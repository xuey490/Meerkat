package ai

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/llm"
)

// ---------------------------------------------------------------------------
// 告警 AI 分析：读取一条告警的归因快照与状态流转，让模型流式输出原因分析与解决办法。
//
// 与终端问答（StartChat）的区别：这里没有终端会话、没有工具调用与代理模式，
// 就是一次「带监控上下文的一次性问答」——运行仍登记进同一个 chatOrchestrator，
// 前端复用 /ai/chat/runs/:runid/stream 与 /cancel 端点消费事件流。
//
// 三个入口共用同一条管线（prepareAlertRun + runAlertConversation）：
//   - StartAlertAnalysis：人工点击「AI 分析」（source = manual）；
//   - StartAlertAutoAnalysis：资源告警 fired 自动触发（source = auto，app 装配层接线）；
//   - StartAlertFollowUp：对已有分析继续追问（带会话历史，不产出新报告）。
// 分析完成后结论落库 sa_ai_reports（含 token 用量），供告警详情页直接回看。
// ---------------------------------------------------------------------------

// 分析报告的来源标记。
const (
	// ReportSourceManual 人工点击「AI 分析」。
	ReportSourceManual = "manual"
	// ReportSourceAuto 告警触发自动分析。
	ReportSourceAuto = "auto"
)

// AlertAnalysisContext 是一次告警分析需要的告警上下文，由装配阶段注入的回调加载。
//
// 字段刻意平铺成简单类型而不是引用 resourcealert 的模型：ai 包不依赖告警包，
// 映射放在 app 装配层做，避免两个业务包互相耦合。
type AlertAnalysisContext struct {
	// AlertID 告警主键。
	AlertID uint
	// AgentID 主机标识。
	AgentID string
	// MetricKey 指标标识（cpu_usage / mem_usage / disk_usage / load_per_core，离线告警可能为空）。
	MetricKey string
	// TargetID 告警目标：磁盘告警为挂载点，其余为空。
	TargetID string
	// DedupKey 告警规则去重键，形如 disk_usage:agent:<id>:<mount>。
	DedupKey string
	// State 当前状态：warning / critical / ok。
	State string
	// Level 告警级别。
	Level string
	// CurrentValue 触发时的指标值。
	CurrentValue float64
	// FirstFiredAt 首次触发时间（已格式化）。
	FirstFiredAt string
	// RepeatCount 本轮告警期间的重申次数。
	RepeatCount int
	// DetailsJSON 归因快照原样 JSON（判定依据/进程归因/系统上下文/关联指标）；离线告警可能为空。
	DetailsJSON string
	// Events 状态流转时间线（按时间升序）。
	Events []AlertAnalysisEvent
}

// AlertAnalysisEvent 是状态流转时间线上的一条事件。
type AlertAnalysisEvent struct {
	// Event 事件类型：fired / upgraded / downgraded / repeated / recovered / acknowledged。
	Event string
	// FromState 变更前状态。
	FromState string
	// ToState 变更后状态。
	ToState string
	// Value 事件发生时的指标值。
	Value float64
	// CreatedAt 事件时间（已格式化）。
	CreatedAt string
}

// WireAlertAnalysis 注入告警上下文加载回调（app 装配阶段调用一次；在 WireChat 之后
// 单独调用，因为资源告警服务的创建晚于 AI 服务，不能并进 ChatDeps）。
func (s *Service) WireAlertAnalysis(load func(alertID uint) (AlertAnalysisContext, error)) {
	s.mu.Lock()
	s.alertContext = load
	s.mu.Unlock()
}

// alertRunPlan 是一次告警会话运行（分析/追问）的装配产物：模型客户端、
// 默认模型名与助手行为设置。三个入口共用，避免校验逻辑漂移。
type alertRunPlan struct {
	// client 模型协议客户端。
	client llm.Provider
	// model 模型名。
	model string
	// redact 是否脱敏（影响系统提示词）。
	redact bool
	// keepHistory 是否保存对话历史。
	keepHistory bool
	// ctxData 告警上下文。
	ctxData AlertAnalysisContext
}

