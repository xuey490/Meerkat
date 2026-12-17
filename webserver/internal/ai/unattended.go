package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/agent"
	"github.com/company/monitor-webserver/internal/ai/gate"
	"github.com/company/monitor-webserver/internal/ai/guard"
	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/policy"
	"github.com/company/monitor-webserver/internal/ai/risk"
	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/internal/monitor"
)

// ToolCallRecord 是无人值守运行里一次工具调用的留痕（报告附录用）。
type ToolCallRecord struct {
	// Name 工具名。
	Name string `json:"name"`
	// Args 调用参数（JSON 文本）。
	Args string `json:"args"`
	// Result 观察结果（已限长）。
	Result string `json:"result"`
	// Denied 是否被拒绝（策略 / 门控 / 护栏）。
	Denied bool `json:"denied"`
	// At 发生时间。
	At time.Time `json:"at"`
}

// UnattendedResult 是一次无人值守运行的产物。
type UnattendedResult struct {
	// FinalText 模型的最终结论。
	FinalText string `json:"finalText"`
	// Steps 实际推理步数。
	Steps int `json:"steps"`
	// ToolCalls 工具调用留痕（含被拒绝的调用）。
	ToolCalls []ToolCallRecord `json:"toolCalls"`
	// Skipped 因无人值守被拒绝的工具名列表（去重）。
	Skipped []string `json:"skipped"`
	// Err 运行失败原因；nil 表示正常收尾。
	Err error `json:"-"`
}

// RunOptions 是一次无人值守任务的运行参数。
type RunOptions struct {
	// Prompt 任务指令（巡检提示词）。
	Prompt string
	// MaxSteps 最大工具调用步数；<=0 时按助手设置。
	MaxSteps int
}

// inspectionPrompt 是无人值守巡检的系统提示词：强制四段式结论
// （问题环节 / 证据 / 推断与置信度 / 下一步与证据缺口），对齐 OpsMini 的诊断提示词。
const inspectionPrompt = "你是运维平台的无人值守巡检智能体，按任务指令自主调用工具获取真实数据并逐步分析。" +
	"只使用工具返回的事实作为证据，不凭记忆臆测；指标查不到时如实说明。多次调用工具时先看全局（主机列表/安全状态），再深入异常主机。" +
	"最终结论必须用以下四段结构输出：\n\n" +
	"### 问题环节\n发现异常的层面（指标/告警/安全/服务）。\n\n" +
	"### 证据（事实）\n逐条列出工具观察到的事实，标注来源工具与主机。\n\n" +
	"### 推断（置信度）\n给出因果链推断，标注高/中/低置信度；证据不足时明确说明缺什么。\n\n" +
	"### 下一步与证据缺口\n列出建议的人工操作（给出可复制的命令）与尚无法确认的事项。" +
	"如遇「需人工确认」的操作被拒绝，不要重试，把它写进下一步并说明原因。"

