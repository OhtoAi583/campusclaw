package auth_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	. "campusclaw/backend/internal/auth"
	"campusclaw/backend/internal/testdb"
)

func TestSessionAndRefreshLifecycle(t *testing.T) {
	pool := testdb.Open(t)
	for _, query := range []string{"INSERT INTO classes(id,name) VALUES(1,'A')", "INSERT INTO users(id,username,password_hash,role,class_id) VALUES(1,'teacher','test','teacher',1)"} {
		if _, err := pool.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	sessions := NewSessionStore(pool, "test-secret", time.Hour)
	raw, _, err := sessions.Create(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	got, err := sessions.Lookup(ctx, raw)
	if err != nil || got.ClassID != 1 {
		t.Fatalf("lookup: %+v %v", got, err)
	}
	if _, err := sessions.ByUserID(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if err := sessions.Invalidate(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.Lookup(ctx, raw); err != ErrNoSession {
		t.Fatal("revoked cookie accepted")
	}
	expired := NewSessionStore(pool, "test-secret", -time.Hour)
	raw, _, err = expired.Create(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expired.Lookup(ctx, raw); err != ErrNoSession {
		t.Fatal("expired cookie accepted")
	}
	if err := sessions.DeleteExpired(ctx); err != nil {
		t.Fatal(err)
	}
	tokens := NewTokenService(pool, "test-secret", time.Minute, time.Hour)
	pair, err := tokens.Issue(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := tokens.Verify(pair.AccessToken)
	if err != nil || claims.Subject != 1 {
		t.Fatalf("verify: %+v %v", claims, err)
	}
	if _, err := tokens.Verify(pair.AccessToken + "x"); err != ErrInvalidToken {
		t.Fatal("tampered JWT accepted")
	}
	expiredTokens := NewTokenService(pool, "test-secret", -time.Minute, time.Hour)
	expiredPair, err := expiredTokens.Issue(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Verify(expiredPair.AccessToken); err != ErrInvalidToken {
		t.Fatal("expired JWT accepted")
	}
	var wg sync.WaitGroup
	var successes atomic.Int64
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := tokens.Refresh(ctx, pair.RefreshToken); err == nil {
				successes.Add(1)
			} else if err != ErrInvalidToken {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("refresh used %d times", successes.Load())
	}
	pair, err = tokens.Issue(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Revoke(ctx, pair.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Refresh(ctx, pair.RefreshToken); err != ErrInvalidToken {
		t.Fatal("revoked refresh accepted")
	}
}

func TestRefreshRollbackOnInsertFailure(t *testing.T) {
	pool := testdb.Open(t)
	for _, query := range []string{"INSERT INTO classes(id,name) VALUES(1,'A')", "INSERT INTO users(id,username,password_hash,role,class_id) VALUES(1,'teacher','test','teacher',1)"} {
		if _, err := pool.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	tokens := NewTokenService(pool, "test-secret", time.Minute, time.Hour)
	ctx := context.Background()
	pair, err := tokens.Issue(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec("CREATE TRIGGER reject_refresh BEFORE INSERT ON refresh_tokens FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='injected failure'"); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Refresh(ctx, pair.RefreshToken); err == nil {
		t.Fatal("expected failure")
	}
	if _, err := pool.Exec("DROP TRIGGER reject_refresh"); err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Refresh(ctx, pair.RefreshToken); err != nil {
		t.Fatalf("failed transaction consumed token: %v", err)
	}
}
