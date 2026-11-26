// 队列状态机的端到端测试：需要真实 MySQL（Jobs 表已由迁移建立）。
// 用法：JOBS_TEST_DSN='user:pass@tcp(127.0.0.1:3306)/campusclaw?parseTime=true' go test ./internal/jobs/
// 未设置时跳过，不与 CI/本机单测路径耦合。
package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"

	_ "github.com/go-sql-driver/mysql"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("JOBS_TEST_DSN")
	if dsn == "" {
		t.Skip("JOBS_TEST_DSN 未设置，跳过队列集成测试")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func cleanupRow(t *testing.T, db *sql.DB, dedupe string) {
	t.Helper()
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM jobs WHERE dedupe_key = ?`, dedupe)
	})
}

// 入队幂等：同一 dedupe_key 两次入队必须指向同一条任务。
func TestEnqueueIdempotent(t *testing.T) {
	db := openTestDB(t)
	q := &Queue{DB: db}
	key := fmt.Sprintf("test:enqueue:%s", t.Name())
	cleanupRow(t, db, key)

	id1, created1, err := q.Enqueue(context.Background(), "grading", GradingPayload{AssignmentID: 1, StudentID: 2, ClassID: 1}, key)
	if err != nil || !created1 {
		t.Fatalf("首次入队应为 created: err=%v created=%v", err, created1)
	}
	id2, created2, err := q.Enqueue(context.Background(), "grading", GradingPayload{AssignmentID: 1, StudentID: 2, ClassID: 1}, key)
	if err != nil {
		t.Fatalf("二次入队失败: %v", err)
	}
	if created2 || id1 != id2 {
		t.Fatalf("同一 dedupe_key 必须幂等: id1=%d id2=%d created2=%v", id1, id2, created2)
	}
}

// 租约-重试-失败状态机：pending → running(attempts+1) → 失败后回到 pending → 达到上限置 failed。
func TestLeaseRetryFailStateMachine(t *testing.T) {
	db := openTestDB(t)
	q := &Queue{DB: db}
	key := fmt.Sprintf("test:state:%s", t.Name())
	cleanupRow(t, db, key)

	id, _, err := q.Enqueue(context.Background(), "grading", GradingPayload{AssignmentID: 1, StudentID: 2, ClassID: 1}, key)
	if err != nil {
		t.Fatalf("入队失败: %v", err)
	}

	job, err := q.Lease(context.Background())
	if err != nil {
		t.Fatalf("租约失败: %v", err)
	}
	if job.ID != id || job.Attempts != 0 {
		t.Fatalf("租约到的任务不符: %+v（期望 id=%d attempts=0，attempts 自增在写库侧）", job, id)
	}

	// 模拟失败两次（未到上限）后回到 pending。
	for round := 1; round <= 2; round++ {
		if err := q.Fail(context.Background(), id, int64(round), 3, errors.New("gateway 502")); err != nil {
			t.Fatalf("Fail 失败: %v", err)
		}
		got, err := q.Get(context.Background(), id)
		if err != nil || got.Status != "pending" {
			t.Fatalf("第 %d 次失败后应回 pending，实际 %+v err=%v", round, got, err)
		}
		if _, err := q.Lease(context.Background()); err != nil {
			t.Fatalf("重新租约失败: %v", err)
		}
	}

	// 第三次失败达到上限，置 failed 且不再可被租约。
	if err := q.Fail(context.Background(), id, 3, 3, errors.New("gateway 502")); err != nil {
		t.Fatalf("Fail 失败: %v", err)
	}
	got, err := q.Get(context.Background(), id)
	if err != nil || got.Status != "failed" {
		t.Fatalf("达到重试上限应为 failed，实际 %+v err=%v", got, err)
	}
	if _, err := q.Lease(context.Background()); !errors.Is(err, ErrNoJob) {
		t.Fatalf("failed 任务不应再被租约，err=%v", err)
	}
}

// 成功路径：Succeed 后任务不再被租约。
func TestSucceedNotReLeased(t *testing.T) {
	db := openTestDB(t)
	q := &Queue{DB: db}
	key := fmt.Sprintf("test:succeed:%s", t.Name())
	cleanupRow(t, db, key)

	id, _, err := q.Enqueue(context.Background(), "grading", GradingPayload{AssignmentID: 1, StudentID: 2, ClassID: 1}, key)
	if err != nil {
		t.Fatalf("入队失败: %v", err)
	}
	job, err := q.Lease(context.Background())
	if err != nil || job.ID != id {
		t.Fatalf("租约失败: %v (%+v)", err, job)
	}
	if err := q.Succeed(context.Background(), id); err != nil {
		t.Fatalf("Succeed 失败: %v", err)
	}
	if _, err := q.Lease(context.Background()); !errors.Is(err, ErrNoJob) {
		t.Fatalf("succeeded 任务不应再被租约，err=%v", err)
	}
}
