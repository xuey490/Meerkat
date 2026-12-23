package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/company/monitor-webserver/internal/ai/llm"
)

// failingProvider 前 failures 次调用按 script 回放终止错误，之后给出最终回答。
type failingProvider struct {
	failures int
	err      error
	calls    int
}

// Stream 实现 llm.Provider：未耗尽失败次数时只发一条终止错误事件（与 llm 层的 pump 一致：
// 原因只放在 Err 里，Text 留空）。
func (p *failingProvider) Stream(ctx context.Context, req llm.Request) (<-chan llm.Event, error) {
	ch := make(chan llm.Event, 4)
	p.calls++
	call := p.calls
	go func() {
		defer close(ch)
		if call <= p.failures {
			ch <- llm.Event{Kind: llm.EventError, Err: p.err}
			return
		}
		ch <- llm.Event{Kind: llm.EventText, Text: "完成"}
		ch <- llm.Event{Kind: llm.EventDone}
	}()
	return ch, nil
}

// Models 实现 llm.Provider（本测试不使用模型目录）。
func (p *failingProvider) Models(ctx context.Context) ([]llm.ModelInfo, error) { return nil, nil }

// stalled 是与 llm 层 stallWatch.err() 同构的流停滞错误（包裹哨兵）。
var stalled = fmt.Errorf("%w: the provider sent nothing for 2m0s", llm.ErrStreamStalled)

// The reason for a failed run is carried by Event.Err; reading only Event.Text
// produced an error with an empty message, and the report showed "执行失败：" with
// nothing after it.
func TestRunReportsProviderStreamError(t *testing.T) {
	_, err := Run(context.Background(), Config{Provider: &failingProvider{failures: 1, err: stalled}, Model: "m"},
		nil, "巡检", nil, nil)
	if err == nil || err.Error() != stalled.Error() {
		t.Fatalf("Run() error = %v, want the provider's reason %q", err, stalled.Error())
	}
}

func TestStreamEventErrorNeverReturnsEmptyError(t *testing.T) {
	sentinel := errors.New("boom")
	if err := streamEventError(llm.Event{Kind: llm.EventError, Err: sentinel, Text: "被忽略"}); !errors.Is(err, sentinel) {
		t.Fatalf("应优先取 Err, got %v", err)
	}
	if err := streamEventError(llm.Event{Kind: llm.EventError, Text: "  原因  "}); err == nil || err.Error() != "原因" {
		t.Fatalf("Err 为空时应回退到 Text, got %v", err)
	}
	if err := streamEventError(llm.Event{Kind: llm.EventError}); err == nil || strings.TrimSpace(err.Error()) == "" {
		t.Fatalf("Err 与 Text 都为空时也不应返回空错误, got %q", err)
	}
}

// A stalled stream is worth another try: the tools of the failed turn have not
// run, so sending the same request again has no side effect.
func TestRunRetriesTransientStreamFailure(t *testing.T) {
	oldStep := streamRetryStep
	streamRetryStep = time.Millisecond
	t.Cleanup(func() { streamRetryStep = oldStep })

	provider := &failingProvider{failures: 2, err: stalled}
	var retries int
	var lastErr error
	cfg := Config{
		Provider: provider, Model: "m", StreamRetries: 2,
		OnRetry: func(attempt int, wait time.Duration, err error) {
			retries++
			if attempt != retries {
				t.Errorf("attempt = %d, want %d", attempt, retries)
			}
			lastErr = err
		},
	}
	msgs, err := Run(context.Background(), cfg, nil, "巡检", nil, nil)
	if err != nil {
		t.Fatalf("两次流停滞都在重试次数内，Run() 不应失败: %v", err)
	}
	if provider.calls != 3 || retries != 2 {
		t.Fatalf("调用 %d 次、重试 %d 次, want 3 / 2", provider.calls, retries)
	}
	if !errors.Is(lastErr, llm.ErrStreamStalled) || len(msgs) != 2 || msgs[1].Text != "完成" {
		t.Fatalf("重试回调应拿到失败原因，且最终回答要保留: retries=%d msgs=%v", retries, msgs)
	}

	// 重试次数用尽后把最后一次的原因原样返回。
	provider = &failingProvider{failures: 3, err: stalled}
	_, err = Run(context.Background(), Config{Provider: provider, Model: "m", StreamRetries: 2}, nil, "巡检", nil, nil)
	if err == nil || err.Error() != stalled.Error() || provider.calls != 3 {
		t.Fatalf("重试用尽应返回原因: calls=%d err=%v", provider.calls, err)
	}
}

// An expired key or a malformed request fails the same way every time: retrying
// only delays the error.
func TestRunDoesNotRetryPermanentFailure(t *testing.T) {
	oldStep := streamRetryStep
	streamRetryStep = time.Millisecond
	t.Cleanup(func() { streamRetryStep = oldStep })

	provider := &failingProvider{failures: 5, err: &llm.HTTPError{StatusCode: http.StatusUnauthorized, Status: "401 Unauthorized"}}
	_, err := Run(context.Background(), Config{Provider: provider, Model: "m", StreamRetries: 2}, nil, "巡检", nil, nil)
	if err == nil || provider.calls != 1 {
		t.Fatalf("401 不应重试: calls=%d err=%v", provider.calls, err)
	}

	// 不启用重试时行为与原先一致：失败即返回。
	provider = &failingProvider{failures: 5, err: stalled}
	_, err = Run(context.Background(), Config{Provider: provider, Model: "m"}, nil, "巡检", nil, nil)
	if err == nil || provider.calls != 1 {
		t.Fatalf("StreamRetries=0 不应重试: calls=%d err=%v", provider.calls, err)
	}
}

func TestTransientStreamError(t *testing.T) {
	incomplete := fmt.Errorf("%w: before message_stop", llm.ErrStreamIncomplete)
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"流停滞", stalled, true},
		{"连接提前断开", incomplete, true},
		{"流被提前关闭", io.ErrUnexpectedEOF, true},
		{"服务商过载", &llm.HTTPError{StatusCode: 503, Status: "503 Service Unavailable"}, true},
		{"限流", &llm.HTTPError{StatusCode: 429, Status: "429 Too Many Requests"}, true},
		{"请求超时", &llm.HTTPError{StatusCode: 408, Status: "408 Request Timeout"}, true},
		{"鉴权失败", &llm.HTTPError{StatusCode: 401, Status: "401 Unauthorized"}, false},
		{"请求非法", &llm.HTTPError{StatusCode: 400, Status: "400 Bad Request"}, false},
		{"模型自身给出的空回答", errors.New("模型返回了空回答"), false},
		{"上下文已取消", stalled, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.name == "上下文已取消" {
				cancel()
			}
			if got := transientStreamError(ctx, tt.err); got != tt.want {
				t.Fatalf("transientStreamError() = %v, want %v", got, tt.want)
			}
		})
	}
}