// prepareAlertRun 校验运行前置条件并装配计划：告警存在、AI 服务已装配、
// 默认服务商与模型可用。三个入口共用。
//
// 参数 Parameters:
//   - alertID (uint): 告警主键。
//
// 返回 Returns:
//   - plan (*alertRunPlan): 装配产物。
//   - err (error): 任一前置条件不满足时返回非 nil（文案可直接展示）。
func (s *Service) prepareAlertRun(alertID uint) (*alertRunPlan, error) {
	s.mu.Lock()
	orch := s.chat
	loadAlert := s.alertContext
	s.mu.Unlock()
	if orch == nil {
		return nil, fmt.Errorf("AI 服务未装配")
	}
	if loadAlert == nil {
		return nil, fmt.Errorf("告警分析未装配")
	}
	ctxData, err := loadAlert(alertID)
	if err != nil {
		return nil, err
	}

	// 解析默认服务商与模型（与终端问答共用同一套设置）。
	provider, model, err := s.DefaultProviderModel()
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, fmt.Errorf("还没有可用的服务商：请先在「AI 服务商」页添加并设置默认模型")
	}
	// 服务商被停用后默认配置仍在，但能力已不可用：明确提示而不是放行到上游报错。
	if !provider.Enabled {
		return nil, fmt.Errorf("AI 功能不可用：默认服务商已停用，请先在「AI 服务商」页启用")
	}
	if model == "" {
		return nil, fmt.Errorf("还没有设置默认模型：请在「AI 服务商」页选择")
	}
	key, err := s.ProviderKey(provider)
	if err != nil {
		return nil, err
	}
	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	return &alertRunPlan{
		client:      NewClient(provider, key),
		model:       model,
		redact:      BoolSetting(values, SettingRedact),
		keepHistory: BoolSetting(values, SettingKeepHistory),
		ctxData:     ctxData,
	}, nil
}

// newRun 为一次告警会话建立运行句柄并登记进编排器。
func (p *alertRunPlan) newRun(orch *chatOrchestrator, question string) *ChatRun {
	run := &ChatRun{
		ID:         newRunID(),
		Kind:       "alert",
		SessionKey: fmt.Sprintf("alert:%d", p.ctxData.AlertID),
		Mode:       "ask",
		Question:   question,
		AgentID:    p.ctxData.AgentID,
		orch:       orch,
		events:     make(chan ChatEvent, 64),
		done:       make(chan struct{}),
		approve:    make(chan approvalReply, 1),
	}
	orch.mu.Lock()
	orch.seq++
	orch.runs[run.ID] = run
	orch.mu.Unlock()
	return run
}

// StartAlertAnalysis 启动一次告警 AI 分析（人工触发，source = manual）。
//
// 参数 Parameters:
//   - alertID (uint): 告警主键（alerts.id）。
//
// 返回 Returns:
//   - run (*ChatRun): 运行句柄（runId 供前端订阅事件流）。
//   - err (error): 未装配、告警不存在或模型未配置时返回非 nil。
func (s *Service) StartAlertAnalysis(alertID uint) (*ChatRun, error) {
	return s.startAlertAnalysis(alertID, ReportSourceManual)
}

// StartAlertAutoAnalysis 启动一次告警 AI 分析（自动触发，source = auto）。
// 由告警装配层在资源告警 fired 事件回调里调用；错误返回给调用方用于
// 限流记账（失败时解除 dedup 标记，下次触发可重试）。
//
// 参数 Parameters:
//   - alertID (uint): 告警主键（alerts.id）。
//
// 返回 Returns:
//   - run (*ChatRun): 运行句柄（自动分析无前端消费方，仅用于取消登记）。
//   - err (error): 模型未配置等前置失败时返回非 nil。
func (s *Service) StartAlertAutoAnalysis(alertID uint) (*ChatRun, error) {
	return s.startAlertAnalysis(alertID, ReportSourceAuto)
}

