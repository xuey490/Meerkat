package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/internal/monitor"
	"github.com/company/monitor-webserver/internal/remote"
)

// ---------------------------------------------------------------------------
// Motty 内置 MCP 工具移植（平台适配版）
//
// Motty 的桌面端工具（本地笔记 / 个人主机目录 / 窗口会话）在 Web 平台映射为：
//   - 主机目录 -> 纳管 Agent（list_hosts / host_query / host_edit 管理连接信息）
//   - 终端会话 -> 活跃 SSH 终端（ssh:N）或 Agent 命令通道（agent_id）
//   - 桌面会话 -> 活跃 native VNC 会话（vnc:N，截图/输入）
//   - 文件传输 -> 平台 SFTP/Agent 文件通道 + 受 mcp.transfer_roots 限制的本地目录
// ZMODEM（rzsz_*）依赖交互式终端原始字节流，Web 平台统一用 SFTP 工具替代，不提供。
// ---------------------------------------------------------------------------

// registerMottyTools 把 Motty 风格的主机/终端/SFTP/桌面/活动/笔记工具挂到平台工具注册表。
func registerMottyTools(registry *tools.Registry, orch *chatOrchestrator) {
	registerMCPNoteTools(registry, orch)

	// ---------------- 主机与会话 ----------------
	registry.Register(tools.Spec{
		Name: "list_hosts", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "列出纳管主机（受 MCP 主机授权范围约束）：稳定主机 id、主机名、地址、系统、在线状态与分组标签。",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		agents, err := mcpScopedAgents(ctx, orch)
		if err != nil {
			return "", nil, err
		}
		rows := make([]map[string]any, 0, len(agents))
		for _, a := range agents {
			rows = append(rows, map[string]any{
				"id": a.ID, "name": a.Hostname, "address": a.CurrentIP,
				"os": a.OS, "online_state": a.OnlineState,
				"group": a.Site, "role": a.Role, "environment": a.Environment,
			})
		}
		return mustJSON(map[string]any{"hosts": rows})
	})

	registry.Register(tools.Spec{
		Name: "list_sessions", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "列出活跃的 SSH 终端会话（ssh:<id>）与 native VNC 桌面会话（vnc:<id>），包含归属主机 agentId、操作人与登录用户。",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		rows, err := mcpListLiveSessions(ctx, orch)
		if err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"sessions": rows})
	})

	registry.Register(tools.Spec{
		Name: "host_query", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "查询纳管主机目录。action: hosts 分页列出主机；groups 列出站点/角色分组；read 按 host_id（agentId）返回单台主机及其远程连接配置（不含凭据明文）。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"action":{"type":"string","enum":["hosts","groups","read"]},` +
			`"id":{"type":"string","maxLength":256},` +
			`"query":{"type":"string","maxLength":256},` +
			`"offset":{"type":"integer","minimum":0},` +
			`"limit":{"type":"integer","minimum":1,"maximum":200}` +
			`},"required":["action"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		return mcpHostQuery(ctx, orch, args)
	})

	registry.Register(tools.Spec{
		Name: "host_edit", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "维护纳管主机的远程连接配置（连接信息）。action: create/update 需要 host_id（agentId）、protocol（ssh/rdp/vnc）、address（以及 user 等），secret 为空表示不修改已有凭据；delete 需要 host_id 与 protocol。主机本身由 Agent 自动注册，不支持在此增删主机或分组。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"action":{"type":"string","enum":["create","update","delete"]},` +
			`"host_id":{"type":"string","maxLength":128},` +
			`"protocol":{"type":"string","enum":["ssh","rdp","vnc"]},` +
			`"address":{"type":"string","maxLength":255},` +
			`"port":{"type":"integer","minimum":1,"maximum":65535},` +
			`"user":{"type":"string","maxLength":128},` +
			`"auth_type":{"type":"string","enum":["password","key"]},` +
			`"secret":{"type":"string","maxLength":16384},` +
			`"passphrase":{"type":"string","maxLength":1024},` +
			`"enabled":{"type":"boolean"},` +
			`"remark":{"type":"string","maxLength":255}` +
			`},"required":["action"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		return mcpHostEdit(ctx, orch, args)
	})

	registry.Register(tools.Spec{
		Name: "host_activity", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "查看通过对外 MCP 服务对某台主机（或全部主机）执行过的最近调用记录：时间、主机、工具、访问决策、是否拒绝、参数摘要与错误原因。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":128,"description":"纳管主机 id（agentId）或会话 id（ssh:N / vnc:N）；省略表示全部。"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":100,"default":20}` +
			`},"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		target := strings.TrimSpace(tools.Arg(args, "session"))
		if target != "" && !strings.HasPrefix(target, "ssh:") && !strings.HasPrefix(target, "vnc:") {
			if err := mcpRequireHostAllowed(ctx, target); err != nil {
				return "", nil, err
			}
		}
		limit := tools.ArgInt(args, "limit", 20)
		if limit < 1 || limit > 100 {
			limit = 20
		}
		rows, err := orch.svc.ListMCPActivity(target, limit)
		if err != nil {
			return "", nil, err
		}
		out := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			out = append(out, map[string]any{
				"time": row.CreatedAt.Format(time.RFC3339), "target": row.Target,
				"tool": row.Tool, "mode": row.Mode, "decision": row.Decision,
				"denied": row.Denied, "summary": row.Args, "error": row.ErrorText,
				"duration_ms": row.DurationMS, "session_id": row.SessionID,
			})
		}
		return mustJSON(map[string]any{"activity": out})
	})

	// ---------------- 终端会话 ----------------
	registry.Register(tools.Spec{
		Name: "terminal_read", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "读取活跃 SSH 终端会话的屏幕或回滚文本（不改变任何状态）。session 为 list_sessions 返回的 ssh:<id>；只有一个活跃会话时可省略。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"lines":{"type":"integer","minimum":1,"maximum":500,"default":60},` +
			`"scope":{"type":"string","enum":["screen","scrollback"],"default":"screen"}` +
			`},"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		live, err := resolveMCPLiveTerminal(orch, tools.Arg(args, "session"))
		if err != nil {
			return "", nil, err
		}
		if err := mcpRequireHostAllowed(ctx, live.AgentID); err != nil {
			return "", nil, err
		}
		lines := tools.ArgInt(args, "lines", 60)
		if lines < 1 || lines > 500 {
			lines = 60
		}
		scope := tools.Arg(args, "scope")
		if scope != "scrollback" {
			scope = "screen"
		}
		text := live.ScreenText(lines, scope)
		if strings.TrimSpace(text) == "" {
			return "（终端暂无可见输出）", nil, nil
		}
		return text, nil, nil
	})

	registry.Register(tools.Spec{
		Name: "terminal_exec", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "在目标主机执行一条非交互命令。传 agent_id（或 session 为主机 id）走主机命令通道（SSH 优先，无 SSH 配置时降级 Agent 本机 exec）；传 session=ssh:<id> 则注入对应用户可见的 SSH 终端。返回输出、退出码与 output_id（可用 tool_output_read 分页读取）。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"command":{"type":"string","minLength":1,"maxLength":8192},` +
			`"timeout_seconds":{"type":"integer","minimum":1,"maximum":600,"default":60}` +
			`},"required":["command"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return tools.Arg(args, "command") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		return mcpTerminalExec(ctx, orch, args)
	})

	registry.Register(tools.Spec{
		Name: "terminal_send", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "向活跃 SSH 终端会话写入原始输入并立即返回（例如 Ctrl-C 为 \"\\u0003\"，回车用 enter=true）。session 为 ssh:<id>。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"data":{"type":"string","maxLength":8192},` +
			`"enter":{"type":"boolean","default":false}` +
			`},"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return tools.Arg(args, "data") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		live, err := resolveMCPLiveTerminal(orch, tools.Arg(args, "session"))
		if err != nil {
			return "", nil, err
		}
		if err := mcpRequireHostAllowed(ctx, live.AgentID); err != nil {
			return "", nil, err
		}
		payload := []byte(tools.Arg(args, "data"))
		if tools.ArgBool(args, "enter") {
			payload = append(payload, '\r')
		}
		if len(payload) == 0 {
			return "", nil, errors.New("data 与 enter 至少要有一个")
		}
		if err := live.WriteInput(payload); err != nil {
			return "", nil, err
		}
		return "已发送输入到终端。", nil, nil
	})

	registry.Register(tools.Spec{
		Name: "terminal_start", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "在目标主机异步启动一条非交互命令并立即返回 job_id；用 terminal_poll 读取输出与状态，terminal_stop 标记取消。命令通过主机命令通道执行（SSH 或 Agent 本机 exec），输出在命令结束后写入作业缓冲。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256,"description":"主机 id（agentId）或 ssh:<id> / agent_id。"},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"command":{"type":"string","minLength":1,"maxLength":8192}` +
			`},"required":["command"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return tools.Arg(args, "command") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		remoteSvc, err := mcpRemote(orch)
		if err != nil {
			return "", nil, err
		}
		agentID, err := resolveMCPTargetAgent(ctx, orch, args)
		if err != nil {
			return "", nil, err
		}
		command := strings.TrimSpace(tools.Arg(args, "command"))
		if command == "" {
			return "", nil, errors.New("command 不能为空")
		}
		job := orch.svc.startMCPJob(remoteSvc, agentID, command)
		return mustJSON(map[string]any{"job_id": job.ID, "state": job.status, "agent_id": agentID})
	})

	registry.Register(tools.Spec{
		Name: "terminal_poll", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "读取 terminal_start 作业自 offset 起的输出与状态（running / completed / failed / cancelled），返回 next_offset、exit_code 等字段。已完成作业保留 10 分钟。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"job_id":{"type":"string","minLength":1,"maxLength":128},` +
			`"offset":{"type":"integer","minimum":0,"default":0},` +
			`"max_bytes":{"type":"integer","minimum":4,"maximum":65536,"default":65536}` +
			`},"required":["job_id"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		id := strings.TrimSpace(tools.Arg(args, "job_id"))
		if id == "" {
			return "", nil, errors.New("job_id 不能为空")
		}
		orch.svc.mcpToolMu.Lock()
		job, ok := orch.svc.mcpJobs[id]
		orch.svc.cleanupMCPJobsLocked(time.Now())
		orch.svc.mcpToolMu.Unlock()
		if !ok {
			return "", nil, fmt.Errorf("作业不存在或已过期: %s", id)
		}
		if err := mcpRequireHostAllowed(ctx, job.AgentID); err != nil {
			return "", nil, err
		}
		snap := mcpJobSnapshot(job, tools.ArgInt(args, "offset", 0), tools.ArgInt(args, "max_bytes", 65536))
		return mustJSON(snap)
	})

	registry.Register(tools.Spec{
		Name: "terminal_stop", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "把运行中的 terminal_start 作业标记为已取消并返回状态。受限于远程命令通道，已发出的命令可能仍在目标机继续运行。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"job_id":{"type":"string","minLength":1,"maxLength":128}` +
			`},"required":["job_id"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return "terminal_stop " + tools.Arg(args, "job_id") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		id := strings.TrimSpace(tools.Arg(args, "job_id"))
		if id == "" {
			return "", nil, errors.New("job_id 不能为空")
		}
		orch.svc.mcpToolMu.Lock()
		existing, exists := orch.svc.mcpJobs[id]
		orch.svc.mcpToolMu.Unlock()
		if !exists {
			return "", nil, fmt.Errorf("作业不存在或已过期: %s", id)
		}
		if err := mcpRequireHostAllowed(ctx, existing.AgentID); err != nil {
			return "", nil, err
		}
		job, ok := orch.svc.stopMCPJob(id)
		if !ok {
			return "", nil, fmt.Errorf("作业不存在或已过期: %s", id)
		}
		return mustJSON(mcpJobSnapshot(job, 0, 0))
	})

	registry.Register(tools.Spec{
		Name: "tool_output_read", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "按字节区间读取 terminal_exec 返回的 output_id 对应保留输出（不重复执行命令）。输出保留 10 分钟。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"output_id":{"type":"string","minLength":1,"maxLength":128},` +
			`"offset":{"type":"integer","minimum":0},` +
			`"max_bytes":{"type":"integer","minimum":4,"maximum":65536,"default":65536}` +
			`},"required":["output_id","offset"],"additionalProperties":false}`),
	}, func(_ context.Context, args json.RawMessage) (string, []llm.Image, error) {
		id := strings.TrimSpace(tools.Arg(args, "output_id"))
		data, next, total, ok := orch.svc.readMCPOutput(id, tools.ArgInt(args, "offset", 0), tools.ArgInt(args, "max_bytes", 65536))
		if !ok {
			return "", nil, fmt.Errorf("输出不存在或已过期: %s", id)
		}
		return mustJSON(map[string]any{
			"output_id": id, "offset": tools.ArgInt(args, "offset", 0), "next_offset": next,
			"total_bytes": total, "output": string(data),
		})
	})

	registry.Register(tools.Spec{
		Name: "terminal_exec_many", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "在多台纳管主机（2-8 台，agentId 或 ssh:<id>）并行执行同一条非交互命令，返回每台主机的输出与退出码（带 output_id）。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"sessions":{"type":"array","minItems":2,"maxItems":8,"uniqueItems":true,"items":{"type":"string","minLength":1,"maxLength":256}},` +
			`"command":{"type":"string","minLength":1,"maxLength":8192},` +
			`"timeout_seconds":{"type":"integer","minimum":1,"maximum":600,"default":60}` +
			`},"required":["sessions","command"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return tools.Arg(args, "command") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		return mcpTerminalExecMany(ctx, orch, args)
	})

	// ---------------- SFTP / 文件 ----------------
	registerMCPSFTPTools(registry, orch)

	// ---------------- 桌面会话 ----------------
	registerMCPDesktopTools(registry, orch)
}

// mcpRemote 取远程运维服务并校验已装配。
func mcpRemote(orch *chatOrchestrator) (*remote.Service, error) {
	if orch == nil || orch.deps.Remote == nil {
		return nil, errors.New("远程运维服务不可用")
	}
	return orch.deps.Remote, nil
}

// mcpScopedAgents 返回当前上下文授权范围内的纳管 Agent 列表。
func mcpScopedAgents(ctx context.Context, orch *chatOrchestrator) ([]monitor.Agent, error) {
	if orch == nil || orch.deps.Monitor == nil {
		return nil, errors.New("监控查询服务不可用")
	}
	page, err := orch.deps.Monitor.Agents(1, 500, "", "")
	if err != nil {
		return nil, err
	}
	scope, scoped := mcpHostScopeFromContext(ctx)
	out := make([]monitor.Agent, 0, len(page.List))
	for _, a := range page.List {
		if scoped && !scope.Allows(a.ID) {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

// parseSessionID 解析形如 "<prefix><数字>" 的会话标识。
func parseSessionID(value, prefix string) (uint, bool) {
	if !strings.HasPrefix(value, prefix) {
		return 0, false
	}
	raw := strings.TrimPrefix(value, prefix)
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}

// resolveMCPAgentOrSession 把主机 id 或 ssh:N / vnc:N 解析为纳管主机 agentId，并校验授权范围。
func resolveMCPAgentOrSession(ctx context.Context, orch *chatOrchestrator, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("目标主机不能为空")
	}
	remoteSvc, err := mcpRemote(orch)
	if err != nil {
		return "", err
	}
	if id, ok := parseSessionID(value, "ssh:"); ok {
		live, found := remoteSvc.LiveTerminalByID(id)
		if !found {
			return "", fmt.Errorf("SSH 会话不存在或已断开: %s", value)
		}
		if err := mcpRequireHostAllowed(ctx, live.AgentID); err != nil {
			return "", err
		}
		return live.AgentID, nil
	}
	if id, ok := parseSessionID(value, "vnc:"); ok {
		agentID := remoteSvc.VNCAgentID(id)
		if agentID == "" {
			return "", fmt.Errorf("VNC 会话不存在: %s", value)
		}
		if err := mcpRequireHostAllowed(ctx, agentID); err != nil {
			return "", err
		}
		return agentID, nil
	}
	if err := mcpRequireHostAllowed(ctx, value); err != nil {
		return "", err
	}
	return value, nil
}

// resolveMCPTargetAgent 从 agent_id / agentId / host_id / session 参数解析主机 agentId。
func resolveMCPTargetAgent(ctx context.Context, orch *chatOrchestrator, args json.RawMessage) (string, error) {
	for _, key := range []string{"agent_id", "agentId", "host_id", "session"} {
		if v := strings.TrimSpace(tools.Arg(args, key)); v != "" {
			return resolveMCPAgentOrSession(ctx, orch, v)
		}
	}
	return "", errors.New("需要指定 agent_id（或 host_id / session）")
}

// resolveMCPLiveTerminal 解析活跃 SSH 终端会话；session 为空且仅有一个会话时取该会话。
func resolveMCPLiveTerminal(orch *chatOrchestrator, session string) (remote.LiveTerminal, error) {
	remoteSvc, err := mcpRemote(orch)
	if err != nil {
		return remote.LiveTerminal{}, err
	}
	session = strings.TrimSpace(session)
	if session == "" {
		items := remoteSvc.LiveTerminals()
		if len(items) == 0 {
			return remote.LiveTerminal{}, errors.New("当前没有活跃的 SSH 终端会话")
		}
		if len(items) > 1 {
			return remote.LiveTerminal{}, errors.New("存在多个活跃 SSH 会话，请用 session 指定 ssh:<id>")
		}
		return items[0], nil
	}
	id, ok := parseSessionID(session, "ssh:")
	if !ok {
		return remote.LiveTerminal{}, fmt.Errorf("session 必须是 ssh:<id> 形式: %s", session)
	}
	live, found := remoteSvc.LiveTerminalByID(id)
	if !found {
		return remote.LiveTerminal{}, fmt.Errorf("SSH 会话不存在或已断开: %s", session)
	}
	return live, nil
}

// mcpListLiveSessions 汇总活跃 SSH 与 VNC 会话（按授权范围过滤）。
func mcpListLiveSessions(ctx context.Context, orch *chatOrchestrator) ([]map[string]any, error) {
	remoteSvc, err := mcpRemote(orch)
	if err != nil {
		return nil, err
	}
	scope, scoped := mcpHostScopeFromContext(ctx)
	rows := []map[string]any{}
	for _, live := range remoteSvc.LiveTerminals() {
		if scoped && !scope.Allows(live.AgentID) {
			continue
		}
		rows = append(rows, map[string]any{
			"id": live.Key(), "kind": "ssh", "agent_id": live.AgentID,
			"username": live.Username, "operator": live.Operator, "state": "active",
		})
	}
	if metas, err := remoteSvc.VNCSessionMeta(); err == nil {
		for _, meta := range metas {
			if _, ok := remoteSvc.VNCSessionByID(meta.ID); !ok {
				continue
			}
			if scoped && !scope.Allows(meta.AgentID) {
				continue
			}
			rows = append(rows, map[string]any{
				"id": fmt.Sprintf("vnc:%d", meta.ID), "kind": "vnc", "agent_id": meta.AgentID,
				"username": meta.Username, "operator": meta.Operator, "state": "active",
			})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return fmt.Sprint(rows[i]["id"]) < fmt.Sprint(rows[j]["id"]) })
	return rows, nil
}

// mcpAgentByID 在全部纳管主机中查找指定 agentId。
func mcpAgentByID(orch *chatOrchestrator, agentID string) (*monitor.Agent, bool) {
	if orch == nil || orch.deps.Monitor == nil {
		return nil, false
	}
	page, err := orch.deps.Monitor.Agents(1, 500, "", "")
	if err != nil {
		return nil, false
	}
	for i := range page.List {
		if page.List[i].ID == agentID {
			return &page.List[i], true
		}
	}
	return nil, false
}

// mcpHostQuery 实现 host_query。
func mcpHostQuery(ctx context.Context, orch *chatOrchestrator, args json.RawMessage) (string, []llm.Image, error) {
	action := tools.Arg(args, "action")
	switch action {
	case "hosts":
		agents, err := mcpScopedAgents(ctx, orch)
		if err != nil {
			return "", nil, err
		}
		query := strings.ToLower(strings.TrimSpace(tools.Arg(args, "query")))
		filtered := make([]monitor.Agent, 0, len(agents))
		for _, a := range agents {
			if query == "" || strings.Contains(strings.ToLower(a.ID), query) ||
				strings.Contains(strings.ToLower(a.Hostname), query) ||
				strings.Contains(strings.ToLower(a.CurrentIP), query) ||
				strings.Contains(strings.ToLower(a.Site), query) ||
				strings.Contains(strings.ToLower(a.Role), query) {
				filtered = append(filtered, a)
			}
		}
		offset := tools.ArgInt(args, "offset", 0)
		if offset < 0 {
			offset = 0
		}
		limit := tools.ArgInt(args, "limit", 50)
		if limit <= 0 || limit > 200 {
			limit = 50
		}
		total := len(filtered)
		if offset > total {
			offset = total
		}
		end := offset + limit
		if end > total {
			end = total
		}
		rows := make([]map[string]any, 0, end-offset)
		for _, a := range filtered[offset:end] {
			rows = append(rows, map[string]any{
				"id": a.ID, "protocol": "agent", "name": a.Hostname, "address": a.CurrentIP,
				"os": a.OS, "online_state": a.OnlineState, "group": a.Site,
				"environment": a.Environment, "role": a.Role,
			})
		}
		var next any
		if end < total {
			next = end
		}
		return mustJSON(map[string]any{"hosts": rows, "total": total, "next_offset": next})
	case "groups":
		agents, err := mcpScopedAgents(ctx, orch)
		if err != nil {
			return "", nil, err
		}
		set := map[string]bool{}
		for _, a := range agents {
			parts := []string{}
			if strings.TrimSpace(a.Site) != "" {
				parts = append(parts, a.Site)
			}
			if strings.TrimSpace(a.Role) != "" {
				parts = append(parts, a.Role)
			}
			if len(parts) > 0 {
				set[strings.Join(parts, "/")] = true
			}
		}
		groups := make([]string, 0, len(set))
		for g := range set {
			groups = append(groups, g)
		}
		sort.Strings(groups)
		return mustJSON(map[string]any{"groups": groups})
	case "read":
		id := strings.TrimSpace(tools.Arg(args, "id"))
		if id == "" {
			return "", nil, errors.New("read 需要 id")
		}
		if err := mcpRequireHostAllowed(ctx, id); err != nil {
			return "", nil, err
		}
		agent, ok := mcpAgentByID(orch, id)
		if !ok {
			return "", nil, fmt.Errorf("主机不存在: %s", id)
		}
		out := map[string]any{
			"id": agent.ID, "name": agent.Hostname, "address": agent.CurrentIP,
			"os": agent.OS, "os_version": agent.OSVersion, "architecture": agent.Architecture,
			"online_state": agent.OnlineState, "site": agent.Site, "role": agent.Role,
			"environment": agent.Environment,
		}
		if remoteSvc, err := mcpRemote(orch); err == nil {
			endpoints := []map[string]any{}
			for _, protocol := range []string{"ssh", "rdp", "vnc"} {
				if view, err := remoteSvc.Endpoint(agent.ID, protocol); err == nil && view != nil {
					endpoints = append(endpoints, map[string]any{
						"protocol": view.Protocol, "host": view.Host, "port": view.Port,
						"username": view.Username, "auth_type": view.AuthType,
						"has_secret": view.HasSecret, "enabled": view.Enabled, "remark": view.Remark,
					})
				}
			}
			out["endpoints"] = endpoints
		}
		return mustJSON(out)
	default:
		return "", nil, fmt.Errorf("未知 host_query action: %s", action)
	}
}

// mcpHostEdit 实现 host_edit（维护纳管主机的远程连接配置）。
func mcpHostEdit(ctx context.Context, orch *chatOrchestrator, args json.RawMessage) (string, []llm.Image, error) {
	remoteSvc, err := mcpRemote(orch)
	if err != nil {
		return "", nil, err
	}
	action := tools.Arg(args, "action")
	hostID := strings.TrimSpace(tools.Arg(args, "host_id"))
	if hostID == "" {
		return "", nil, errors.New("需要 host_id（纳管主机 agentId）")
	}
	if err := mcpRequireHostAllowed(ctx, hostID); err != nil {
		return "", nil, err
	}
	if _, ok := mcpAgentByID(orch, hostID); !ok {
		return "", nil, fmt.Errorf("主机不存在: %s", hostID)
	}
	protocol := strings.ToLower(strings.TrimSpace(tools.Arg(args, "protocol")))
	switch action {
	case "create", "update":
		if protocol == "" {
			return "", nil, errors.New(action + " 需要 protocol（ssh/rdp/vnc）")
		}
		form := remote.EndpointForm{
			Protocol:   protocol,
			Host:       tools.Arg(args, "address"),
			Port:       tools.ArgInt(args, "port", 0),
			Username:   tools.Arg(args, "user"),
			AuthType:   tools.Arg(args, "auth_type"),
			Secret:     tools.Arg(args, "secret"),
			Passphrase: tools.Arg(args, "passphrase"),
			Enabled:    true,
			Remark:     tools.Arg(args, "remark"),
		}
		if tools.HasJSONKey(args, "enabled") {
			form.Enabled = tools.ArgBool(args, "enabled")
		}
		if action == "update" {
			if existing, err := remoteSvc.Endpoint(hostID, protocol); err == nil && existing != nil {
				if form.Host == "" {
					form.Host = existing.Host
				}
				if form.Port <= 0 {
					form.Port = existing.Port
				}
				if form.Username == "" {
					form.Username = existing.Username
				}
				if form.AuthType == "" {
					form.AuthType = existing.AuthType
				}
				if !tools.HasJSONKey(args, "enabled") {
					form.Enabled = existing.Enabled
				}
				if form.Remark == "" {
					form.Remark = existing.Remark
				}
			}
		}
		if err := remoteSvc.SaveEndpoint(hostID, form, 0); err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"host_id": hostID, "protocol": protocol, "action": action, "ok": true})
	case "delete":
		if protocol == "" {
			return "", nil, errors.New("delete 需要 protocol（ssh/rdp/vnc）")
		}
		if err := remoteSvc.DeleteEndpoint(hostID, protocol); err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"host_id": hostID, "protocol": protocol, "deleted": true})
	default:
		return "", nil, errors.New("host_edit 仅支持 create / update / delete（主机自动注册，不支持分组编辑）")
	}
}

// formatExecOutput 格式化命令输出与退出码，并把输出存入保留输出表返回 output_id。
func (s *Service) formatExecOutput(output string, exitCode int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "命令已执行（退出码 %d）：\n%s", exitCode, output)
	if outID := s.storeMCPOutput([]byte(output)); outID != "" {
		fmt.Fprintf(&b, "\n\n[output_id: %s, bytes: %d; 可用 tool_output_read 分页读取]", outID, len(output))
	}
	return b.String()
}

// mcpTerminalExec 实现 terminal_exec。
func mcpTerminalExec(ctx context.Context, orch *chatOrchestrator, args json.RawMessage) (string, []llm.Image, error) {
	remoteSvc, err := mcpRemote(orch)
	if err != nil {
		return "", nil, err
	}
	command := strings.TrimSpace(tools.Arg(args, "command"))
	if command == "" {
		return "", nil, errors.New("command 不能为空")
	}
	timeout := tools.ArgInt(args, "timeout_seconds", 60)
	if timeout < 1 || timeout > 600 {
		timeout = 60
	}
	agentID := strings.TrimSpace(tools.Arg(args, "agent_id"))
	session := strings.TrimSpace(tools.Arg(args, "session"))
	if agentID == "" && session != "" && !strings.HasPrefix(session, "ssh:") {
		agentID = session
	}
	if agentID != "" {
		resolved, err := resolveMCPAgentOrSession(ctx, orch, agentID)
		if err != nil {
			return "", nil, err
		}
		out, code, runErr := remoteSvc.RunCommandWithExit(resolved, command, time.Duration(timeout)*time.Second)
		if runErr != nil {
			return "", nil, runErr
		}
		return orch.svc.formatExecOutput(out, code), nil, nil
	}
	live, err := resolveMCPLiveTerminal(orch, session)
	if err != nil {
		return "", nil, err
	}
	if err := mcpRequireHostAllowed(ctx, live.AgentID); err != nil {
		return "", nil, err
	}
	h := &chatHandlers{orch: orch}
	result, images, err := h.terminalExec(ctx, live, command, timeout)
	if err != nil {
		return "", nil, err
	}
	if outID := orch.svc.storeMCPOutput([]byte(result)); outID != "" {
		result += fmt.Sprintf("\n\n[output_id: %s, bytes: %d]", outID, len(result))
	}
	return result, images, nil
}

// mcpTerminalExecMany 实现 terminal_exec_many。
func mcpTerminalExecMany(ctx context.Context, orch *chatOrchestrator, args json.RawMessage) (string, []llm.Image, error) {
	remoteSvc, err := mcpRemote(orch)
	if err != nil {
		return "", nil, err
	}
	command := strings.TrimSpace(tools.Arg(args, "command"))
	if command == "" {
		return "", nil, errors.New("command 不能为空")
	}
	targets := tools.ArgStringSlice(args, "sessions")
	if len(targets) < 2 || len(targets) > 8 {
		return "", nil, errors.New("sessions 需要 2-8 项")
	}
	timeout := tools.ArgInt(args, "timeout_seconds", 60)
	if timeout < 1 || timeout > 600 {
		timeout = 60
	}
	seen := map[string]bool{}
	type targetResult struct {
		Source   string `json:"source"`
		AgentID  string `json:"agent_id,omitempty"`
		ExitCode int    `json:"exit_code"`
		Output   string `json:"output"`
		OutputID string `json:"output_id,omitempty"`
		Error    string `json:"error,omitempty"`
	}
	results := make([]targetResult, len(targets))
	var wg sync.WaitGroup
	for i, raw := range targets {
		agentID, err := resolveMCPAgentOrSession(ctx, orch, raw)
		if err != nil {
			results[i] = targetResult{Source: raw, ExitCode: -1, Error: err.Error()}
			continue
		}
		if seen[agentID] {
			results[i] = targetResult{Source: raw, AgentID: agentID, ExitCode: -1, Error: "重复的主机目标"}
			continue
		}
		seen[agentID] = true
		wg.Add(1)
		go func(idx int, source, target string) {
			defer wg.Done()
			out, code, runErr := remoteSvc.RunCommandWithExit(target, command, time.Duration(timeout)*time.Second)
			res := targetResult{Source: source, AgentID: target, ExitCode: code, Output: out}
			if runErr != nil {
				res.Error = runErr.Error()
			}
			res.OutputID = orch.svc.storeMCPOutput([]byte(out))
			results[idx] = res
		}(i, raw, agentID)
	}
	wg.Wait()
	return mustJSON(map[string]any{"results": results})
}

// registerMCPSFTPTools 注册 SFTP / 文件传输 / 校验工具。
func registerMCPSFTPTools(registry *tools.Registry, orch *chatOrchestrator) {
	registry.Register(tools.Spec{
		Name: "sftp_list", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "列出目标主机上某个目录的内容（SSH 优先，无 SSH 配置时走 Agent 文件通道）。需要 agent_id（或 host_id / session）。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"path":{"type":"string","minLength":1,"maxLength":4096},` +
			`"limit":{"type":"integer","minimum":1,"maximum":1000,"default":500}` +
			`},"required":["path"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		remoteSvc, agentID, err := mcpResolveRemoteTarget(ctx, orch, args)
		if err != nil {
			return "", nil, err
		}
		dir := strings.TrimSpace(tools.Arg(args, "path"))
		if dir == "" {
			return "", nil, errors.New("path 不能为空")
		}
		entries, err := remoteSvc.SFTPListDir(agentID, dir)
		if err != nil {
			return "", nil, err
		}
		limit := tools.ArgInt(args, "limit", 500)
		if limit <= 0 || limit > 1000 {
			limit = 500
		}
		truncated := false
		if len(entries) > limit {
			entries = entries[:limit]
			truncated = true
		}
		return mustJSON(map[string]any{"agent_id": agentID, "path": dir, "entries": entries, "truncated": truncated})
	})

	registry.Register(tools.Spec{
		Name: "sftp_read", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "读取目标主机上远程文件的文本内容（最多 max_bytes，默认 256KiB）。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"path":{"type":"string","minLength":1,"maxLength":4096},` +
			`"max_bytes":{"type":"integer","minimum":1,"maximum":262144,"default":262144}` +
			`},"required":["path"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		remoteSvc, agentID, err := mcpResolveRemoteTarget(ctx, orch, args)
		if err != nil {
			return "", nil, err
		}
		remotePath := strings.TrimSpace(tools.Arg(args, "path"))
		if remotePath == "" {
			return "", nil, errors.New("path 不能为空")
		}
		data, err := remoteSvc.SFTPRead(agentID, remotePath)
		if err != nil {
			return "", nil, err
		}
		maxBytes := tools.ArgInt(args, "max_bytes", 262144)
		if maxBytes <= 0 || maxBytes > 262144 {
			maxBytes = 262144
		}
		totalBytes := len(data)
		cut := totalBytes > maxBytes
		if cut {
			data = data[:maxBytes]
		}
		text := string(data)
		if cut {
			text += fmt.Sprintf("\n\n[文件已截断：仅读取前 %d 字节，总大小 %d 字节]", maxBytes, totalBytes)
		}
		return text, nil, nil
	})

	registry.Register(tools.Spec{
		Name: "sftp_write", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "把 UTF-8 文本写入目标主机的远程文件；overwrite=false 时目标已存在则失败。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"path":{"type":"string","minLength":1,"maxLength":4096},` +
			`"content":{"type":"string","maxLength":262144},` +
			`"overwrite":{"type":"boolean","default":false}` +
			`},"required":["path","content"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return "sftp_write " + tools.Arg(args, "path") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		remoteSvc, agentID, err := mcpResolveRemoteTarget(ctx, orch, args)
		if err != nil {
			return "", nil, err
		}
		remotePath := strings.TrimSpace(tools.Arg(args, "path"))
		if remotePath == "" {
			return "", nil, errors.New("path 不能为空")
		}
		if !tools.ArgBool(args, "overwrite") {
			exists, err := remoteFileExists(remoteSvc, agentID, remotePath)
			if err != nil {
				return "", nil, fmt.Errorf("检查目标文件失败: %w", err)
			}
			if exists {
				return "", nil, errors.New("目标文件已存在；如需覆盖请设置 overwrite=true")
			}
		}
		content := tools.Arg(args, "content")
		if err := remoteSvc.SFTPWrite(agentID, remotePath, []byte(content)); err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"agent_id": agentID, "path": remotePath, "bytes": len(content), "ok": true})
	})

	registry.Register(tools.Spec{
		Name: "sftp_remove", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "删除目标主机上的一个远程文件或空目录（不可恢复）。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"path":{"type":"string","minLength":1,"maxLength":4096}` +
			`},"required":["path"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return "sftp_remove " + tools.Arg(args, "path") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		remoteSvc, agentID, err := mcpResolveRemoteTarget(ctx, orch, args)
		if err != nil {
			return "", nil, err
		}
		remotePath := strings.TrimSpace(tools.Arg(args, "path"))
		if remotePath == "" {
			return "", nil, errors.New("path 不能为空")
		}
		if err := remoteSvc.SFTPRemove(agentID, remotePath); err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"agent_id": agentID, "path": remotePath, "deleted": true})
	})

	registry.Register(tools.Spec{
		Name: "sftp_stat", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "查看远程路径的大小、类型（文件/目录）、权限与修改时间（通过列父目录获得）。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"path":{"type":"string","minLength":1,"maxLength":4096}` +
			`},"required":["path"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		remoteSvc, agentID, err := mcpResolveRemoteTarget(ctx, orch, args)
		if err != nil {
			return "", nil, err
		}
		remotePath := strings.TrimSpace(tools.Arg(args, "path"))
		info, err := mcpRemoteStat(remoteSvc, agentID, remotePath)
		if err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{"agent_id": agentID, "path": remotePath, "stat": info})
	})

	registry.Register(tools.Spec{
		Name: "sftp_checksum", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "流式计算远程普通文件的 SHA-256 / SHA-512 校验和（不返回文件内容；符号链接拒绝）。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"path":{"type":"string","minLength":1,"maxLength":4096},` +
			`"algorithm":{"type":"string","enum":["sha256","sha512"],"default":"sha256"}` +
			`},"required":["path"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		remoteSvc, agentID, err := mcpResolveRemoteTarget(ctx, orch, args)
		if err != nil {
			return "", nil, err
		}
		remotePath := strings.TrimSpace(tools.Arg(args, "path"))
		info, err := mcpRemoteStat(remoteSvc, agentID, remotePath)
		if err != nil {
			return "", nil, err
		}
		if info.IsDir {
			return "", nil, errors.New("目标是目录，不能计算校验和")
		}
		if strings.HasPrefix(strings.ToUpper(info.Mode), "L") {
			return "", nil, errors.New("拒绝对符号链接计算校验和")
		}
		algorithm := tools.Arg(args, "algorithm")
		if algorithm == "" {
			algorithm = "sha256"
		}
		var h hash.Hash
		switch algorithm {
		case "sha256":
			h = sha256.New()
		case "sha512":
			h = sha512.New()
		default:
			return "", nil, errors.New("algorithm 只支持 sha256 或 sha512")
		}
		if err := remoteSvc.SFTPDownload(agentID, remotePath, h); err != nil {
			return "", nil, err
		}
		return mustJSON(map[string]any{
			"agent_id": agentID, "path": remotePath, "algorithm": algorithm,
			"checksum": fmt.Sprintf("%x", h.Sum(nil)),
		})
	})

	registry.Register(tools.Spec{
		Name: "sftp_upload", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "把本机（webserver）文件上传到目标主机。local_path 必须位于 mcp.transfer_roots 配置的目录内；默认返回 transfer_id（用 transfer_status 轮询），wait=true 时同步等待最终结果。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"local_path":{"type":"string","minLength":1,"maxLength":4096},` +
			`"remote_path":{"type":"string","minLength":1,"maxLength":4096},` +
			`"recursive":{"type":"boolean","default":false},` +
			`"existing":{"type":"string","enum":["fail","replace","resume"],"default":"fail"},` +
			`"wait":{"type":"boolean","default":false}` +
			`},"required":["local_path","remote_path"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return "sftp_upload " + tools.Arg(args, "remote_path") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		remoteSvc, agentID, err := mcpResolveRemoteTarget(ctx, orch, args)
		if err != nil {
			return "", nil, err
		}
		if tools.ArgBool(args, "recursive") {
			return "", nil, errors.New("递归传输暂不支持")
		}
		localPath, err := mcpValidateLocalPath(orch, tools.Arg(args, "local_path"), true)
		if err != nil {
			return "", nil, err
		}
		remotePath := strings.TrimSpace(tools.Arg(args, "remote_path"))
		if remotePath == "" {
			return "", nil, errors.New("remote_path 不能为空")
		}
		res, err := orch.svc.beginMCPUpload(ctx, remoteSvc, agentID, localPath, remotePath,
			tools.Arg(args, "existing"), tools.ArgBool(args, "wait"))
		if err != nil {
			return "", nil, err
		}
		return mustJSON(res)
	})

	registry.Register(tools.Spec{
		Name: "sftp_download", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "从目标主机下载远程文件到本机（webserver）。local_path 必须位于 mcp.transfer_roots 配置的目录内；默认返回 transfer_id（用 transfer_status 轮询），wait=true 时同步等待最终结果。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"agent_id":{"type":"string","maxLength":128},` +
			`"local_path":{"type":"string","minLength":1,"maxLength":4096},` +
			`"remote_path":{"type":"string","minLength":1,"maxLength":4096},` +
			`"recursive":{"type":"boolean","default":false},` +
			`"existing":{"type":"string","enum":["fail","replace","resume"],"default":"fail"},` +
			`"wait":{"type":"boolean","default":false}` +
			`},"required":["local_path","remote_path"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return "sftp_download " + tools.Arg(args, "remote_path") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		remoteSvc, agentID, err := mcpResolveRemoteTarget(ctx, orch, args)
		if err != nil {
			return "", nil, err
		}
		if tools.ArgBool(args, "recursive") {
			return "", nil, errors.New("递归传输暂不支持")
		}
		localPath, err := mcpValidateLocalPath(orch, tools.Arg(args, "local_path"), false)
		if err != nil {
			return "", nil, err
		}
		remotePath := strings.TrimSpace(tools.Arg(args, "remote_path"))
		if remotePath == "" {
			return "", nil, errors.New("remote_path 不能为空")
		}
		res, err := orch.svc.beginMCPDownload(ctx, remoteSvc, agentID, localPath, remotePath,
			tools.Arg(args, "existing"), tools.ArgBool(args, "wait"))
		if err != nil {
			return "", nil, err
		}
		return mustJSON(res)
	})

	registry.Register(tools.Spec{
		Name: "transfer_status", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "按 transfer_id 查询传输任务状态（queued / running / completed / failed / cancelled）；省略 transfer_id 时列出本进程最近的传输记录。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"transfer_id":{"type":"string","maxLength":64}` +
			`},"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		id := strings.TrimSpace(tools.Arg(args, "transfer_id"))
		status, ok := orch.svc.mcpTransferStatus(id)
		if !ok {
			return "", nil, fmt.Errorf("传输任务不存在: %s", id)
		}
		if id != "" {
			if agentID, found := orch.svc.mcpTransferAgentID(id); found {
				if err := mcpRequireHostAllowed(ctx, agentID); err != nil {
					return "", nil, err
				}
			}
		}
		return mustJSON(map[string]any{"transfers": status})
	})

	registry.Register(tools.Spec{
		Name: "transfer_cancel", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "请求取消一个传输任务（尽力在下一个数据块停止；已产生的部分文件不会自动清理）。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"transfer_id":{"type":"string","minLength":1,"maxLength":64}` +
			`},"required":["transfer_id"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return "transfer_cancel " + tools.Arg(args, "transfer_id") },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		id := strings.TrimSpace(tools.Arg(args, "transfer_id"))
		if agentID, found := orch.svc.mcpTransferAgentID(id); found {
			if err := mcpRequireHostAllowed(ctx, agentID); err != nil {
				return "", nil, err
			}
		}
		res, ok := orch.svc.mcpTransferCancel(id)
		if !ok {
			return "", nil, fmt.Errorf("传输任务不存在: %s", id)
		}
		return mustJSON(map[string]any{"transfer": res})
	})
}

// mcpResolveRemoteTarget 解析 SFTP 工具的目标主机并校验授权范围。
func mcpResolveRemoteTarget(ctx context.Context, orch *chatOrchestrator, args json.RawMessage) (*remote.Service, string, error) {
	remoteSvc, err := mcpRemote(orch)
	if err != nil {
		return nil, "", err
	}
	agentID, err := resolveMCPTargetAgent(ctx, orch, args)
	if err != nil {
		return nil, "", err
	}
	return remoteSvc, agentID, nil
}

// mcpRemoteStat 通过列父目录获取远程路径元信息。
func mcpRemoteStat(remoteSvc *remote.Service, agentID, remotePath string) (*remote.SftpFileInfo, error) {
	remotePath = strings.TrimSpace(remotePath)
	if remotePath == "" {
		return nil, errors.New("path 不能为空")
	}
	dir := pathDir(remotePath)
	base := pathBase(remotePath)
	if base == "/" || base == "." || base == "" {
		return nil, errors.New("path 必须是具体文件或目录路径，不能是根目录占位")
	}
	entries, err := remoteSvc.SFTPListDir(agentID, dir)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if entries[i].Name == base {
			return &entries[i], nil
		}
	}
	return nil, fmt.Errorf("远程路径不存在: %s", remotePath)
}

// pathDir 返回 POSIX 远程路径的父目录（远程文件通道统一按 POSIX 语义处理）。
func pathDir(p string) string {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	idx := strings.LastIndex(p, "/")
	if idx <= 0 {
		return "/"
	}
	return p[:idx]
}

// pathBase 返回 POSIX 远程路径的末段。
func pathBase(p string) string {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		return "/"
	}
	idx := strings.LastIndex(p, "/")
	if idx < 0 {
		return p
	}
	return p[idx+1:]
}

// mcpValidateLocalPath 校验本地传输路径位于 mcp.transfer_roots 白名单内。
func mcpValidateLocalPath(orch *chatOrchestrator, raw string, mustBeFile bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("local_path 不能为空")
	}
	if !filepath.IsAbs(raw) {
		return "", errors.New("local_path 必须是绝对路径")
	}
	values, err := orch.svc.Settings()
	if err != nil {
		return "", err
	}
	roots := splitTransferRoots(values[SettingMCPTransferRoots])
	validated, err := pathWithinRoot(raw, roots)
	if err != nil {
		return "", err
	}
	if mustBeFile {
		info, err := os.Stat(validated)
		if err != nil {
			return "", fmt.Errorf("本地文件不可用: %w", err)
		}
		if info.IsDir() {
			return "", errors.New("local_path 必须指向文件，暂不支持目录")
		}
		return validated, nil
	}
	parent := filepath.Dir(validated)
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("本地目标目录不存在: %s", parent)
	}
	return validated, nil
}

// ---------------- 桌面会话工具 ----------------
func registerMCPDesktopTools(registry *tools.Registry, orch *chatOrchestrator) {
	registry.Register(tools.Spec{
		Name: "desktop_screenshot", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "截取活跃 native VNC 远程桌面会话的屏幕（返回 PNG 图片与分辨率）。session 为 list_sessions 返回的 vnc:<id>；仅有一个 VNC 会话时可省略。可选 region 按千分比裁剪。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"region":{"type":"object","properties":{` +
			`"x":{"type":"integer","minimum":0,"maximum":999},"y":{"type":"integer","minimum":0,"maximum":999},` +
			`"width":{"type":"integer","minimum":1,"maximum":1000},"height":{"type":"integer","minimum":1,"maximum":1000}` +
			`},"required":["x","y","width","height"],"additionalProperties":false},` +
			`"detail":{"type":"string","enum":["standard","high"],"default":"standard"}` +
			`},"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		return mcpDesktopScreenshot(ctx, orch, args)
	})

	registry.Register(tools.Spec{
		Name: "desktop_act", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "操作活跃 native VNC 远程桌面：actions 为 1-12 步（click/move/type/key/wait），坐标按屏幕千分比（0-1000）。支持 left/right 点击、双击、文本输入、按键与等待；drag/scroll/修饰键暂不支持。默认执行后返回一张截图。session 为 vnc:<id>。",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256},` +
			`"actions":{"type":"array","minItems":1,"maxItems":12,"items":{"type":"object","properties":{` +
			`"type":{"type":"string","enum":["click","move","drag","scroll","type","key","wait"]},` +
			`"x":{"type":"integer","minimum":0,"maximum":1000},"y":{"type":"integer","minimum":0,"maximum":1000},` +
			`"to_x":{"type":"integer","minimum":0,"maximum":1000},"to_y":{"type":"integer","minimum":0,"maximum":1000},` +
			`"button":{"type":"string","enum":["left","middle","right"],"default":"left"},` +
			`"count":{"type":"integer","minimum":1,"maximum":3,"default":1},` +
			`"modifiers":{"type":"array","items":{"type":"string","enum":["shift","ctrl","alt","meta"]}},` +
			`"dx":{"type":"integer","minimum":-30,"maximum":30},"dy":{"type":"integer","minimum":-30,"maximum":30},` +
			`"text":{"type":"string","minLength":1,"maxLength":2048},` +
			`"key":{"type":"string","minLength":1,"maxLength":64},` +
			`"ms":{"type":"integer","minimum":1,"maximum":3000}` +
			`},"required":["type"],"additionalProperties":false}},` +
			`"screenshot":{"type":"boolean","default":true},` +
			`"settle_ms":{"type":"integer","minimum":0,"maximum":3000,"default":400},` +
			`"detail":{"type":"string","enum":["standard","high"],"default":"standard"}` +
			`},"required":["actions"],"additionalProperties":false}`),
		CommandOf: func(args json.RawMessage) string { return "desktop_act" },
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		return mcpDesktopAct(ctx, orch, args)
	})
}

