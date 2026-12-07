package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestWorkerRetryExhaustionAndRecovery(t *testing.T) {
	pool := openTestDB(t)
	q := &Queue{DB: pool}
	id, _, err := q.Enqueue(context.Background(), "grading", GradingPayload{}, "retry")
	if err != nil {
		t.Fatal(err)
	}
	notified := 0
	w := &Worker{Queue: q, Handlers: map[string]Handler{"grading": func(context.Context, json.RawMessage) error { return errors.New("injected timeout") }}, OnFailure: func(context.Context, json.RawMessage, error) { notified++ }}
	for attempt := 1; attempt <= 3; attempt++ {
		w.once(context.Background(), 3)
		j, err := q.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		want := "pending"
		if attempt == 3 {
			want = "failed"
		}
		if j.Status != want || j.Attempts != attempt {
			t.Fatalf("attempt %d: %+v", attempt, j)
		}
	}
	if notified != 1 {
		t.Fatalf("terminal callback count %d", notified)
	}
	id, _, err = q.Enqueue(context.Background(), "grading", GradingPayload{}, "recover")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Lease(context.Background()); err != nil {
		t.Fatal(err)
	}
	q.Now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	leased, err := q.Lease(context.Background())
	if err != nil || leased.ID != id {
		t.Fatalf("stale job not recovered: %+v %v", leased, err)
	}
}
