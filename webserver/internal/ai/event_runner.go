// 事件自主处置 Runner：把事件中心触发的事件交给 AI Agent 自主分析/处置，
// 并归档完整报告（对齐 OpsMini internal/router/sentinel.go 的 incidentRunner）。
//
// 三种模式语义（与引擎的硬降级共同构成安全边界）：
//   - shadow：只读调查（ModeAsk 门控），「打算怎么做」写进报告，不动手；
//   - assist：只读与低危可逆动作（AutoTools 白名单）自动执行，其余需人工
//     确认的动作挂起（落审批留痕，事件转 awaiting_approval，由人处置）；
//   - auto：与 assist 相同的预算与护栏，白名单动作直接执行（引擎对 critical
//     事件已强制降级 assist）。
//
// 与交互助手的关键差异：无终端会话（工具为平台只读工具 + 事件响应工具）；
// 运行结束归档 HTML 报告并把路径返回给引擎写回事件（report_rel）。
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/agent"
	"github.com/company/monitor-webserver/internal/ai/gate"
	"github.com/company/monitor-webserver/internal/ai/guard"
	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/policy"
	"github.com/company/monitor-webserver/internal/ai/report"
	"github.com/company/monitor-webserver/internal/ai/risk"
	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/internal/remote"
	"github.com/company/monitor-webserver/pkg/textx"
)

// EventSignal 是注入 AI 的一条关联信号（纯数据视图，避免 ai 依赖事件中心包）。
type EventSignal struct {
	Kind       string    `json:"kind"`
	Severity   string    `json:"severity"`
	Subject    string    `json:"subject"`
	Message    string    `json:"message"`
	Evidence   string    `json:"evidence"`
	ObservedAt time.Time `json:"observedAt"`
}

// EventIncidentRequest 是一次事件处置运行的输入（由装配层从引擎 RunRequest 映射）。
type EventIncidentRequest struct {
	// IncidentID / AgentID / AgentName / Title / Family / Subject 事件元信息。
	IncidentID string
	AgentID    string
	AgentName  string
	Title      string
	Family     string
	Subject    string
	// Mode shadow / assist / auto（引擎已做 family=change 与急停的硬降级）。
	Mode string
	// Prompt 策略提示词（{title} 已替换）。
	Prompt string
	// AllowedTools / DeniedTools / AutoTools 策略的工具白名单、拒绝清单与自动清单。
	AllowedTools []string
	DeniedTools  []string
	AutoTools    []string
	// MaxSteps / MaxSeconds / MaxWrites / MaxTokens 预算（<=0 用默认值）。
	MaxSteps   int
	MaxSeconds int
	MaxWrites  int
	MaxTokens  int
	// Signals 事件的关联信号（证据主体）。
	Signals []EventSignal
	// RelatedChanges 相关变更摘要（仅元数据）。
	RelatedChanges []string
	// Manual 手动触发的补分析（无策略上下文，恒为只读 shadow 语义）。
	Manual bool
}

// EventIncidentResult 是一次事件处置运行的产物（由装配层映射回引擎 RunResult）。
type EventIncidentResult struct {
	SessionID  string
	Summary    string
	Steps      int
	Tools      int
	Writes     int
	Tokens     int
	ReportRel  string
	Skipped    []string
	Suspended  bool
	ApprovalID string
	// SuspensionState 挂起时的续跑现场（JSON 文本，由事件中心落库）。
	SuspensionState string
	BudgetExceeded  bool
	NoModel         bool
	// ErrText 运行失败原因（err 非 nil 时与 err.Error() 一致，供装配层透传）。
	ErrText string
}

// EventRunnerDeps 注入事件响应工具需要的平台能力（装配层闭合包依赖：
// ai 不 import eventcenter；动作经事件中心 Service 执行以复用审计留痕）。
type EventRunnerDeps struct {
	// QuarantineFile 隔离文件（返回结果摘要文本）。
	QuarantineFile func(ctx context.Context, incidentID, path, reason string) (string, error)
	// RestoreQuarantine 还原本事件最近一次隔离的文件。
	RestoreQuarantine func(ctx context.Context, incidentID string) (string, error)
	// FreezeProcess / ResumeProcess 冻结 / 恢复进程（按名称模式）。
	FreezeProcess func(ctx context.Context, incidentID, pattern string) (string, error)
	ResumeProcess func(ctx context.Context, incidentID, pattern string) (string, error)
	// BlockIP / UnblockIP 临时封禁 / 解封 IP。
	BlockIP   func(ctx context.Context, incidentID, ip, reason string) (string, error)
	UnblockIP func(ctx context.Context, incidentID, ip string) (string, error)
	// TruncateLog 备份后把日志截断到最后 N 行（保持 inode）。
	TruncateLog func(ctx context.Context, incidentID, path string, lines int) (string, error)
	// SnapshotPath 快照一个路径（取证/可回滚证据），返回归档位置摘要。
	SnapshotPath func(ctx context.Context, incidentID, path string) (string, error)
	// RestoreSnapshot 把远端文件/目录回滚到指定快照归档（对齐 OpsMini
	// restore_snapshot；归档位置由 snapshot_path 的结果给出）。
	RestoreSnapshot func(ctx context.Context, incidentID, archive string) (string, error)
	// RunCommand 在事件主机上执行一条预组装的只读命令（探测工具用；装配层经
	// 事件中心 SSH/Agent 执行通道注入）。命令由 Runner 侧按参数清洗后组装。
	RunCommand func(ctx context.Context, agentID, command string) (string, error)
	// CheckTokenBudget 运行前的 token 配额检查：返回 false 时运行被跳过。
	CheckTokenBudget func(policyMaxTokens int) (bool, string)
}

// WireEventRunner 注入事件响应工具的平台依赖（启动装配时调用一次）。
//
// 参数 Parameters:
//   - deps (EventRunnerDeps): 平台能力闭包集合。
func (s *Service) WireEventRunner(deps EventRunnerDeps) {
	s.mu.Lock()
	s.eventDeps = deps
	s.mu.Unlock()
}

// eventRunnerSystemPrompt 是事件自主处置的系统提示词：四段式结论
// （对齐 OpsMini 无人值守诊断提示词），并明确「证据优先、拒绝重试被拒动作」。
const eventRunnerSystemPrompt = "你是运维平台事件中心的自主处置智能体，由安全策略按事件触发。" +
	"只使用工具返回的事实作为证据，不凭记忆臆测；先取证，后判断；影子模式只调查不动手。" +
	"被安全策略拒绝的操作不要重试，把它和原因写进结论。\n" +
	"最终结论必须用以下四段结构输出：\n\n" +
	"### 问题环节\n本事件涉及的主机、对象与异常层面。\n\n" +
	"### 证据（事实）\n逐条列出工具观察到的事实，标注来源工具与主机。\n\n" +
	"### 推断（置信度）\n给出判定与因果链推断，标注高/中/低置信度；证据不足时明确说明。\n\n" +
	"### 下一步与证据缺口\n列出建议的人工操作（给出可复制的命令）与尚无法确认的事项。"

