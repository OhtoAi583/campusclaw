package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"campusclaw/backend/internal/assignments"
	"campusclaw/backend/internal/audit"
	"campusclaw/backend/internal/httpx"
)

// createAssignment 教师为本班发布作业。截止时间接受 RFC3339（前端 <input type="datetime-local"> 拼秒）。
func (s *server) createAssignment(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req struct {
		Title    string `json:"title"`
		Prompt   string `json:"prompt"`
		Deadline string `json:"deadline"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request")
		return
	}
	title, prompt := strings.TrimSpace(req.Title), strings.TrimSpace(req.Prompt)
	if title == "" || len([]rune(title)) > 120 || prompt == "" || len([]rune(prompt)) > 3000 {
		httpx.Fail(w, http.StatusBadRequest, "invalid_fields")
		return
	}
	deadline, err := time.Parse(time.RFC3339, strings.TrimSpace(req.Deadline))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_deadline")
		return
	}
	a, err := s.deps.Assignments.CreateAssignment(r.Context(), session, title, prompt, deadline)
	switch {
	case errors.Is(err, assignments.ErrDeadlinePassed):
		httpx.Fail(w, http.StatusBadRequest, "invalid_deadline")
	case err != nil:
		slog.Error("发布作业失败", "error", err)
		httpx.PermanentFailure(w)
	default:
		s.deps.Audit.RecordFor(r.Context(), session, "assignment.create", "assignment", audit.ResultOK, clientIP(r),
			map[string]any{"assignment_id": a.ID, "title": title, "deadline": deadline.Format(time.RFC3339)})
		slog.Info("发布作业", "assignment_id", a.ID, "class_id", session.ClassID, "title", title, "deadline", deadline)
		httpx.JSON(w, http.StatusCreated, a)
	}
}

// listAssignments 列出本班作业（教师附提交数，学生附自己的状态）。
func (s *server) listAssignments(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	items, err := s.deps.Assignments.ListAssignments(r.Context(), session)
	if err != nil {
		slog.Error("读取作业列表失败", "error", err)
		httpx.PermanentFailure(w)
		return
	}
	if items == nil {
		items = []assignments.Assignment{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "class_id": session.ClassID})
}

// submitAssignment 学生提交或覆盖重交，批改任务入队异步执行（迭代 5）：
// 立即返回 202 + job_id；前端轮询 GET /api/jobs/{id} 直到批改完成。
func (s *server) submitAssignment(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	assignmentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_id")
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request")
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" || len([]rune(content)) > s.deps.Config.Grading.AnswerMaxChars {
		httpx.Fail(w, http.StatusBadRequest, "invalid_content")
		return
	}
	sub, jobID, err := s.deps.Assignments.Submit(r.Context(), session, assignmentID, content)
	switch {
	case errors.Is(err, assignments.ErrNotFound):
		s.deps.Audit.RecordFor(r.Context(), session, "assignment.submit", "assignment", audit.ResultDenied, clientIP(r),
			map[string]string{"reason": "not_found_or_cross_class"})
		httpx.Fail(w, http.StatusNotFound, "not_found")
	case errors.Is(err, assignments.ErrDeadlinePassed):
		s.deps.Audit.RecordFor(r.Context(), session, "assignment.submit", "assignment", audit.ResultDenied, clientIP(r),
			map[string]string{"reason": "deadline_passed"})
		httpx.Fail(w, http.StatusBadRequest, "deadline_passed")
	case err != nil:
		slog.Error("提交作业失败", "error", err)
		httpx.PermanentFailure(w)
	default:
		s.deps.Audit.RecordFor(r.Context(), session, "assignment.submit", "assignment", audit.ResultOK, clientIP(r),
			map[string]int64{"assignment_id": assignmentID, "submission_id": sub.ID})
		s.deps.Audit.RecordFor(r.Context(), session, "grading.enqueue", "job", audit.ResultOK, clientIP(r),
			map[string]int64{"job_id": jobID})
		slog.Info("作业提交已受理", "assignment_id", assignmentID, "student_id", session.UserID, "job_id", jobID)
		httpx.JSON(w, http.StatusAccepted, map[string]any{
			"job_id": jobID, "submission_id": sub.ID, "status": "grading",
		})
	}
}

// listSubmissions 教师查看某份作业的全部提交。
func (s *server) listSubmissions(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	assignmentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_id")
		return
	}
	items, err := s.deps.Assignments.ListSubmissions(r.Context(), session, assignmentID)
	switch {
	case errors.Is(err, assignments.ErrNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found")
	case err != nil:
		slog.Error("读取提交列表失败", "error", err)
		httpx.PermanentFailure(w)
	default:
		if items == nil {
			items = []assignments.Submission{}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

// getSubmission 读取单次提交：学生只能是自己的（否则与不存在同形）；教师看本班。
func (s *server) getSubmission(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	sub, found := s.findSubmissionOrFail(w, r)
	if !found {
		return
	}
	if session.Role == "student" && sub.StudentID != session.UserID {
		httpx.Fail(w, http.StatusNotFound, "not_found")
		return
	}
	httpx.JSON(w, http.StatusOK, sub)
}

func (s *server) findSubmissionOrFail(w http.ResponseWriter, r *http.Request) (assignments.Submission, bool) {
	session, _ := httpx.SessionFrom(r.Context())
	submissionID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_id")
		return assignments.Submission{}, false
	}
	sub, err := s.deps.Assignments.GetSubmission(r.Context(), session, submissionID)
	switch {
	case errors.Is(err, assignments.ErrNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found")
		return assignments.Submission{}, false
	case err != nil:
		slog.Error("读取提交失败", "error", err)
		httpx.PermanentFailure(w)
		return assignments.Submission{}, false
	}
	return sub, true
}

// getMySubmission 学生读取自己对某作业的提交与批改结果；未提交与不存在同形 404。
func (s *server) getMySubmission(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	assignmentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_id")
		return
	}
	sub, err := s.deps.Assignments.GetMySubmission(r.Context(), session, assignmentID)
	switch {
	case errors.Is(err, assignments.ErrNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found")
	case err != nil:
		slog.Error("读取我的提交失败", "error", err)
		httpx.PermanentFailure(w)
	default:
		httpx.JSON(w, http.StatusOK, sub)
	}
}

// gradeSubmission 教师改分（0–100），覆盖 AI 分并记录改分人。
func (s *server) gradeSubmission(w http.ResponseWriter, r *http.Request) {
	if _, ok := httpx.SessionFrom(r.Context()); !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	submissionID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_id")
		return
	}
	var req struct {
		Score int `json:"score"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if req.Score < 0 || req.Score > 100 {
		httpx.Fail(w, http.StatusBadRequest, "invalid_score")
		return
	}
	session, _ := httpx.SessionFrom(r.Context())
	sub, err := s.deps.Assignments.Grade(r.Context(), session, submissionID, req.Score)
	switch {
	case errors.Is(err, assignments.ErrNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found")
	case err != nil:
		slog.Error("改分失败", "error", err)
		httpx.PermanentFailure(w)
	default:
		s.deps.Audit.RecordFor(r.Context(), session, "grade.override", "submission", audit.ResultOK, clientIP(r),
			map[string]any{"submission_id": sub.ID, "student_id": sub.StudentID, "score": req.Score})
		slog.Info("作业改分", "submission_id", sub.ID, "student_id", sub.StudentID, "score", req.Score, "grader", session.UserID)
		httpx.JSON(w, http.StatusOK, sub)
	}
}

// explainSubmission 生成（或返回缓存的）错题讲解。
func (s *server) explainSubmission(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	submissionID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_id")
		return
	}
	text, err := s.deps.Assignments.Explain(r.Context(), session, submissionID)
	switch {
	case errors.Is(err, assignments.ErrSubmissionChanged):
		httpx.Fail(w, http.StatusConflict, "submission_changed")
	case errors.Is(err, assignments.ErrNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found")
	case errors.Is(err, assignments.ErrSkillDisabled):
		httpx.Fail(w, http.StatusBadRequest, "skill_disabled")
	case errors.Is(err, assignments.ErrNotMistaken):
		httpx.Fail(w, http.StatusBadRequest, "not_mistaken")
	case errors.Is(err, assignments.ErrGradingFailed):
		httpx.Fail(w, http.StatusBadRequest, "grading_failed")
	case err != nil:
		slog.Error("生成错题讲解失败", "error", err)
		httpx.PermanentFailure(w)
	default:
		slog.Info("错题讲解生成", "submission_id", submissionID, "user_id", session.UserID)
		httpx.JSON(w, http.StatusOK, map[string]any{"explanation": text})
	}
}
