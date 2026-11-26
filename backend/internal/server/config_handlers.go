package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"campusclaw/backend/internal/audit"
	"campusclaw/backend/internal/httpx"
	"campusclaw/backend/internal/platform"
)

// 核心占位符：模板渲染约定见 chat.Service——question 是所有模板的必需要素，
// 删掉它会让渲染静默产出空问题（这正是"可验收"的对立面）。
const requiredQuestionVar = "{{question}}"

// ValidateTemplatePlaceholders 校验模板保留核心占位符；纯函数，独立可测。
func ValidateTemplatePlaceholders(system, user string) error {
	if !strings.Contains(user, requiredQuestionVar) && !strings.Contains(system, requiredQuestionVar) {
		return errors.New("模板必须保留 " + requiredQuestionVar + " 占位符")
	}
	return nil
}

// updateTemplate 教师编辑提示词模板正文（迭代 6）。
func (s *server) updateTemplate(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id := r.PathValue("id")
	var req struct {
		SystemTemplate string `json:"system_template"`
		UserTemplate   string `json:"user_template"`
		Description    string `json:"description"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := ValidateTemplatePlaceholders(req.SystemTemplate, req.UserTemplate); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "missing_placeholder")
		return
	}
	if strings.TrimSpace(req.SystemTemplate) == "" || strings.TrimSpace(req.UserTemplate) == "" {
		httpx.Fail(w, http.StatusBadRequest, "empty_template")
		return
	}
	err := s.deps.Platform.UpdateTemplate(r.Context(), id, req.SystemTemplate, req.UserTemplate, strings.TrimSpace(req.Description))
	if errors.Is(err, platform.ErrNotFound) {
		httpx.Fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		slog.Error("更新模板失败", "error", err)
		httpx.PermanentFailure(w)
		return
	}
	s.deps.Audit.RecordFor(r.Context(), session, "config.updated", "template:"+id, audit.ResultOK, clientIP(r),
		map[string]any{"system_chars": len([]rune(req.SystemTemplate)), "user_chars": len([]rune(req.UserTemplate))})
	slog.Info("模板已更新", "template", id, "teacher", session.UserID)
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// updateApp 教师编辑应用参数（模型 / temperature / max_tokens / KB 开关与 top_k / 启用）。
func (s *server) updateApp(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id := r.PathValue("id")
	var req struct {
		Model       *string  `json:"model"`
		Temperature *float64 `json:"temperature"`
		MaxTokens   *int     `json:"max_tokens"`
		KBEnabled   *bool    `json:"kb_enabled"`
		KBTopK      *int     `json:"kb_top_k"`
		Enabled     *bool    `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if req.Temperature != nil && (*req.Temperature < 0 || *req.Temperature > 2) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_temperature")
		return
	}
	if req.MaxTokens != nil && (*req.MaxTokens < 100 || *req.MaxTokens > 8000) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_max_tokens")
		return
	}
	if req.KBTopK != nil && (*req.KBTopK < 1 || *req.KBTopK > 10) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_top_k")
		return
	}
	if req.Model != nil && strings.TrimSpace(*req.Model) == "" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_model")
		return
	}
	err := s.deps.Platform.UpdateApp(r.Context(), id, platform.AppUpdate{
		Model: req.Model, Temperature: req.Temperature, MaxTokens: req.MaxTokens,
		KBEnabled: req.KBEnabled, KBTopK: req.KBTopK, Enabled: req.Enabled,
	})
	if errors.Is(err, platform.ErrNotFound) {
		httpx.Fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		slog.Error("更新应用失败", "error", err)
		httpx.PermanentFailure(w)
		return
	}
	s.deps.Audit.RecordFor(r.Context(), session, "config.updated", "app:"+id, audit.ResultOK, clientIP(r), nil)
	slog.Info("应用已更新", "app", id, "teacher", session.UserID)
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// toggleSkill 教师启用或停用技能。
func (s *server) toggleSkill(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id := r.PathValue("id")
	action := r.PathValue("action")
	var enabled bool
	switch action {
	case "enable":
		enabled = true
	case "disable":
		enabled = false
	default:
		httpx.Fail(w, http.StatusBadRequest, "invalid_action")
		return
	}
	err := s.deps.Platform.SetSkillEnabled(r.Context(), id, enabled)
	if errors.Is(err, platform.ErrNotFound) {
		httpx.Fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		slog.Error("技能启停失败", "error", err)
		httpx.PermanentFailure(w)
		return
	}
	s.deps.Audit.RecordFor(r.Context(), session, "skill.toggled", "skill:"+id, audit.ResultOK, clientIP(r),
		map[string]string{"action": action})
	slog.Info("技能启停", "skill", id, "enabled", enabled, "teacher", session.UserID)
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "ok", "enabled": enabled})
}