// registerPlatformTools 把平台级只读工具挂到无人值守任务的注册表。
// 这些工具不依赖终端会话，直接读平台数据库与时序库（天然 L0）。
func registerPlatformTools(registry *tools.Registry, orch *chatOrchestrator) {
	deps := orch.deps
	registerChangeTools(registry, orch)

	registry.Register(tools.Spec{
		Name: "list_agents", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "List all monitored servers (agents) with id, name, online state, IP and OS.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		if deps.Monitor == nil {
			return "", nil, fmt.Errorf("监控查询服务不可用")
		}
		page, err := deps.Monitor.Agents(1, 200, "", "")
		if err != nil {
			return "", nil, err
		}
		rows := make([]map[string]any, 0, len(page.List))
		for _, a := range page.List {
			rows = append(rows, map[string]any{
				"agentId": a.ID, "hostname": a.Hostname, "state": a.OnlineState,
				"ip": a.CurrentIP, "os": a.OS,
			})
		}
		out, _ := json.Marshal(map[string]any{"agents": rows, "total": page.Total})
		return string(out), nil, nil
	})

	registry.Register(tools.Spec{
		Name: tools.NameHostResources, Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "Read recent CPU/memory/disk/load metrics of a monitored server from the platform time-series database.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"agentId":{"type":"string","description":"Server (agent) id; see list_agents."},` +
			`"minutes":{"type":"integer","minimum":1,"maximum":1440,"default":30}` +
			`},"required":["agentId"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		h := &chatHandlers{orch: orch}
		return h.hostResources(tools.Arg(args, "agentId"), tools.ArgInt(args, "minutes", 30))
	})

	registry.Register(tools.Spec{
		Name: "query_alerts", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "Query recent metric alerts (state warning/critical/ok/offline, scope active/history).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"limit":{"type":"integer","minimum":1,"maximum":100,"default":20},` +
			`"scope":{"type":"string","enum":["active","history"],"default":"active"},` +
			`"agentId":{"type":"string","description":"Optional server filter."}` +
			`},"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.Monitor == nil {
			return "", nil, fmt.Errorf("监控查询服务不可用")
		}
		limit := tools.ArgInt(args, "limit", 20)
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		page, err := deps.Monitor.Alerts(monitor.AlertQuery{
			Page: 1, Size: limit,
			Scope:   tools.Arg(args, "scope"),
			AgentID: tools.Arg(args, "agentId"),
		})
		if err != nil {
			return "", nil, err
		}
		rows := make([]map[string]any, 0, len(page.List))
		for _, a := range page.List {
			rows = append(rows, map[string]any{
				"id": a.ID, "agentId": a.AgentID, "state": a.State, "metric": a.DedupKey,
				"target": a.TargetID, "value": a.CurrentValue, "firedAt": a.FirstFiredAt,
			})
		}
		out, _ := json.Marshal(map[string]any{"alerts": rows, "total": page.Total})
		return string(out), nil, nil
	})

	registry.Register(tools.Spec{
		Name: "security_status", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "Read the LOCAL webserver host security posture: total score, grade and per-module summary (baseline/login/firewall/file-integrity/threats).",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		if deps.SecurityStatus == nil {
			return "安全中心未装配，无法读取安全状态。", nil, nil
		}
		text, err := deps.SecurityStatus()
		return text, nil, err
	})

	registry.Register(tools.Spec{
		Name: "agents_security", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "Read security baseline summaries of ALL MONITORED SERVERS (agents): latest baseline score per host and failed check items. Requires a prior remote scan from the Security Center.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		if deps.AgentsSecurity == nil {
			return "安全中心未装配，无法读取纳管主机安全状态。", nil, nil
		}
		text, err := deps.AgentsSecurity()
		return text, nil, err
	})

	registry.Register(tools.Spec{
		Name: "query_metrics", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "Query recent time-series points of one metric category (cpu/mem/disk/net/…) for a monitored server from the platform time-series database. Use it for trend and anomaly evidence; host_resources is a simpler preset of the same data.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"agentId":{"type":"string","description":"Server (agent) id; see list_agents."},` +
			`"measurement":{"type":"string","enum":["cpu","mem","swap","disk","diskio","net","system","processes","netstat","docker"],"default":"cpu","description":"Metric category (Telegraf measurement)."},` +
			`"fields":{"type":"string","description":"Optional comma-separated field filter, e.g. usage_active,usage_system. Omit for all fields."},` +
			`"minutes":{"type":"integer","minimum":1,"maximum":1440,"default":60,"description":"Look this many minutes back."},` +
			`"limit":{"type":"integer","minimum":1,"maximum":300,"default":60,"description":"Max points to return."}` +
			`},"required":["agentId"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.Monitor == nil {
			return "", nil, fmt.Errorf("监控查询服务不可用")
		}
		agentID := tools.Arg(args, "agentId")
		if agentID == "" {
			return "", nil, fmt.Errorf("agentId 不能为空")
		}
		measurement := tools.Arg(args, "measurement")
		if measurement == "" {
			measurement = "cpu"
		}
		minutes := tools.ArgInt(args, "minutes", 60)
		if minutes <= 0 {
			minutes = 60
		}
		limit := tools.ArgInt(args, "limit", 60)
		if limit <= 0 || limit > 300 {
			limit = 60
		}
		query := monitor.MetricQuery{
			Measurement: measurement,
			AgentID:     agentID,
			Start:       fmt.Sprintf("-%dm", minutes),
			Fields:      monitor.SplitFields(tools.Arg(args, "fields")),
			Window:      "1m",
			Aggregate:   "mean",
			Limit:       limit,
		}
		points, err := deps.Monitor.Metrics(query)
		if err != nil {
			return "", nil, err
		}
		if len(points) == 0 {
			return fmt.Sprintf("服务器 %s 的 %s 指标在最近 %d 分钟内没有数据。", agentID, measurement, minutes), nil, nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "服务器 %s 的 %s 指标（最近 %d 分钟，%d 个点，1 分钟均值）：\n",
			agentID, measurement, minutes, len(points))
		lastField := ""
		for _, p := range points {
			if p.Field != lastField {
				fmt.Fprintf(&b, "- %s：", p.Field)
				lastField = p.Field
			} else {
				b.WriteString("; ")
			}
			fmt.Fprintf(&b, "%v(%s)", p.Value, p.Time.Format("15:04"))
		}
		b.WriteString("\n")
		return b.String(), nil, nil
	})

	registry.Register(tools.Spec{
		Name: "query_services", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "List service/port probe states of a monitored server: probe name, state (ok/fail), latency and last error.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"agentId":{"type":"string","description":"Server (agent) id; see list_agents."}` +
			`},"required":["agentId"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if deps.Monitor == nil {
			return "", nil, fmt.Errorf("监控查询服务不可用")
		}
		agentID := tools.Arg(args, "agentId")
		if agentID == "" {
			return "", nil, fmt.Errorf("agentId 不能为空")
		}
		probes, err := deps.Monitor.Services(agentID)
		if err != nil {
			return "", nil, err
		}
		if len(probes) == 0 {
			return fmt.Sprintf("服务器 %s 没有配置服务探测。", agentID), nil, nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, "服务器 %s 的服务探测（%d 项）：\n", agentID, len(probes))
		for _, p := range probes {
			line := fmt.Sprintf("- %s（%s）：%s，延迟 %dms",
				p.Name, p.TargetID, p.State, p.LatencyMS)
			if p.LastError != "" {
				errText := p.LastError
				if len(errText) > 160 {
					errText = errText[:160] + "…"
				}
				line += "，最后错误：" + errText
			}
			b.WriteString(line + "\n")
		}
		return b.String(), nil, nil
	})
}

// unattendedDenyApprover 是无人值守运行的审批回调：一律拒绝并把原因回灌给模型。
// 拒绝文案由门控层的 Result.Reason 生成，模型据此改用只读工具或在结论中列出需人工介入的事项。
func unattendedDenyApprover(_ context.Context, _ gate.Request, _ risk.Level, _ []string) (bool, error) {
	return false, nil
}

// RunUnattendedTask 执行一次无人值守巡检任务（定时任务调用）。
//
// 与交互对话的差异：
//   - 工具集为平台级只读工具 + 外部 MCP 工具（无终端会话）；
//   - 分级策略为 confirm 的调用直接拒绝，拒绝原因回灌给模型（RunOptions 语义）；
//   - 全部工具调用留痕，供 HTML 报告附录展示。
//
// 参数 Parameters:
//   - ctx (context.Context): 任务级超时与取消（调度层已设上限）。
//   - opt (RunOptions): 任务指令与步数上限。
//
// 返回 Returns:
//   - res (*UnattendedResult): 运行产物（结论/步数/工具留痕/被拒绝清单）；失败时仍返回已收集的部分。
//   - err (error): 模型或运行失败时返回非 nil（结论可能不完整）。
func (s *Service) RunUnattendedTask(ctx context.Context, opt RunOptions) (*UnattendedResult, error) {
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	if orch == nil {
		return nil, fmt.Errorf("终端 AI 助手未装配")
	}
	prompt := strings.TrimSpace(opt.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("任务指令不能为空")
	}

	provider, model, err := s.DefaultProviderModel()
	if err != nil {
		return nil, err
	}
	if provider == nil || model == "" {
		return nil, fmt.Errorf("AI 巡检需要先配置默认服务商与模型（AI 服务商页）")
	}
	if !provider.Enabled {
		return nil, fmt.Errorf("AI 功能不可用：默认服务商已停用")
	}
	key, err := s.ProviderKey(provider)
	if err != nil {
		return nil, err
	}

	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	maxSteps := opt.MaxSteps
	if maxSteps <= 0 {
		maxSteps = IntSetting(values, SettingMaxSteps, 30)
	}
	redact := BoolSetting(values, SettingRedact)
	toolPolicy, err := policyMapOf(values)
	if err != nil {
		return nil, err
	}

	registry := tools.NewRegistry()
	registry.MergeFrom(s.platformTools)
	registry.MergeFrom(s.externalTools)

	gateClient := gate.New(gate.ModeAgent, gate.Policy{
		AutoUpTo:      autoUpToLevel(values[SettingAutoUpTo]),
		BlockCritical: true,
	}, unattendedDenyApprover, func(command string) bool {
		if orch.deps.Remote == nil {
			return false
		}
		return orch.deps.Remote.CheckDangerousCommand(command).Matched
	})

	res := &UnattendedResult{ToolCalls: []ToolCallRecord{}, Skipped: []string{}}
	agentCfg := agent.Config{
		Provider:   NewClient(provider, key),
		Model:      model,
		System:     inspectionPrompt,
		Mode:       gate.ModeAgent,
		Gate:       gateClient,
		Tools:      registry,
		MaxSteps:   maxSteps,
		Redact:     redact,
		SessionID:  "unattended-" + strconvFormatTime(time.Now()),
		ToolPolicy: toolPolicy,
		Unattended: true,
		// L3 硬禁止护栏与交互会话、对外 MCP 端点同源：先于策略与门控扫描
		// 全部调用参数，命中即拒（平台数据目录自保护同样生效）。
		Guard: guard.NewGuard(s.chatDataDirs),
	}

	emit := func(ev agent.Event) {
		if ev.Kind != agent.EventToolDone {
			if ev.Kind == agent.EventToolStart {
				res.Steps = ev.Step
			}
			return
		}
		record := ToolCallRecord{Name: ev.ToolName, Args: ev.ToolArgs, Result: ev.Text, Denied: ev.IsError, At: time.Now()}
		if ev.Step > res.Steps {
			res.Steps = ev.Step
		}
		if ev.IsError && strings.Contains(ev.Text, "已被安全策略拒绝执行") {
			res.Skipped = appendUnique(res.Skipped, ev.ToolName)
		}
		if len(record.Result) > 4096 {
			record.Result = record.Result[:4096] + "…"
		}
		res.ToolCalls = append(res.ToolCalls, record)
	}

	msgs, err := agent.Run(ctx, agentCfg, nil, prompt, nil, emit)
	if err == nil && len(msgs) > 0 {
		if last := msgs[len(msgs)-1]; last.Role == llm.RoleAssistant {
			res.FinalText = last.Text
		}
	}
	return res, err
}

// policyMapOf 从设置值解析按工具策略覆盖表。
func policyMapOf(values map[string]string) (policy.Map, error) {
	return policy.ParseMap(values[SettingToolPolicy])
}

// appendUnique 追加去重。
func appendUnique(list []string, v string) []string {
	for _, item := range list {
		if item == v {
			return list
		}
	}
	return append(list, v)
}

// strconvFormatTime 生成运行 ID 用的紧凑时间戳。
func strconvFormatTime(t time.Time) string {
	return t.Format("20060102-150405")
}
