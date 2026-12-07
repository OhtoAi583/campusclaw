// Package chat 负责一次"应用对话"的编排：
// 解析应用 → 渲染提示词模板 → 检索本班知识库 → 注入技能 → 挂载 MCP 工具 → 调用模型（含工具循环）→ 落库取证。
// Ask 一次性返回；AskStream 以 SSE 逐增量输出（迭代 4，见 change add-assignment-grading 的 design D4）。
package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"campusclaw/backend/internal/llm"
	"campusclaw/backend/internal/mcp"
	"campusclaw/backend/internal/observability"
	"campusclaw/backend/internal/platform"
	"campusclaw/backend/internal/search"
)

// MaxSkillChars 是注入 system prompt 的技能正文总长度上限。
const MaxSkillChars = 12000

// MaxToolRounds 是工具调用循环的最大轮数。
const MaxToolRounds = 3

// Citation 是一条出处。
type Citation struct {
	Index         int     `json:"index"`
	MaterialID    int64   `json:"material_id"`
	MaterialTitle string  `json:"material_title"`
	OriginalName  string  `json:"original_name"`
	ChunkIndex    int     `json:"chunk_index"`
	StartOffset   int     `json:"start_offset"`
	EndOffset     int     `json:"end_offset"`
	Snippet       string  `json:"snippet"`
	Score         float64 `json:"score"`
}

// Meta 描述本次请求"到底带了什么"，直接对应验收问题。
type Meta struct {
	AppID         string   `json:"app_id"`
	AppName       string   `json:"app_name"`
	Model         string   `json:"model"`
	Temperature   float64  `json:"temperature"`
	MaxTokens     int      `json:"max_tokens"`
	TemplateID    string   `json:"template_id"`
	TemplateUsed  bool     `json:"template_used"`
	KBEnabled     bool     `json:"kb_enabled"`
	KBChunks      int      `json:"kb_chunks"`
	KBChars       int      `json:"kb_chars"`
	KBTotalChunks int      `json:"kb_total_chunks"`
	SkillIDs      []string `json:"skill_ids"`
	SkillChars    int      `json:"skill_chars"`
	ToolNames     []string `json:"tool_names"`
	LLMCalls      []int64  `json:"llm_call_ids"`
	ToolRounds    int      `json:"tool_rounds"`
	LatencyMS     int64    `json:"latency_ms"`
	// FinalStreamed 标记最终答案是否真的逐 token 推送；
	// 带 MCP 工具的应用会退回一次性下发（design D4 的妥协点）。
	FinalStreamed bool `json:"final_streamed"`
}

// Result 是一次对话的结果。
type Result struct {
	Answer         string     `json:"answer"`
	Citations      []Citation `json:"citations"`
	ConversationID string     `json:"conversation_id"`
	Meta           Meta       `json:"meta"`
}

// SSEEvent 是流式会话的一帧。
type SSEEvent struct {
	Event string `json:"-"`
	Data  any    `json:"-"`
}

type mcpSession struct {
	server string
	conn   *mcp.Session
}

// Service 编排一次对话。
type Service struct {
	Platform *platform.Store
	Search   *search.Service
	LLM      *llm.Client
	Metrics  *observability.Metrics
}

// prepared 是 Ask 与 AskStream 共享的前置编排结果。
type prepared struct {
	app         platform.App
	messages    []llm.Message
	hits        []search.Result
	totalChunks int
	contextText string
	citations   []Citation
	skillIDs    []string
	skillChars  int
	sessions    []mcpSession
	tools       []llm.Tool
	toolOwner   map[string]string
	toolNames   []string
}

// closeSessions 关闭编排期间打开的 MCP stdio 会话。
func (p *prepared) closeSessions() {
	for _, sess := range p.sessions {
		sess.conn.Close()
	}
}

// meta 汇总准备阶段的计量字段（LLMCalls / ToolRounds / LatencyMS 由调用方补）。
func (p *prepared) meta() Meta {
	return Meta{
		AppID: p.app.ID, AppName: p.app.Name, Model: p.app.Model,
		Temperature: p.app.Temperature, MaxTokens: p.app.MaxTokens,
		TemplateID: p.app.Template.ID, TemplateUsed: true,
		KBEnabled: p.app.KBEnabled, KBChunks: len(p.hits), KBChars: len([]rune(p.contextText)),
		KBTotalChunks: p.totalChunks,
		SkillIDs:      p.skillIDs, SkillChars: p.skillChars, ToolNames: p.toolNames,
	}
}

