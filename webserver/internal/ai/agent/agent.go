// Package agent 是终端 AI 助手的 ReAct 循环：把用户问题交给模型，流式回传文本，
// 按模型的工具调用经过门控后执行，直到模型给出不含工具调用的最终回答。
//
// 循环形状与事件语义对齐 Motty 的 agent（EventText/EventToolCall/...），按 Web
// 平台场景做了裁剪：无 steer 注入、无 CLI 会话提供者、工具集由调用方注入。
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/company/monitor-webserver/internal/ai/gate"
	"github.com/company/monitor-webserver/internal/ai/guard"
	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/policy"
	"github.com/company/monitor-webserver/internal/ai/risk"
	"github.com/company/monitor-webserver/internal/ai/tools"
)

// 循环参数默认值。
const (
	defaultMaxSteps      = 30
	defaultMaxResultByte = 64 << 10 // 单个工具结果发送给模型的字节上限
	defaultMaxHistory    = 256 << 10
)

// Config 是一次代理运行的配置。
type Config struct {
	// Provider 协议客户端。
	Provider llm.Provider
	// Model 模型名。
	Model string
	// System 系统提示词。
	System string
	// Mode 门控模式（问答 / 代理）。
	Mode gate.Mode
	// Gate 工具门控；代理模式必填。
	Gate *gate.Gate
	// Tools 工具集；nil 等价于无工具。
	Tools *tools.Registry
	// MaxSteps 单次运行最多执行工具的轮数。
	MaxSteps int
	// MaxToolResultBytes 单个工具结果的字节上限。
	MaxToolResultBytes int
	// MaxHistoryBytes 历史消息的总字节上限（超限从头截断）。
	MaxHistoryBytes int
	// SessionID 会话关联 ID（部分服务商用于缓存亲和）。
	SessionID string
	// ReasoningEffort 推理档位（模型支持时生效）。
	ReasoningEffort string
	// Redact 发送前对工具结果做敏感信息遮蔽。
	Redact bool
	// Guard L3 硬禁止护栏；非 nil 时对每次工具调用的全部字符串参数扫描，
	// 命中直接拒绝（先于门控与审批，批准也无法放行）。
	Guard *guard.Guard
	// ToolPolicy 按工具的分级授权覆盖表；nil 表示全部按固有风险等级决定。
	ToolPolicy policy.Map
	// God 上帝模式（仅交互式会话）：跳过一切人工确认（含人工覆盖的 confirm
	// 与外部 MCP 白名单默认）；deny 工具、L3 护栏、Critical 与平台硬拦截仍生效。
	// 无人值守运行必须保持 false。
	God bool
	// Unattended 无人值守运行（定时任务）：策略为 confirm 的工具直接拒绝，
	// 拒绝原因回灌给模型继续推理（「无人值守自动拒绝高危操作」语义）。
	Unattended bool
}

// EventKind 区分运行期事件。
type EventKind uint8

const (
	// EventText 回答文本增量。
	EventText EventKind = iota
	// EventReasoning 推理文本增量。
	EventReasoning
	// EventToolStart 工具开始执行（Call 为调用参数）。
	EventToolStart
	// EventToolDone 工具执行完成（Text 为结果，IsError 表示失败或被拒绝）。
	EventToolDone
	// EventDone 运行结束。
	EventDone
	// EventError 运行失败（Text 为原因，运行终止）。
	EventError
)

// Event 是发往前端的一条运行事件。
type Event struct {
	Kind       EventKind
	Text       string
	ToolCallID string
	ToolName   string
	ToolArgs   string
	Step       int
	IsError    bool
}

