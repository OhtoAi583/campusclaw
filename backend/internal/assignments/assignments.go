// Package assignments 实现作业主线：发布、提交（覆盖重交）、AI 批改、教师改分、错题讲解。
// 班级边界只取服务端会话；越权访问一律与"不存在"同形（see spec assignment-grading）。
package assignments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"campusclaw/backend/internal/audit"
	"campusclaw/backend/internal/auth"
	"campusclaw/backend/internal/chat"
	"campusclaw/backend/internal/jobs"
	"campusclaw/backend/internal/llm"
	"campusclaw/backend/internal/observability"
	"campusclaw/backend/internal/platform"
	"campusclaw/backend/internal/search"
)

// 对外可见的错误，处理器据此映射状态码。
var (
	ErrNotFound          = errors.New("assignment_or_submission_not_found")
	ErrDeadlinePassed    = errors.New("deadline_passed")
	ErrSkillDisabled     = errors.New("skill_disabled")
	ErrNotMistaken       = errors.New("not_mistaken")
	ErrGradingFailed     = errors.New("grading_failed")
	ErrSubmissionChanged = errors.New("submission_changed")
)

// 截止时间之后 2 分钟内的请求视为网络抖动，不算超时提交（边界写法见 design D5）。
const deadlineGrace = 2 * time.Minute

// rawAssignment 是 worker 视角的作业行（无会话时使用），与普通 Assignment 分开避免污染对外 JSON。
type rawAssignment struct {
	ID        int64
	ClassID   int64
	Title     string
	Prompt    string
	Deadline  time.Time
	CreatedBy int64
	CreatedAt time.Time
	ClassName string
}

// Assignment 是一份本班作业。
type Assignment struct {
	ID        int64     `json:"id"`
	ClassID   int64     `json:"class_id"`
	Title     string    `json:"title"`
	Prompt    string    `json:"prompt"`
	Deadline  time.Time `json:"deadline"`
	CreatedBy int64     `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	// 列表附加信息：教师视角是提交数，学生视角是自己的提交状态与分数。
	SubmissionCount int    `json:"submission_count"`
	MyStatus        string `json:"my_status,omitempty"`
	MyScore         *int   `json:"my_score,omitempty"`
	Closed          bool   `json:"closed"`
}

// Submission 是一份学生提交。
type Submission struct {
	ID           int64      `json:"id"`
	AssignmentID int64      `json:"assignment_id"`
	StudentID    int64      `json:"student_id"`
	Content      string     `json:"content"`
	Status       string     `json:"status"`
	Score        *int       `json:"score,omitempty"`
	GradedBy     *int64     `json:"graded_by,omitempty"`
	GradedAt     *time.Time `json:"graded_at,omitempty"`
	AIScore      *int       `json:"ai_score,omitempty"`
	AIFeedback   string     `json:"ai_feedback,omitempty"`
	Explanation  string     `json:"explanation,omitempty"`
	SubmittedAt  time.Time  `json:"submitted_at"`
	Revision     int64      `json:"revision"`
	// 教师视角附加：学生登录名与作业标题。
	StudentName     string `json:"student_name,omitempty"`
	AssignmentTitle string `json:"assignment_title,omitempty"`
	// EffectiveScore 是展示分数：教师改分优先，否则用 AI 分。
	EffectiveScore *int `json:"effective_score,omitempty"`
	IsMistake      bool `json:"is_mistake"`
}

// Service 提供作业主线的全部用例。
type Service struct {
	DB          *sql.DB
	Platform    *platform.Store
	Search      *search.Service
	LLM         *llm.Client
	Queue       *jobs.Queue
	Audit       audit.Recorder
	Model       string
	PassScore   int
	ContextTopK int
	Now         func() time.Time // 可注入，便于测试截止语义
	Metrics     *observability.Metrics
}

// CreateAssignment 由本班教师创建一份作业；截止时间必须是未来时刻。
func (s *Service) CreateAssignment(ctx context.Context, session auth.Session, title, prompt string, deadline time.Time) (Assignment, error) {
	if !deadline.After(s.now()) {
		return Assignment{}, fmt.Errorf("deadline must be in the future: %w", ErrDeadlinePassed)
	}
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO assignments (class_id, title, prompt, deadline, created_by)
		VALUES (?, ?, ?, ?, ?)`, session.ClassID, title, prompt, deadline.UTC(), session.UserID)
	if err != nil {
		return Assignment{}, fmt.Errorf("创建作业失败: %w", err)
	}
	id, _ := res.LastInsertId()
	return s.GetAssignment(ctx, session, id)
}

