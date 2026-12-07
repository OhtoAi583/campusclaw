package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"campusclaw/backend/internal/httpx"
	"campusclaw/backend/internal/platform"
)

// chatStreamHandler 以 SSE 推送一次应用对话（迭代 4）。
// 帧协议：event: meta|delta|error|done，data: 一行 JSON；客户端断开会自动中断编排。
func (s *server) chatStreamHandler(w http.ResponseWriter, r *http.Request) {
	session, ok := httpx.SessionFrom(r.Context())
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req struct {
		AppID          string `json:"app_id"`
		Question       string `json:"question"`
		ConversationID string `json:"conversation_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if strings.TrimSpace(req.Question) == "" || req.AppID == "" {
		httpx.Fail(w, http.StatusBadRequest, "missing_fields")
		return
	}
	if req.ConversationID == "" {
		req.ConversationID = fmt.Sprintf("c%d-%d", session.UserID, time.Now().UnixNano())
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.PermanentFailure(w)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	emit := func(event string, payload any) error {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	result, err := s.deps.Chat.AskStream(r.Context(), req.AppID, session.ClassID, session.UserID,
		session.ClassName, strings.TrimSpace(req.Question), req.ConversationID, emit)
	switch {
	case errors.Is(err, platform.ErrNotFound):
		// 应用不存在：头已经发出去了，用 error 帧收尾（与鉴权一致不额外区分）。
		_ = emit("error", map[string]string{"message": "app_not_found"})
	case err != nil:
		slog.Error("流式对话失败", "error", err)
		return
	default:
		slog.Info("流式应用对话完成", "app", req.AppID, "user_id", session.UserID,
			"class_id", session.ClassID, "streamed", result.Meta.FinalStreamed,
			"llm_calls", result.Meta.LLMCalls, "latency_ms", result.Meta.LatencyMS)
	}
}
