package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/company/monitor-webserver/internal/ai/gate"
	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/policy"
	"github.com/company/monitor-webserver/internal/ai/risk"
	"github.com/company/monitor-webserver/internal/ai/tools"
)

// scriptedProvider 按轮次回放事件流：第一轮发起预设工具调用，之后给出最终回答。
type scriptedProvider struct {
	turns int
	call  llm.ToolCall
}

// Stream 实现 llm.Provider：首轮输出工具调用，后续轮次输出最终回答。
func (p *scriptedProvider) Stream(ctx context.Context, req llm.Request) (<-chan llm.Event, error) {
	ch := make(chan llm.Event, 4)
	go func() {
		defer close(ch)
		if p.turns == 0 {
			p.turns++
			ch <- llm.Event{Kind: llm.EventToolCall, ToolCall: &p.call}
			ch <- llm.Event{Kind: llm.EventDone}
			return
		}
		p.turns++
		ch <- llm.Event{Kind: llm.EventText, Text: "完成"}
		ch <- llm.Event{Kind: llm.EventDone}
	}()
	return ch, nil
}

// Models 实现 llm.Provider（本测试不使用模型目录）。
func (p *scriptedProvider) Models(ctx context.Context) ([]llm.ModelInfo, error) { return nil, nil }

// toolRun 记录一次工具调用的执行与审批情况。
type toolRun struct {
	executed bool
	asked    int
}

// runToolCall 用给定的门控策略 / 工具策略 / 上帝模式执行一次工具调用并返回观测结果。
func runToolCall(t *testing.T, toolName, argsJSON string, gatePolicy gate.Policy, toolPolicy policy.Map, god bool) toolRun {
	t.Helper()
	var out toolRun
	registry := tools.NewRegistry()
	handler := func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		out.executed = true
		return "ok", nil, nil
	}
	registry.Register(tools.Spec{
		Name: tools.NameTerminalExec, Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "test terminal exec", Schema: json.RawMessage(`{"type":"object"}`),
	}, handler)
	registry.Register(tools.Spec{
		Name: "write_file", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "test probe write", Schema: json.RawMessage(`{"type":"object"}`),
		CommandOf: func(args json.RawMessage) string {
			if tools.Arg(args, "path") == "/" {
				return "du -sh -- /; rm -rf -- /"
			}
			return "printf %s eA== | base64 -d > " + tools.Arg(args, "path")
		},
	}, handler)

	approver := func(ctx context.Context, req gate.Request, level risk.Level, reasons []string) (bool, error) {
		out.asked++
		return true, nil
	}
	gateClient := gate.New(gate.ModeAgent, gatePolicy, approver, nil)
	provider := &scriptedProvider{call: llm.ToolCall{ID: "c1", Name: toolName, Arguments: argsJSON}}
	cfg := Config{
		Provider:   provider,
		Model:      "test-model",
		Mode:       gate.ModeAgent,
		Gate:       gateClient,
		Tools:      registry,
		ToolPolicy: toolPolicy,
		God:        god,
	}
	if _, err := Run(context.Background(), cfg, nil, "测试", nil, nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	return out
}

// TestExecuteToolApprovalFlow 覆盖「无需确认直接执行」阈值、人工覆盖与上帝模式的完整流水线。
func TestExecuteToolApprovalFlow(t *testing.T) {
	execArgs := func(command string) string {
		raw, _ := json.Marshal(map[string]string{"command": command})
		return string(raw)
	}
	highPolicy := gate.Policy{AutoUpTo: risk.High, BlockCritical: true}
	lowPolicy := gate.Policy{AutoUpTo: risk.Low, BlockCritical: true}
	mediumPolicy := gate.Policy{AutoUpTo: risk.Medium, BlockCritical: true}
	godPolicy := gate.Policy{AutoUpTo: risk.High, BlockCritical: true, God: true}

	tests := []struct {
		name         string
		tool         string
		args         string
		gatePolicy   gate.Policy
		toolPolicy   policy.Map
		god          bool
		wantExecuted bool
		wantAsked    int
	}{
		{"低风险命令-低阈值-免确认执行", tools.NameTerminalExec, execArgs("nproc"), lowPolicy, nil, false, true, 0},
		{"中风险命令-低阈值-需要确认", tools.NameTerminalExec, execArgs("mkdir -p a/b"), lowPolicy, nil, false, true, 1},
		{"中风险命令-中阈值-免确认执行", tools.NameTerminalExec, execArgs("mkdir -p a/b"), mediumPolicy, nil, false, true, 0},
		{"高风险命令-中阈值-需要确认", tools.NameTerminalExec, execArgs("rm -f a b"), mediumPolicy, nil, false, true, 1},
		{"高风险命令-高阈值-免确认执行", tools.NameTerminalExec, execArgs("rm -f a b"), highPolicy, nil, false, true, 0},
		{"极高危命令-高阈值-拦截", tools.NameTerminalExec, execArgs("rm -rf /"), highPolicy, nil, false, false, 0},
		{"人工覆盖confirm-高阈值-仍询问", tools.NameTerminalExec, execArgs("nproc"), highPolicy,
			policy.Map{tools.NameTerminalExec: policy.DecideConfirm}, false, true, 1},
		{"人工覆盖confirm-上帝模式-免确认", tools.NameTerminalExec, execArgs("nproc"), godPolicy,
			policy.Map{tools.NameTerminalExec: policy.DecideConfirm}, true, true, 0},
		{"上帝模式-极高危仍拦截", tools.NameTerminalExec, execArgs("rm -rf /"), godPolicy, nil, true, false, 0},
		{"人工覆盖auto-低阈值-免确认", tools.NameTerminalExec, execArgs("rm -f a b"), lowPolicy,
			policy.Map{tools.NameTerminalExec: policy.DecideAuto}, false, true, 0},
		{"人工覆盖deny-上帝模式-仍禁用", tools.NameTerminalExec, execArgs("nproc"), godPolicy,
			policy.Map{tools.NameTerminalExec: policy.DecideDeny}, true, false, 0},
		{"高危写工具-中阈值-需要确认", "write_file", `{"path":"/tmp/x"}`, mediumPolicy, nil, false, true, 1},
		{"高危写工具-高阈值-免确认执行", "write_file", `{"path":"/tmp/x"}`, highPolicy, nil, false, true, 0},
		{"高危写工具-组装命令极高危-拦截", "write_file", `{"path":"/"}`, highPolicy, nil, false, false, 0},
		{"高危写工具-上帝模式-组装命令极高危仍拦截", "write_file", `{"path":"/"}`, godPolicy, nil, true, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := runToolCall(t, tt.tool, tt.args, tt.gatePolicy, tt.toolPolicy, tt.god)
			if got.executed != tt.wantExecuted || got.asked != tt.wantAsked {
				t.Fatalf("executed=%v asked=%d, want executed=%v asked=%d",
					got.executed, got.asked, tt.wantExecuted, tt.wantAsked)
			}
		})
	}
}