// startAlertAnalysis 是人工/自动分析的公共入口：装配 → 建运行 → 跑分析管线。
func (s *Service) startAlertAnalysis(alertID uint, source string) (*ChatRun, error) {
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	plan, err := s.prepareAlertRun(alertID)
	if err != nil {
		return nil, err
	}
	run := plan.newRun(orch, alertAnalysisQuestion(plan.ctxData))
	s.runAlertConversation(run, plan, buildAlertAnalysisPrompt(plan.ctxData), nil, source)
	return run, nil
}

// StartAlertFollowUp 对一条告警的既有分析继续追问：带上该告警会话的历史消息，
// 模型以问答模式（无工具）回答。追问不产出新的分析报告，只进对话历史。
//
// 参数 Parameters:
//   - alertID (uint): 告警主键（会话键 alert:<id> 与分析共享）。
//   - question (string): 追问内容。
//
// 返回 Returns:
//   - run (*ChatRun): 运行句柄。
//   - err (error): 前置条件不满足或问题为空时返回非 nil。
func (s *Service) StartAlertFollowUp(alertID uint, question string) (*ChatRun, error) {
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	plan, err := s.prepareAlertRun(alertID)
	if err != nil {
		return nil, err
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, fmt.Errorf("追问内容不能为空")
	}
	// 带上该告警会话的最近历史（含原始分析），模型能衔接上文回答。
	sessionKey := fmt.Sprintf("alert:%d", alertID)
	var history []llm.Message
	if plan.keepHistory {
		if rows, err := s.ListChatMessages(sessionKey, 20); err == nil {
			for _, m := range rows {
				switch m.Role {
				case "user":
					history = append(history, llm.Message{Role: llm.RoleUser, Text: m.Content})
				case "assistant":
					history = append(history, llm.Message{Role: llm.RoleAssistant, Text: m.Content})
				}
			}
		}
	}
	run := plan.newRun(orch, question)
	s.runAlertConversation(run, plan, question, history, "")
	return run, nil
}

