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
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/gate"
	"github.com/company/monitor-webserver/internal/ai/guard"
	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/policy"
	"github.com/company/monitor-webserver/internal/ai/risk"
	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/pkg/textx"
)

// 循环参数默认值。
const (
	defaultMaxSteps      = 30
	defaultMaxResultByte = 64 << 10 // 单个工具结果发送给模型的字节上限
	defaultMaxHistory    = 256 << 10
)

// streamRetryStep 两次模型重试之间的等待步长：第 n 次重试前等 n × 3s（3s、6s……）。
// 声明为变量只为让测试缩短等待。
var streamRetryStep = 3 * time.Second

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
	// AutoApproveCallID 指定单个工具调用 ID 视为已获人工批准（挂起运行续跑用）：
	// 仅跳过该次调用的门控询问，L3 护栏、策略禁用与 Critical 拦截仍然生效；
	// 同一轮/后续轮的其他调用仍走正常门控。
	AutoApproveCallID string
	// StreamRetries 单轮模型调用在瞬时失败（流停滞、连接提前断开、网络中断、
	// 服务商 408/429/5xx）时的额外重试次数；0 表示不重试。失败那一轮的工具调用
	// 还没执行（工具在流正常收尾后才跑），原样重发请求没有副作用。
	// 交互会话保持 0（立即把错误呈现给用户）；无人值守任务建议设 2：
	// 定时巡检撞上服务商一次流停滞，不该让整次任务作废。
	// 重试不回收失败那次已发出的文本增量，所以只给不消费文本增量的运行启用。
	StreamRetries int
	// OnRetry 模型调用因瞬时失败准备重试时的回调（attempt 为重试序号，从 1 开始）；nil 表示不关心。
	OnRetry func(attempt int, wait time.Duration, err error)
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
	// EventDone 运行结束；Usage 是各轮用量之和。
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
	// Usage 截至本事件的服务商用量累计（EventDone/EventError 上有意义）。
	Usage llm.Usage
	// UsageIncomplete 任一轮服务商未返回用量时为真（总额偏小的标记）。
	UsageIncomplete bool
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
	return runLoop(ctx, cfg, msgs, base, emit)
}

// Resume 在人工对挂起动作做出决定后继续一次运行。
//
// history 以「包含待确认工具调用的 assistant 消息」结尾（可附带该轮中排在
// 待确认调用之前的工具结果）。pendingIndex 是待确认调用在该 assistant 消息
// ToolCalls 中的下标：
//   - approved=true：以 cfg.AutoApproveCallID 放行并执行该调用，结果回填；
//   - approved=false：回填拒绝说明，不再执行；
//   - 同一轮里排在它后面的调用按 OpsMini 语义跳过（提示模型下一轮重新发起）。
//
// 返回本次新增的消息（含工具结果与后续推理消息）。
func Resume(ctx context.Context, cfg Config, history []llm.Message, pendingIndex int, approved bool, emit func(Event)) ([]llm.Message, error) {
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
	msgs := append([]llm.Message(nil), trimHistory(history, cfg.MaxHistoryBytes)...)
	if len(msgs) == 0 || msgs[len(msgs)-1].Role != llm.RoleAssistant || len(msgs[len(msgs)-1].ToolCalls) == 0 {
		return nil, errors.New("agent: 挂起会话缺少待确认的工具调用")
	}
	calls := msgs[len(msgs)-1].ToolCalls
	if pendingIndex < 0 || pendingIndex >= len(calls) {
		return nil, errors.New("agent: 待确认的工具调用下标越界")
	}
	step := 1
	for _, m := range msgs {
		if m.Role == llm.RoleAssistant && len(m.ToolCalls) > 0 {
			step++
		}
	}
	base := len(msgs)
	for i := pendingIndex; i < len(calls); i++ {
		call := calls[i]
		var (
			resultText string
			images     []llm.Image
		)
		switch {
		case i == pendingIndex && approved:
			resultText, images = executeTool(ctx, cfg, call, emit, step)
		case i == pendingIndex:
			resultText = "用户拒绝执行该操作，已取消。请不要再次尝试相同的调用，改为向用户说明影响并给出替代建议。"
			emit(doneEvent(call, resultText, true, step))
		default:
			resultText = "未执行：同一轮的其它操作因需要人工确认而被跳过。如需执行请在下一轮重新发起。"
			emit(doneEvent(call, resultText, true, step))
		}
		msgs = append(msgs, llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Text: resultText, Images: images})
		if ctx.Err() != nil && i == pendingIndex && approved {
			return msgs[base:], ctx.Err()
		}
	}
	return runLoop(ctx, cfg, msgs, base, emit)
}