// prepare 执行"应用解析 → 检索 → 模板渲染 → 技能注入 → 工具挂载"。
func (s *Service) prepare(ctx context.Context, appID string, classID int64, classSlug, question string) (*prepared, error) {
	app, err := s.Platform.GetApp(ctx, appID)
	if err != nil {
		return nil, err
	}

	// 1) 知识库：只取命中的 top-k 切片，不把整库塞给模型。
	var hits []search.Result
	var totalChunks int
	if app.KBEnabled {
		hits, totalChunks, err = s.Search.Search(ctx, classID, question, app.KBTopK)
		if err != nil {
			return nil, err
		}
	}
	contextText, citations := buildContext(hits)

	// 2) 提示词模板：渲染后**原样**作为 system / user 消息发出去。
	system := render(app.Template.SystemTemplate, map[string]string{
		"app_name": app.Name, "class_name": classSlug, "question": question, "context": contextText,
	})
	user := render(app.Template.UserTemplate, map[string]string{
		"app_name": app.Name, "class_name": classSlug, "question": question, "context": contextText,
	})

	// 3) 技能：启用技能的**完整正文**拼进 system prompt（有总长度上限）。
	skillIDs := make([]string, 0, len(app.Skills))
	skillChars := 0
	var skillBuf strings.Builder
	for _, sk := range app.Skills {
		body := strings.TrimSpace(sk.Body)
		if skillChars+len([]rune(body)) > MaxSkillChars {
			body = string([]rune(body)[:maxInt(0, MaxSkillChars-skillChars)])
		}
		skillIDs = append(skillIDs, sk.ID)
		skillChars += len([]rune(body))
		fmt.Fprintf(&skillBuf, "\n\n## 已启用技能：%s\n\n%s", sk.Name, body)
	}
	if skillBuf.Len() > 0 {
		system += skillBuf.String()
	}

	messages := []llm.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}

	// 4) MCP：建立会话、拉取工具 schema，并原样放进请求的 tools 字段。
	var sessions []mcpSession
	var tools []llm.Tool
	toolOwner := map[string]string{}
	for _, srv := range app.MCPServers {
		conn, err := mcp.Start(ctx, srv.Command, splitArgs(srv.Args)...)
		if err != nil {
			slog.Error("连接 MCP 服务器失败", "server", srv.ID, "error", err)
			continue
		}
		sessions = append(sessions, mcpSession{server: srv.ID, conn: conn})
		list, err := conn.ListTools(ctx)
		if err != nil {
			slog.Error("拉取 MCP 工具失败", "server", srv.ID, "error", err)
			continue
		}
		for _, t := range list {
			var tool llm.Tool
			tool.Type = "function"
			tool.Function.Name = t.Name
			tool.Function.Description = t.Description
			tool.Function.Parameters = t.InputSchema
			tools = append(tools, tool)
			toolOwner[t.Name] = srv.ID
		}
	}
	toolNames := make([]string, 0, len(tools))
	for _, t := range tools {
		toolNames = append(toolNames, t.Function.Name)
	}
	sort.Strings(toolNames)

	return &prepared{
		app: app, messages: messages, hits: hits, totalChunks: totalChunks,
		contextText: contextText, citations: citations,
		skillIDs: skillIDs, skillChars: skillChars,
		sessions: sessions, tools: tools, toolOwner: toolOwner, toolNames: toolNames,
	}, nil
}

// Ask 执行一次应用对话（非流式，一次性返回）。
func (s *Service) Ask(ctx context.Context, appID string, classID, userID int64, classSlug, question, conversationID string) (result Result, retErr error) {
	if appID == "solve-tutor" {
		defer func() { s.Metrics.Skill("solve-guide", retErr) }()
	}
	return s.ask(ctx, appID, classID, userID, classSlug, question, conversationID)
}