// runAlertConversation 驱动一次告警会话运行：落历史 → 流式请求 → 回落历史与
// 报告。reportSource 非空（manual / auto）时把结论写入 sa_ai_reports；
// 追问传空串。该方法立即返回，流事件经 run.Events() 消费。
//
// 参数 Parameters:
//   - run (*ChatRun): 已登记的运行句柄。
//   - plan (*alertRunPlan): 装配产物。
//   - userText (string): 发给模型的用户消息（分析为完整上下文提示词，追问为问题原文）。
//   - history ([]llm.Message): 带入的历史消息（追问）；分析为 nil。
//   - reportSource (string): 报告来源标记；空串表示不落报告。
func (s *Service) runAlertConversation(run *ChatRun, plan *alertRunPlan, userText string, history []llm.Message, reportSource string) {
	orch := run.orch
	ctx, cancel := context.WithCancel(context.Background())
	run.cancel = cancel

	go func() {
		defer cancel()
		defer func() {
			orch.mu.Lock()
			delete(orch.runs, run.ID)
			orch.mu.Unlock()
			close(run.events)
			close(run.done)
		}()

		// 用户消息先落历史，便于事后审计这条告警让模型看过什么。
		if plan.keepHistory {
			_ = s.AppendChatMessage(&ChatMessage{RunID: run.ID, SessionKind: run.Kind,
				SessionKey: run.SessionKey, AgentID: run.AgentID, Role: "user", Content: userText})
		}

		msgs := append(history, llm.Message{Role: llm.RoleUser, Text: userText})
		stream, err := plan.client.Stream(ctx, llm.Request{
			Model:     plan.model,
			System:    alertAnalysisSystemPrompt(plan.redact),
			Messages:  msgs,
			MaxTokens: 4096,
			SessionID: run.ID,
		})
		if err != nil {
			run.events <- ChatEvent{Type: "error", Text: err.Error(), IsError: true, RunID: run.ID}
			return
		}
		var (
			final strings.Builder
			usage llm.Usage
		)
		for ev := range stream {
			switch ev.Kind {
			case llm.EventText:
				final.WriteString(ev.Text)
				// 文本增量可丢（缓冲满时），避免慢消费阻塞模型流。
				select {
				case run.events <- ChatEvent{Type: "text", Text: ev.Text, RunID: run.ID}:
				default:
				}
			case llm.EventReasoning:
				select {
				case run.events <- ChatEvent{Type: "reasoning", Text: ev.Text, RunID: run.ID}:
				default:
				}
			case llm.EventDone:
				usage = usage.Add(ev.Usage)
				run.events <- ChatEvent{Type: "done", RunID: run.ID}
			case llm.EventError:
				if ctx.Err() != nil {
					// 用户主动取消：不再补发错误帧。
					return
				}
				run.events <- ChatEvent{Type: "error", Text: ev.Err.Error(), IsError: true, RunID: run.ID}
			}
		}

		// 助手回复落历史（取消或出错时不落：半截答案没有审计价值）。
		if plan.keepHistory && ctx.Err() == nil {
			if text := strings.TrimSpace(final.String()); text != "" {
				_ = s.AppendChatMessage(&ChatMessage{RunID: run.ID, SessionKind: run.Kind,
					SessionKey: run.SessionKey, AgentID: run.AgentID, Role: "assistant", Content: text})
			}
		}
		// 分析（非追问）落报告表：告警详情页直接回看最近一次结论。
		if reportSource != "" && ctx.Err() == nil {
			s.saveAnalysisReport(plan, final.String(), usage, reportSource)
		}
	}()
}

// saveAnalysisReport 把一次分析结论写入 sa_ai_reports（best-effort：
// 落库失败只记日志，不影响运行收尾）。
func (s *Service) saveAnalysisReport(plan *alertRunPlan, summary string, usage llm.Usage, source string) {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return
	}
	row := &AnalysisReport{
		AlertID:   plan.ctxData.AlertID,
		AgentID:   plan.ctxData.AgentID,
		MetricKey: plan.ctxData.MetricKey,
		Severity:  plan.ctxData.Level,
		Source:    source,
		Summary:   summary,
		Model:     plan.model,
		TokensIn:  usage.InputTokens,
		TokensOut: usage.OutputTokens,
		CreatedAt: time.Now(),
	}
	if err := s.db.Create(row).Error; err != nil {
		slog.Warn("告警分析报告落库失败", "alert_id", plan.ctxData.AlertID, "err", err)
	}
}