// Run 执行一次问答：history + userText（可带截图）交给模型并循环执行工具调用。
// emit 只会在 Run 的 goroutine 里被调用，不得阻塞；传 nil 等价于丢弃事件。
// 返回本次新增的消息（追加到历史用）；失败/取消时只返回完整的轮次。
func Run(ctx context.Context, cfg Config, history []llm.Message, userText string, images []llm.Image, emit func(Event)) ([]llm.Message, error) {
	if emit == nil {
		emit = func(Event) {}
	}
	if cfg.Provider == nil {
		err := errors.New("agent: 没有可用的模型服务商")
		emit(Event{Kind: EventError, Text: err.Error()})
		return nil, err
	}
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = defaultMaxSteps
	}
	if cfg.MaxToolResultBytes <= 0 {
		cfg.MaxToolResultBytes = defaultMaxResultByte
	}
	if cfg.MaxHistoryBytes <= 0 {
		cfg.MaxHistoryBytes = defaultMaxHistory
	}

	// 组装历史与用户消息。
	msgs := make([]llm.Message, 0, len(history)+8)
	msgs = append(msgs, trimHistory(history, cfg.MaxHistoryBytes)...)
	base := len(msgs)
	msgs = append(msgs, llm.Message{Role: llm.RoleUser, Text: userText, Images: images})

	// 工具与模式：问答模式不给工具（纯回答），代理模式挂载全部注册工具。
	var specs []llm.ToolSpec
	if cfg.Mode == gate.ModeAgent && cfg.Tools != nil {
		for _, t := range cfg.Tools.Specs() {
			specs = append(specs, llm.ToolSpec{Name: t.Name, Description: t.Description, Schema: t.Schema})
		}
	}

	var step int
	for turn := 1; ; turn++ {
		if ctx.Err() != nil {
			return msgs[base:], ctx.Err()
		}
		step++
		if step > cfg.MaxSteps+1 {
			// 步数耗尽：强制模型基于已有结果收尾，不再给工具。
			msgs = append(msgs, llm.Message{Role: llm.RoleUser,
				Text: "已达到最大工具调用步数，请基于以上结果直接给出最终回答。"})
			text, err := finalAnswer(ctx, cfg, msgs, emit, step)
			if err == nil {
				msgs = append(msgs, llm.Message{Role: llm.RoleAssistant, Text: text})
			}
			return msgs[base:], err
		}

		req := llm.Request{
			Model:           cfg.Model,
			System:          cfg.System,
			Messages:        msgs,
			Tools:           specs,
			ReasoningEffort: cfg.ReasoningEffort,
			SessionID:       cfg.SessionID,
		}
		text, calls, err := stream(ctx, cfg.Provider, req, emit, step)
		if ctx.Err() != nil {
			return msgs[base:], ctx.Err()
		}
		if err != nil {
			emit(Event{Kind: EventError, Text: err.Error(), Step: step})
			return msgs[base:], err
		}

		// 无工具调用即最终回答。
		if len(calls) == 0 {
			if strings.TrimSpace(text) == "" {
				err := errors.New("模型返回了空回答")
				emit(Event{Kind: EventError, Text: err.Error(), Step: step})
				return msgs[base:], err
			}
			msgs = append(msgs, llm.Message{Role: llm.RoleAssistant, Text: text})
			emit(Event{Kind: EventDone, Step: step})
			return msgs[base:], nil
		}

		// 问答模式拿到工具调用（不该发生，协议层已不给工具）：按错误收尾。
		if cfg.Mode != gate.ModeAgent {
			err := errors.New("问答模式不执行工具调用")
			emit(Event{Kind: EventError, Text: err.Error(), Step: step})
			return msgs[base:], err
		}

		// 规范化调用 ID。
		for i := range calls {
			if calls[i].ID == "" {
				calls[i].ID = "call_" + strconv.Itoa(turn*10+i)
			}
			if calls[i].Arguments == "" {
				calls[i].Arguments = "{}"
			}
		}
		msgs = append(msgs, llm.Message{Role: llm.RoleAssistant, Text: text, ToolCalls: calls})

		// 依次执行：门控 → 工具 → 结果回填。
		for _, call := range calls {
			resultText, images := executeTool(ctx, cfg, call, emit, step)
			msgs = append(msgs, llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Text: resultText, Images: images})
		}
	}
}

