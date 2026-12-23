package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/capture"
	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/shellkind"
	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/internal/monitor"
	"github.com/company/monitor-webserver/internal/remote"
)

// measurementFor 把指标类目映射到 Telegraf measurement（在平台白名单内）。
func measurementFor(category string) string {
	switch category {
	case "CPU":
		return "cpu"
	case "内存":
		return "mem"
	case "磁盘":
		return "disk"
	case "负载":
		return "system"
	}
	return "cpu"
}

// maxExecOutput 是单条命令捕获输出的上限（同 Motty 默认 64 KiB）。
const maxExecOutput = 64 << 10

// chatHandlers 持有工具处理所需的运行期上下文。
type chatHandlers struct {
	orch      *chatOrchestrator
	run       *ChatRun
	sessionID uint
}

// registerTerminalTools 挂载 SSH 终端会话的工具。
func registerTerminalTools(registry *tools.Registry, h *chatHandlers, live remote.LiveTerminal) {
	registry.Register(tools.Spec{
		Name: tools.NameListSessions, Kind: tools.KindRead,
		Description: "List the AI-accessible SSH terminal sessions (id, agentId, username, operator).",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		liveList := h.orch.deps.Remote.LiveTerminals()
		rows := make([]map[string]any, 0, len(liveList))
		for _, t := range liveList {
			rows = append(rows, map[string]any{
				"id": t.Key(), "agentId": t.AgentID, "username": t.Username, "operator": t.Operator,
			})
		}
		out, _ := json.Marshal(map[string]any{"sessions": rows})
		return string(out), nil, nil
	})

	registry.Register(tools.Spec{
		Name: tools.NameTerminalRead, Kind: tools.KindRead,
		Description: "Read recent text from this SSH terminal session without changing anything.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"lines":{"type":"integer","minimum":1,"maximum":500,"default":60},` +
			`"scope":{"type":"string","enum":["screen","scrollback"],"default":"screen"}` +
			`},"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		lines := tools.ArgInt(args, "lines", 60)
		scope := tools.Arg(args, "scope")
		text := live.ScreenText(lines, scope)
		if strings.TrimSpace(text) == "" {
			return "（终端暂无可见输出）", nil, nil
		}
		return text, nil, nil
	})

	registry.Register(tools.Spec{
		Name: tools.NameTerminalExec, Kind: tools.KindExec,
		Description: "Run one command in this SSH terminal session; the user sees it run. Returns output and exit status.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"command":{"type":"string","minLength":1,"maxLength":8192},` +
			`"timeout_seconds":{"type":"integer","minimum":1,"maximum":600,"default":60}` +
			`},"required":["command"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		command := tools.Arg(args, "command")
		timeout := tools.ArgInt(args, "timeout_seconds", 60)
		if timeout < 1 {
			timeout = 60
		}
		if timeout > 600 {
			timeout = 600
		}
		return h.terminalExec(ctx, live, command, timeout)
	})

	registry.Register(tools.Spec{
		Name: tools.NameTerminalSend, Kind: tools.KindExec,
		Description: "Send raw input (e.g. Ctrl-C \"\\u0003\" or Enter) to this SSH terminal and return at once.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"data":{"type":"string","maxLength":8192},` +
			`"enter":{"type":"boolean","default":false}` +
			`},"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		data := tools.Arg(args, "data")
		payload := []byte(data)
		if tools.ArgBool(args, "enter") {
			payload = append(payload, '\r')
		}
		if len(payload) == 0 {
			return "未发送任何输入", nil, fmt.Errorf("data 与 enter 至少要有一个")
		}
		if err := live.WriteInput(payload); err != nil {
			return "", nil, err
		}
		return "已发送输入到终端。", nil, nil
	})

	registry.Register(tools.Spec{
		Name: tools.NameHostResources, Kind: tools.KindRead,
		Description: "Read recent CPU/memory metrics of a monitored server from the platform time-series database.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"agentId":{"type":"string","description":"Server (agent) id; defaults to this terminal's host."},` +
			`"minutes":{"type":"integer","minimum":1,"maximum":1440,"default":30}` +
			`},"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		agentID := tools.Arg(args, "agentId")
		if agentID == "" {
			agentID = live.AgentID
		}
		minutes := tools.ArgInt(args, "minutes", 30)
		return h.hostResources(agentID, minutes)
	})

	// 目标机探测 / 运维工具（移植自 OpsMini）：预组装命令、结构化参数，
	// 只读类免确认——排障时优先用它们收集事实，而不是直接 terminal_exec。
	registerProbeTools(registry, h, live)
}

// registerDesktopTools 挂载 VNC 桌面会话的工具。
func registerDesktopTools(registry *tools.Registry, h *chatHandlers) {
	registry.Register(tools.Spec{
		Name: tools.NameListSessions, Kind: tools.KindRead,
		Description: "List the AI-accessible desktop sessions.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		out, _ := json.Marshal(map[string]any{"sessions": []map[string]any{{
			"id": fmt.Sprintf("vnc:%d", h.sessionID),
		}}})
		return string(out), nil, nil
	})

	registry.Register(tools.Spec{
		Name: tools.NameDesktopScreenshot, Kind: tools.KindRead,
		Description: "Take a screenshot of this remote desktop and look at it. Returns the image attached to this result.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		if h.orch.deps.DesktopScreenshot == nil {
			return "", nil, fmt.Errorf("该会话不支持截图（仅原生 VNC 支持）")
		}
		png, w, height, err := h.orch.deps.DesktopScreenshot(h.sessionID)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("截图成功（%dx%d），图像已附在本结果中。", w, height),
			[]llm.Image{{MediaType: llm.ImagePNG, Data: png}}, nil
	})

	registry.Register(tools.Spec{
		Name: tools.NameDesktopAct, Kind: tools.KindExec,
		Description: "Perform one input action on this remote desktop: click/double_click/right_click/move (x,y), type (text) or key (key name).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"action":{"type":"string","enum":["click","double_click","right_click","move","type","key"]},` +
			`"x":{"type":"integer"},"y":{"type":"integer"},` +
			`"text":{"type":"string"},"key":{"type":"string"}` +
			`},"required":["action"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if h.orch.deps.DesktopAct == nil {
			return "", nil, fmt.Errorf("该会话不支持桌面操作（仅原生 VNC 支持）")
		}
		action := tools.Arg(args, "action")
		x := tools.ArgInt(args, "x", 0)
		y := tools.ArgInt(args, "y", 0)
		if err := h.orch.deps.DesktopAct(h.sessionID, action, tools.Arg(args, "text"), tools.Arg(args, "key"), x, y); err != nil {
			return "", nil, err
		}
		return "已执行桌面操作：" + action, nil, nil
	})
}

// terminalExec 用 capture 包在可见终端里执行一条命令：包装命令 → 探针捕获输出
// 与退出码 → 超时中止。语义与 Motty 的 terminal_exec 工具一致。
func (h *chatHandlers) terminalExec(ctx context.Context, live remote.LiveTerminal, command string, timeoutSeconds int) (string, []llm.Image, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", nil, fmt.Errorf("命令不能为空")
	}
	term := h.orch.deps.Remote.TerminalOf(live.SessionID)
	if term == nil {
		return "", nil, fmt.Errorf("终端会话已断开")
	}
	kind := term.ShellKind()
	nonce := ""
	consolePrompt := ""
	if kind == shellkind.Console {
		consolePrompt = consolePromptOf(term.ScreenText(5, "screen"))
		if consolePrompt == "" {
			return "", nil, fmt.Errorf("无法识别设备提示符，暂不支持在该会话执行命令")
		}
	} else {
		nonce = capture.NewNonce()
	}
	wrapped, err := capture.WrapFor(kind, command, nonce)
	if err != nil {
		return "", nil, fmt.Errorf("该会话的 shell 类型（%s）不支持命令包装： %w", kind, err)
	}
	tap := capture.NewTap(nonce, maxExecOutput)
	if kind == shellkind.Console {
		tap = capture.NewConsoleTap(maxExecOutput)
	}
	tap.SetEcho(wrapped)
	// PowerShell 的行编辑器会等待光标位置应答，扣住输出会卡住它；设备控制台
	// 没有 shell 语法。这两类让用户看到 shell 原样回显（同 Motty）。
	if kind != shellkind.PowerShell && kind != shellkind.Console {
		tap.SetDisplay(capture.DisplayCommandFor(kind, command))
	}
	if !term.AttachTap(tap) {
		return "", nil, fmt.Errorf("该终端已有 AI 命令在执行，请稍后再试")
	}
	defer func() {
		if leftover := term.DetachTap(tap); len(leftover) > 0 {
			term.WriteScrollback(leftover)
		}
	}()

	if err := live.WriteInput(wrapped); err != nil {
		return "", nil, err
	}

	// 等待完成标记（设备控制台由 FinishConsole 按提示符收尾）。
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	for {
		if ctx.Err() != nil {
			return "错误：执行被取消", nil, nil
		}
		result := tap.Result()
		if result.Done {
			var b strings.Builder
			fmt.Fprintf(&b, "命令已执行（退出码 %d）：\n%s", result.ExitCode, result.Output)
			if result.Truncated {
				b.WriteString("\n[... 输出过长已截断 ...]")
			}
			return b.String(), nil, nil
		}
		if kind == shellkind.Console && consoleReturned(term, consolePrompt) {
			tap.FinishConsole(consolePrompt, -1)
			result := tap.Result()
			return fmt.Sprintf("命令已发送到设备控制台（无退出码）：\n%s", result.Output), nil, nil
		}
		if time.Now().After(deadline) {
			return fmt.Sprintf("错误：命令在 %d 秒内未完成，已停止等待（命令可能仍在终端里运行）。", timeoutSeconds), nil, nil
		}
		sleep := 150 * time.Millisecond
		select {
		case <-ctx.Done():
			return "错误：执行被取消", nil, nil
		case <-time.After(sleep):
		}
	}
}

// consoleReturned 判断设备控制台是否回到提示符（末行以已知提示符开头）。
func consoleReturned(term *remote.Terminal, prompt string) bool {
	text := term.ScreenText(3, "screen")
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) == 0 {
		return false
	}
	last := strings.TrimSpace(lines[len(lines)-1])
	return prompt != "" && strings.HasPrefix(last, strings.TrimSpace(prompt))
}

// consolePromptOf 取屏幕末行作为设备提示符（同 Motty：提示符即完成信号）。
func consolePromptOf(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) == 0 {
		return ""
	}
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "" || len(last) > 128 {
		return ""
	}
	return last
}

// hostResources 查询平台时序库中该服务器近 N 分钟的 CPU / 内存 / 磁盘 / 负载指标。
func (h *chatHandlers) hostResources(agentID string, minutes int) (string, []llm.Image, error) {
	monitorSvc := h.orch.deps.Monitor
	if monitorSvc == nil {
		return "", nil, fmt.Errorf("监控查询服务不可用")
	}
	if minutes <= 0 {
		minutes = 30
	}
	start := fmt.Sprintf("-%dm", minutes)
	var b strings.Builder
	queries := []struct {
		name   string
		fields string
	}{
		// CPU 取 usage_idle 再换算成整机使用率（见 monitor.CPUUsagePoints）：Telegraf 的
		// cpu 插件不产出 usage_active，按它查会让每台在线主机的 CPU 都是「暂无数据」。
		{"CPU", "usage_idle"},
		{"内存", "used_percent"},
		{"磁盘", "used_percent"},
		{"负载", "load1,load5,load15"},
	}
	b.WriteString(fmt.Sprintf("服务器 %s 最近 %d 分钟指标（时间为本地时间）：\n", agentID, minutes))
	for _, q := range queries {
		points, err := monitorSvc.Metrics(monitor.MetricQuery{
			Measurement: measurementFor(q.name),
			AgentID:     agentID,
			Start:       start,
			Fields:      strings.Split(q.fields, ","),
			Window:      "1m",
			Aggregate:   "mean",
			Limit:       60,
		})
		if err != nil {
			// 查询出错与「没有数据」是两回事：混为一谈会让模型把时序库故障当成指标缺失。
			fmt.Fprintf(&b, "- %s：查询失败（%v）\n", q.name, err)
			continue
		}
		if q.name == "CPU" {
			points = monitor.CPUUsagePoints(points)
		}
		if len(points) == 0 {
			fmt.Fprintf(&b, "- %s：暂无数据\n", q.name)
			continue
		}
		// 只保留最近几个点，避免结果过长。
		latest := points
		if len(latest) > 6 {
			latest = latest[len(latest)-6:]
		}
		fmt.Fprintf(&b, "- %s：", q.name)
		for i, p := range latest {
			if i > 0 {
				b.WriteString("; ")
			}
			fmt.Fprintf(&b, "%s=%v(%s)", p.Field, p.Value, p.Time.Local().Format("15:04"))
		}
		b.WriteString("\n")
	}
	return b.String(), nil, nil
}