// ListAnalysisReports 返回某告警的分析报告（按时间倒序）。
//
// 参数 Parameters:
//   - alertID (uint): 告警主键。
//   - limit (int): 返回条数上限；<=0 或 >50 时按 10 处理。
func (s *Service) ListAnalysisReports(alertID uint, limit int) ([]AnalysisReport, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows := []AnalysisReport{}
	err := s.db.Where("alert_id = ?", alertID).Order("id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// alertAnalysisQuestion 返回运行的简短问题摘要（历史列表预览用）。
func alertAnalysisQuestion(c AlertAnalysisContext) string {
	target := c.TargetID
	if target == "" {
		target = "-"
	}
	return fmt.Sprintf("分析告警：%s（%s，目标 %s，当前值 %.1f）", metricDisplayName(c.MetricKey), c.State, target, c.CurrentValue)
}

// metricDisplayName 把指标标识映射为中文名（离线等未知指标原样返回）。
func metricDisplayName(metricKey string) string {
	switch metricKey {
	case "cpu_usage":
		return "CPU 利用率"
	case "mem_usage":
		return "内存利用率"
	case "load_per_core":
		return "系统负载"
	case "disk_usage":
		return "磁盘利用率"
	case "":
		return "未知指标"
	default:
		return metricKey
	}
}

// alertAnalysisEventName 把流转事件类型映射为中文。
func alertAnalysisEventName(event string) string {
	switch event {
	case "fired":
		return "触发"
	case "upgraded":
		return "升级"
	case "downgraded":
		return "降级"
	case "repeated":
		return "持续"
	case "recovered":
		return "恢复"
	case "acknowledged":
		return "人工确认"
	default:
		return event
	}
}

// buildAlertAnalysisPrompt 组装用户提示词：告警字段 + 归因快照 + 状态流转时间线。
func buildAlertAnalysisPrompt(c AlertAnalysisContext) string {
	var b strings.Builder
	b.WriteString("请分析下面这条监控告警，给出可能的原因分析和解决办法。\n\n")
	b.WriteString("【告警信息】\n")
	fmt.Fprintf(&b, "- 告警 ID：%d\n", c.AlertID)
	fmt.Fprintf(&b, "- 主机：%s\n", c.AgentID)
	fmt.Fprintf(&b, "- 指标：%s（%s）\n", metricDisplayName(c.MetricKey), c.MetricKey)
	if c.TargetID != "" {
		fmt.Fprintf(&b, "- 目标：%s\n", c.TargetID)
	}
	fmt.Fprintf(&b, "- 告警规则：%s\n", c.DedupKey)
	fmt.Fprintf(&b, "- 状态：%s，级别：%s\n", c.State, c.Level)
	fmt.Fprintf(&b, "- 当前值：%.1f\n", c.CurrentValue)
	fmt.Fprintf(&b, "- 首次触发：%s\n", c.FirstFiredAt)
	fmt.Fprintf(&b, "- 重申次数：%d\n", c.RepeatCount)

	if strings.TrimSpace(c.DetailsJSON) != "" {
		b.WriteString("\n【归因快照】（触发时的判定依据、资源占用Top进程、系统上下文、同机关联指标）\n```json\n")
		b.WriteString(c.DetailsJSON)
		b.WriteString("\n```\n")
	} else {
		b.WriteString("\n【归因快照】无（该告警没有采集到归因数据，例如主机离线类告警）\n")
	}

	if len(c.Events) > 0 {
		b.WriteString("\n【状态流转】\n")
		for _, ev := range c.Events {
			fmt.Fprintf(&b, "- %s %s（%s → %s），值 %.4g\n",
				ev.CreatedAt, alertAnalysisEventName(ev.Event), ev.FromState, ev.ToState, ev.Value)
		}
	}
	return b.String()
}

// alertAnalysisSystemPrompt 组装系统提示词。
func alertAnalysisSystemPrompt(redact bool) string {
	var b strings.Builder
	b.WriteString("你是运维平台的告警分析助手，根据平台提供的告警数据（归因快照、系统上下文、状态流转）帮助运维人员判断告警成因并给出处理办法。")
	b.WriteString("回答用简体中文，直接给结论，不要复述原始数据。")
	b.WriteString("按以下结构输出：先「## 可能原因」按可能性从高到低列出 2~4 条，每条说明数据依据；再「## 解决办法」给出具体可操作的步骤，涉及命令时说明该命令的作用；需要长期关注时最后附一条简短的「## 后续建议」。")
	b.WriteString("归因快照为空时，基于告警字段本身合理推断并说明数据不足。")
	if redact {
		b.WriteString("输出中不要复述任何密码、密钥或令牌的明文。")
	}
	return b.String()
}

// alertAnalysisTimeFormat 统一传给模型的时间格式（秒精度，与前端展示一致）。
const alertAnalysisTimeFormat = "2006-01-02 15:04:05"

// FormatAlertTime 把告警/事件时间格式化为传给模型的文本；零值返回空串。
// 导出供 app 装配层在构造 AlertAnalysisContext 时使用。
func FormatAlertTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(alertAnalysisTimeFormat)
}