// GetAssignment 取一份本班作业；跨班与不存在同形返回 ErrNotFound。
func (s *Service) GetAssignment(ctx context.Context, session auth.Session, id int64) (Assignment, error) {
	var a Assignment
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, class_id, title, prompt, deadline, created_by, created_at
		FROM assignments WHERE id = ? AND class_id = ?`, id, session.ClassID).
		Scan(&a.ID, &a.ClassID, &a.Title, &a.Prompt, &a.Deadline, &a.CreatedBy, &a.CreatedAt)
	return a, s.scanAssignmentErr(session, id, err)
}

// scanAssignmentErr 把"不存在"与"跨班"折叠成同一个错误（越权不泄露存在性）。
func (s *Service) scanAssignmentErr(session auth.Session, id int64, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("读取作业失败: %w", err)
	}
	return nil
}

// ListAssignments 返回本班全部作业；教师附带提交数，学生附带自己的状态与分数。
func (s *Service) ListAssignments(ctx context.Context, session auth.Session) ([]Assignment, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT a.id, a.class_id, a.title, a.prompt, a.deadline, a.created_by, a.created_at,
		       CASE WHEN ? THEN (SELECT COUNT(*) FROM submissions n WHERE n.assignment_id = a.id) ELSE 0 END,
		       COALESCE(mine.status,''), mine.ai_score, mine.score
		FROM assignments a
		LEFT JOIN submissions mine ON mine.assignment_id = a.id AND mine.student_id = ?
		WHERE a.class_id = ?
		ORDER BY a.deadline DESC, a.id DESC`, session.Role == "teacher", session.UserID, session.ClassID)
	if err != nil {
		return nil, fmt.Errorf("读取作业列表失败: %w", err)
	}
	defer rows.Close()
	var out []Assignment
	for rows.Next() {
		var a Assignment
		var aiScore, score sql.NullInt64
		if err := rows.Scan(&a.ID, &a.ClassID, &a.Title, &a.Prompt, &a.Deadline, &a.CreatedBy, &a.CreatedAt,
			&a.SubmissionCount, &a.MyStatus, &aiScore, &score); err != nil {
			return nil, err
		}
		if session.Role == "student" {
			if score.Valid {
				n := int(score.Int64)
				a.MyScore = &n
			} else if aiScore.Valid {
				n := int(aiScore.Int64)
				a.MyScore = &n
			}
		}
		a.Closed = !a.Deadline.After(s.now())
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Submit 由本班学生在截止前提交或覆盖重交，批改任务入队异步执行（迭代 5）。
// 返回 (提交, 批任务 id)；批任务完成与否不影响提交本身的落库。
func (s *Service) Submit(ctx context.Context, session auth.Session, assignmentID int64, content string) (Submission, int64, error) {
	a, err := s.GetAssignment(ctx, session, assignmentID)
	if err != nil {
		return Submission{}, 0, err
	}
	if !a.Deadline.After(s.now().Add(-deadlineGrace)) {
		return Submission{}, 0, ErrDeadlinePassed
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Submission{}, 0, err
	}
	defer tx.Rollback()
	// The unique row serializes concurrent requests without holding a lock during LLM calls.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO submissions (assignment_id, student_id, content, status, submitted_at, updated_at)
		VALUES (?, ?, ?, 'grading', ?, ?)
		ON DUPLICATE KEY UPDATE id = id`,
		assignmentID, session.UserID, content, s.now().UTC(), s.now().UTC())
	if err != nil {
		return Submission{}, 0, fmt.Errorf("写入提交失败: %w", err)
	}
	var submissionID, revision int64
	var previous string
	if err := tx.QueryRowContext(ctx, `SELECT id, content, revision FROM submissions
		WHERE assignment_id = ? AND student_id = ? FOR UPDATE`, assignmentID, session.UserID).
		Scan(&submissionID, &previous, &revision); err != nil {
		return Submission{}, 0, err
	}
	if previous == content {
		var existing int64
		var status string
		err := tx.QueryRowContext(ctx, `SELECT id,status FROM jobs WHERE dedupe_key = ?`,
			fmt.Sprintf("grading:%d:%d:%d", assignmentID, session.UserID, revision)).Scan(&existing, &status)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Submission{}, 0, err
		}
		if err == nil && status != "failed" {
			if err := tx.Commit(); err != nil {
				return Submission{}, 0, err
			}
			sub, err := s.getSubmission(ctx, assignmentID, session.UserID)
			return sub, existing, err
		}
	}
	revision++
	if _, err := tx.ExecContext(ctx, `UPDATE submissions SET content = ?, revision = ?, status = 'grading',
		ai_score = NULL, ai_feedback = NULL, explanation = NULL, submitted_at = ?, updated_at = ? WHERE id = ?`,
		content, revision, s.now().UTC(), s.now().UTC(), submissionID); err != nil {
		return Submission{}, 0, err
	}
	dedupe := fmt.Sprintf("grading:%d:%d:%d", assignmentID, session.UserID, revision)
	jobID, _, err := s.Queue.EnqueueTx(ctx, tx, "grading", jobs.GradingPayload{
		AssignmentID: assignmentID, StudentID: session.UserID, ClassID: session.ClassID, Revision: revision,
	}, dedupe)
	if err != nil {
		return Submission{}, 0, fmt.Errorf("批改任务入队失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Submission{}, 0, err
	}
	sub, err := s.getSubmission(ctx, assignmentID, session.UserID)
	return sub, jobID, err
}

// GradeSubmission 用「作业批改」技能对一份提交评分；worker 与手动重批共用。
// 错误分两类：技能停用 / 输出无法解析 → 标记批改失败并用 TerminalError 包装（不重试）；
// 网关类错误不改提交状态，交给队列重试。
func (s *Service) GradeSubmission(ctx context.Context, p jobs.GradingPayload) (retErr error) {
	sub, err := s.getSubmission(ctx, p.AssignmentID, p.StudentID)
	if err != nil {
		return jobs.TerminalError{Err: err}
	}
	if sub.Revision != p.Revision {
		return nil
	}
	defer func() { s.Metrics.Skill("assignment-grading", retErr) }()
	skill, err := s.Platform.GetSkill(ctx, "assignment-grading")
	if err != nil {
		return jobs.TerminalError{Err: fmt.Errorf("读取批改技能失败: %w", err)}
	}
	if !skill.Enabled {
		s.markGradingFailed(ctx, p, "批改技能已停用，待教师启用后重批")
		s.Audit.Record(ctx, audit.Entry{ActorID: p.StudentID, Role: "worker", ClassID: p.ClassID,
			Action: "grading.failed", Resource: fmt.Sprintf("assignment:%d", p.AssignmentID), Result: audit.ResultFailed,
			Detail: map[string]string{"reason": "skill_disabled"}})
		return jobs.TerminalError{Err: ErrSkillDisabled}
	}
	a, err := s.getAssignmentRaw(ctx, p.AssignmentID, p.ClassID)
	if err != nil {
		return jobs.TerminalError{Err: fmt.Errorf("读取作业失败: %w", err)}
	}
	tpl, err := s.Platform.GetTemplate(ctx, "tpl-grading")
	if err != nil {
		return jobs.TerminalError{Err: fmt.Errorf("读取批改模板失败: %w", err)}
	}

	hits, _, err := s.Search.Search(ctx, p.ClassID, a.Title+" "+truncateRunes(a.Prompt, 80), s.ContextTopK)
	if err != nil {
		// 检索失败属于环境类问题，交给队列重试。
		return fmt.Errorf("批改背景检索失败: %w", err)
	}
	contextText, _ := buildContextText(hits)
	body := strings.TrimSpace(skill.Body)
	if len([]rune(body)) > chat.MaxSkillChars {
		body = string([]rune(body)[:chat.MaxSkillChars])
	}
	vars := map[string]string{
		"class_name": a.ClassName, "question": a.Prompt, "answer": sub.Content, "context": contextText,
	}
	system := renderTemplate(tpl.SystemTemplate, vars) + "\n\n## 已启用技能：" + skill.Name + "\n\n" + body
	messages := []llm.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: renderTemplate(tpl.UserTemplate, vars)},
	}

	req := llm.Request{Model: s.Model, Messages: messages, Temperature: 0.2, MaxTokens: 700, Stream: false}
	started := time.Now()
	resp, reqBody, respBody, err := s.LLM.Chat(ctx, req)
	latency := time.Since(started).Milliseconds()
	convID := fmt.Sprintf("grading-%d-%d", p.AssignmentID, sub.ID)
	if err != nil {
		_, _ = chat.SaveCall(ctx, s.DB, platform.App{ID: "grading"}, p.StudentID, p.ClassID, convID, "error",
			reqBody, respBody, latency, 0, 0, len(hits), len([]rune(contextText)), len([]rune(body)), nil)
		// Keep grading while retryable; the worker marks failure only after exhaustion.
		s.Audit.Record(ctx, audit.Entry{ActorID: p.StudentID, Role: "worker", ClassID: p.ClassID,
			Action: "grading.failed", Resource: fmt.Sprintf("assignment:%d", p.AssignmentID), Result: audit.ResultFailed,
			Detail: map[string]string{"reason": "gateway"}})
		return fmt.Errorf("批改调用失败: %w", err)
	}
	_, _ = chat.SaveCall(ctx, s.DB, platform.App{ID: "grading"}, p.StudentID, p.ClassID, convID, "ok",
		reqBody, respBody, latency, 0, 0, len(hits), len([]rune(contextText)), len([]rune(body)), nil)

	raw := strings.TrimSpace(resp.Choices[0].Message.Content)
	score, feedback, ok := ParseGrading(raw)
	if !ok {
		s.markGradingFailed(ctx, p, raw)
		s.Audit.Record(ctx, audit.Entry{ActorID: p.StudentID, Role: "worker", ClassID: p.ClassID,
			Action: "grading.failed", Resource: fmt.Sprintf("assignment:%d", p.AssignmentID), Result: audit.ResultFailed,
			Detail: map[string]string{"reason": "unparseable_score"}})
		return jobs.TerminalError{Err: ErrGradingFailed}
	}
	res, err := s.DB.ExecContext(ctx, `
		UPDATE submissions SET status = 'graded', ai_score = ?, ai_feedback = ?, updated_at = ?
		WHERE assignment_id = ? AND student_id = ? AND revision = ?`,
		score, feedback, s.now().UTC(), p.AssignmentID, p.StudentID, p.Revision)
	if err != nil {
		return fmt.Errorf("写回批改结果失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	s.Audit.Record(ctx, audit.Entry{ActorID: p.StudentID, Role: "worker", ClassID: p.ClassID,
		Action: "grading.done", Resource: fmt.Sprintf("assignment:%d", p.AssignmentID), Result: audit.ResultOK,
		Detail: map[string]int{"ai_score": score}})
	return nil
}

// getAssignmentRaw 按 id + class_id 取作业（worker 无会话时使用），附班级名。
func (s *Service) getAssignmentRaw(ctx context.Context, id, classID int64) (rawAssignment, error) {
	var out rawAssignment
	err := s.DB.QueryRowContext(ctx, `
		SELECT a.id, a.class_id, a.title, a.prompt, a.deadline, a.created_by, a.created_at, c.name
		FROM assignments a JOIN classes c ON c.id = a.class_id
		WHERE a.id = ? AND a.class_id = ?`, id, classID).
		Scan(&out.ID, &out.ClassID, &out.Title, &out.Prompt, &out.Deadline, &out.CreatedBy, &out.CreatedAt, &out.ClassName)
	return out, mapScanErr(err, "读取作业失败")
}

// markGradingFailed 把提交置为批改失败；feedback 为空时只改状态。
func (s *Service) markGradingFailed(ctx context.Context, p jobs.GradingPayload, feedback string) {
	if feedback == "" {
		_, _ = s.DB.ExecContext(ctx, `UPDATE submissions SET status = 'grading_failed', updated_at = ?
			WHERE assignment_id = ? AND student_id = ? AND revision = ?`, time.Now().UTC(), p.AssignmentID, p.StudentID, p.Revision)
		return
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE submissions SET status = 'grading_failed', ai_feedback = ?, updated_at = ?
		WHERE assignment_id = ? AND student_id = ? AND revision = ?`, feedback, time.Now().UTC(), p.AssignmentID, p.StudentID, p.Revision)
}

