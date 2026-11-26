// Package llm 封装与兼容 OpenAI 的对话网关的交互。
// 它只负责"发什么、收到什么"，不掺业务逻辑——这样请求体可以被原样记录下来做验收。
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ToolCall 是模型返回的工具调用。
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Message 是对话消息。工具结果用 Role=tool + ToolCallID 回填。
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

// Tool 是提供给模型的工具定义（function calling schema）。
type Tool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

// Request 是发给 /chat/completions 的完整请求体。
type Request struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature"`
	MaxTokens   int       `json:"max_tokens"`
	Tools       []Tool    `json:"tools,omitempty"`
	Stream      bool      `json:"stream"`
}

// Usage 是 token 用量。
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Response 是网关返回体（只保留本平台需要的字段）。
type Response struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Index   int     `json:"index"`
		Message Message `json:"message"`
		Finish  string  `json:"finish_reason"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Client 是对话网关客户端。
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// New 构造客户端。
func New(baseURL, apiKey string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Client{BaseURL: baseURL, APIKey: apiKey, HTTP: &http.Client{Timeout: timeout}}
}

// Chat 发送一次请求，同时返回原始请求体与原始响应体，供上层落库。
func (c *Client) Chat(ctx context.Context, req Request) (Response, []byte, []byte, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return Response{}, nil, nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Response{}, body, nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return Response{}, body, nil, fmt.Errorf("调用对话网关失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Response{}, body, raw, err
	}
	if resp.StatusCode != http.StatusOK {
		return Response{}, body, raw, fmt.Errorf("对话网关返回 %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var parsed Response
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, body, raw, fmt.Errorf("解析网关响应失败: %w", err)
	}
	if parsed.Error != nil {
		return Response{}, body, raw, fmt.Errorf("对话网关报错: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return Response{}, body, raw, fmt.Errorf("对话网关未返回候选")
	}
	return parsed, body, raw, nil
}

// streamChoice 是流式响应里一条 chunk 的增量。
type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		Finish *string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ChatStream 以 stream: true 请求网关，逐 chunk 通过 onDelta 回调文本增量。
// 返回累计的完整正文与原始 chunk 的拼接（第二个返回值，供落库回放）。
// 解析遇到 [DONE] 结束；任何协议错误都让上层按"失败"处理，不得交付半截结果。
func (c *Client) ChatStream(ctx context.Context, req Request, onDelta func(delta string) error) (string, []byte, []byte, error) {
	req.Stream = true
	body, err := json.Marshal(req)
	if err != nil {
		return "", nil, nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", body, nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return "", body, nil, fmt.Errorf("调用对话网关失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		return "", body, raw, fmt.Errorf("对话网关返回 %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}

	var full strings.Builder
	var captured bytes.Buffer
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			return full.String(), body, captured.Bytes(), nil
		}
		captured.WriteString(line)
		captured.WriteByte('\n')
		var chunk streamChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			return "", body, captured.Bytes(), fmt.Errorf("解析流式 chunk 失败: %w", err)
		}
		if chunk.Error != nil {
			return "", body, captured.Bytes(), fmt.Errorf("对话网关报错: %s", chunk.Error.Message)
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta.Content
		if delta == "" {
			continue
		}
		full.WriteString(delta)
		if err := onDelta(delta); err != nil {
			return "", body, captured.Bytes(), err
		}
	}
	if err := scanner.Err(); err != nil {
		return "", body, captured.Bytes(), fmt.Errorf("读取流式响应失败: %w", err)
	}
	return full.String(), body, captured.Bytes(), nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