// executeTool 对单个工具调用做「L3 护栏 → 分级策略 → 门控 → 执行」的完整流水线，
// 返回结果文本与可选图片（截图类工具）。拒绝以文本形式回给模型，让它自行调整，
// 不中断运行（无人值守任务的「自动拒绝高危」依赖这一语义）。
func executeTool(ctx context.Context, cfg Config, call llm.ToolCall, emit func(Event), step int) (string, []llm.Image) {
	var spec tools.Spec
	var known bool
	if cfg.Tools != nil {
		spec, known = cfg.Tools.Get(call.Name)
	}
	if !known {
		return "错误：未知工具 " + call.Name, nil
	}

	args := json.RawMessage(call.Arguments)

	// 1) L3 硬禁止：先于一切检查与审批，命中即拒绝。
	if cfg.Guard != nil {
		if v, hit := cfg.Guard.ScanArgs(args); hit {
			emit(doneEvent(call, "未执行："+v.Reason, true, step))
			return "未执行：" + v.Reason, nil
		}
	}

	// 2) 分级授权策略：deny 拒绝；confirm 在无人值守时拒绝，交互时按来源处理。
	//    - 人工显式覆盖的 confirm 与外部 MCP 白名单默认：强制走审批（上帝模式除外）；
	//    - 按工具固有风险推导的 confirm：不强制审批，交给门控按 ai.auto_up_to
	//      阈值与命令风险分级判定——这是「无需确认直接执行」设置生效的关键。
	decision := policy.Decide(spec, cfg.ToolPolicy)
	forceConfirm := false
	forceAuto := false
	switch decision.Action {
	case policy.DecideDeny:
		reason := "未执行：工具 " + call.Name + " 已被管理员禁用。"
		if spec.EffectiveRisk() != tools.RiskReadonly {
			reason += "请改用只读工具获取信息，并在结论中说明该操作需要人工执行。"
		}
		emit(doneEvent(call, reason, true, step))
		return reason, nil
	case policy.DecideConfirm:
		if cfg.Unattended {
			reason := fmt.Sprintf("无人值守的运行：工具 %s 属于「需人工确认」的操作，已被安全策略拒绝执行。"+
				"请改用只读工具获取信息，并在结论中说明该操作需要人工介入。", call.Name)
			emit(doneEvent(call, reason, true, step))
			return reason, nil
		}
		if !cfg.God && decision.Source != policy.SourceRisk {
			// 交互模式：交给门控并强制走审批卡片。
			forceConfirm = true
		}
	case policy.DecideAuto:
		if decision.Source == policy.SourceOverride {
			// 管理员显式设为 auto：跳过风险阈值，但仍受 Critical / 硬拦截约束。
			forceAuto = true
		}
	}

	emit(Event{Kind: EventToolStart, ToolCallID: call.ID, ToolName: call.Name, ToolArgs: call.Arguments, Step: step})

	// 3) 门控：执行类工具按风险分级；只读工具免门控（被强制确认的外部工具除外）。
	if spec.EffectiveRisk() != tools.RiskReadonly || forceConfirm {
		if cfg.Gate != nil {
			req := gate.Request{
				Tool:         call.Name,
				Kind:         gate.KindExec,
				Command:      gateCommand(spec, args),
				BaseLevel:    gateBaseLevel(spec, args),
				Summary:      tools.Summary(spec, args),
				ForceConfirm: forceConfirm,
				ForceAuto:    forceAuto,
			}
			if res, err := cfg.Gate.Authorize(ctx, req); err != nil {
				emit(doneEvent(call, "未执行："+res.Reason, true, step))
				return "未执行：" + res.Reason, nil
			}
		} else {
			reason := "未执行：该操作需要人工确认，但当前没有可用的审批通道。"
			if cfg.Unattended {
				reason = fmt.Sprintf("无人值守的运行：工具 %s 属于「需人工确认」的操作，已被安全策略拒绝执行。"+
					"请改用只读工具获取信息，并在结论中说明该操作需要人工介入。", call.Name)
			}
			emit(doneEvent(call, reason, true, step))
			return reason, nil
		}
	}

	var images []llm.Image
	resultText := ""
	result, toolImages, found, err := cfg.Tools.Call(ctx, call.Name, args)
	switch {
	case !found:
		resultText = "错误：工具未注册 " + call.Name
	case err != nil:
		if ctx.Err() != nil {
			resultText = "错误：执行被取消"
		} else {
			resultText = "错误：" + err.Error()
		}
	case strings.TrimSpace(result) == "":
		resultText = "（命令执行完成，无输出）"
	default:
		resultText = result
		images = toolImages
	}
	// 结果限长 + 可选脱敏（图片不脱敏，只限长文本）。
	if len(resultText) > cfg.MaxToolResultBytes {
		resultText = resultText[:cfg.MaxToolResultBytes] + "\n[... 结果过长已截断 ...]"
	}
	if cfg.Redact {
		resultText = Redact(resultText)
	}
	emit(doneEvent(call, resultText, err != nil, step))
	return resultText, images
}

func doneEvent(call llm.ToolCall, text string, isErr bool, step int) Event {
	return Event{Kind: EventToolDone, ToolCallID: call.ID, ToolName: call.Name, Text: text, IsError: isErr, Step: step}
}

// toolBaseLevel 把工具固有风险映射为门控风险等级：L1 低危写 → Medium，
// L2 高危写 → High；只读或未标注返回 Low（由命令文本分级决定）。
//
// 参数 Parameters:
//   - r (tools.Risk): 工具生效风险等级（readonly / low_write / high_write）。
//
// 返回 Returns:
//   - (risk.Level): 对应的命令风险等级下限。
func toolBaseLevel(r tools.Risk) risk.Level {
	switch r {
	case tools.RiskLowWrite:
		return risk.Medium
	case tools.RiskHighWrite:
		return risk.High
	}
	return risk.Low
}

