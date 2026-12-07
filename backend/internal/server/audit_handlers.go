package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"campusclaw/backend/internal/audit"
	"campusclaw/backend/internal/httpx"
	"campusclaw/backend/internal/jobs"
)

// getJob 返回一条队列任务的状态（供前端轮询）。
// 权限：本班教师可见；学生只能看自己触发的任务（payload.student_id 必须等于会话用户）。
func (s *server) getJob(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_id")
		return
	}
	job, err := s.deps.Queue.Get(r.Context(), id)
	if errors.Is(err, jobs.ErrNoJob) {
		httpx.Fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		httpx.PermanentFailure(w)
		return
	}
	var p jobs.GradingPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil || p.ClassID != session.ClassID {
		httpx.Fail(w, http.StatusNotFound, "not_found")
		return
	}
	if session.Role == "student" && p.StudentID != session.UserID {
		httpx.Fail(w, http.StatusNotFound, "not_found")
		return
	}
	httpx.JSON(w, http.StatusOK, job)
}

// listAudit 查询本班审计记录（仅教师）。
func (s *server) listAudit(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	action := r.URL.Query().Get("action")
	result := r.URL.Query().Get("result")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	items, total, err := s.deps.Audit.List(r.Context(), session.ClassID, action, result, page)
	if err != nil {
		httpx.PermanentFailure(w)
		return
	}
	if items == nil {
		items = []audit.Entry{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "page_size": 50})
}