// eventRunnerDefaultMaxTokens 是策略未配 MaxTokens 时的单次运行 token 上限
// （对齐 OpsMini 每事件默认 200000）。
const eventRunnerDefaultMaxTokens = 200000

// RunEventIncident 执行一次事件触发的自主处置并归档报告。
//
// 返回 Returns:
//   - res (EventIncidentResult): 运行产物（引擎写回事件用）；NoModel 表示未配置服务商。
//   - err (error): 运行失败时返回非 nil（已收集的部分结果仍返回）。
func (s *Service) RunEventIncident(ctx context.Context, req EventIncidentRequest) (EventIncidentResult, error) {
	s.mu.Lock()
	orch := s.chat
	deps := s.eventDeps
	s.mu.Unlock()
	res := EventIncidentResult{}
	if orch == nil {
		return res, fmt.Errorf("终端 AI 助手未装配，无法自主处置")
	}

	provider, model, err := s.DefaultProviderModel()
	if err != nil {
		return res, err
	}
	if provider == nil || model == "" {
		res.NoModel = true
		res.Summary = "尚未配置 AI 服务商与模型，无法自主处置。"
		return res, nil
	}
	if !provider.Enabled {
		res.NoModel = true
		res.Summary = "AI 功能不可用：默认服务商已停用。"
		return res, nil
	}
	key, err := s.ProviderKey(provider)
	if err != nil {
		if errors.Is(err, remote.ErrCipherMismatch) {
			return res, fmt.Errorf("AI 服务商「%s」的 API Key 解密失败，请重新保存 API Key: %w", provider.Name, err)
		}
		return res, err
	}

	// token 配额：单次上限（策略 MaxTokens 或默认值）+ 日配额（装配层注入）。
	budget := req.MaxTokens
	if budget <= 0 {
		budget = eventRunnerDefaultMaxTokens
	}
	if deps.CheckTokenBudget != nil {
		if ok, reason := deps.CheckTokenBudget(budget); !ok {
			res.BudgetExceeded = true
			res.Summary = "跳过：token 配额不足（" + reason + "）。"
			return res, nil
		}
	}

	values, err := s.Settings()
	if err != nil {
		return res, err
	}
	maxSteps := req.MaxSteps
	if maxSteps <= 0 {
		maxSteps = IntSetting(values, SettingMaxSteps, 30)
	}
	redact := BoolSetting(values, SettingRedact)
	userPolicy, err := policyMapOf(values)
	if err != nil {
		return res, err
	}

	// 模式判定：手动补分析恒为 shadow。
	mode := req.Mode
	if req.Manual {
		mode = "shadow"
	}

	// 工具集：平台只读工具 + 外部 MCP + 本事件的响应工具与只读探测工具。
	// 探测工具（sys_overview / read_file 等）让自主运行具备 OpsMini 同款的
	// 目标机取证能力——策略 AllowTools 里的 readTools 在这里才真正可用。
	registry := tools.NewRegistry()
	registry.MergeFrom(s.platformTools)
	registry.MergeFrom(s.externalTools)
	stripHostTools(registry) // 平台 MCP 主机工具带 agent_id，事件处置改由下方按白名单重挂
	bindEventHostContext(registry, req.AgentID)
	registerEventResponseTools(registry, deps, req)
	registerEventReadTools(registry, deps, req)
	registerEventWriteTools(registry, deps, req)

	// 按工具策略：合并管理员配置 + 策略的拒绝清单与自动清单。
	toolPolicy := policy.Map{}
	for k, v := range userPolicy {
		toolPolicy[k] = v
	}
	for _, t := range req.DeniedTools {
		toolPolicy[t] = policy.DecideDeny
	}
	// AutoTools 显式放为 auto（Source=override → 门控 ForceAuto，跳过阈值判定；
	// Critical 与硬拦截仍在门控兜底）。
	for _, t := range req.AutoTools {
		if mode != "shadow" && toolPolicy[t] != policy.DecideDeny {
			toolPolicy[t] = policy.DecideAuto
		}
	}

	// 门控：shadow=ModeAsk（写动作一律拒绝）；assist/auto=ModeAgent + AutoUpTo
	// medium（低危可逆动作自动，更高等级走审批 → 挂起）。
	gateMode := gate.ModeAgent
	autoUpTo := risk.Medium
	if mode == "shadow" {
		gateMode = gate.ModeAsk
	}

	// 挂起钩子：assist/auto 模式下门控问到审批时，落审批留痕、记录挂起动作、
	// 取消运行上下文（agent 循环收到取消后收尾）。
	var (
		suspendReason strings.Builder
		suspended     bool
		approvalID    string
		cancelRun     context.CancelFunc
		lastStarted   llm.ToolCall
	)
	runCtx, cancel := context.WithCancel(ctx)
	cancelRun = cancel
	approver := func(_ context.Context, greq gate.Request, level risk.Level, reasons []string) (bool, error) {
		if suspended {
			return false, nil
		}
		suspended = true
		suspendReason.WriteString(fmt.Sprintf("动作「%s」(%s) 需人工确认：%s",
			greq.Summary, greq.Tool, strings.Join(reasons, "；")))
		// 审批留痕（pending，10 分钟过期；终态镜像进动作审计由事件中心完成）。
		approvalID = "incident:" + req.IncidentID + ":" + strconvFormatTime(time.Now())
		_ = s.RecordApproval(&Approval{
			ID:      approvalID,
			RunID:   "incident:" + req.IncidentID,
			Tool:    greq.Tool,
			Command: clipApprovalField(greq.Command, approvalCommandMax),
			Summary: clipApprovalField(greq.Summary, approvalSummaryMax),
			Target:  clipApprovalField("agent:"+req.AgentID, approvalTargetMax),
			Level:   level.String(),
		})
		if cancelRun != nil {
			cancelRun()
		}
		return false, nil
	}
	dangerous := func(command string) bool {
		if orch.deps.Remote == nil {
			return false
		}
		return orch.deps.Remote.CheckDangerousCommand(command).Matched
	}
	gateClient := gate.New(gateMode, gate.Policy{AutoUpTo: autoUpTo, BlockCritical: true}, approver, dangerous)

	res.SessionID = "incident-" + req.IncidentID + "-" + strconvFormatTime(time.Now())
	unres := &UnattendedResult{ToolCalls: []ToolCallRecord{}, Skipped: []string{}}
	agentCfg := agent.Config{
		Provider:      NewClient(provider, key),
		Model:         model,
		System:        eventRunnerSystemPrompt,
		Mode:          gateMode,
		Gate:          gateClient,
		Tools:         registry,
		MaxSteps:      maxSteps,
		Redact:        redact,
		SessionID:     res.SessionID,
		ToolPolicy:    toolPolicy,
		Unattended:    mode == "shadow",
		StreamRetries: unattendedStreamRetries,
		OnRetry: func(_ int, _ time.Duration, retryErr error) {
			unres.Retries++
			unres.RetryReason = retryErr.Error()
		},
		Guard: guard.NewGuard(s.chatDataDirs),
	}

	// 写预算与 token 预算的运行时记账：每次工具完成事件后检查。
	writes := 0
	tokens := 0
	emit := func(ev agent.Event) {
		switch ev.Kind {
		case agent.EventToolStart:
			// 记录最近一次开始的工具调用：挂起时据此定位待确认调用在消息历史里的位置。
			lastStarted = llm.ToolCall{ID: ev.ToolCallID, Name: ev.ToolName, Arguments: ev.ToolArgs}
		case agent.EventToolDone:
			if ev.Step > unres.Steps {
				unres.Steps = ev.Step
			}
			unres.ToolCalls = append(unres.ToolCalls, toolCallRecord(ev, time.Now()))
			if ev.IsError && strings.Contains(ev.Text, "已被安全策略拒绝执行") {
				unres.Skipped = appendUnique(unres.Skipped, ev.ToolName)
			}
			if !ev.IsError && isWriteToolCall(registry, ev.ToolName) {
				writes++
				// 写预算超限（对齐 OpsMini MaxWrites）：取消运行，防止失控续写。
				// 响应工具全部可逆，超限动作由事后验证/回滚兜底。
				if req.MaxWrites > 0 && writes > req.MaxWrites && !suspended && cancelRun != nil {
					res.BudgetExceeded = true
					unres.Skipped = appendUnique(unres.Skipped, ev.ToolName)
					cancelRun()
				}
			}
		case agent.EventDone, agent.EventError:
			tokens = ev.Usage.InputTokens + ev.Usage.OutputTokens
		}
		if ev.Step > 0 && req.MaxSteps > 0 && ev.Step >= req.MaxSteps && !suspended {
			res.BudgetExceeded = true
		}
		if budget > 0 && tokens >= budget && !suspended && cancelRun != nil {
			res.BudgetExceeded = true
			cancelRun()
		}
	}

	prompt := buildEventPrompt(req)
	started := time.Now()
	msgs, runErr := agent.Run(runCtx, agentCfg, nil, prompt, nil, emit)
	if runErr == nil && len(msgs) > 0 {
		if last := msgs[len(msgs)-1]; last.Role == llm.RoleAssistant {
			unres.FinalText = last.Text
		}
	}
	if errors.Is(runErr, context.Canceled) && suspended {
		runErr = nil // 挂起不算运行失败
	}

	// 组装结果。
	res.Steps = unres.Steps
	res.Tools = len(unres.ToolCalls)
	res.Writes = writes
	res.Tokens = tokens
	res.Skipped = unres.Skipped
	res.Summary = strings.TrimSpace(unres.FinalText)
	if suspended {
		res.Suspended = true
		res.ApprovalID = approvalID
		if res.Summary == "" {
			res.Summary = "运行在需人工确认的动作处挂起。"
		}
		res.Summary += "\n\n待人工确认：" + suspendReason.String() +
			"\n请在事件详情里「批准执行」或「拒绝」；也可直接执行人工处置动作。"
		// 保存续跑现场：消息历史截到待确认调用之前的工具结果 + 待确认调用本身。
		res.SuspensionState = buildEventSuspensionJSON(msgs, lastStarted, eventSuspension{
			SessionID: res.SessionID,
			Steps:     res.Steps, Tools: res.Tools, Writes: res.Writes, Tokens: res.Tokens,
			MaxSteps: maxSteps, MaxWrites: req.MaxWrites, MaxTokens: budget,
			Mode: mode, StartedAt: started,
		})
	}

	// 归档报告（挂起不归档：结论不完整，等人工处置闭环后的事件摘要已是记录）。
	if !suspended {
		status := "success"
		if runErr != nil {
			status = "failed"
		}
		taskName := "自主处置/" + sanitizeReportTaskName(req.Title)
		opt := RunOptions{Prompt: prompt, MaxSteps: maxSteps}
		body := BuildUnattendedReportBody(opt, unres, time.Since(started), status)
		meta := reportMetaFor(res.SessionID, req.Title, status, unres, time.Since(started))
		if rel, err := s.ArchiveReport(taskName, meta, body); err == nil {
			res.ReportRel = rel
		} else {
			// 报告归档失败不吞掉运行结论，只记日志（报告目录不可写等环境问题）。
			slog.Warn("event runner: archive report failed", "error", err)
		}
	}

	if runErr != nil {
		res.ErrText = runErr.Error()
		return res, runErr
	}
	return res, nil
}