func (s *Service) ask(ctx context.Context, appID string, classID, userID int64, classSlug, question, conversationID string) (Result, error) {
	started := time.Now()
	p, err := s.prepare(ctx, appID, classID, classSlug, question)
	if err != nil {
		return Result{}, err
	}
	defer p.closeSessions()

	// 5) 调模型：有 tool_calls 就执行工具并把结果回填，最多 MaxToolRounds 轮。
	var callIDs []int64
	var answer string
	toolRounds := 0
	messages := p.messages
	for round := 0; round <= MaxToolRounds; round++ {
		req := llm.Request{
			Model: p.app.Model, Messages: messages,
			Temperature: p.app.Temperature, MaxTokens: p.app.MaxTokens,
			Tools: p.tools, Stream: false,
		}
		startedCall := time.Now()
		resp, reqBody, respBody, err := s.LLM.Chat(ctx, req)
		latency := time.Since(startedCall).Milliseconds()
		if err != nil {
			_, _ = s.recordCall(ctx, p.app, userID, classID, conversationID, "error",
				reqBody, respBody, latency, toolRounds, round, p)
			return Result{}, err
		}
		id, _ := s.recordCall(ctx, p.app, userID, classID, conversationID, "ok",
			reqBody, respBody, latency, toolRounds, round, p)
		if id > 0 {
			callIDs = append(callIDs, id)
		}
		msg := resp.Choices[0].Message
		if len(msg.ToolCalls) == 0 {
			answer = strings.TrimSpace(msg.Content)
			break
		}
		// 记录 assistant 的工具请求，然后执行工具、回填结果。
		messages = append(messages, msg)
		for _, tc := range msg.ToolCalls {
			output, callErr := s.callTool(ctx, p.sessions, p.toolOwner, tc)
			if callErr != nil {
				output = "工具调用失败: " + callErr.Error()
			}
			messages = append(messages, llm.Message{
				Role: "tool", ToolCallID: tc.ID, Name: tc.Function.Name, Content: output,
			})
		}
		toolRounds++
	}
	if answer == "" {
		answer = "（模型未返回文本内容）"
	}

	meta := p.meta()
	meta.LLMCalls, meta.ToolRounds = callIDs, toolRounds
	meta.LatencyMS = time.Since(started).Milliseconds()
	return Result{Answer: answer, Citations: p.citations, ConversationID: conversationID, Meta: meta}, nil
}

// AskStream 执行流式应用对话（迭代 4）。
// emit 收到的事件序列固定为：meta → delta... → done，或 meta → error。
// 无 MCP 工具的应用首轮真正逐 token 推送；带工具的应用先跑完非流式工具循环，
// 再把最终答案整体作为一帧 delta 下发（FinalStreamed=false，见 design D4）。
func (s *Service) AskStream(ctx context.Context, appID string, classID, userID int64, classSlug, question, conversationID string,
	emit func(event string, payload any) error) (result Result, retErr error) {
	if appID == "solve-tutor" {
		defer func() { s.Metrics.Skill("solve-guide", retErr) }()
	}
	started := time.Now()
	p, err := s.prepare(ctx, appID, classID, classSlug, question)
	if err != nil {
		return Result{}, err
	}
	defer p.closeSessions()

	meta := p.meta()
	if err := emit("meta", map[string]any{"citations": p.citations, "meta": meta}); err != nil {
		return Result{}, err
	}

	if len(p.tools) > 0 {
		// 工具路径：整段非流式跑完，最终答案一帧下发。
		result, err := s.ask(ctx, appID, classID, userID, classSlug, question, conversationID)
		if err != nil {
			_ = emit("error", map[string]string{"message": "对话失败"})
			return Result{}, err
		}
		if err := emit("delta", map[string]any{"text": result.Answer}); err != nil {
			return Result{}, err
		}
		result.Meta.FinalStreamed = false
		if err := emit("done", map[string]any{"answer": result.Answer, "citations": result.Citations, "meta": result.Meta}); err != nil {
			return Result{}, err
		}
		return result, nil
	}

	req := llm.Request{
		Model: p.app.Model, Messages: p.messages,
		Temperature: p.app.Temperature, MaxTokens: p.app.MaxTokens,
		Stream: true,
	}
	var callErr error
	answer, reqBody, respBody, err := s.LLM.ChatStream(ctx, req, func(delta string) error {
		return emit("delta", map[string]any{"text": delta})
	})
	if err != nil {
		_, _ = s.recordCall(ctx, p.app, userID, classID, conversationID, "error",
			reqBody, respBody, time.Since(started).Milliseconds(), 0, 0, p)
		_ = emit("error", map[string]string{"message": "对话失败"})
		return Result{}, err
	}
	callID, _ := s.recordCall(ctx, p.app, userID, classID, conversationID, "ok",
		reqBody, respBody, time.Since(started).Milliseconds(), 0, 0, p)
	if callErr != nil {
		_ = emit("error", map[string]string{"message": "对话失败"})
		return Result{}, callErr
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		answer = "（模型未返回文本内容）"
	}

	meta.LLMCalls = []int64{callID}
	meta.LatencyMS = time.Since(started).Milliseconds()
	meta.FinalStreamed = true
	result = Result{Answer: answer, Citations: p.citations, ConversationID: conversationID, Meta: meta}
	if err := emit("done", map[string]any{"answer": answer, "citations": p.citations, "meta": meta}); err != nil {
		return Result{}, err
	}
	return result, nil
}