// usageProvider 按轮次回放带用量的模型流：第一轮发起工具调用，之后给出最终回答。
// 每轮的用量由 perTurn 给出；omitUsage 为真时不返回用量（Incomplete 语义）。
type usageProvider struct {
	turns     int
	call      llm.ToolCall
	perTurn   llm.Usage
	omitUsage bool
}

// Stream 实现 llm.Provider。
func (p *usageProvider) Stream(ctx context.Context, req llm.Request) (<-chan llm.Event, error) {
	ch := make(chan llm.Event, 4)
	go func() {
		defer close(ch)
		if p.turns == 0 {
			p.turns++
			ch <- llm.Event{Kind: llm.EventToolCall, ToolCall: &p.call}
			if !p.omitUsage {
				ch <- llm.Event{Kind: llm.EventDone, Usage: p.perTurn}
			} else {
				ch <- llm.Event{Kind: llm.EventDone}
			}
			return
		}
		p.turns++
		ch <- llm.Event{Kind: llm.EventText, Text: "完成"}
		if !p.omitUsage {
			ch <- llm.Event{Kind: llm.EventDone, Usage: p.perTurn}
		} else {
			ch <- llm.Event{Kind: llm.EventDone}
		}
	}()
	return ch, nil
}

// Models 实现 llm.Provider（本测试不使用模型目录）。
func (p *usageProvider) Models(ctx context.Context) ([]llm.ModelInfo, error) { return nil, nil }

// TestRunUsageAccumulation 覆盖 done 帧的跨轮用量累计与未返回用量的 Incomplete 标记。
func TestRunUsageAccumulation(t *testing.T) {
	registry := tools.NewRegistry()
	registry.Register(tools.Spec{
		Name: tools.NameTerminalExec, Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "test terminal exec", Schema: json.RawMessage(`{"type":"object"}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		return "ok", nil, nil
	})

	t.Run("两轮用量求和", func(t *testing.T) {
		provider := &usageProvider{
			call:    llm.ToolCall{ID: "c1", Name: tools.NameTerminalExec, Arguments: `{"command":"nproc"}`},
			perTurn: llm.Usage{InputTokens: 100, OutputTokens: 10, CacheReadTokens: 80},
		}
		var done *Event
		cfg := Config{
			Provider: provider, Model: "test-model", Mode: gate.ModeAgent,
			Gate: gate.New(gate.ModeAgent, gate.Policy{AutoUpTo: risk.High, BlockCritical: true}, nil, nil),
			Tools: registry,
		}
		if _, err := Run(context.Background(), cfg, nil, "测试", nil, func(ev Event) {
			if ev.Kind == EventDone {
				done = &ev
			}
		}); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if done == nil {
			t.Fatal("Run 未发 done 事件")
		}
		want := llm.Usage{InputTokens: 200, OutputTokens: 20, CacheReadTokens: 160}
		if done.Usage != want {
			t.Fatalf("Usage = %+v, want %+v", done.Usage, want)
		}
		if done.UsageIncomplete {
			t.Fatal("UsageIncomplete = true, want false")
		}
	})

	t.Run("未返回用量标记Incomplete", func(t *testing.T) {
		provider := &usageProvider{
			call:      llm.ToolCall{ID: "c1", Name: tools.NameTerminalExec, Arguments: `{"command":"nproc"}`},
			omitUsage: true,
		}
		var done *Event
		cfg := Config{
			Provider: provider, Model: "test-model", Mode: gate.ModeAgent,
			Gate: gate.New(gate.ModeAgent, gate.Policy{AutoUpTo: risk.High, BlockCritical: true}, nil, nil),
			Tools: registry,
		}
		if _, err := Run(context.Background(), cfg, nil, "测试", nil, func(ev Event) {
			if ev.Kind == EventDone {
				done = &ev
			}
		}); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if done == nil {
			t.Fatal("Run 未发 done 事件")
		}
		if !done.UsageIncomplete {
			t.Fatal("UsageIncomplete = false, want true")
		}
	})
}