// eventSuspension 是一次挂起运行的续跑现场（落 ec_suspensions.state_json）。
type eventSuspension struct {
	// History 截到待确认调用之前的消息历史（以包含待确认调用的 assistant 消息结尾）。
	History []llm.Message `json:"history"`
	// PendingIndex 待确认调用在最后一条 assistant 消息 ToolCalls 中的下标。
	PendingIndex int `json:"pendingIndex"`
	// PendingCall 待确认的工具调用本身。
	PendingCall llm.ToolCall `json:"pendingCall"`
	// SessionID 原运行的会话 ID（续跑沿用，报告与动作审计能串起来）。
	SessionID string `json:"sessionId"`
	// Steps / Tools / Writes / Tokens 已消耗的计数（续跑在基础上累加）。
	Steps  int `json:"steps"`
	Tools  int `json:"tools"`
	Writes int `json:"writes"`
	Tokens int `json:"tokens"`
	// MaxSteps / MaxWrites / MaxTokens 原策略预算（续跑仍受同一预算约束）。
	MaxSteps  int `json:"maxSteps"`
	MaxWrites int `json:"maxWrites"`
	MaxTokens int `json:"maxTokens"`
	// Mode 运行模式与开始时间。
	Mode      string    `json:"mode"`
	StartedAt time.Time `json:"startedAt"`
}

// buildEventSuspensionJSON 从运行消息里截取续跑现场并序列化。
//
// 截取规则：找到包含待确认调用的 assistant 消息，保留到该消息为止 + 同一轮里
// 排在待确认调用之前的工具结果；待确认调用及之后的调用在续跑时重新处理。
func buildEventSuspensionJSON(msgs []llm.Message, pending llm.ToolCall, base eventSuspension) string {
	idx, callIdx := -1, -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != llm.RoleAssistant {
			continue
		}
		for j := range msgs[i].ToolCalls {
			if msgs[i].ToolCalls[j].ID == pending.ID {
				idx, callIdx = i, j
				break
			}
		}
		if idx >= 0 {
			break
		}
	}
	if idx < 0 || callIdx < 0 {
		return ""
	}
	trim := idx + 1 + callIdx
	if trim > len(msgs) {
		trim = len(msgs)
	}
	base.History = append([]llm.Message(nil), msgs[:trim]...)
	base.PendingIndex = callIdx
	base.PendingCall = msgs[idx].ToolCalls[callIdx]
	if base.PendingCall.Name == "" {
		base.PendingCall.Name = pending.Name
	}
	if base.PendingCall.Arguments == "" {
		base.PendingCall.Arguments = pending.Arguments
	}
	b, err := json.Marshal(base)
	if err != nil {
		return ""
	}
	return string(b)
}