// recordCall 落库一次调用，并返回 llm_calls 主键；status 为 'ok' 或 'error'。
func (s *Service) recordCall(ctx context.Context, app platform.App, userID, classID int64, conversationID, status string,
	reqBody, respBody []byte, latency int64, toolRounds, round int, p *prepared) (int64, error) {
	if status == "error" {
		_, _ = SaveCall(ctx, s.Platform.DB, app, userID, classID, conversationID, status,
			reqBody, respBody, latency, toolRounds, round, len(p.hits), len([]rune(p.contextText)), p.skillChars, p.tools)
		return 0, nil
	}
	return SaveCall(ctx, s.Platform.DB, app, userID, classID, conversationID, status,
		reqBody, respBody, latency, toolRounds, round, len(p.hits), len([]rune(p.contextText)), p.skillChars, p.tools)
}

func (s *Service) callTool(ctx context.Context, sessions []mcpSession, owner map[string]string, tc llm.ToolCall) (string, error) {
	var args map[string]any
	if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
		return "", fmt.Errorf("解析工具参数失败: %w", err)
	}
	serverID := owner[tc.Function.Name]
	for _, sess := range sessions {
		if sess.server == serverID {
			return sess.conn.CallTool(ctx, tc.Function.Name, args)
		}
	}
	return "", fmt.Errorf("未找到提供工具 %s 的 MCP 服务器", tc.Function.Name)
}

func buildContext(hits []search.Result) (string, []Citation) {
	var b strings.Builder
	citations := make([]Citation, 0, len(hits))
	for i, h := range hits {
		fmt.Fprintf(&b, "[%d] 《%s》（第 %d 块，字符 %d-%d）\n%s\n\n",
			i+1, h.MaterialTitle, h.ChunkIndex+1, h.StartOffset, h.EndOffset, strings.TrimSpace(h.Content))
		citations = append(citations, Citation{
			Index: i + 1, MaterialID: h.MaterialID, MaterialTitle: h.MaterialTitle,
			OriginalName: h.OriginalName, ChunkIndex: h.ChunkIndex,
			StartOffset: h.StartOffset, EndOffset: h.EndOffset, Snippet: h.Content, Score: h.Score,
		})
	}
	if b.Len() == 0 {
		return "（本班材料中没有检索到相关片段）", citations
	}
	return b.String(), citations
}

func render(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}

func splitArgs(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return strings.Fields(s)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// SaveCall 把一次 LLM 调用的完整请求 / 响应写入 llm_calls，供验收回放。
// 除应用对话外，作业批改与错题讲解也复用同一条落库路径。
func SaveCall(ctx context.Context, db *sql.DB, app platform.App, userID, classID int64, conversationID, status string,
	reqBody, respBody []byte, latency int64, toolRounds, round, kbChunks, kbChars, skillChars int, tools []llm.Tool) (int64, error) {
	res, err := db.ExecContext(ctx, `
		INSERT INTO llm_calls (app_id, user_id, class_id, conversation_id, model, request_json, response_json,
			status, latency_ms, tool_rounds, round_index, kb_chunks, kb_chars, skill_chars, tools_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		app.ID, userID, classID, conversationID, app.Model, string(reqBody), string(respBody),
		status, latency, toolRounds, round, kbChunks, kbChars, skillChars, mustJSON(tools))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
