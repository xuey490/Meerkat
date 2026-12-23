// OpsMini 主机工具的多机适配：同一套工具名，参数增加 agent_id，经 SSH /
// Agent 命令通道在目标机执行。OpsMini 是单机面板，工具默认打本机；本平台
// 用 Agent 采集多台服务器，所以每个主机工具都必须点名目标。
//
// 不移植：docker_*（R10）、list_websites / list_databases / cron_write
// （OpsMini 面板数据模型）、search_skills / install_skill（SkillHub）。
// remember 写入平台笔记库（见 registerMCPNoteTools）。
package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/tools"
)

var (
	hostUnitPattern = regexp.MustCompile(`^[A-Za-z0-9_.@:-]+$`)
	hostLogPattern  = regexp.MustCompile(`^/var/log/[A-Za-z0-9_./-]+$`)
)

// registerHostTools 把 OpsMini 主机工具挂到平台 MCP / 权限目录。
func registerHostTools(registry *tools.Registry, orch *chatOrchestrator) {
	for _, spec := range tools.ProbeSpecs() {
		registered := spec
		registered.Schema = schemaWithAgentID(spec.Schema)
		registered.Description = spec.Description + " Requires agent_id of the target server (see list_agents)."
		name := spec.Name
		registered.CommandOf = func(args json.RawMessage) string {
			command, _, err := buildProbeCommand(name, args)
			if err != nil {
				return ""
			}
			return command
		}
		registry.Register(registered, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
			command, timeout, err := buildProbeCommand(name, args)
			if err != nil {
				return "", nil, err
			}
			return runHostCommand(ctx, orch, args, command, timeout)
		})
	}

	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "list_cron_jobs", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "List crontab entries, /etc/cron.d jobs and systemd timers on the target server. Requires agent_id.",
		Schema:      schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)),
	}, func(json.RawMessage) (string, int, error) {
		return "echo '=== user crontab ==='; crontab -l 2>/dev/null; " +
			"echo '=== /etc/crontab ==='; cat /etc/crontab 2>/dev/null; " +
			"echo '=== /etc/cron.d ==='; ls -l /etc/cron.d 2>/dev/null; " +
			"for f in /etc/cron.d/*; do [ -f \"$f\" ] && echo \"--- $f\" && cat \"$f\"; done; " +
			"echo '=== systemd timers ==='; systemctl list-timers --all --no-pager 2>/dev/null | head -40", probeTimeout, nil
	})

	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "clean_logs", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Empty a log file under /var/log after recording its previous size. Requires agent_id and path.",
		Schema: schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","description":"Absolute log path under /var/log."}` +
			`},"required":["path"],"additionalProperties":false}`)),
	}, func(args json.RawMessage) (string, int, error) {
		p := strings.TrimSpace(tools.Arg(args, "path"))
		if !hostLogPattern.MatchString(p) {
			return "", 0, fmt.Errorf("path 必须是 /var/log 下的绝对路径")
		}
		return fmt.Sprintf("ls -l -- %s; cp -a -- %s %s.bak.$(date +%%s) && : > %s && echo cleaned %s",
			p, p, p, p, p), probeTimeout, nil
	})

	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "service_control", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Start, stop, restart, reload, enable or disable a systemd service on the target server. Requires agent_id.",
		Schema: schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{` +
			`"service":{"type":"string","description":"systemd unit name, e.g. nginx"},` +
			`"action":{"type":"string","enum":["start","stop","restart","reload","enable","disable"]}` +
			`},"required":["service","action"],"additionalProperties":false}`)),
	}, func(args json.RawMessage) (string, int, error) {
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
	})

	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "firewall_rule", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
		Description: "Open or close a firewall port, or enable/disable the host firewall (ufw / firewalld / iptables). Requires agent_id. High risk.",
		Schema: schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{` +
			`"action":{"type":"string","enum":["allow_port","deny_port","enable","disable"]},` +
			`"port":{"type":"integer","minimum":1,"maximum":65535},` +
			`"proto":{"type":"string","enum":["tcp","udp"],"default":"tcp"}` +
			`},"required":["action"],"additionalProperties":false}`)),
	}, buildFirewallCommand)

	registerHostResponseTools(registry, orch)
}

