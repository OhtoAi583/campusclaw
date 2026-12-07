// Package jobs 是数据库消息队列与消费者：
// jobs 表承载任务，worker 用 FOR UPDATE SKIP LOCKED 租约取任务，失败按次数重试。
// 与真实 MQ 的语义映射（解耦/削峰/重试/幂等消费）见 README「异步批改」一节。
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// ErrNoJob 表示当前没有可执行的任务，worker 会退避后继续轮询。
var ErrNoJob = errors.New("no pending job")

// Payload 是批改任务的载荷：是谁对哪份作业。
type GradingPayload struct {
	AssignmentID int64 `json:"assignment_id"`
	StudentID    int64 `json:"student_id"`
	ClassID      int64 `json:"class_id"`
	Revision     int64 `json:"revision"`
}

// Job 是一条队列任务。
type Job struct {
	ID       int64           `json:"id"`
	Type     string          `json:"type"`
	Payload  json.RawMessage `json:"payload"`
	Status   string          `json:"status"`
	Attempts int             `json:"attempts"`
	Error    string          `json:"error,omitempty"`
	Created  string          `json:"created_at"`
	Details  *GradingPayload `json:"details,omitempty"`
}

// TerminalError 包装不可重试的失败（如技能停用、输出无法解析），队列直接置 failed。
// 未包装的错误默认可重试——网关抖动是常态，不该为一次 502 就记失败。
type TerminalError struct{ Err error }

func (e TerminalError) Error() string { return e.Err.Error() }
func (e TerminalError) Unwrap() error { return e.Err }

// IsRetryable 判定一次失败应重试（返回 true）还是直接置 failed。
func IsRetryable(err error) bool {
	var terminal TerminalError
	return !errors.As(err, &terminal)
}

// Queue 是 jobs 表的存取层。
type Queue struct {
	DB         *sql.DB
	Now        func() time.Time
	StaleAfter time.Duration // 卡死 running 任务租约过期时间
}

func (q *Queue) now() time.Time {
	if q.Now != nil {
		return q.Now()
	}
	return time.Now()
}

func (q *Queue) staleAfter() time.Duration {
	if q.StaleAfter > 0 {
		return q.StaleAfter
	}
	return 10 * time.Minute
}

// Enqueue 入队任务；同一 dedupe_key 幂等——重复入队返回已存在的任务而不是再造一条。
func (q *Queue) Enqueue(ctx context.Context, typ string, payload any, dedupeKey string) (jobID int64, created bool, err error) {
	return enqueue(ctx, q.DB, typ, payload, dedupeKey)
}

// EnqueueTx shares the business transaction, so no submission can outlive a failed enqueue.
func (q *Queue) EnqueueTx(ctx context.Context, tx *sql.Tx, typ string, payload any, dedupeKey string) (int64, bool, error) {
	return enqueue(ctx, tx, typ, payload, dedupeKey)
}

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func enqueue(ctx context.Context, db executor, typ string, payload any, dedupeKey string) (jobID int64, created bool, err error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, false, err
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO jobs (type, payload_json, dedupe_key) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE id = id`, typ, string(data), dedupeKey)
	if err != nil {
		return 0, false, fmt.Errorf("入队失败: %w", err)
	}
	id, _ := res.LastInsertId()
	if id == 0 {
		// 命中唯一键：拿回既有任务 id。
		var existing int64
		if err := db.QueryRowContext(ctx, `SELECT id FROM jobs WHERE dedupe_key = ?`, dedupeKey).Scan(&existing); err != nil {
			return 0, false, fmt.Errorf("回读幂等任务失败: %w", err)
		}
		return existing, false, nil
	}
	return id, true, nil
}

// Lease 以 SELECT ... FOR UPDATE SKIP LOCKED 取一条待执行（或租约已过期的）任务并标 running。
// 事务提交即生效；同一事务同时判断 attempts，避免并发消费者拿到同一行。
func (q *Queue) Lease(ctx context.Context) (Job, error) {
	tx, err := q.DB.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()

	cutoff := q.now().Add(-q.staleAfter()).UTC()
	var job Job
	var payload string
	var errText sql.NullString
	var created time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT id, type, payload_json, status, attempts, COALESCE(error,''), created_at
		FROM jobs
		WHERE status = 'pending' OR (status = 'running' AND leased_at < ?)
		ORDER BY id LIMIT 1
		FOR UPDATE SKIP LOCKED`, cutoff).
		Scan(&job.ID, &job.Type, &payload, &job.Status, &job.Attempts, &errText, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNoJob
	}
	if err != nil {
		return Job{}, fmt.Errorf("租约取任务失败: %w", err)
	}
	job.Payload = json.RawMessage(payload)
	job.Error = errText.String
	job.Created = created.UTC().Format(time.RFC3339)

	if _, err := tx.ExecContext(ctx, `
		UPDATE jobs SET status = 'running', attempts = attempts + 1, leased_at = ?, updated_at = ?
		WHERE id = ?`, q.now().UTC(), q.now().UTC(), job.ID); err != nil {
		return Job{}, fmt.Errorf("租约标记失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Job{}, fmt.Errorf("租约提交失败: %w", err)
	}
	return job, nil
}