// resolveMCPVNC 解析活跃 VNC 会话 ID 并校验主机范围。
func resolveMCPVNC(ctx context.Context, orch *chatOrchestrator, session string) (uint, error) {
	remoteSvc, err := mcpRemote(orch)
	if err != nil {
		return 0, err
	}
	session = strings.TrimSpace(session)
	var sessionID uint
	if session == "" {
		metas, err := remoteSvc.VNCSessionMeta()
		if err != nil {
			return 0, err
		}
		candidates := []uint{}
		for _, meta := range metas {
			if _, ok := remoteSvc.VNCSessionByID(meta.ID); ok {
				candidates = append(candidates, meta.ID)
			}
		}
		if len(candidates) == 0 {
			return 0, errors.New("当前没有活跃的 native VNC 会话")
		}
		if len(candidates) > 1 {
			return 0, errors.New("存在多个活跃 VNC 会话，请用 session 指定 vnc:<id>")
		}
		sessionID = candidates[0]
	} else {
		id, ok := parseSessionID(session, "vnc:")
		if !ok {
			return 0, fmt.Errorf("session 必须是 vnc:<id> 形式: %s", session)
		}
		if _, ok := remoteSvc.VNCSessionByID(id); !ok {
			return 0, fmt.Errorf("VNC 会话不存在或已断开: %s", session)
		}
		sessionID = id
	}
	agentID := remoteSvc.VNCAgentID(sessionID)
	if agentID != "" {
		if err := mcpRequireHostAllowed(ctx, agentID); err != nil {
			return 0, err
		}
	}
	return sessionID, nil
}