// FailJob completes the submission state after a terminal error or exhausted retries.
func (s *Service) FailJob(ctx context.Context, p jobs.GradingPayload) {
	s.markGradingFailed(ctx, p, "")
}

// Grade 由本班教师改分；分数必须在 0–100。
func (s *Service) Grade(ctx context.Context, session auth.Session, submissionID int64, score int) (Submission, error) {
	sub, err := s.submissionByID(ctx, session, submissionID)
	if err != nil {
		return Submission{}, err
	}
	if score < 0 || score > 100 {
		return Submission{}, fmt.Errorf("invalid score")
	}
	now := s.now().UTC()
	_, err = s.DB.ExecContext(ctx, `
		UPDATE submissions SET score = ?, graded_by = ?, graded_at = ?, updated_at = ? WHERE id = ?`,
		score, session.UserID, now, now, sub.ID)
	if err != nil {
		return Submission{}, fmt.Errorf("改分失败: %w", err)
	}
	return s.submissionByID(ctx, session, submissionID)
}

// Explain 为低于判错阈值的提交生成（或返回缓存的）错题讲解。
func (s *Service) Explain(ctx context.Context, session auth.Session, submissionID int64) (text string, retErr error) {
	defer func() { s.Metrics.Skill("mistake-explain", retErr) }()
	skill, err := s.Platform.GetSkill(ctx, "mistake-explain")
	if err != nil {
		return "", fmt.Errorf("读取讲解技能失败: %w", err)
	}
	if !skill.Enabled {
		return "", ErrSkillDisabled
	}
	sub, err := s.submissionByID(ctx, session, submissionID)
	if err != nil {
		return "", err
	}
	if session.Role == "student" && sub.StudentID != session.UserID {
		return "", ErrNotFound
	}
	if sub.Explanation != "" {
		return sub.Explanation, nil
	}
	score := sub.EffectiveScore
	if score == nil || *score >= s.PassScore {
		return "", ErrNotMistaken
	}
	if sub.AIFeedback == "" {
		return "", ErrGradingFailed
	}
	a, err := s.GetAssignment(ctx, session, sub.AssignmentID)
	if err != nil {
		return "", err
	}
	tpl, err := s.Platform.GetTemplate(ctx, "tpl-mistake")
	if err != nil {
		return "", fmt.Errorf("读取讲解模板失败: %w", err)
	}
	hits, _, err := s.Search.Search(ctx, session.ClassID, a.Title+" "+truncateRunes(sub.AIFeedback, 60), s.ContextTopK)
	if err != nil {
		return "", fmt.Errorf("讲解背景检索失败: %w", err)
	}
	contextText, _ := buildContextText(hits)
	body := strings.TrimSpace(skill.Body)
	if len([]rune(body)) > chat.MaxSkillChars {
		body = string([]rune(body)[:chat.MaxSkillChars])
	}
	vars := map[string]string{
		"class_name": session.ClassName, "question": a.Prompt, "answer": sub.Content,
		"feedback": sub.AIFeedback, "context": contextText,
	}
	system := renderTemplate(tpl.SystemTemplate, vars) + "\n\n## 已启用技能：" + skill.Name + "\n\n" + body
	messages := []llm.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: renderTemplate(tpl.UserTemplate, vars)},
	}
	req := llm.Request{Model: s.Model, Messages: messages, Temperature: 0.3, MaxTokens: 800, Stream: false}
	started := time.Now()
	resp, reqBody, respBody, err := s.LLM.Chat(ctx, req)
	latency := time.Since(started).Milliseconds()
	convID := fmt.Sprintf("explain-%d", sub.ID)
	if err != nil {
		_, _ = chat.SaveCall(ctx, s.DB, platform.App{ID: "grading"}, session.UserID, session.ClassID, convID, "error",
			reqBody, respBody, latency, 0, 0, len(hits), len([]rune(contextText)), len([]rune(body)), nil)
		return "", fmt.Errorf("讲解调用失败: %w", err)
	}
	_, _ = chat.SaveCall(ctx, s.DB, platform.App{ID: "grading"}, session.UserID, session.ClassID, convID, "ok",
		reqBody, respBody, latency, 0, 0, len(hits), len([]rune(contextText)), len([]rune(body)), nil)

	text = strings.TrimSpace(resp.Choices[0].Message.Content)
	res, err := s.DB.ExecContext(ctx, `UPDATE submissions SET explanation = ?, updated_at = ?
		WHERE id = ? AND revision = ? AND COALESCE(score, ai_score) < ?`,
		text, s.now().UTC(), sub.ID, sub.Revision, s.PassScore)
	if err != nil {
		return "", fmt.Errorf("缓存讲解失败: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return "", err
	} else if n == 0 {
		return "", ErrSubmissionChanged
	}
	return text, nil
}

