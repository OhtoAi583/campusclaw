package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"campusclaw/backend/internal/assignments"
	"campusclaw/backend/internal/audit"
	"campusclaw/backend/internal/auth"
	"campusclaw/backend/internal/config"
	"campusclaw/backend/internal/db"
	"campusclaw/backend/internal/jobs"
	"campusclaw/backend/internal/kb"
	"campusclaw/backend/internal/materials"
	"campusclaw/backend/internal/platform"
	"campusclaw/backend/internal/search"
	"campusclaw/backend/internal/testdb"
)

func acceptance(t *testing.T) (Deps, *httptest.Server, map[string]string) {
	t.Helper()
	pool := testdb.Open(t)
	hasher, err := auth.NewHasher(4)
	if err != nil {
		t.Fatal(err)
	}
	idx := &kb.Indexer{Embedder: kb.NewHashingEmbedder(512), ChunkSize: 600, Overlap: 80}
	dir := t.TempDir()
	seed := config.Seed{TeacherAPassword: "test-teacher-only", StudentA1Password: "test-student-only", StudentB1Password: "test-other-only"}
	if err := db.Seed(context.Background(), pool, seed, hasher, dir, idx); err != nil {
		t.Fatal(err)
	}
	if err := platform.SeedPlatform(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewSessionStore(pool, "test-session-only", time.Hour)
	query := &search.Service{DB: pool, Embedder: idx.Embedder, TopKMax: 20, QueryMax: 200, MinScore: 0.15}
	queue := &jobs.Queue{DB: pool}
	recorder := audit.Recorder{DB: pool}
	deps := Deps{DB: pool, Hasher: hasher, Sessions: sessions, Tokens: auth.NewTokenService(pool, "test-jwt-only", time.Minute, time.Hour),
		Limiter: auth.NewLimiter(5, time.Minute, time.Minute), Platform: platform.NewStore(pool), Search: query, Queue: queue, Audit: recorder,
		Config:      config.Config{Grading: config.Grading{AnswerMaxChars: 4000}, Search: config.Search{Timeout: time.Second}},
		Materials:   &materials.Handler{Store: materials.NewStore(pool).WithIndexer(idx), UploadDir: dir, MaxUploadBytes: 2 << 20, Audit: recorder},
		Assignments: &assignments.Service{DB: pool, Queue: queue, PassScore: 60},
	}
	srv := httptest.NewServer(New(deps))
	t.Cleanup(srv.Close)
	cookies := map[string]string{}
	for _, name := range []string{"teacher_a", "student_a1", "student_b1"} {
		var id int64
		if err := pool.QueryRow("SELECT id FROM users WHERE username=?", name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		token, _, err := sessions.Create(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		cookies[name] = "campusclaw_session=" + token
	}
	return deps, srv, cookies
}

func call(t *testing.T, base, method, path, cookie string, body any, want int) []byte {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, base+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != want {
		t.Fatalf("%s %s: want %d got %d %s", method, path, want, resp.StatusCode, raw)
	}
	return raw
}

func TestHTTPAuthorizationAndIsolation(t *testing.T) {
	deps, srv, c := acceptance(t)
	call(t, srv.URL, "GET", "/api/assignments", "", nil, 401)
	call(t, srv.URL, "POST", "/api/assignments", c["student_a1"], map[string]string{}, 403)
	call(t, srv.URL, "GET", "/api/audit", c["student_a1"], nil, 403)
	call(t, srv.URL, "PATCH", "/api/apps/kb-qa", c["student_a1"], map[string]any{}, 403)
	call(t, srv.URL, "POST", "/api/search", c["student_a1"], map[string]any{"query": "", "top_k": 3}, 400)
	call(t, srv.URL, "POST", "/api/login", "", map[string]string{"username": "' OR 1=1 --", "password": "bad"}, 401)
	result, err := deps.DB.Exec(`INSERT INTO llm_calls
		(app_id,user_id,class_id,conversation_id,model,status,request_json,response_json,tools_json)
		VALUES ('kb-qa',1,1,'private-teacher-call','test','ok','{}','{}','[]')`)
	if err != nil {
		t.Fatal(err)
	}
	callID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"student_a1", "student_b1"} {
		hidden := call(t, srv.URL, "GET", fmt.Sprintf("/api/llm-calls/%d", callID), c[account], nil, 404)
		absent := call(t, srv.URL, "GET", "/api/llm-calls/999999", c[account], nil, 404)
		if !bytes.Equal(hidden, absent) {
			t.Fatal("model call existence leaked")
		}
		raw := call(t, srv.URL, "GET", "/api/llm-calls?conversation_id=private-teacher-call", c[account], nil, 200)
		var list struct {
			Items []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(raw, &list); err != nil || len(list.Items) != 0 {
			t.Fatalf("model calls leaked to %s: %s", account, raw)
		}
	}
	call(t, srv.URL, "GET", fmt.Sprintf("/api/llm-calls/%d", callID), c["teacher_a"], nil, 200)
	stream := "data: {\"choices\":[]}\n\ndata: [DONE]\n\n"
	if _, err := deps.DB.Exec("UPDATE llm_calls SET response_json=?, tools_json=NULL WHERE id=?", stream, callID); err != nil {
		t.Fatal(err)
	}
	rawCall := call(t, srv.URL, "GET", fmt.Sprintf("/api/llm-calls/%d", callID), c["teacher_a"], nil, 200)
	var document struct {
		ID       int64  `json:"id"`
		Response string `json:"response"`
	}
	if err := json.Unmarshal(rawCall, &document); err != nil || document.ID != callID || document.Response != stream {
		t.Fatalf("SSE evidence must remain a valid JSON document: %s (%v)", rawCall, err)
	}
	var material int64
	if err := deps.DB.QueryRow("SELECT id FROM materials WHERE class_id=1 LIMIT 1").Scan(&material); err != nil {
		t.Fatal(err)
	}
	denied := call(t, srv.URL, "GET", fmt.Sprintf("/api/materials/%d", material), c["student_b1"], nil, 404)
	missing := call(t, srv.URL, "GET", "/api/materials/999999", c["student_b1"], nil, 404)
	if !bytes.Equal(denied, missing) {
		t.Fatal("existence leaked")
	}
	for _, mode := range []string{"keyword", "vector", "hybrid"} {
		raw := call(t, srv.URL, "POST", "/api/search", c["student_b1"], map[string]any{"query": "语文阅读课 概括能力 仿写", "mode": mode, "top_k": 3}, 200)
		var result struct {
			Count int `json:"count"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		if result.Count != 0 {
			t.Fatalf("%s leaked class A knowledge: %s", mode, raw)
		}
	}
	teacher := auth.Session{UserID: 1, ClassID: 1, Role: "teacher"}
	a, err := deps.Assignments.CreateAssignment(context.Background(), teacher, "Question", "Answer", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/assignments/%d/submit", a.ID)
	call(t, srv.URL, "POST", path, c["student_b1"], map[string]string{"content": "attack"}, 404)
	raw := call(t, srv.URL, "POST", path, c["student_a1"], map[string]string{"content": "answer"}, 202)
	var submitted struct {
		Job        int64 `json:"job_id"`
		Submission int64 `json:"submission_id"`
	}
	if err := json.Unmarshal(raw, &submitted); err != nil {
		t.Fatal(err)
	}
	call(t, srv.URL, "GET", fmt.Sprintf("/api/jobs/%d", submitted.Job), c["student_b1"], nil, 404)
	call(t, srv.URL, "POST", fmt.Sprintf("/api/submissions/%d/grade", submitted.Submission), c["student_a1"], map[string]int{"score": 100}, 403)
	call(t, srv.URL, "GET", "/ready", "", nil, 200)
	deps.DB.Close()
	call(t, srv.URL, "GET", "/health", "", nil, 200)
	call(t, srv.URL, "GET", "/ready", "", nil, 503)
}

// Opt-in load measurement uses real HTTP and SQL, excluding model execution.
func TestHTTPPerformance(t *testing.T) {
	if os.Getenv("RUN_BENCH") != "1" {
		t.Skip("set RUN_BENCH=1")
	}
	deps, srv, c := acceptance(t)
	teacher := auth.Session{UserID: 1, ClassID: 1, Role: "teacher"}
	var id int64
	for i := 0; i < 300; i++ {
		a, err := deps.Assignments.CreateAssignment(context.Background(), teacher, fmt.Sprintf("Task %d", i), "Answer", time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		id = a.ID
	}
	cases := []struct{ name, method, path, cookie, body string }{
		{"query", "GET", "/api/assignments", c["teacher_a"], ""},
		{"submit", "POST", fmt.Sprintf("/api/assignments/%d/submit", id), c["student_a1"], `{"content":"benchmark answer"}`},
		{"search", "POST", "/api/search", c["student_a1"], `{"query":"导入环节","top_k":3,"mode":"hybrid"}`},
	}
	for _, tc := range cases {
		for _, concurrency := range []int{1, 5, 20} {
			var mu sync.Mutex
			var durations []float64
			var failures atomic.Int64
			var wg sync.WaitGroup
			started := time.Now()
			until := started.Add(2 * time.Second)
			for i := 0; i < concurrency; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for time.Now().Before(until) {
						req, _ := http.NewRequest(tc.method, srv.URL+tc.path, bytes.NewBufferString(tc.body))
						req.Header.Set("Cookie", tc.cookie)
						req.Header.Set("Content-Type", "application/json")
						begin := time.Now()
						resp, err := http.DefaultClient.Do(req)
						if err != nil {
							failures.Add(1)
						} else {
							io.Copy(io.Discard, resp.Body)
							resp.Body.Close()
							if resp.StatusCode >= 400 {
								failures.Add(1)
							}
						}
						mu.Lock()
						durations = append(durations, float64(time.Since(begin).Microseconds())/1000)
						mu.Unlock()
					}
				}()
			}
			wg.Wait()
			elapsed := time.Since(started).Seconds()
			sort.Float64s(durations)
			if len(durations) == 0 {
				t.Fatal("no samples")
			}
			p95 := durations[int(float64(len(durations)-1)*0.95)]
			fmt.Printf("BENCH endpoint=%s concurrency=%d samples=%d rps=%.2f p95_ms=%.2f errors=%d\n", tc.name, concurrency, len(durations), float64(len(durations))/elapsed, p95, failures.Load())
			if failures.Load() != 0 {
				t.Error("load errors")
			}
			if os.Getenv("BENCH_GATE") == "1" && (p95 > 1500 || float64(len(durations))/elapsed < 10) {
				t.Error("performance threshold exceeded")
			}
		}
	}
}
