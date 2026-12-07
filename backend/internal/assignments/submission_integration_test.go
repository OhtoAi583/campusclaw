package assignments

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"campusclaw/backend/internal/auth"
	"campusclaw/backend/internal/jobs"
	"campusclaw/backend/internal/kb"
	"campusclaw/backend/internal/llm"
	"campusclaw/backend/internal/platform"
	"campusclaw/backend/internal/search"
	"campusclaw/backend/internal/testdb"
)

func fixture(t *testing.T) (*Service, auth.Session, int64) {
	t.Helper()
	pool := testdb.Open(t)
	statements := []string{
		"INSERT INTO classes (id,name) VALUES (1,'A'),(2,'B')",
		"INSERT INTO users (id,username,password_hash,role,class_id) VALUES (1,'teacher','test','teacher',1),(2,'student','test','student',1),(3,'other','test','student',2)",
	}
	for _, q := range statements {
		if _, err := pool.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{DB: pool, Queue: &jobs.Queue{DB: pool}, PassScore: 60}
	teacher := auth.Session{UserID: 1, ClassID: 1, Role: "teacher"}
	a, err := s.CreateAssignment(context.Background(), teacher, "Question", "Answer", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return s, auth.Session{UserID: 2, ClassID: 1, Role: "student"}, a.ID
}

func TestLateGradingCannotOverwriteResubmission(t *testing.T) {
	s, student, id := fixture(t)
	if err := platform.SeedPlatform(context.Background(), s.DB); err != nil {
		t.Fatal(err)
	}
	s.Platform = platform.NewStore(s.DB)
	s.Search = &search.Service{DB: s.DB, Embedder: kb.NewHashingEmbedder(512), TopKMax: 20, QueryMax: 200, MinScore: 0.15}
	s.ContextTopK = 3
	entered, release := make(chan struct{}), make(chan struct{})
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "分数：80\nGood"}}}})
	}))
	defer gateway.Close()
	s.LLM = llm.New(gateway.URL, "test-only", 5*time.Second)
	sub, job, err := s.Submit(context.Background(), student, id, "first")
	if err != nil {
		t.Fatal(err)
	}
	j, err := s.Queue.Get(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	var p jobs.GradingPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.GradeSubmission(context.Background(), p) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("grading failed before model: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("model was not called")
	}
	_, _, err = s.Submit(context.Background(), student, id, "second")
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	current, err := s.GetSubmission(context.Background(), student, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Content != "second" || current.AIScore != nil || current.Status != "grading" {
		t.Fatalf("stale result applied: %+v", current)
	}
	s.FailJob(context.Background(), p)
	current, err = s.GetSubmission(context.Background(), student, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != "grading" {
		t.Fatal("stale failure overwrote current revision")
	}
}

func TestTeacherScoreSurvivesResubmission(t *testing.T) {
	s, student, id := fixture(t)
	sub, _, err := s.Submit(context.Background(), student, id, "first")
	if err != nil {
		t.Fatal(err)
	}
	teacher := auth.Session{UserID: 1, ClassID: 1, Role: "teacher"}
	if _, err := s.Grade(context.Background(), teacher, sub.ID, 91); err != nil {
		t.Fatal(err)
	}
	sub, _, err = s.Submit(context.Background(), student, id, "second")
	if err != nil {
		t.Fatal(err)
	}
	if sub.EffectiveScore == nil || *sub.EffectiveScore != 91 {
		t.Fatal("teacher score lost")
	}
}

func TestLateExplanationCannotOverwriteResubmission(t *testing.T) {
	s, student, id := fixture(t)
	ctx := context.Background()
	if err := platform.SeedPlatform(ctx, s.DB); err != nil {
		t.Fatal(err)
	}
	s.Platform = platform.NewStore(s.DB)
	s.Search = &search.Service{DB: s.DB, Embedder: kb.NewHashingEmbedder(512), TopKMax: 20, QueryMax: 200, MinScore: 0.15}
	s.ContextTopK = 3
	sub, _, err := s.Submit(ctx, student, id, "first")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("UPDATE submissions SET status='graded',ai_score=20,ai_feedback='incomplete' WHERE id=?", sub.ID); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "old explanation"}}}})
	}))
	defer gateway.Close()
	defer unblock()
	s.LLM = llm.New(gateway.URL, "test-only", 5*time.Second)
	done := make(chan error, 1)
	go func() { _, err := s.Explain(ctx, student, sub.ID); done <- err }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("explanation failed before model: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("model not called")
	}
	if _, _, err := s.Submit(ctx, student, id, "second"); err != nil {
		t.Fatal(err)
	}
	unblock()
	if err := <-done; err != ErrSubmissionChanged {
		t.Fatalf("want stale conflict, got %v", err)
	}
	current, err := s.GetSubmission(ctx, student, sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Explanation != "" || current.Content != "second" {
		t.Fatalf("stale explanation applied: %+v", current)
	}
}

func scalar(t *testing.T, pool *sql.DB, q string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSubmitRollbackWhenQueueFails(t *testing.T) {
	s, student, id := fixture(t)
	if _, err := s.DB.Exec("CREATE TRIGGER reject_jobs BEFORE INSERT ON jobs FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'injected queue failure'"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Submit(context.Background(), student, id, "first answer"); err == nil {
		t.Fatal("expected injected failure")
	}
	if n := scalar(t, s.DB, "SELECT COUNT(*) FROM submissions"); n != 0 {
		t.Fatalf("orphan submissions after rollback: %d", n)
	}
}

func TestConcurrentIdenticalSubmissions(t *testing.T) {
	s, student, id := fixture(t)
	var wg sync.WaitGroup
	results := make(chan int64, 20)
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, job, err := s.Submit(context.Background(), student, id, "same answer")
			if err != nil {
				errs <- err
			} else {
				results <- job
			}
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var first int64
	for job := range results {
		if first == 0 {
			first = job
		}
		if job != first {
			t.Errorf("duplicate job: %d != %d", job, first)
		}
	}
	if n := scalar(t, s.DB, "SELECT COUNT(*) FROM jobs"); n != 1 {
		t.Fatalf("want one job, got %d", n)
	}
}

func TestFailedOverwriteKeepsPreviousAnswer(t *testing.T) {
	s, student, id := fixture(t)
	if _, _, err := s.Submit(context.Background(), student, id, "original"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("CREATE TRIGGER reject_jobs BEFORE INSERT ON jobs FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'injected queue failure'"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Submit(context.Background(), student, id, "replacement"); err == nil {
		t.Fatal("expected failure")
	}
	sub, err := s.GetMySubmission(context.Background(), student, id)
	if err != nil {
		t.Fatal(err)
	}
	if sub.Content != "original" {
		t.Fatalf("failed transaction overwrote answer: %q", sub.Content)
	}
}

func TestSubmissionAuthorization(t *testing.T) {
	s, student, id := fixture(t)
	sub, _, err := s.Submit(context.Background(), student, id, "answer")
	if err != nil {
		t.Fatal(err)
	}
	other := auth.Session{UserID: 3, ClassID: 2, Role: "student"}
	for _, target := range []int64{id, 999999} {
		if _, _, err := s.Submit(context.Background(), other, target, "attack"); err != ErrNotFound {
			t.Fatal(fmt.Sprintf("cross-class or missing assignment: %v", err))
		}
	}
	if _, err := s.GetSubmission(context.Background(), other, sub.ID); err != ErrNotFound {
		t.Fatalf("cross-class submission: %v", err)
	}
}