// ResumeEventIncident 在人工批准/拒绝待确认动作后继续一次挂起的事件处置。
//
// 对齐 OpsMini incidentRunner.ResumeIncident：
//   - approved=true：执行被批准的动作（仅跳过该次调用的门控询问），继续推理；
//   - approved=false：回填拒绝说明，让模型基于现状给出结论；
//   - 续跑中再次遇到需确认动作：保持挂起并返回新的 approvalID 与现场；
//   - 续跑结束：归档报告并返回最终结果，由事件中心写回状态与验证。
func (s *Service) ResumeEventIncident(ctx context.Context, req EventIncidentRequest, stateJSON, approvalID string, approved bool) (EventIncidentResult, error) {
	var state eventSuspension
	if err := json.Unmarshal([]byte(stateJSON), &state); err != nil || len(state.History) == 0 {
		return EventIncidentResult{}, fmt.Errorf("挂起现场无效或已过期")
	}
	s.mu.Lock()
	orch := s.chat
	deps := s.eventDeps
	s.mu.Unlock()
	res := EventIncidentResult{SessionID: state.SessionID}
	if orch == nil {
		return res, fmt.Errorf("终端 AI 助手未装配，无法继续处置")
	}
	provider, model, err := s.DefaultProviderModel()
	if err != nil {
		return res, err
	}
	if provider == nil || model == "" || !provider.Enabled {
		res.NoModel = true
		res.Summary = "尚未配置可用的 AI 服务商与模型，无法继续处置。"
		return res, nil
	}
	key, err := s.ProviderKey(provider)
	if err != nil {
		return res, err
	}
	values, err := s.Settings()
	if err != nil {
		return res, err
	}
	maxSteps := state.MaxSteps
	if maxSteps <= 0 {
		maxSteps = IntSetting(values, SettingMaxSteps, 30)
	}
	budget := state.MaxTokens
	if budget <= 0 {
		budget = eventRunnerDefaultMaxTokens
	}
	redact := BoolSetting(values, SettingRedact)
	userPolicy, err := policyMapOf(values)
	if err != nil {
		return res, err
	}
	mode := state.Mode
	if mode == "" {
		mode = req.Mode
	}
	if mode == "" {
		mode = "assist"
	}

	registry := tools.NewRegistry()
	registry.MergeFrom(s.platformTools)
	registry.MergeFrom(s.externalTools)
	stripHostTools(registry)
	bindEventHostContext(registry, req.AgentID)
	registerEventResponseTools(registry, deps, req)
	registerEventReadTools(registry, deps, req)
	registerEventWriteTools(registry, deps, req)
	toolPolicy := policy.Map{}
	for k, v := range userPolicy {
		toolPolicy[k] = v
	}
	for _, t := range req.DeniedTools {
		toolPolicy[t] = policy.DecideDeny
	}
	for _, t := range req.AutoTools {
		if mode != "shadow" && toolPolicy[t] != policy.DecideDeny {
			toolPolicy[t] = policy.DecideAuto
		}
	}
	gateMode := gate.ModeAgent
	autoUpTo := risk.Medium
	if mode == "shadow" {
		gateMode = gate.ModeAsk
	}

	var (
		suspendReason strings.Builder
		suspended     bool
		newApprovalID string
		cancelRun     context.CancelFunc
		lastStarted   llm.ToolCall
	)
	runCtx, cancel := context.WithCancel(ctx)
	cancelRun = cancel
	defer cancel()
	approver := func(_ context.Context, greq gate.Request, level risk.Level, reasons []string) (bool, error) {
		if suspended {
			return false, nil
		}
		suspended = true
		suspendReason.WriteString(fmt.Sprintf("动作「%s」(%s) 需人工确认：%s",
			greq.Summary, greq.Tool, strings.Join(reasons, "；")))
		newApprovalID = "incident:" + req.IncidentID + ":" + strconvFormatTime(time.Now())
		_ = s.RecordApproval(&Approval{
			ID:      newApprovalID,
			RunID:   "incident:" + req.IncidentID,
			Tool:    greq.Tool,
			Command: clipApprovalField(greq.Command, approvalCommandMax),
			Summary: clipApprovalField(greq.Summary, approvalSummaryMax),
			Target:  clipApprovalField("agent:"+req.AgentID, approvalTargetMax),
			Level:   level.String(),
		})
		if cancelRun != nil {
			cancelRun()
		}
		return false, nil
	}
	dangerous := func(command string) bool {
		if orch.deps.Remote == nil {
			return false
		}
		return orch.deps.Remote.CheckDangerousCommand(command).Matched
	}
	gateClient := gate.New(gateMode, gate.Policy{AutoUpTo: autoUpTo, BlockCritical: true}, approver, dangerous)
	autoApproveID := ""
	if approved {
		autoApproveID = state.PendingCall.ID
	}
	agentCfg := agent.Config{
		Provider:          NewClient(provider, key),
		Model:             model,
		System:            eventRunnerSystemPrompt,
		Mode:              gateMode,
		Gate:              gateClient,
		Tools:             registry,
		MaxSteps:          maxSteps,
		Redact:            redact,
		SessionID:         res.SessionID,
		ToolPolicy:        toolPolicy,
		Unattended:        mode == "shadow",
		AutoApproveCallID: autoApproveID,
		StreamRetries:     unattendedStreamRetries,
		Guard:             guard.NewGuard(s.chatDataDirs),
	}

	unres := &UnattendedResult{ToolCalls: []ToolCallRecord{}, Skipped: []string{}}
	writes := 0
	tokens := 0
	emit := func(ev agent.Event) {
		switch ev.Kind {
		case agent.EventToolStart:
			lastStarted = llm.ToolCall{ID: ev.ToolCallID, Name: ev.ToolName, Arguments: ev.ToolArgs}
		case agent.EventToolDone:
			if ev.Step > unres.Steps {
				unres.Steps = ev.Step
			}
			unres.ToolCalls = append(unres.ToolCalls, toolCallRecord(ev, time.Now()))
			if ev.IsError && strings.Contains(ev.Text, "已被安全策略拒绝执行") {
				unres.Skipped = appendUnique(unres.Skipped, ev.ToolName)
			}
			if !ev.IsError && isWriteToolCall(registry, ev.ToolName) {
				writes++
				if state.MaxWrites > 0 && state.Writes+writes > state.MaxWrites && !suspended && cancelRun != nil {
					res.BudgetExceeded = true
					unres.Skipped = appendUnique(unres.Skipped, ev.ToolName)
					cancelRun()
				}
			}
		case agent.EventDone, agent.EventError:
			tokens = ev.Usage.InputTokens + ev.Usage.OutputTokens
		}
		if ev.Step > 0 && state.MaxSteps > 0 && ev.Step >= state.MaxSteps && !suspended {
			res.BudgetExceeded = true
		}
		if budget > 0 && state.Tokens+tokens >= budget && !suspended && cancelRun != nil {
			res.BudgetExceeded = true
			cancelRun()
		}
	}

	started := time.Now()
	msgs, runErr := agent.Resume(runCtx, agentCfg, state.History, state.PendingIndex, approved, emit)
	if errors.Is(runErr, context.Canceled) && suspended {
		runErr = nil
	}
	fullMsgs := append(append([]llm.Message(nil), state.History...), msgs...)
	if runErr == nil {
		for i := len(fullMsgs) - 1; i >= 0; i-- {
			if fullMsgs[i].Role == llm.RoleAssistant && len(fullMsgs[i].ToolCalls) == 0 {
				unres.FinalText = fullMsgs[i].Text
				break
			}
		}
	}

	res.Steps = state.Steps
	if unres.Steps > res.Steps {
		res.Steps = unres.Steps
	}
	res.Tools = state.Tools + len(unres.ToolCalls)
	res.Writes = state.Writes + writes
	res.Tokens = state.Tokens + tokens
	res.Skipped = unres.Skipped
	res.Summary = strings.TrimSpace(unres.FinalText)
	if suspended {
		res.Suspended = true
		res.ApprovalID = newApprovalID
		if res.Summary == "" {
			res.Summary = "续跑再次停在需人工确认的动作处。"
		}
		res.Summary += "\n\n待人工确认：" + suspendReason.String() +
			"\n请在事件详情里「批准执行」或「拒绝」。"
		res.SuspensionState = buildEventSuspensionJSON(fullMsgs, lastStarted, eventSuspension{
			SessionID: res.SessionID,
			Steps:     res.Steps, Tools: res.Tools, Writes: res.Writes, Tokens: res.Tokens,
			MaxSteps: state.MaxSteps, MaxWrites: state.MaxWrites, MaxTokens: state.MaxTokens,
			Mode: mode, StartedAt: state.StartedAt,
		})
	}
	if !suspended {
		status := "success"
		if runErr != nil {
			status = "failed"
		}
		taskName := "自主处置/" + sanitizeReportTaskName(req.Title)
		opt := RunOptions{Prompt: req.Prompt, MaxSteps: maxSteps}
		body := BuildUnattendedReportBody(opt, unres, time.Since(started), status)
		meta := reportMetaFor(res.SessionID, req.Title, status, unres, time.Since(started))
		if rel, err := s.ArchiveReport(taskName, meta, body); err == nil {
			res.ReportRel = rel
		} else {
			slog.Warn("event runner: archive resume report failed", "error", err)
		}
	}
	if runErr != nil {
		res.ErrText = runErr.Error()
		return res, runErr
	}
	_ = approvalID
	return res, nil
}

