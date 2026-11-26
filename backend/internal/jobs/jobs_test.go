package jobs

import (
	"errors"
	"fmt"
	"testing"
)

// TerminalError 标记为不可重试；包装链任意深度都必须识别。
func TestIsRetryable(t *testing.T) {
	if IsRetryable(TerminalError{Err: errors.New("skill disabled")}) {
		t.Fatal("TerminalError 必须不可重试")
	}
	if IsRetryable(fmt.Errorf("wrap: %w", TerminalError{Err: errors.New("x")})) {
		t.Fatal("包装后的 TerminalError 仍必须不可重试")
	}
	if !IsRetryable(errors.New("gateway 502")) {
		t.Fatal("未标记的错误默认可重试（网关抖动是常态）")
	}
	if !IsRetryable(fmt.Errorf("wrap: %w", errors.New("timeout"))) {
		t.Fatal("包装过的网关错误也应可重试")
	}
}