// Succeed 标记任务成功。
func (q *Queue) Succeed(ctx context.Context, id int64) error {
	_, err := q.DB.ExecContext(ctx, `
		UPDATE jobs SET status = 'succeeded', updated_at = ? WHERE id = ?`, q.now().UTC(), id)
	return err
}

// Fail 按 attempts 决定放回 pending 重试还是置 failed。
func (q *Queue) Fail(ctx context.Context, id, currentAttempts int64, maxAttempts int, cause error) error {
	status := "pending"
	if int(currentAttempts) >= maxAttempts {
		status = "failed"
	}
	_, err := q.DB.ExecContext(ctx, `
		UPDATE jobs SET status = ?, error = ?, updated_at = ? WHERE id = ?`,
		status, truncateRunes(cause.Error(), 500), q.now().UTC(), id)
	return err
}

// Get 读取单条任务（供轮询）；不存在的返回 ErrNoJob。
func (q *Queue) Get(ctx context.Context, id int64) (Job, error) {
	var j Job
	var payload string
	var errText sql.NullString
	var created time.Time
	err := q.DB.QueryRowContext(ctx, `
		SELECT id, type, payload_json, status, attempts, COALESCE(error,''), created_at
		FROM jobs WHERE id = ?`, id).
		Scan(&j.ID, &j.Type, &payload, &j.Status, &j.Attempts, &errText, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNoJob
	}
	if err != nil {
		return Job{}, err
	}
	j.Payload = json.RawMessage(payload)
	j.Error = errText.String
	j.Created = created.UTC().Format(time.RFC3339)
	return j, nil
}

// Worker 绑定任务类型与处理器，循环消费。
type Worker struct {
	Queue        *Queue
	Handlers     map[string]Handler
	MaxAttempts  int
	PollInterval time.Duration
	OnFailure    func(context.Context, json.RawMessage, error)
}

// Handler 处理一条任务；返回可重试错误重走队列，返回 RetryError{} 包装的错误直接失败。
type Handler func(ctx context.Context, payload json.RawMessage) error

// Run 循环到 ctx 结束；租约与处理拆开，处理期间崩溃由 stale 回收兜底。
func (w *Worker) Run(ctx context.Context) {
	interval := w.PollInterval
	if interval <= 0 {
		interval = time.Second
	}
	maxAttempts := w.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.once(ctx, maxAttempts)
		}
	}
}

func (w *Worker) once(ctx context.Context, maxAttempts int) {
	job, err := w.Queue.Lease(ctx)
	if errors.Is(err, ErrNoJob) {
		return
	}
	if err != nil {
		slog.Warn("队列租约失败", "error", err)
		return
	}
	handler, ok := w.Handlers[job.Type]
	if !ok {
		_ = w.Queue.Fail(ctx, job.ID, int64(job.Attempts+1), maxAttempts, TerminalError{Err: fmt.Errorf("未知任务类型: %s", job.Type)})
		slog.Warn("未知任务类型", "job", job.ID, "type", job.Type)
		return
	}
	if err := handler(ctx, job.Payload); err != nil {
		if (!IsRetryable(err) || job.Attempts+1 >= maxAttempts) && w.OnFailure != nil {
			w.OnFailure(ctx, job.Payload, err)
		}
		if !IsRetryable(err) {
			_ = w.Queue.Fail(ctx, job.ID, int64(maxAttempts), maxAttempts, err)
			slog.Warn("任务不可重试，直接失败", "job", job.ID, "type", job.Type, "error", err)
			return
		}
		_ = w.Queue.Fail(ctx, job.ID, int64(job.Attempts+1), maxAttempts, err)
		slog.Warn("任务失败，等待重试", "job", job.ID, "type", job.Type, "attempts", job.Attempts+1, "error", err)
		return
	}
	if err := w.Queue.Succeed(ctx, job.ID); err != nil {
		slog.Warn("标记成功失败", "job", job.ID, "error", err)
	}
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