// buildEventPrompt 组装用户提示词：策略 playbook + 事件上下文证据块。
func buildEventPrompt(req EventIncidentRequest) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(req.Prompt))
	if b.Len() == 0 {
		fmt.Fprintf(&b, "请分析事件「%s」并给出处置结论。", req.Title)
	}
	fmt.Fprintf(&b, "\n\n## 事件上下文\n- 事件：%s\n- 主机：%s（%s）\n- 场景：%s\n- 对象：%s",
		req.Title, req.AgentName, req.AgentID, req.Family, req.Subject)
	if len(req.Signals) > 0 {
		fmt.Fprintf(&b, "\n\n## 关联信号（%d 条，最多展示 50 条）\n", len(req.Signals))
		for i, sig := range req.Signals {
			if i >= 50 {
				break
			}
			fmt.Fprintf(&b, "- [%s/%s] %s", sig.Kind, sig.Severity, sig.Message)
			if sig.Subject != "" {
				fmt.Fprintf(&b, "（对象：%s）", sig.Subject)
			}
			if ev := strings.TrimSpace(sig.Evidence); ev != "" {
				fmt.Fprintf(&b, "\n  证据：%s", textx.Truncate(ev, 512))
			}
			b.WriteString("\n")
		}
	}
	if len(req.RelatedChanges) > 0 {
		fmt.Fprintf(&b, "\n## 同期相关变更（元数据，正文用 change_diff 工具按需查看）\n")
		for _, line := range req.RelatedChanges {
			fmt.Fprintf(&b, "- %s\n", line)
		}
	}
	return b.String()
}