// ListSubmissions 返回某份作业的全部提交（教师本班视角）。
func (s *Service) ListSubmissions(ctx context.Context, session auth.Session, assignmentID int64) ([]Submission, error) {
	a, err := s.GetAssignment(ctx, session, assignmentID)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT s.id, s.assignment_id, s.student_id, s.content, s.status,
		       s.score, s.graded_by, s.graded_at, s.ai_score, COALESCE(s.ai_feedback, ''), COALESCE(s.explanation, ''), s.submitted_at, s.revision,
		       u.username
		FROM submissions s JOIN users u ON u.id = s.student_id
		WHERE s.assignment_id = ?
		ORDER BY s.ai_score IS NULL, s.ai_score ASC, s.id ASC`, a.ID)
	if err != nil {
		return nil, fmt.Errorf("读取提交列表失败: %w", err)
	}
	defer rows.Close()
	var out []Submission
	for rows.Next() {
		sub, err := s.scanSubmission(rows)
		if err != nil {
			return nil, err
		}
		sub.AssignmentTitle = a.Title
		s.decorate(&sub)
		out = append(out, sub)
	}
	return out, rows.Err()
}

// GetSubmission 读取单次提交：教师看本班任意，学生只能看自己的；
// 学生读他人提交与"没有这份提交"同形，不泄露存在性。
func (s *Service) GetSubmission(ctx context.Context, session auth.Session, submissionID int64) (Submission, error) {
	return s.submissionByID(ctx, session, submissionID)
}

// GetMySubmission 读取学生对某作业的提交（学生重进页面时回显批改结果）。
// 没有提交与"作业不存在"同形返回 ErrNotFound。
func (s *Service) GetMySubmission(ctx context.Context, session auth.Session, assignmentID int64) (Submission, error) {
	if _, err := s.GetAssignment(ctx, session, assignmentID); err != nil {
		return Submission{}, err
	}
	return s.getSubmission(ctx, assignmentID, session.UserID)
}

// submissionByID 按主键读取提交并做归属核对（作业的 class_id 必须等于会话班级；
// 学生只能读自己的那一份）。
func (s *Service) submissionByID(ctx context.Context, session auth.Session, id int64) (Submission, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT s.id, s.assignment_id, s.student_id, s.content, s.status,
		       s.score, s.graded_by, s.graded_at, s.ai_score, COALESCE(s.ai_feedback, ''), COALESCE(s.explanation, ''), s.submitted_at, s.revision,
		       u.username
		FROM submissions s JOIN assignments a ON a.id = s.assignment_id JOIN users u ON u.id = s.student_id
		WHERE s.id = ? AND a.class_id = ?`, id, session.ClassID)
	sub, err := s.scanSubmissionRow(row)
	if err != nil {
		return Submission{}, mapScanErr(err, "读取提交失败")
	}
	if session.Role == "student" && sub.StudentID != session.UserID {
		return Submission{}, ErrNotFound
	}
	s.decorate(&sub)
	return sub, nil
}