// runLoop 是 Run / Resume 共用的「推理 → 工具 → 观察」循环。
// base 是本次调用新增消息的起始下标（返回值只包含 base 之后的消息）。
func runLoop(ctx context.Context, cfg Config, msgs []llm.Message, base int, emit func(Event)) ([]llm.Message, error) {
	// 工具与模式：问答模式不给工具（纯回答），代理模式挂载全部注册工具。
	var specs []llm.ToolSpec
	if cfg.Mode == gate.ModeAgent && cfg.Tools != nil {
		for _, t := range cfg.Tools.Specs() {
			specs = append(specs, llm.ToolSpec{Name: t.Name, Description: t.Description, Schema: t.Schema})
		}
	}

	var (
		step  int
		usage llm.Usage
		// usageIncomplete 任一轮服务商没返回用量时为真：总额偏小，前端据此提示。
		usageIncomplete bool
	)
	for turn := 1; ; turn++ {
		if ctx.Err() != nil {
			return msgs[base:], ctx.Err()
		}
		step++
		if step > cfg.MaxSteps+1 {
			// 步数耗尽：强制模型基于已有结果收尾，不再给工具。
			msgs = append(msgs, llm.Message{Role: llm.RoleUser,
				Text: "已达到最大工具调用步数，请基于以上结果直接给出最终回答。"})
			text, u, err := finalAnswer(ctx, cfg, msgs, emit, step)
			usage = usage.Add(u)
			usageIncomplete = usageIncomplete || u == (llm.Usage{})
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
		text, calls, u, err := streamWithRetry(ctx, cfg, req, emit, step)
		usage = usage.Add(u)
		usageIncomplete = usageIncomplete || u == (llm.Usage{})
		if ctx.Err() != nil {
			return msgs[base:], ctx.Err()
		}
		if err != nil {
			emit(Event{Kind: EventError, Text: err.Error(), Step: step, Usage: usage, UsageIncomplete: usageIncomplete})
			return msgs[base:], err
		}

		// 无工具调用即最终回答。
		if len(calls) == 0 {
			if strings.TrimSpace(text) == "" {
				err := errors.New("模型返回了空回答")
				emit(Event{Kind: EventError, Text: err.Error(), Step: step, Usage: usage, UsageIncomplete: usageIncomplete})
				return msgs[base:], err
			}
			msgs = append(msgs, llm.Message{Role: llm.RoleAssistant, Text: text})
			emit(Event{Kind: EventDone, Step: step, Usage: usage, UsageIncomplete: usageIncomplete})
			return msgs[base:], nil
		}

		// 问答模式拿到工具调用（不该发生，协议层已不给工具）：按错误收尾。
		if cfg.Mode != gate.ModeAgent {
			err := errors.New("问答模式不执行工具调用")
			emit(Event{Kind: EventError, Text: err.Error(), Step: step, Usage: usage, UsageIncomplete: usageIncomplete})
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
			// 运行被取消（挂起或预算耗尽）时立即停止，不再执行同轮后续调用：
			// 否则后续调用也会被门控拒绝并写入无意义的「未执行」结果。
			if ctx.Err() != nil {
				return msgs[base:], ctx.Err()
			}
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
		if cfg.Unattended && call.ID != cfg.AutoApproveCallID {
			reason := fmt.Sprintf("无人值守的运行：工具 %s 属于「需人工确认」的操作，已被安全策略拒绝执行。"+
				"请改用只读工具获取信息，并在结论中说明该操作需要人工介入。", call.Name)
			emit(doneEvent(call, reason, true, step))
			return reason, nil
		}
		if call.ID != cfg.AutoApproveCallID && !cfg.God && decision.Source != policy.SourceRisk {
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
	// 人工已批准的待确认调用（续跑）跳过询问，但上面的护栏/策略禁用仍然生效。
	if (spec.EffectiveRisk() != tools.RiskReadonly || forceConfirm) && call.ID != cfg.AutoApproveCallID {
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
	// 结果限长 + 可选脱敏（图片不脱敏，只限长文本）。按字符边界截断：字节切片会
	// 把中文切断成非法 UTF-8，随请求发回服务商时变成乱码。
	if len(resultText) > cfg.MaxToolResultBytes {
		resultText = textx.Truncate(resultText, cfg.MaxToolResultBytes) + "\n[... 结果过长已截断 ...]"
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

// denialMarkers 是 executeTool 在护栏、分级策略或门控拒绝执行时写进结果文本的固定标记。
var denialMarkers = []string{"未执行：", "已被安全策略拒绝执行"}

// IsDenied 判断一条工具结果文本是否为「未执行」的拒绝（护栏 / 分级策略 / 门控）。
// 报告据此区分「被安全策略拒绝」与「工具执行失败」：两者都以错误事件收尾，
// 混在一起会让一次普通的查询失败看起来像是被策略拦了。
func IsDenied(resultText string) bool {
	for _, marker := range denialMarkers {
		if strings.Contains(resultText, marker) {
			return true
		}
	}
	return false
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

// stream 调一次模型并聚合本轮文本与工具调用，透传文本/推理增量；
// usage 是本轮服务商返回的用量（未返回时为零值）。
func stream(ctx context.Context, p llm.Provider, req llm.Request, emit func(Event), step int) (string, []llm.ToolCall, llm.Usage, error) {
	events, err := p.Stream(ctx, req)
	if err != nil {
		return "", nil, llm.Usage{}, err
	}
	var (
		text  strings.Builder
		calls []llm.ToolCall
		usage llm.Usage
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
			usage = ev.Usage
		case llm.EventError:
			// 失败原因在 Err 里（llm 层的 pump 只填 Err，Text 为空）：只读 Text 会得到
			// 一条空错误，报告上只剩「执行失败：」，无从判断是流停滞、网络中断还是鉴权失败。
			derr = streamEventError(ev)
		}
	}
	if derr != nil {
		return text.String(), calls, usage, derr
	}
	return text.String(), calls, usage, nil
}

// streamEventError 把 llm 层的终止错误事件转成 error：优先取 Err，其次 Text，都没有时
// 给出兜底说明而不是返回空字符串错误。
func streamEventError(ev llm.Event) error {
	if ev.Err != nil {
		return ev.Err
	}
	if reason := strings.TrimSpace(ev.Text); reason != "" {
		return errors.New(reason)
	}
	return errors.New("模型数据流异常结束（服务商未返回原因）")
}

// transientStreamError 判断一次模型调用失败是否值得原样重试：流停滞、连接提前断开、
// 网络层中断、服务商限流或过载（408/429/5xx）换个时间点往往就好了；鉴权失败、请求
// 非法等 4xx 重试多少次结果都一样。上下文已取消（任务超时 / 人工停止）不重试。
func transientStreamError(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	if errors.Is(err, llm.ErrStreamStalled) || errors.Is(err, llm.ErrStreamIncomplete) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return true
	}
	var httpErr *llm.HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode == http.StatusRequestTimeout ||
			httpErr.StatusCode == http.StatusTooManyRequests ||
			httpErr.StatusCode >= 500
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

// streamWithRetry 调一次模型，瞬时失败时按 cfg.StreamRetries 原样重发（流停滞本身要等满
// 空闲超时才判失败，所以每次重试的代价是一次完整的超时周期）。任务上下文在等待中
// 结束时直接返回上下文错误，不再发起新请求。
func streamWithRetry(ctx context.Context, cfg Config, req llm.Request, emit func(Event), step int) (string, []llm.ToolCall, llm.Usage, error) {
	text, calls, usage, err := stream(ctx, cfg.Provider, req, emit, step)
	for attempt := 1; attempt <= cfg.StreamRetries && transientStreamError(ctx, err); attempt++ {
		wait := time.Duration(attempt) * streamRetryStep
		if cfg.OnRetry != nil {
			cfg.OnRetry(attempt, wait, err)
		}
		select {
		case <-ctx.Done():
			return text, calls, usage, ctx.Err()
		case <-time.After(wait):
		}
		// 失败的那次通常没有用量；重试成功时以最后一轮的用量为准。
		text, calls, usage, err = stream(ctx, cfg.Provider, req, emit, step)
	}
	return text, calls, usage, err
}

// finalAnswer 在步数耗尽后做一次无工具的收尾请求，返回最终文本与本轮用量。
func finalAnswer(ctx context.Context, cfg Config, msgs []llm.Message, emit func(Event), step int) (string, llm.Usage, error) {
	req := llm.Request{
		Model:           cfg.Model,
		System:          cfg.System,
		Messages:        msgs,
		ReasoningEffort: cfg.ReasoningEffort,
		SessionID:       cfg.SessionID,
	}
	text, _, usage, err := streamWithRetry(ctx, cfg, req, emit, step)
	if err != nil {
		emit(Event{Kind: EventError, Text: err.Error(), Step: step, Usage: usage})
		return "", usage, err
	}
	if strings.TrimSpace(text) == "" {
		err := errors.New("模型返回了空回答")
		emit(Event{Kind: EventError, Text: err.Error(), Step: step, Usage: usage})
		return "", usage, err
	}
	emit(Event{Kind: EventDone, Step: step, Usage: usage})
	return text, usage, nil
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