// registerEventResponseTools 把本事件可用的响应工具注册进注册表。
// 只有出现在策略 AllowTools 里的响应工具会被注册（AllowedTools 为空时全部注册，
// 由门控与按工具策略兜底）；agentID/incidentID 在注册时固化进闭包。
func registerEventResponseTools(registry *tools.Registry, deps EventRunnerDeps, req EventIncidentRequest) {
	allowed := map[string]bool{}
	for _, t := range req.AllowedTools {
		allowed[t] = true
	}
	incidentID := req.IncidentID
	// notWired 是处置通道未装配时的统一报错（不该静默成功）。
	notWired := func() (string, []llm.Image, error) {
		return "", nil, fmt.Errorf("处置通道未装配（事件中心未连接远程凭据服务），请改用只读工具取证")
	}

	register := func(spec tools.Spec, fn func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error)) {
		if len(req.AllowedTools) > 0 && !allowed[spec.Name] {
			return
		}
		registry.Register(spec, fn)
	}

	register(tools.Spec{
		Name: "quarantine_file", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Quarantine (move aside, NOT delete) a suspicious file on the incident host. Reversible via restore_quarantine.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","minLength":1,"description":"Absolute file path to quarantine."}}` +
			`,"required":["path"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.QuarantineFile == nil {
			return notWired()
		}
		path := tools.Arg(args, "path")
		if path == "" {
			return "", nil, fmt.Errorf("path 不能为空")
		}
		out, err := deps.QuarantineFile(ctx, incidentID, path, "AI 自主处置隔离")
		return out, nil, err
	})

	register(tools.Spec{
		Name: "restore_quarantine", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Restore the file quarantined for this incident back to its original path (undo quarantine_file).",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		if deps.RestoreQuarantine == nil {
			return notWired()
		}
		out, err := deps.RestoreQuarantine(ctx, incidentID)
		return out, nil, err
	})

	register(tools.Spec{
		Name: "freeze_process", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "SIGSTOP-freeze processes matching a name pattern on the incident host (reversible via resume_process; do NOT kill).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"pattern":{"type":"string","minLength":1,"description":"Process name pattern, e.g. xmrig."}}` +
			`,"required":["pattern"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.FreezeProcess == nil {
			return notWired()
		}
		pattern := tools.Arg(args, "pattern")
		if pattern == "" {
			return "", nil, fmt.Errorf("pattern 不能为空")
		}
		out, err := deps.FreezeProcess(ctx, incidentID, pattern)
		return out, nil, err
	})

	register(tools.Spec{
		Name: "resume_process", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "SIGCONT-resume processes previously frozen by freeze_process.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"pattern":{"type":"string","minLength":1,"description":"Process name pattern."}}` +
			`,"required":["pattern"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.ResumeProcess == nil {
			return notWired()
		}
		pattern := tools.Arg(args, "pattern")
		if pattern == "" {
			return "", nil, fmt.Errorf("pattern 不能为空")
		}
		out, err := deps.ResumeProcess(ctx, incidentID, pattern)
		return out, nil, err
	})

	register(tools.Spec{
		Name: "block_ip", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Temporarily block a source IP on the incident host's firewall with a TTL (auto-expires; reversible via unblock_ip).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"ip":{"type":"string","minLength":1,"description":"IPv4/IPv6 address to block."}}` +
			`,"required":["ip"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.BlockIP == nil {
			return notWired()
		}
		ip := tools.Arg(args, "ip")
		if ip == "" {
			return "", nil, fmt.Errorf("ip 不能为空")
		}
		out, err := deps.BlockIP(ctx, incidentID, ip, "AI 自主处置封禁")
		return out, nil, err
	})

	register(tools.Spec{
		Name: "unblock_ip", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Remove a temporary firewall block for an IP (undo block_ip).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"ip":{"type":"string","minLength":1,"description":"IP address to unblock."}}` +
			`,"required":["ip"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.UnblockIP == nil {
			return notWired()
		}
		ip := tools.Arg(args, "ip")
		if ip == "" {
			return "", nil, fmt.Errorf("ip 不能为空")
		}
		out, err := deps.UnblockIP(ctx, incidentID, ip)
		return out, nil, err
	})

	register(tools.Spec{
		Name: "truncate_log", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Back up then truncate a fast-growing log file to its last N lines (default 1000, keeps inode). Use only for runaway logs after confirming the writer.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","minLength":1,"description":"Absolute log file path."},` +
			`"lines":{"type":"integer","minimum":10,"maximum":100000,"default":1000,"description":"Keep the last N lines."}}` +
			`,"required":["path"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.TruncateLog == nil {
			return notWired()
		}
		path := tools.Arg(args, "path")
		if path == "" {
			return "", nil, fmt.Errorf("path 不能为空")
		}
		lines := tools.ArgInt(args, "lines", 1000)
		out, err := deps.TruncateLog(ctx, incidentID, path, lines)
		return out, nil, err
	})

	register(tools.Spec{
		Name: "snapshot_path", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Create a tar.gz snapshot of a file or directory on the incident host as forensic evidence before deeper actions.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","minLength":1,"description":"Absolute path to snapshot."}}` +
			`,"required":["path"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.SnapshotPath == nil {
			return notWired()
		}
		path := tools.Arg(args, "path")
		if path == "" {
			return "", nil, fmt.Errorf("path 不能为空")
		}
		out, err := deps.SnapshotPath(ctx, incidentID, path)
		return out, nil, err
	})

	register(tools.Spec{
		Name: "restore_snapshot", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Restore a file/directory on the incident host from a snapshot archive created earlier by snapshot_path (undo a modification; verification failures use this to roll back).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"archive":{"type":"string","minLength":1,"description":"Snapshot archive path returned by snapshot_path."}}` +
			`,"required":["archive"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.RestoreSnapshot == nil {
			return notWired()
		}
		archive := tools.Arg(args, "archive")
		if archive == "" {
			return "", nil, fmt.Errorf("archive 不能为空（snapshot_path 的返回值）")
		}
		out, err := deps.RestoreSnapshot(ctx, incidentID, archive)
		return out, nil, err
	})
}

// ---------------------------------------------------------------------------
// 只读探测工具（对齐 OpsMini readTools：sys_overview / list_processes /
// list_ports / list_services / list_disks / list_network / dir_usage /
// read_file / search_logs）
//
// OpsMini 在单机面板里直接读本机；我方是中心 + 多 Agent，探测改为「服务端按
// 结构化参数预组装只读命令 → SSH/Agent 执行通道下发」。所有参数做字符集白名单
// 清洗（与平台探测工具同一防线），命令不含任何模型可控的拼接面。
// ---------------------------------------------------------------------------

// maxReadBytes 是 read_file 单次读取的字节上限。
const maxReadBytes = 64 << 10

// safePathArg 校验绝对路径参数：只允许路径安全字符，拒绝注入与相对路径。
func safePathArg(p string) string {
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") || len(p) > 512 {
		return ""
	}
	for _, r := range p {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '/', r == '.', r == '_', r == '-', r == ':':
		default:
			return ""
		}
	}
	if strings.Contains(p, "..") {
		return ""
	}
	return p
}

// safeKeywordArg 校验关键词参数：固定字符串搜索用，只允许可见安全字符。
func safeKeywordArg(k string) string {
	k = strings.TrimSpace(k)
	if k == "" || len(k) > 128 {
		return ""
	}
	for _, r := range k {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_', r == '-', r == '.', r == ':', r == '/', r == '=', r == '%',
			r >= 0x4e00 && r <= 0x9fff: // 中文
		default:
			return ""
		}
	}
	return k
}

// shQuote 把已清洗的参数包成单引号安全片段（双保险，参数本身已过白名单）。
func shQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "") + "'"
}

// registerEventReadTools 注册事件主机的只读探测工具（AllowTools 白名单控制）。
func registerEventReadTools(registry *tools.Registry, deps EventRunnerDeps, req EventIncidentRequest) {
	allowed := map[string]bool{}
	for _, t := range req.AllowedTools {
		allowed[t] = true
	}
	agentID := req.AgentID

	// run 是探测工具的统一执行器：清洗 → 组装 → 经注入的通道执行。
	run := func(spec tools.Spec, assemble func(args json.RawMessage) (string, error)) {
		if len(req.AllowedTools) > 0 && !allowed[spec.Name] {
			return
		}
		registry.Register(spec, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
			if deps.RunCommand == nil {
				return "", nil, fmt.Errorf("探测通道未装配（事件中心未连接远程凭据服务）")
			}
			if agentID == "" {
				return "", nil, fmt.Errorf("事件缺少主机信息，无法执行探测")
			}
			cmd, err := assemble(args)
			if err != nil {
				return "", nil, err
			}
			out, err := deps.RunCommand(ctx, agentID, cmd)
			if err != nil {
				return "", nil, err
			}
			if strings.TrimSpace(out) == "" {
				return "（命令执行完成，无输出）", nil, nil
			}
			return out, nil, nil
		})
	}

	run(tools.Spec{
		Name: "sys_overview", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "One-shot live overview of the incident host: hostname, uptime, load, memory, root disk, process count and listening-port count. Call this first when investigating performance or host state.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(_ json.RawMessage) (string, error) {
		return "hostname 2>/dev/null; uptime 2>/dev/null; free -m 2>/dev/null | sed -n '2p'; " +
			"df -P / 2>/dev/null | tail -1; echo \"processes: $(ps aux 2>/dev/null | wc -l)\"; " +
			"echo \"listen_ports: $(ss -ltn 2>/dev/null | tail -n +2 | wc -l)\"", nil
	})

	run(tools.Spec{
		Name: "list_processes", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "List processes of the incident host sorted by memory or CPU (top N), optionally filtered by a name/command-line keyword.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"sort":{"type":"string","enum":["mem","cpu"],"default":"mem"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":200,"default":20},` +
			`"filter":{"type":"string","description":"Optional name/cmdline keyword."}` +
			`},"additionalProperties":false}`),
	}, func(args json.RawMessage) (string, error) {
		limit := tools.ArgInt(args, "limit", 20)
		if limit <= 0 || limit > 200 {
			limit = 20
		}
		sortKey := tools.Arg(args, "sort")
		if sortKey == "cpu" {
			sortKey = "-%cpu"
		} else {
			sortKey = "-%mem"
		}
		cmd := "ps aux --sort=" + sortKey + " | head -" + fmt.Sprint(limit+1)
		if kw := safeKeywordArg(tools.Arg(args, "filter")); kw != "" {
			cmd += " | grep -iF " + shQuote(kw)
		}
		return cmd, nil
	})

	run(tools.Spec{
		Name: "list_ports", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "List listening TCP/UDP ports of the incident host with owning process (ss).",
		Schema:      json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","minimum":1,"maximum":500,"default":100}},"additionalProperties":false}`),
	}, func(args json.RawMessage) (string, error) {
		limit := tools.ArgInt(args, "limit", 100)
		if limit <= 0 || limit > 500 {
			limit = 100
		}
		return "ss -ltnup 2>/dev/null | head -" + fmt.Sprint(limit+1), nil
	})

	run(tools.Spec{
		Name: "list_services", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "List systemd services of the incident host: running by default, or failed units to spot breakage.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"state":{"type":"string","enum":["running","failed"],"default":"running"}}` +
			`,"additionalProperties":false}`),
	}, func(args json.RawMessage) (string, error) {
		state := tools.Arg(args, "state")
		if state != "failed" {
			state = "running"
		}
		return "systemctl list-units --type=service --state=" + state + " --no-pager 2>/dev/null | head -60", nil
	})

	run(tools.Spec{
		Name: "list_disks", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "List real disk partitions and usage of the incident host (df, pseudo filesystems filtered).",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(_ json.RawMessage) (string, error) {
		return "df -Ph 2>/dev/null | grep -vE 'tmpfs|udev|overlay|squashfs'", nil
	})

	run(tools.Spec{
		Name: "list_network", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "List network interfaces with addresses and the kernel routing table of the incident host.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(_ json.RawMessage) (string, error) {
		return "ip -brief address 2>/dev/null; echo '--- routes ---'; ip route 2>/dev/null", nil
	})

	run(tools.Spec{
		Name: "dir_usage", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "Show total size of a directory and its largest first-level children (du) on the incident host — find what is eating the disk.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","minLength":1,"description":"Absolute directory path, e.g. /var."},` +
			`"depth":{"type":"integer","minimum":0,"maximum":2,"default":1}` +
			`},"required":["path"],"additionalProperties":false}`),
	}, func(args json.RawMessage) (string, error) {
		path := safePathArg(tools.Arg(args, "path"))
		if path == "" {
			return "", fmt.Errorf("path 必须是合法的绝对路径")
		}
		depth := tools.ArgInt(args, "depth", 1)
		if depth < 0 || depth > 2 {
			depth = 1
		}
		return fmt.Sprintf("du -sh %s 2>/dev/null; echo '--- top children ---'; du -h --max-depth=%d %s 2>/dev/null | sort -rh | head -20",
			shQuote(path), depth, shQuote(path)), nil
	})

	run(tools.Spec{
		Name: "read_file", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "Read the beginning of a text file on the incident host (limited bytes) — inspect configs, scripts, evidence files.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","minLength":1,"description":"Absolute file path."},` +
			`"bytes":{"type":"integer","minimum":256,"maximum":65536,"default":8192}` +
			`},"required":["path"],"additionalProperties":false}`),
	}, func(args json.RawMessage) (string, error) {
		path := safePathArg(tools.Arg(args, "path"))
		if path == "" {
			return "", fmt.Errorf("path 必须是合法的绝对路径")
		}
		size := tools.ArgInt(args, "bytes", 8192)
		if size <= 0 || size > maxReadBytes {
			size = 8192
		}
		return "head -c " + fmt.Sprint(size) + " " + shQuote(path) + " 2>/dev/null", nil
	})

	run(tools.Spec{
		Name: "search_logs", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "Search a fixed keyword in the tail of a log file on the incident host (grep -F, case-insensitive, last matches first).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","minLength":1,"description":"Absolute log file path."},` +
			`"keyword":{"type":"string","minLength":1,"description":"Fixed string to search."},` +
			`"limit":{"type":"integer","minimum":1,"maximum":100,"default":30,"description":"Max matches to return."}` +
			`},"required":["path","keyword"],"additionalProperties":false}`),
	}, func(args json.RawMessage) (string, error) {
		path := safePathArg(tools.Arg(args, "path"))
		if path == "" {
			return "", fmt.Errorf("path 必须是合法的绝对路径")
		}
		kw := safeKeywordArg(tools.Arg(args, "keyword"))
		if kw == "" {
			return "", fmt.Errorf("keyword 含不支持的字符")
		}
		limit := tools.ArgInt(args, "limit", 30)
		if limit <= 0 || limit > 100 {
			limit = 30
		}
		return fmt.Sprintf("tail -c 5242880 %s 2>/dev/null | grep -iF %s | tail -%d",
			shQuote(path), shQuote(kw), limit), nil
	})

	run(tools.Spec{
		Name: "list_cron_jobs", Kind: tools.KindExec, Risk: tools.RiskReadonly,
		Description: "List crontab entries, /etc/cron.d jobs and systemd timers on the incident host.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(_ json.RawMessage) (string, error) {
		return "echo '=== user crontab ==='; crontab -l 2>/dev/null; " +
			"echo '=== /etc/crontab ==='; cat /etc/crontab 2>/dev/null; " +
			"echo '=== /etc/cron.d ==='; ls -l /etc/cron.d 2>/dev/null; " +
			"echo '=== systemd timers ==='; systemctl list-timers --all --no-pager 2>/dev/null | head -40", nil
	})
}

// bindEventHostContext 把平台工具里需要 agentId 的调用默认绑到当前事件主机。
func bindEventHostContext(registry *tools.Registry, agentID string) {
	if registry == nil || strings.TrimSpace(agentID) == "" {
		return
	}
	orig := registry.Clone()
	for _, name := range []string{"query_metrics", "change_history", "change_diff", "query_services", "host_resources", "security_status"} {
		spec, ok := orig.Get(name)
		if !ok {
			continue
		}
		toolName := name
		registry.Register(spec, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
			result, images, found, err := orig.Call(ctx, toolName, injectAgentID(args, agentID))
			if !found {
				return "", nil, fmt.Errorf("工具 %s 未注册", toolName)
			}
			return result, images, err
		})
	}
}

// registerEventWriteTools 把 OpsMini 同款受控写工具绑到事件主机（策略白名单控制）。
func registerEventWriteTools(registry *tools.Registry, deps EventRunnerDeps, req EventIncidentRequest) {
	allowed := map[string]bool{}
	for _, t := range req.AllowedTools {
		allowed[t] = true
	}
	agentID := req.AgentID
	run := func(spec tools.Spec, assemble func(args json.RawMessage) (string, error)) {
		if len(req.AllowedTools) > 0 && !allowed[spec.Name] {
			return
		}
		registry.Register(spec, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
			if deps.RunCommand == nil {
				return "", nil, fmt.Errorf("处置通道未装配（事件中心未连接远程凭据服务）")
			}
			if agentID == "" {
				return "", nil, fmt.Errorf("事件缺少主机信息，无法执行处置")
			}
			cmd, err := assemble(args)
			if err != nil {
				return "", nil, err
			}
			out, err := deps.RunCommand(ctx, agentID, cmd)
			if err != nil {
				return "", nil, err
			}
			if strings.TrimSpace(out) == "" {
				return "（命令执行完成，无输出）", nil, nil
			}
			return out, nil, nil
		})
	}
	probe := func(name string, risk tools.Risk, desc string) {
		spec, ok := findProbeSpec(name)
		if !ok {
			return
		}
		spec.Kind = tools.KindExec
		spec.Risk = risk
		spec.Description = desc
		run(spec, func(args json.RawMessage) (string, error) {
			cmd, _, err := buildProbeCommand(name, args)
			return cmd, err
		})
	}
	probe(tools.NameCleanTemp, tools.RiskLowWrite, "Delete files older than N days under /tmp and /var/tmp on the incident host.")
	probe(tools.NameKillProcess, tools.RiskHighWrite, "Send SIGTERM/SIGKILL to a process on the incident host. Prefer freeze_process first.")
	probe(tools.NameWriteFile, tools.RiskHighWrite, "Write a file on the incident host after backing up the original.")
	probe(tools.NameDeletePath, tools.RiskHighWrite, "Delete a file or directory on the incident host.")
	probe(tools.NameCompressDir, tools.RiskHighWrite, "Archive a directory on the incident host.")
	probe(tools.NameModifySSHd, tools.RiskHighWrite, "Change one sshd_config option on the incident host after backup and sshd -t.")

	run(tools.Spec{
		Name: "service_control", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Start/stop/restart/reload/enable/disable a systemd service on the incident host.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"service":{"type":"string"},"action":{"type":"string","enum":["start","stop","restart","reload","enable","disable"]}` +
			`},"required":["service","action"],"additionalProperties":false}`),
	}, func(args json.RawMessage) (string, error) {
		cmd, _, err := buildServiceControlCommand(args)
		return cmd, err
	})
	run(tools.Spec{
		Name: "clean_logs", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Empty a /var/log file on the incident host after making a backup copy.",
		Schema:      json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false}`),
	}, func(args json.RawMessage) (string, error) {
		cmd, _, err := buildCleanLogsCommand(args)
		return cmd, err
	})
	run(tools.Spec{
		Name: "firewall_rule", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "Open/close a firewall port or enable/disable the firewall on the incident host.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"action":{"type":"string","enum":["allow_port","deny_port","enable","disable"]},` +
			`"port":{"type":"integer"},"proto":{"type":"string","enum":["tcp","udp"]}` +
			`},"required":["action"],"additionalProperties":false}`),
	}, func(args json.RawMessage) (string, error) {
		cmd, _, err := buildFirewallCommand(args)
		return cmd, err
	})
}

