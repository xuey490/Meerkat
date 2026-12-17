package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/company/monitor-webserver/internal/ai/agent"
	"github.com/company/monitor-webserver/internal/ai/gate"
	"github.com/company/monitor-webserver/internal/ai/guard"
	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/risk"
	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/internal/monitor"
	"github.com/company/monitor-webserver/internal/remote"
)

// ChatDeps 是终端 AI 助手依赖的平台服务，由装配阶段注入。
type ChatDeps struct {
	// Remote SSH 终端注册表与高危命令硬拦截。
	Remote *remote.Service
	// Monitor 指标查询（host_resources 工具）。
	Monitor *monitor.Service
	// DesktopScreenshot VNC 截图：返回 PNG 字节与尺寸描述；nil 表示 VNC 会话不可用。
	DesktopScreenshot func(sessionID uint) (png []byte, width, height int, err error)
	// DesktopAct VNC 输入注入：action = click/double_click/right_click/move/type/key。
	DesktopAct func(sessionID uint, action, text, key string, x, y int) error
	// SecurityStatus 中心本机安全评分摘要（Markdown 文本，安全中心装配后注入）；nil 表示未装配。
	SecurityStatus func() (string, error)
	// AgentsSecurity 全部纳管主机的安全基线摘要（远程扫描结果，安全中心装配后注入）；nil 表示未装配。
	AgentsSecurity func() (string, error)
	// DataDirs 平台数据目录集合（报告归档、备份、上传等，L3 护栏的
	// 面板自保护规则用）；为空时跳过该组规则。
	DataDirs []string
}

// WireChat 注入终端 AI 助手依赖（app 装配阶段调用一次）。
// 同时装配平台级工具注册表、外部 MCP 工具注册表与 MCP 客户端管理器。
func (s *Service) WireChat(deps ChatDeps) {
	s.externalTools = tools.NewRegistry()
	s.platformTools = tools.NewRegistry()
	s.chatDataDirs = deps.DataDirs
	s.mcpClient = NewMCPClientManager(s.externalTools)
	s.chat = &chatOrchestrator{svc: s, deps: deps, runs: map[string]*ChatRun{}}
	registerPlatformTools(s.platformTools, s.chat)
	if rows, err := s.ListMCPServers(); err == nil && s.mcpClient != nil {
		s.mcpClient.Reload(rows)
	}
}

// chatOrchestrator 管理进行中的问答运行。
type chatOrchestrator struct {
	mu   sync.Mutex
	svc  *Service
	deps ChatDeps
	runs map[string]*ChatRun
	seq  int
}

// ChatRun 是一次问答运行（SSE 流的载体）。
type ChatRun struct {
	// ID 运行 ID。
	ID string
	// Kind 会话类型：ssh / vnc。
	Kind string
	// SessionKey 会话标识（ssh:42 / vnc:7）。
	SessionKey string
	// AgentID 目标资产主键（ssh_sessions.agent_id / rdp_sessions.agent_id）。
	AgentID string
	// Mode 模式：ask / agent。
	Mode string
	// Question 用户问题。
	Question string

	orch    *chatOrchestrator
	events  chan ChatEvent
	done    chan struct{}
	cancel  context.CancelFunc
	approve chan approvalReply
	pending *approvalRequest
	// lastOperator 最近一次审批决定人（ApproveChatRun 写入；经 approve 通道同步，
	// 审批回调在收到应答后读取，无需加锁）。
	lastOperator string
}

type approvalReply struct {
	approved bool
}

// approvalRequest 是一次待审批动作（前端卡片）。
type approvalRequest struct {
	ID      string   `json:"id"`
	Tool    string   `json:"tool"`
	Command string   `json:"command,omitempty"`
	Summary string   `json:"summary"`
	Target  string   `json:"target"`
	Level   string   `json:"level"`
	Reasons []string `json:"reasons,omitempty"`
}

