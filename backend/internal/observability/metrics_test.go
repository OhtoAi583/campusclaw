package observability

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsAndSSE(t *testing.T) {
	m := New(nil)
	m.Skill("solve-guide", nil)
	m.Skill("assignment-grading", errors.New("injected"))
	w := httptest.NewRecorder()
	m.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Pattern = "POST /api/chat/stream"
		w.(http.Flusher).Flush()
		w.Write([]byte("data: {}\n\n"))
	})).ServeHTTP(w, httptest.NewRequest("POST", "/api/chat/stream", nil))
	if !w.Flushed {
		t.Fatal("stream buffering introduced")
	}
	out := httptest.NewRecorder()
	m.Handler().ServeHTTP(out, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{`skill_invocations_total{skill="solve-guide",status="ok"} 1`, `skill_invocations_total{skill="assignment-grading",status="error"} 1`, `http_request_duration_seconds_count`, `grading_queue_depth -1`} {
		if !strings.Contains(out.Body.String(), want) {
			t.Fatalf("missing metric %s", want)
		}
	}
}