// mcpDesktopScreenshot 实现 desktop_screenshot。
func mcpDesktopScreenshot(ctx context.Context, orch *chatOrchestrator, args json.RawMessage) (string, []llm.Image, error) {
	sessionID, err := resolveMCPVNC(ctx, orch, tools.Arg(args, "session"))
	if err != nil {
		return "", nil, err
	}
	if orch.deps.DesktopScreenshot == nil {
		return "", nil, errors.New("桌面截图不可用")
	}
	pngData, w, h, err := orch.deps.DesktopScreenshot(sessionID)
	if err != nil {
		return "", nil, err
	}
	if regionRaw := jsonArgRaw(args, "region"); len(regionRaw) > 0 && string(regionRaw) != "null" {
		var region struct {
			X      int `json:"x"`
			Y      int `json:"y"`
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		if err := json.Unmarshal(regionRaw, &region); err != nil {
			return "", nil, errors.New("region 参数不合法")
		}
		if region.X < 0 || region.Y < 0 || region.Width < 1 || region.Height < 1 ||
			region.X+region.Width > 1000 || region.Y+region.Height > 1000 {
			return "", nil, errors.New("region 必须在 0-1000 千分比范围内")
		}
		cropped, err := cropPNG(pngData, region.X, region.Y, region.Width, region.Height)
		if err != nil {
			return "", nil, err
		}
		pngData = cropped
		w = maxInt(1, w*region.Width/1000)
		h = maxInt(1, h*region.Height/1000)
	}
	return fmt.Sprintf("截图成功（%dx%d），图像已附在本结果中。", w, h),
		[]llm.Image{{MediaType: llm.ImagePNG, Data: pngData}}, nil
}

// cropPNG 按千分比区域裁剪 PNG。
func cropPNG(data []byte, x, y, width, height int) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	W, H := bounds.Dx(), bounds.Dy()
	x0 := bounds.Min.X + W*x/1000
	y0 := bounds.Min.Y + H*y/1000
	x1 := bounds.Min.X + W*(x+width)/1000
	y1 := bounds.Min.Y + H*(y+height)/1000
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}
	if x1 > bounds.Max.X {
		x1 = bounds.Max.X
	}
	if y1 > bounds.Max.Y {
		y1 = bounds.Max.Y
	}
	rect := image.Rect(x0, y0, x1, y1)
	dst := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(dst, dst.Bounds(), img, rect.Min, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// jsonArgRaw 取参数 JSON 中某个键的原始值。
func jsonArgRaw(args json.RawMessage, key string) json.RawMessage {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(args, &m); err != nil {
		return nil
	}
	return m[key]
}

// mcpDesktopAction 是 desktop_act 的一个动作。
type mcpDesktopAction struct {
	Type      string   `json:"type"`
	X         int      `json:"x"`
	Y         int      `json:"y"`
	Button    string   `json:"button"`
	Count     int      `json:"count"`
	Modifiers []string `json:"modifiers"`
	Text      string   `json:"text"`
	Key       string   `json:"key"`
	MS        int      `json:"ms"`
}

// mcpDesktopAct 实现 desktop_act。
func mcpDesktopAct(ctx context.Context, orch *chatOrchestrator, args json.RawMessage) (string, []llm.Image, error) {
	sessionID, err := resolveMCPVNC(ctx, orch, tools.Arg(args, "session"))
	if err != nil {
		return "", nil, err
	}
	if orch.deps.DesktopAct == nil {
		return "", nil, errors.New("桌面操作不可用")
	}
	var actions []mcpDesktopAction
	if err := json.Unmarshal(jsonArgRaw(args, "actions"), &actions); err != nil || len(actions) == 0 {
		return "", nil, errors.New("actions 必须是非空数组")
	}
	if len(actions) > 12 {
		return "", nil, errors.New("actions 最多 12 步")
	}
	needsScreen := false
	for _, act := range actions {
		switch act.Type {
		case "click", "move":
			needsScreen = true
		}
	}
	screenW, screenH := 0, 0
	if needsScreen {
		if orch.deps.DesktopScreenshot == nil {
			return "", nil, errors.New("桌面截图不可用，无法换算坐标")
		}
		_, w, h, err := orch.deps.DesktopScreenshot(sessionID)
		if err != nil {
			return "", nil, err
		}
		screenW, screenH = w, h
	}
	for _, act := range actions {
		if len(act.Modifiers) > 0 {
			return "", nil, errors.New("暂不支持 modifiers 组合键")
		}
		switch act.Type {
		case "click", "move":
			if act.X < 0 || act.X > 1000 || act.Y < 0 || act.Y > 1000 {
				return "", nil, errors.New("x/y 必须在 0-1000 千分比范围内")
			}
			px := screenW * act.X / 1000
			py := screenH * act.Y / 1000
			mapped := act.Type
			if act.Type == "click" {
				switch {
				case act.Button == "right":
					mapped = "right_click"
				case act.Button == "middle":
					return "", nil, errors.New("暂不支持鼠标中键")
				case act.Count >= 2:
					mapped = "double_click"
				}
			}
			if err := orch.deps.DesktopAct(sessionID, mapped, "", "", px, py); err != nil {
				return "", nil, err
			}
		case "type":
			if strings.TrimSpace(act.Text) == "" {
				return "", nil, errors.New("type 需要 text")
			}
			if err := orch.deps.DesktopAct(sessionID, "type", act.Text, "", 0, 0); err != nil {
				return "", nil, err
			}
		case "key":
			if strings.TrimSpace(act.Key) == "" {
				return "", nil, errors.New("key 需要 key 名称")
			}
			if err := orch.deps.DesktopAct(sessionID, "key", "", act.Key, 0, 0); err != nil {
				return "", nil, err
			}
		case "wait":
			ms := act.MS
			if ms < 1 || ms > 3000 {
				ms = 200
			}
			select {
			case <-ctx.Done():
				return "", nil, ctx.Err()
			case <-time.After(time.Duration(ms) * time.Millisecond):
			}
		case "drag", "scroll":
			return "", nil, fmt.Errorf("暂不支持桌面动作: %s", act.Type)
		default:
			return "", nil, fmt.Errorf("未知桌面动作: %s", act.Type)
		}
	}
	settle := tools.ArgInt(args, "settle_ms", 400)
	if settle < 0 || settle > 3000 {
		settle = 400
	}
	if settle > 0 {
		select {
		case <-ctx.Done():
			return "", nil, ctx.Err()
		case <-time.After(time.Duration(settle) * time.Millisecond):
		}
	}
	if !tools.HasJSONKey(args, "screenshot") || tools.ArgBool(args, "screenshot") {
		if orch.deps.DesktopScreenshot != nil {
			pngData, w, h, err := orch.deps.DesktopScreenshot(sessionID)
			if err == nil {
				return fmt.Sprintf("已执行 %d 步桌面操作，截图（%dx%d）已附。", len(actions), w, h),
					[]llm.Image{{MediaType: llm.ImagePNG, Data: pngData}}, nil
			}
		}
	}
	return fmt.Sprintf("已执行 %d 步桌面操作。", len(actions)), nil, nil
}