func findProbeSpec(name string) (tools.Spec, bool) {
	for _, spec := range tools.ProbeSpecs() {
		if spec.Name == name {
			return spec, true
		}
	}
	return tools.Spec{}, false
}

func buildServiceControlCommand(args json.RawMessage) (string, int, error) {
	unit := strings.TrimSpace(tools.Arg(args, "service"))
	action := strings.TrimSpace(tools.Arg(args, "action"))
	if !hostUnitPattern.MatchString(unit) {
		return "", 0, fmt.Errorf("service 名含不支持的字符")
	}
	switch action {
	case "start", "stop", "restart", "reload", "enable", "disable":
	default:
		return "", 0, fmt.Errorf("action 必须是 start/stop/restart/reload/enable/disable")
	}
	return fmt.Sprintf("systemctl %s %s && systemctl is-active %s; systemctl is-enabled %s",
		action, unit, unit, unit), probeTimeout, nil
}

func buildCleanLogsCommand(args json.RawMessage) (string, int, error) {
	p := strings.TrimSpace(tools.Arg(args, "path"))
	if !hostLogPattern.MatchString(p) {
		return "", 0, fmt.Errorf("path 必须是 /var/log 下的绝对路径")
	}
	return fmt.Sprintf("ls -l -- %s; cp -a -- %s %s.bak.$(date +%%s) && : > %s && echo cleaned %s",
		p, p, p, p, p), probeTimeout, nil
}

// isWriteToolCall 判断一次工具调用是否为写动作（写预算记账用）。
func isWriteToolCall(registry *tools.Registry, name string) bool {
	spec, ok := registry.Get(name)
	if !ok {
		return false
	}
	return spec.EffectiveRisk() != tools.RiskReadonly
}

// sanitizeReportTaskName 把事件标题转成报告归档目录名安全的形式。
func sanitizeReportTaskName(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.', r == ' ':
			b.WriteRune(r)
		case r > 127: // 中文等保留
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		out = "incident"
	}
	if len([]rune(out)) > 80 {
		out = string([]rune(out)[:80])
	}
	return out
}

// reportMetaFor 组装归档报告的页眉元信息。
func reportMetaFor(sessionID, title, status string, unres *UnattendedResult, dur time.Duration) report.Meta {
	return report.Meta{
		Title: title, Status: status, Unattended: true,
		Steps: unres.Steps, ToolCalls: len(unres.ToolCalls), Skipped: unres.Skipped,
		Duration: dur.Round(time.Second).String(), SessionID: sessionID,
		GeneratedAt: time.Now(),
	}
}