// hostToolNames 是平台 MCP 上的主机工具名（事件处置会先卸掉再按白名单重挂）。
func hostToolNames() []string {
	names := make([]string, 0, 32)
	for _, spec := range tools.ProbeSpecs() {
		names = append(names, spec.Name)
	}
	return append(names,
		"list_cron_jobs", "clean_logs", "service_control", "firewall_rule",
		"quarantine_file", "restore_quarantine", "block_ip", "unblock_ip",
		"snapshot_path", "restore_snapshot",
	)
}

func stripHostTools(registry *tools.Registry) {
	if registry == nil {
		return
	}
	for _, name := range hostToolNames() {
		registry.Remove(name)
	}
}

// bindHostToolsContext 让交互会话里的主机工具默认打到当前会话主机。
func bindHostToolsContext(registry *tools.Registry, agentID string) {
	if registry == nil || strings.TrimSpace(agentID) == "" {
		return
	}
	orig := registry.Clone()
	for _, name := range hostToolNames() {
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

func registerHostResponseTools(registry *tools.Registry, orch *chatOrchestrator) {
	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "quarantine_file", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Quarantine (move aside, NOT delete) a suspicious file on the target server. Reversible via restore_quarantine. Requires agent_id.",
		Schema: schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","description":"Absolute file path to quarantine."},` +
			`"reason":{"type":"string"}` +
			`},"required":["path"],"additionalProperties":false}`)),
	}, func(args json.RawMessage) (string, int, error) {
		p := strings.TrimSpace(tools.Arg(args, "path"))
		if !safeHostPath(p) {
			return "", 0, fmt.Errorf("path 必须是合法的绝对路径")
		}
		const dir = "/var/lib/meerkat-quarantine"
		return fmt.Sprintf(
			`mkdir -p %[1]s && chmod 700 %[1]s && `+
				`sha=$(sha256sum %[2]q 2>/dev/null | cut -d" " -f1) && `+
				`sz=$(stat -c '%%s' %[2]q 2>/dev/null) && md=$(stat -c '%%a' %[2]q 2>/dev/null) && `+
				`mv %[2]q %[1]s/ && name=$(basename %[2]q) && mv %[1]s/$name %[1]s/$name.quarantined && chmod 000 %[1]s/$name.quarantined && `+
				`echo "quarantined %[2]s -> %[1]s/$name.quarantined sha256=$sha size=$sz mode=$md; restore with restore_quarantine stored_path=%[1]s/$name.quarantined original_path=%[2]s"`,
			dir, p), probeTimeout, nil
	})

	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "restore_quarantine", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Restore a previously quarantined file. Requires agent_id, stored_path from quarantine_file, and original_path. Requires agent_id.",
		Schema: schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{` +
			`"stored_path":{"type":"string"},"original_path":{"type":"string"}` +
			`},"required":["stored_path","original_path"],"additionalProperties":false}`)),
	}, func(args json.RawMessage) (string, int, error) {
		stored := strings.TrimSpace(tools.Arg(args, "stored_path"))
		orig := strings.TrimSpace(tools.Arg(args, "original_path"))
		if !safeHostPath(stored) || !strings.HasPrefix(stored, "/var/lib/meerkat-quarantine/") || !safeHostPath(orig) {
			return "", 0, fmt.Errorf("stored_path 必须位于隔离目录，original_path 必须是合法绝对路径")
		}
		return fmt.Sprintf(`mv %q %q && chmod 644 %q && echo restored %s`, stored, orig, orig, orig), probeTimeout, nil
	})

	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "block_ip", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Temporarily drop traffic from a source IP on the target server firewall. Default TTL 60 minutes. Requires agent_id.",
		Schema: schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{` +
			`"ip":{"type":"string"},"ttl_minutes":{"type":"integer","minimum":1,"maximum":1440,"default":60}` +
			`},"required":["ip"],"additionalProperties":false}`)),
	}, func(args json.RawMessage) (string, int, error) {
		ip := strings.TrimSpace(tools.Arg(args, "ip"))
		if !safeHostIP(ip) {
			return "", 0, fmt.Errorf("非法 IP")
		}
		ttl := tools.ArgInt(args, "ttl_minutes", 60)
		if ttl < 1 || ttl > 1440 {
			ttl = 60
		}
		return fmt.Sprintf(
			`iptables -w -I INPUT -s %q -j DROP 2>/dev/null || nft add rule inet filter input ip saddr %q drop; `+
				`nohup sh -c 'sleep %d; iptables -w -D INPUT -s %q -j DROP 2>/dev/null; nft delete rule inet filter input ip saddr %q drop 2>/dev/null' >/dev/null 2>&1 & `+
				`echo blocked %s ttl=%dm`,
			ip, ip, ttl*60, ip, ip, ip, ttl), probeTimeout, nil
	})

	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "unblock_ip", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Remove a temporary firewall block created by block_ip. Requires agent_id.",
		Schema:      schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{"ip":{"type":"string"}},"required":["ip"],"additionalProperties":false}`)),
	}, func(args json.RawMessage) (string, int, error) {
		ip := strings.TrimSpace(tools.Arg(args, "ip"))
		if !safeHostIP(ip) {
			return "", 0, fmt.Errorf("非法 IP")
		}
		return fmt.Sprintf(`iptables -w -D INPUT -s %q -j DROP 2>/dev/null; nft delete rule inet filter input ip saddr %q drop 2>/dev/null; echo unblocked %s`, ip, ip, ip), probeTimeout, nil
	})

	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "snapshot_path", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Snapshot a file on the target server before modifying it. Returns an archive path for restore_snapshot. Requires agent_id.",
		Schema:      schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false}`)),
	}, func(args json.RawMessage) (string, int, error) {
		p := strings.TrimSpace(tools.Arg(args, "path"))
		if !safeHostPath(p) {
			return "", 0, fmt.Errorf("path 必须是合法的绝对路径")
		}
		return fmt.Sprintf(
			`mkdir -p /var/tmp/meerkat-snap && base=$(basename %q) && arch=/var/tmp/meerkat-snap/mcp-$base-$(date +%%Y%%m%%d-%%H%%M%%S) && cp -p %q "$arch" && printf '%%s' %q > "$arch.orig" && echo "snapshot $arch"`,
			p, p, p), probeTimeout, nil
	})

	registerHostCommandTool(registry, orch, tools.Spec{
		Name: "restore_snapshot", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Description: "Restore a file from a snapshot_path archive on the target server. Requires agent_id.",
		Schema:      schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{"archive":{"type":"string"}},"required":["archive"],"additionalProperties":false}`)),
	}, func(args json.RawMessage) (string, int, error) {
		arch := strings.TrimSpace(tools.Arg(args, "archive"))
		if !safeHostPath(arch) || !strings.HasPrefix(arch, "/var/tmp/meerkat-snap/") || strings.HasSuffix(arch, ".orig") {
			return "", 0, fmt.Errorf("archive 必须是 snapshot_path 返回的快照路径")
		}
		return fmt.Sprintf(`orig=$(cat %q.orig) && echo "$orig" | grep -Eq '^/[A-Za-z0-9_./:-]+$' && cp -p %q "$orig" && echo restored "$orig"`, arch, arch), probeTimeout, nil
	})
}

func safeHostPath(p string) bool {
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") || len(p) > 512 || strings.Contains(p, "..") {
		return false
	}
	for _, r := range p {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '/', r == '.', r == '_', r == '-', r == ':':
		default:
			return false
		}
	}
	return true
}

func safeHostIP(ip string) bool {
	if ip == "" || len(ip) > 64 {
		return false
	}
	for _, r := range ip {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F', r == '.', r == ':':
		default:
			return false
		}
	}
	return true
}

func registerHostCommandTool(registry *tools.Registry, orch *chatOrchestrator, spec tools.Spec, assemble func(json.RawMessage) (string, int, error)) {
	registered := spec
	registered.CommandOf = func(args json.RawMessage) string {
		command, _, err := assemble(args)
		if err != nil {
			return ""
		}
		return command
	}
	registry.Register(registered, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		command, timeout, err := assemble(args)
		if err != nil {
			return "", nil, err
		}
		return runHostCommand(ctx, orch, args, command, timeout)
	})
}

func runHostCommand(ctx context.Context, orch *chatOrchestrator, args json.RawMessage, command string, timeoutSec int) (string, []llm.Image, error) {
	remoteSvc, err := mcpRemote(orch)
	if err != nil {
		return "", nil, err
	}
	agentID, err := resolveMCPTargetAgent(ctx, orch, args)
	if err != nil {
		return "", nil, err
	}
	if hostLooksWindows(orch, agentID) {
		return "", nil, fmt.Errorf("该工具目前面向 POSIX（Linux）主机；%s 是 Windows，请改用 terminal_exec 并给出对应命令", agentID)
	}
	if timeoutSec <= 0 {
		timeoutSec = probeTimeout
	}
	out, code, runErr := remoteSvc.RunCommandWithExit(agentID, command, time.Duration(timeoutSec)*time.Second)
	if runErr != nil {
		return "", nil, runErr
	}
	if strings.TrimSpace(out) == "" {
		out = "（命令执行完成，无输出）"
	}
	if code != 0 {
		return fmt.Sprintf("exit=%d\n%s", code, out), nil, nil
	}
	return out, nil, nil
}

func hostLooksWindows(orch *chatOrchestrator, agentID string) bool {
	if orch == nil || orch.deps.Monitor == nil {
		return false
	}
	page, err := orch.deps.Monitor.Agents(1, 500, "", "")
	if err != nil {
		return false
	}
	for _, a := range page.List {
		if a.ID == agentID {
			return strings.Contains(strings.ToLower(a.OS), "win")
		}
	}
	return false
}

func schemaWithAgentID(raw json.RawMessage) json.RawMessage {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	props, _ := m["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	props["agent_id"] = map[string]any{
		"type":        "string",
		"description": "Target server (agent) id; see list_agents or list_hosts.",
	}
	m["properties"] = props
	required := []any{}
	switch v := m["required"].(type) {
	case []any:
		required = append(required, v...)
	}
	has := false
	for _, item := range required {
		if s, ok := item.(string); ok && (s == "agent_id" || s == "agentId") {
			has = true
			break
		}
	}
	if !has {
		required = append(required, "agent_id")
	}
	m["required"] = required
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

func buildFirewallCommand(args json.RawMessage) (string, int, error) {
	action := strings.TrimSpace(tools.Arg(args, "action"))
	proto := strings.TrimSpace(tools.Arg(args, "proto"))
	if proto != "udp" {
		proto = "tcp"
	}
	port := tools.ArgInt(args, "port", 0)
	switch action {
	case "enable":
		return "(command -v ufw >/dev/null && ufw --force enable) || " +
			"(command -v firewall-cmd >/dev/null && firewall-cmd --reload) || " +
			"echo '未找到 ufw/firewalld，请人工确认防火墙状态'", probeTimeout, nil
	case "disable":
		return "(command -v ufw >/dev/null && ufw disable) || " +
			"(command -v firewall-cmd >/dev/null && systemctl stop firewalld) || " +
			"echo '未找到 ufw/firewalld，请人工确认防火墙状态'", probeTimeout, nil
	case "allow_port", "deny_port":
		if port < 1 || port > 65535 {
			return "", 0, fmt.Errorf("port 必须是 1-65535")
		}
		if action == "allow_port" {
			return fmt.Sprintf("(command -v ufw >/dev/null && ufw allow %d/%s) || "+
				"(command -v firewall-cmd >/dev/null && firewall-cmd --add-port=%d/%s --permanent && firewall-cmd --reload) || "+
				"iptables -I INPUT -p %s --dport %d -j ACCEPT", port, proto, port, proto, proto, port), probeTimeout, nil
		}
		return fmt.Sprintf("(command -v ufw >/dev/null && ufw deny %d/%s) || "+
			"(command -v firewall-cmd >/dev/null && firewall-cmd --remove-port=%d/%s --permanent && firewall-cmd --reload) || "+
			"iptables -I INPUT -p %s --dport %d -j DROP", port, proto, port, proto, proto, port), probeTimeout, nil
	default:
		return "", 0, fmt.Errorf("action 必须是 allow_port/deny_port/enable/disable")
	}
}

// injectAgentID 在事件处置时把缺省主机补成当前事件主机。
func injectAgentID(args json.RawMessage, agentID string) json.RawMessage {
	if strings.TrimSpace(agentID) == "" {
		return args
	}
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil || m == nil {
		m = map[string]any{}
	}
	if strings.TrimSpace(fmt.Sprint(nilToEmpty(m["agentId"]))) == "" &&
		strings.TrimSpace(fmt.Sprint(nilToEmpty(m["agent_id"]))) == "" {
		m["agentId"] = agentID
		m["agent_id"] = agentID
	}
	out, err := json.Marshal(m)
	if err != nil {
		return args
	}
	return out
}

func nilToEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}