// getSubmission 按作业 + 学生读取提交（批改完成后的回读）。
func (s *Service) getSubmission(ctx context.Context, assignmentID, studentID int64) (Submission, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT s.id, s.assignment_id, s.student_id, s.content, s.status,
		       s.score, s.graded_by, s.graded_at, s.ai_score, COALESCE(s.ai_feedback, ''), COALESCE(s.explanation, ''), s.submitted_at, s.revision,
		       (SELECT username FROM users WHERE id = s.student_id)
		FROM submissions s WHERE s.assignment_id = ? AND s.student_id = ?`, assignmentID, studentID)
	sub, err := s.scanSubmissionRow(row)
	if err != nil {
		return Submission{}, mapScanErr(err, "读取提交失败")
	}
	s.decorate(&sub)
	return sub, nil
}

// decorate 补齐展示用字段：有效分数与"是否错题"。
func (s *Service) decorate(sub *Submission) {
	switch {
	case sub.Score != nil:
		sub.EffectiveScore = sub.Score
	case sub.AIScore != nil:
		sub.EffectiveScore = sub.AIScore
	}
	sub.IsMistake = sub.EffectiveScore != nil && *sub.EffectiveScore < s.PassScore
}

func (s *Service) scanSubmission(rows *sql.Rows) (Submission, error) {
	var (
		sub      Submission
		gradedAt sql.NullTime
		aiScore  sql.NullInt64
		score    sql.NullInt64
		gradedBy sql.NullInt64
	)
	err := rows.Scan(&sub.ID, &sub.AssignmentID, &sub.StudentID, &sub.Content, &sub.Status,
		&score, &gradedBy, &gradedAt, &aiScore, &sub.AIFeedback, &sub.Explanation, &sub.SubmittedAt, &sub.Revision, &sub.StudentName)
	if err != nil {
		return Submission{}, err
	}
	if score.Valid {
		v := int(score.Int64)
		sub.Score = &v
	}
	if gradedBy.Valid {
		v := gradedBy.Int64
		sub.GradedBy = &v
	}
	if gradedAt.Valid {
		t := gradedAt.Time
		sub.GradedAt = &t
	}
	if aiScore.Valid {
		v := int(aiScore.Int64)
		sub.AIScore = &v
	}
	return sub, nil
}

// scanSubmissionRow 与 scanSubmission 同构，但面向 QueryRow。
func (s *Service) scanSubmissionRow(row *sql.Row) (Submission, error) {
	var sub Submission
	var (
		gradedAt sql.NullTime
		aiScore  sql.NullInt64
		score    sql.NullInt64
		gradedBy sql.NullInt64
	)
	err := row.Scan(&sub.ID, &sub.AssignmentID, &sub.StudentID, &sub.Content, &sub.Status,
		&score, &gradedBy, &gradedAt, &aiScore, &sub.AIFeedback, &sub.Explanation, &sub.SubmittedAt, &sub.Revision, &sub.StudentName)
	if err != nil {
		return Submission{}, err
	}
	if score.Valid {
		v := int(score.Int64)
		sub.Score = &v
	}
	if gradedBy.Valid {
		v := gradedBy.Int64
		sub.GradedBy = &v
	}
	if gradedAt.Valid {
		t := gradedAt.Time
		sub.GradedAt = &t
	}
	if aiScore.Valid {
		v := int(aiScore.Int64)
		sub.AIScore = &v
	}
	return sub, nil
}

func mapScanErr(err error, what string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("%s: %w", what, err)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// buildContextText 复用与 chat 一致的出处编号格式。
func buildContextText(hits []search.Result) (string, int) {
	if len(hits) == 0 {
		return "（本班材料中没有检索到相关片段）", 0
	}
	var b strings.Builder
	for i, h := range hits {
		fmt.Fprintf(&b, "[%d] 《%s》（第 %d 块，字符 %d-%d）\n%s\n\n",
			i+1, h.MaterialTitle, h.ChunkIndex+1, h.StartOffset, h.EndOffset, strings.TrimSpace(h.Content))
	}
	return b.String(), len([]rune(b.String()))
}

// renderTemplate 与 chat 一致的简单 {{变量}} 替换。
func renderTemplate(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}

// truncateRunes 按字符截短。
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