// gateBaseLevel 取工具固有风险对应的门控风险等级下限：命令文本由模型在
// command 参数里给出的工具（terminal_exec）不设下限，完全按命令文本分级；
// 其余执行类工具（探测 / 运维 / 桌面 / 发送输入）按工具固有风险映射。
//
// 参数 Parameters:
//   - spec (tools.Spec): 工具定义；CommandOf 非 nil 表示命令由服务端预组装。
//   - args (json.RawMessage): 模型给出的调用参数。
//
// 返回 Returns:
//   - (risk.Level): 风险等级下限；按命令文本分级时为 risk.Low。
func gateBaseLevel(spec tools.Spec, args json.RawMessage) risk.Level {
	if spec.CommandOf == nil && tools.Arg(args, "command") != "" {
		return risk.Low
	}
	return toolBaseLevel(spec.EffectiveRisk())
}

// gateCommand 取用于门控风险分级与审批审计的命令文本：优先工具的 CommandOf
// （探测 / 运维工具由服务端预组装的命令），其次参数的 command 字段
// （terminal_exec），最后是 terminal_send 的待发送输入 data。
//
// 参数 Parameters:
//   - spec (tools.Spec): 工具定义；CommandOf 可为 nil。
//   - args (json.RawMessage): 模型给出的调用参数。
//
// 返回 Returns:
//   - (string): 命令文本；无可用文本时返回空串。
func gateCommand(spec tools.Spec, args json.RawMessage) string {
	if spec.CommandOf != nil {
		if command := spec.CommandOf(args); command != "" {
			return command
		}
	}
	if command := tools.Arg(args, "command"); command != "" {
		return command
	}
	if spec.Name == tools.NameTerminalSend {
		return tools.Arg(args, "data")
	}
	return ""
}

// stream 调一次模型并聚合本轮文本与工具调用，透传文本/推理增量。
func stream(ctx context.Context, p llm.Provider, req llm.Request, emit func(Event), step int) (string, []llm.ToolCall, error) {
	events, err := p.Stream(ctx, req)
	if err != nil {
		return "", nil, err
	}
	var (
		text  strings.Builder
		calls []llm.ToolCall
		derr  error
	)
	for ev := range events {
		switch ev.Kind {
		case llm.EventText:
			text.WriteString(ev.Text)
			emit(Event{Kind: EventText, Text: ev.Text, Step: step})
		case llm.EventReasoning:
			emit(Event{Kind: EventReasoning, Text: ev.Text, Step: step})
		case llm.EventThinking:
			// 思考块保持原样即可，本运行不回传给服务商签名续聊之外的消费方。
		case llm.EventToolCall:
			if ev.ToolCall != nil {
				calls = append(calls, *ev.ToolCall)
			}
		case llm.EventDone:
		case llm.EventError:
			derr = fmt.Errorf("%s", ev.Text)
		}
	}
	if derr != nil {
		return text.String(), calls, derr
	}
	return text.String(), calls, nil
}

// finalAnswer 在步数耗尽后做一次无工具的收尾请求，返回最终文本。
func finalAnswer(ctx context.Context, cfg Config, msgs []llm.Message, emit func(Event), step int) (string, error) {
	req := llm.Request{
		Model:           cfg.Model,
		System:          cfg.System,
		Messages:        msgs,
		ReasoningEffort: cfg.ReasoningEffort,
		SessionID:       cfg.SessionID,
	}
	text, _, err := stream(ctx, cfg.Provider, req, emit, step)
	if err != nil {
		emit(Event{Kind: EventError, Text: err.Error(), Step: step})
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		err := errors.New("模型返回了空回答")
		emit(Event{Kind: EventError, Text: err.Error(), Step: step})
		return "", err
	}
	emit(Event{Kind: EventDone, Step: step})
	return text, nil
}

// trimHistory 按字节上限从头截断历史（保留最近消息）。
func trimHistory(history []llm.Message, limit int) []llm.Message {
	total := 0
	cut := 0
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		total += len(m.Text) + len(m.ToolCallID) + 16
		for _, c := range m.ToolCalls {
			total += len(c.ID) + len(c.Name) + len(c.Arguments) + 16
		}
		if total > limit {
			cut = i + 1
			break
		}
	}
	return history[cut:]
}
