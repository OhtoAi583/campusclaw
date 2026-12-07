package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 逐 chunk 校验增量回调与累计结果，并确认 [DONE] 后原始帧被完整带回。
func TestChatStreamParsesDeltas(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		chunks := []string{"第一句。", "第二句。", ""}
		for _, c := range chunks {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", c)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "key", 5*time.Second)
	var deltas []string
	full, rawReq, rawResp, err := c.ChatStream(context.Background(),
		Request{Model: "m", Messages: []Message{{Role: "user", Content: "q"}}},
		func(delta string) error {
			deltas = append(deltas, delta)
			return nil
		})
	if err != nil {
		t.Fatalf("ChatStream 失败: %v", err)
	}
	if full != "第一句。第二句。" {
		t.Fatalf("累计正文不符: %q", full)
	}
	if len(deltas) != 2 || deltas[0] != "第一句。" || deltas[1] != "第二句。" {
		t.Fatalf("增量回调不符: %#v", deltas)
	}
	if !strings.Contains(string(rawResp), "第一句。") || !strings.Contains(string(rawResp), "第二句。") {
		t.Fatal("原始帧带回应包含全部 chunk")
	}
	if !strings.Contains(string(rawReq), `"stream":true`) {
		t.Fatal("请求体必须带 stream: true")
	}
}

// 网关返回错误状态时必须按失败处理，不得把半截结果当完成。
func TestChatStreamGatewayError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprint(w, `{"error":{"message":"upstream busy"}}`)
	}))
	defer srv.Close()

	c := New(srv.URL, "key", 5*time.Second)
	_, _, raw, err := c.ChatStream(context.Background(),
		Request{Model: "m", Messages: []Message{{Role: "user", Content: "q"}}}, func(string) error { return nil })
	if err == nil {
		t.Fatal("网关 502 应返回错误")
	}
	if !strings.Contains(err.Error(), "502") {
		t.Fatalf("错误应包含状态码: %v", err)
	}
	if !strings.Contains(string(raw), "upstream busy") {
		t.Fatal("原始响应应带回网关错误体")
	}
}

// 流内 error 字段（网关协议错误）也必须终结为错误。
func TestChatStreamInStreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"error\":{\"message\":\"rate limited\"}}\n\n")
	}))
	defer srv.Close()

	c := New(srv.URL, "key", 5*time.Second)
	_, _, _, err := c.ChatStream(context.Background(),
		Request{Model: "m", Messages: []Message{{Role: "user", Content: "q"}}}, func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("流内 error 应被抛回: %v", err)
	}
}