// ChatEvent 是推送给前端的一条 SSE 事件（序列化为 data: {...}）。
type ChatEvent struct {
	Type       string           `json:"type"` // text / reasoning / tool_start / tool_done / approval_request / done / error
	Text       string           `json:"text,omitempty"`
	RunID      string           `json:"runId,omitempty"`
	ToolCallID string           `json:"toolCallId,omitempty"`
	Tool       string           `json:"tool,omitempty"`
	Args       string           `json:"args,omitempty"`
	IsError    bool             `json:"isError,omitempty"`
	Request    *approvalRequest `json:"request,omitempty"`
}

// Events 返回事件流（流结束时通道关闭）。
func (r *ChatRun) Events() <-chan ChatEvent { return r.events }

// Done 返回运行结束信号。
func (r *ChatRun) Done() <-chan struct{} { return r.done }

// Approve 回填一次审批决定（按运行 ID 匹配最近一次待审批动作）。
func (r *ChatRun) Approve(approved bool) {
	select {
	case r.approve <- approvalReply{approved: approved}:
	default:
	}
}

// Cancel 取消运行。
func (r *ChatRun) Cancel() { r.cancel() }

// StartChat 启动一次终端问答（SSE 流随后从 Events 消费）。
//
// 参数 Parameters:
//   - kind (string): 会话类型 ssh / vnc。
//   - sessionID (uint): 平台会话主键（SSH 的 ssh_sessions.id / VNC 的 native 会话号）。
//   - mode (string): ask（问答，只读）/ agent（代理，可执行）。
//   - question (string): 用户问题。
func (s *Service) StartChat(kind, mode string, sessionID uint, question string) (*ChatRun, error) {
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	if orch == nil {
		return nil, fmt.Errorf("终端 AI 助手未装配")
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, fmt.Errorf("问题不能为空")
	}
	if kind != "ssh" && kind != "vnc" {
		return nil, fmt.Errorf("不支持的会话类型: %s", kind)
	}
	agentMode := mode == "agent"

	// 解析默认服务商与模型。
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
	client := NewClient(provider, key)

	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	maxSteps := IntSetting(values, SettingMaxSteps, 30)
	contextLines := IntSetting(values, SettingContextLines, 60)
	redact := BoolSetting(values, SettingRedact)
	keepHistory := BoolSetting(values, SettingKeepHistory)
	// 分级授权：按工具覆盖表（deny / confirm / auto）。
	toolPolicy, err := policyMapOf(values)
	if err != nil {
		return nil, err
	}

	// 风险策略：低/中/高 → risk 等级；god = 上帝模式（跳过人工确认，仅保留
	// Critical 拦截、L3 护栏与平台硬拦截）。
	godMode := values[SettingAutoUpTo] == AutoUpToGod
	gatePolicy := gate.Policy{AutoUpTo: autoUpToLevel(values[SettingAutoUpTo]), BlockCritical: true, God: godMode}

	sessionKey := fmt.Sprintf("%s:%d", kind, sessionID)

	run := &ChatRun{
		ID:         newRunID(),
		Kind:       kind,
		SessionKey: sessionKey,
		Mode:       mode,
		Question:   question,
		orch:       orch,
		events:     make(chan ChatEvent, 64),
		done:       make(chan struct{}),
		approve:    make(chan approvalReply, 1),
	}

	// 终端会话注册工具 + 合并平台级与外部 MCP 工具（模型可跨会话查询平台数据）。
	registry := tools.NewRegistry()
	h := &chatHandlers{orch: orch, run: run, sessionID: sessionID}
	var history []llm.Message
	var images []llm.Image
	contextNote := ""

	// 保存历史开启时，把该终端会话的最近对话作为上下文带入。
	if keepHistory {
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

	// 合并平台级只读工具与外部 MCP 工具（跨会话可用的平台数据查询能力）。
	registry.MergeFrom(s.platformTools)
	registry.MergeFrom(s.externalTools)

	switch kind {
	case "ssh":
		live, ok := orch.deps.Remote.LiveTerminalByID(sessionID)
		if !ok {
			return nil, fmt.Errorf("终端会话已断开，请重新连接后再试")
		}
		run.AgentID = live.AgentID
		registerTerminalTools(registry, h, live)
		// 问答模式：把最近的终端可见内容随问题发给模型。
		if contextLines > 0 {
			if text := live.ScreenText(contextLines, "screen"); strings.TrimSpace(text) != "" {
				contextNote = "\n\n[当前终端可见内容]\n```\n" + text + "\n```"
			}
		}
	case "vnc":
		run.AgentID = orch.deps.Remote.VNCAgentID(sessionID)
		registerDesktopTools(registry, h)
		// VNC 问答：附一张当前屏幕截图（视觉模型）。
		if orch.deps.DesktopScreenshot != nil {
			if png, w, hgt, err := orch.deps.DesktopScreenshot(sessionID); err == nil && len(png) > 0 {
				media := llm.ImagePNG
				images = append(images, llm.Image{MediaType: media, Data: png})
				contextNote = fmt.Sprintf("\n\n[当前桌面截图已附加，分辨率 %dx%d]", w, hgt)
			}
		}
	}

	// 审批回调：把待审批动作推给前端，等待用户决定；全程落库留痕（HITL 持久化）。
	approver := func(ctx context.Context, req gate.Request, level risk.Level, reasons []string) (bool, error) {
		ask := &approvalRequest{
			ID:      run.ID + ":" + strconv.FormatInt(time.Now().UnixNano(), 36),
			Tool:    req.Tool,
			Command: req.Command,
			Summary: req.Summary,
			Target:  req.Target,
			Level:   level.String(),
			Reasons: reasons,
		}
		// 先落库再展示：即使页面刷新/进程重启，审批记录也可回查。
		reasonsJSON, _ := json.Marshal(reasons)
		_ = s.RecordApproval(&Approval{
			ID: ask.ID, RunID: run.ID, Tool: ask.Tool, Command: ask.Command,
			Summary: ask.Summary, Target: ask.Target, Level: ask.Level,
			ReasonsJSON: string(reasonsJSON),
		})
		run.orch.mu.Lock()
		run.pending = ask
		run.orch.mu.Unlock()
		select {
		case run.events <- ChatEvent{Type: "approval_request", RunID: run.ID, Request: ask}:
		case <-ctx.Done():
			return false, ctx.Err()
		}
		select {
		case reply := <-run.approve:
			run.orch.mu.Lock()
			run.pending = nil
			run.orch.mu.Unlock()
			_ = s.ResolveApproval(ask.ID, reply.approved, run.lastOperator)
			return reply.approved, nil
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}

	gateClient := gate.New(gateMode(agentMode), gatePolicy, approver, func(command string) bool {
		if orch.deps.Remote == nil {
			return false
		}
		return orch.deps.Remote.CheckDangerousCommand(command).Matched
	})

	agentCfg := agent.Config{
		Provider:        client,
		Model:           model,
		System:          systemPrompt(kind, redact, godMode),
		Mode:            gateMode(agentMode),
		Gate:            gateClient,
		Tools:           registry,
		MaxSteps:        maxSteps,
		ReasoningEffort: "",
		Redact:          redact,
		SessionID:       run.ID,
		// 分级授权：L3 护栏 + 按工具策略覆盖（deny/confirm/auto）。
		Guard:      guard.NewGuard(orch.deps.DataDirs),
		ToolPolicy: toolPolicy,
		// 上帝模式：跳过一切人工确认（Critical 与 L3 / 硬拦截仍生效）。
		God: godMode,
	}

	// 运行 ID 登记。
	orch.mu.Lock()
	orch.seq++
	orch.runs[run.ID] = run
	orch.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	run.cancel = cancel

	userText := question + contextNote
	go func() {
		defer cancel()
		defer func() {
			orch.mu.Lock()
			delete(orch.runs, run.ID)
			orch.mu.Unlock()
			close(run.events)
			close(run.done)
		}()

		// 用户问题先落历史。
		if keepHistory {
			_ = s.AppendChatMessage(&ChatMessage{RunID: run.ID, SessionKind: kind,
				SessionKey: sessionKey, AgentID: run.AgentID, Role: "user", Content: question})
		}

		emit := func(ev agent.Event) {
			ce := ChatEvent{RunID: run.ID}
			switch ev.Kind {
			case agent.EventText:
				ce.Type, ce.Text = "text", ev.Text
			case agent.EventReasoning:
				ce.Type, ce.Text = "reasoning", ev.Text
			case agent.EventToolStart:
				ce.Type, ce.ToolCallID, ce.Tool, ce.Args = "tool_start", ev.ToolCallID, ev.ToolName, ev.ToolArgs
			case agent.EventToolDone:
				ce.Type, ce.ToolCallID, ce.Tool, ce.Text, ce.IsError =
					"tool_done", ev.ToolCallID, ev.ToolName, ev.Text, ev.IsError
			case agent.EventDone:
				ce.Type = "done"
			case agent.EventError:
				ce.Type, ce.Text, ce.IsError = "error", ev.Text, true
			}
			switch ce.Type {
			case "done", "error":
				// 关键事件必须送达：等缓冲有空间（消费方持续读取，不会久等）。
				run.events <- ce
			default:
				// 文本/工具增量可丢（缓冲满时），避免慢消费阻塞模型流。
				select {
				case run.events <- ce:
				default:
				}
			}
		}

		newMsgs, err := agent.Run(ctx, agentCfg, history, userText, images, emit)

		// 助手回复落历史（含最终消息文本；工具明细在事件流里，前端已渲染）。
		if keepHistory && err == nil && len(newMsgs) > 0 {
			final := newMsgs[len(newMsgs)-1]
			if final.Role == llm.RoleAssistant && strings.TrimSpace(final.Text) != "" {
				_ = s.AppendChatMessage(&ChatMessage{RunID: run.ID, SessionKind: kind,
					SessionKey: sessionKey, AgentID: run.AgentID, Role: "assistant", Content: final.Text})
			}
		}
		if err != nil && ctx.Err() == nil {
			select {
			case run.events <- ChatEvent{Type: "error", Text: err.Error(), IsError: true, RunID: run.ID}:
			default:
			}
		}
	}()

	return run, nil
}

// GetChatRun 按运行 ID 取进行中的运行。
func (s *Service) GetChatRun(id string) (*ChatRun, bool) {
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	if orch == nil {
		return nil, false
	}
	orch.mu.Lock()
	defer orch.mu.Unlock()
	run, ok := orch.runs[id]
	return run, ok
}

// ApproveChatRun 对运行最近一次待审批动作回填决定（operator 记入审计）。
func (s *Service) ApproveChatRun(id string, approved bool, operator string) error {
	run, ok := s.GetChatRun(id)
	if !ok {
		return fmt.Errorf("运行不存在或已结束")
	}
	run.orch.mu.Lock()
	pending := run.pending
	run.orch.mu.Unlock()
	if pending == nil {
		return fmt.Errorf("当前没有等待审批的操作")
	}
	run.lastOperator = operator
	run.Approve(approved)
	return nil
}

// TerminalSessions 返回 AI 可见的活跃终端会话（目标选择器数据源）。
func (s *Service) TerminalSessions() ([]remote.LiveTerminal, error) {
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	if orch == nil || orch.deps.Remote == nil {
		return nil, fmt.Errorf("终端 AI 助手未装配")
	}
	live := orch.deps.Remote.LiveTerminals()
	sort.Slice(live, func(i, j int) bool { return live[i].SessionID < live[j].SessionID })
	return live, nil
}

// DesktopSessionInfo 是 AI 可见的 VNC 桌面会话条目。
type DesktopSessionInfo struct {
	// SessionID 远程桌面审计会话主键。
	SessionID uint   `json:"sessionId"`
	AgentID   string `json:"agentId"`
	Username  string `json:"username"`
	Operator  string `json:"operator"`
}

// HasDesktopSessions 判断是否有活跃的 native VNC 会话。
func (s *Service) HasDesktopSessions() bool {
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	return orch != nil && orch.deps.Remote != nil && orch.deps.Remote.HasVNCSessions()
}

// DesktopSessions 返回活跃 native VNC 桌面会话（含 AI 句柄校验）。
func (s *Service) DesktopSessions() []DesktopSessionInfo {
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	if orch == nil || orch.deps.Remote == nil {
		return nil
	}
	rows, err := orch.deps.Remote.VNCSessionMeta()
	if err != nil {
		return nil
	}
	out := make([]DesktopSessionInfo, 0, len(rows))
	for _, r := range rows {
		if _, ok := orch.deps.Remote.VNCSessionByID(r.ID); ok {
			out = append(out, DesktopSessionInfo{
				SessionID: r.ID, AgentID: r.AgentID, Username: r.Username, Operator: r.Operator,
			})
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// 辅助
// ---------------------------------------------------------------------------

func gateMode(agentMode bool) gate.Mode {
	if agentMode {
		return gate.ModeAgent
	}
	return gate.ModeAsk
}

func autoUpToLevel(v string) risk.Level {
	switch v {
	case "medium":
		return risk.Medium
	case "high", AutoUpToGod:
		return risk.High
	}
	return risk.Low
}

func newRunID() string {
	return "run_" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

// systemPrompt 构建终端助手的系统提示词；godMode 为真时追加上帝模式提示，
// 提醒模型命令会直接执行、破坏性操作前先确认目标与后果。
func systemPrompt(kind string, redact, godMode bool) string {
	var b strings.Builder
	b.WriteString("你是运维平台内嵌的终端 AI 助手，帮助运维人员排查和处理当前打开会话里的服务器或桌面问题。")
	b.WriteString("回答用简体中文，简洁直接，给出可执行的命令时说明其作用。")
	if kind == "ssh" {
		b.WriteString("你可以读取终端可见内容；代理模式下可以在用户的终端里执行命令——执行前先用 terminal_read 看清当前状态。")
		b.WriteString("优先使用 host_resources 查看平台已采集的监控指标，而不是在目标机上重复执行采集命令。")
		b.WriteString("排障时优先调用内置的只读探测工具收集事实（sys_overview 总览、list_processes 进程、list_ports 端口、list_disks 磁盘、list_network 网络、list_services 服务、dir_usage 目录体积、read_file 读文件、search_logs 搜日志），")
		b.WriteString("不要为这些目的直接用 terminal_exec 拼命令；terminal_exec 只用于探测工具覆盖不到的查询。")
		b.WriteString("清理临时文件、截断日志、写文件、删文件、压缩归档、杀进程等变更操作有对应的专用工具（clean_temp / truncate_log / write_file / delete_path / compress_dir / kill_process 等），")
		b.WriteString("它们会按风险等级请求用户确认；执行前先说明你打算做什么。")
	} else {
		b.WriteString("你可以通过截图查看远程桌面的当前画面；代理模式下可以执行点击、输入等桌面操作。")
	}
	if godMode {
		b.WriteString("当前已开启上帝模式：工具调用会直接执行，不再弹出人工确认；执行删除、覆盖、重启等破坏性操作前务必确认目标与后果，避免误操作。")
	}
	if redact {
		b.WriteString("输出中不要复述任何密码、密钥或令牌的明文。")
	}
	return b.String()
}
