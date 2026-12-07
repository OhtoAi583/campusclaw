// Package audit 提供可查询的审计记录：旁路写入 audit_logs，
// 失败只记日志、绝不阻断业务（审计是证据，不是业务前置）。
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"campusclaw/backend/internal/auth"
)

// Entry 是一条审计记录。
type Entry struct {
	ID       int64  `json:"id"`
	ActorID  int64  `json:"actor_id"`
	Actor    string `json:"actor"`
	Role     string `json:"role"`
	ClassID  int64  `json:"class_id"`
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Result   string `json:"result"`
	Detail   any    `json:"detail,omitempty"`
	IP       string `json:"ip"`
	Created  string `json:"created_at"`
}

// Recorder 写入审计。DB 直连写入——事件必须落库，但败了只能留日志，
// 因为业务已经走完了，不能把已完成动作回头判失败。
type Recorder struct{ DB *sql.DB }

// Record 写入一条审计；任何错误都降级为 slog。
// Recorder 未装配（DB 为 nil）时直接忽略——审计是旁路，不该为装配遗漏拖垮业务。
func (r Recorder) Record(ctx context.Context, e Entry) {
	if r.DB == nil {
		return
	}
	detail := []byte(nil)
	if e.Detail != nil {
		if raw, err := json.Marshal(e.Detail); err == nil {
			detail = raw
		}
	}
	if _, err := r.DB.ExecContext(ctx, `
		INSERT INTO audit_logs (actor_id, role, class_id, action, resource, result, detail_json, ip)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ActorID, e.Role, e.ClassID, e.Action, e.Resource, e.Result, string(detail), e.IP); err != nil {
		slog.Warn("审计写入失败（业务不受影响）", "action", e.Action, "error", err)
	}
}

// RecordFor 是会话视角的快捷写入：操作者、角色、班级一律取自服务端会话。
func (r Recorder) RecordFor(ctx context.Context, session auth.Session, action, resource, result string, ip string, detail any) {
	r.Record(ctx, Entry{
		ActorID: session.UserID, Role: session.Role, ClassID: session.ClassID,
		Action: action, Resource: resource, Result: result, IP: ip, Detail: detail,
	})
}

// List 查询审计：仅本班（class_id = 会话班级）或未分班事件（class_id = 0）。
// JOIN users 拼操作者名，WHERE 一律带表前缀，避免列名在两张表上歧义。
func (r Recorder) List(ctx context.Context, classID int64, action, result string, page int) (items []Entry, total int, err error) {
	const pageSize = 50
	where := `(a.class_id = ? OR a.class_id = 0)`
	args := []any{classID}
	if action != "" {
		where += ` AND a.action = ?`
		args = append(args, action)
	}
	if result != "" {
		where += ` AND a.result = ?`
		args = append(args, result)
	}
	if err := r.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs a WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计审计失败: %w", err)
	}
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * pageSize
	rows, err := r.DB.QueryContext(ctx, `
		SELECT a.id, a.actor_id, COALESCE(u.username,''), a.role, a.class_id, a.action, a.resource,
		       a.result, a.detail_json, a.ip, a.created_at
		FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_id
		WHERE `+where+`
		ORDER BY a.id DESC LIMIT ? OFFSET ?`, append(args, pageSize, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("读取审计失败: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e Entry
		var detail sql.NullString
		var created time.Time
		if err := rows.Scan(&e.ID, &e.ActorID, &e.Actor, &e.Role, &e.ClassID, &e.Action, &e.Resource,
			&e.Result, &detail, &e.IP, &created); err != nil {
			return nil, 0, err
		}
		e.Created = created.UTC().Format(time.RFC3339)
		if detail.Valid && detail.String != "" {
			var d any
			if json.Unmarshal([]byte(detail.String), &d) == nil {
				e.Detail = d
			}
		}
		items = append(items, e)
	}
	return items, total, rows.Err()
}

// Denied 是越权/拒绝类记录的统一结果文案，避免各处写法漂移难以检索。
const (
	ResultOK     = "ok"
	ResultDenied = "denied"
	ResultFailed = "failed"
)

// Lookup 辅助：把 sql.ErrNoRows 映射为"查不到"的哨兵错误。
var ErrNotFound = errors.New("audit entry not found")
