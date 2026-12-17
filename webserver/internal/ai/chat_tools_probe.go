package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/risk"
	"github.com/company/monitor-webserver/internal/ai/shellkind"
	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/internal/remote"
)

// ---------------------------------------------------------------------------
// 目标机探测 / 运维工具的执行层：把结构化参数组装成 POSIX 命令，经用户的
// 可见终端（capture 包装）执行。组装层做字符集校验，杜绝参数注入——这是
// 这些工具能以 L0（只读免确认）开放的前提。
// ---------------------------------------------------------------------------

// 探测命令的默认超时（秒）与慢操作超时。
const (
	probeTimeout     = 30
	probeSlowTimeout = 300
)

// probePathPattern 限定路径参数：绝对路径，仅 [A-Za-z0-9_./-]，
// 不含空白、引号、分号等任何 shell 元字符。
var probePathPattern = regexp.MustCompile(`^/[A-Za-z0-9_./-]+$`)

// probeKeywordPattern 限定 search_logs 的关键词（固定字符串匹配，
// 字符集刻意收敛，绕过引号/管道注入）。
var probeKeywordPattern = regexp.MustCompile(`^[A-Za-z0-9_ .:/@%#=,()\[\]-]*$`)

// probeValuePattern 限定 sshd 的取值（yes/no 类标志与 Port 数字单独校验）。
var probeValuePattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// registerProbeTools 把目标机探测 / 运维工具挂进 SSH 会话的工具注册表。
// 每个工具的 handler 都是「校验参数 → 组装命令 → 经可见终端执行」；
// Spec.CommandOf 同时暴露预组装命令，供门控做风险分级与审批审计。
func registerProbeTools(registry *tools.Registry, h *chatHandlers, live remote.LiveTerminal) {
	for _, spec := range tools.ProbeSpecs() {
		name := spec.Name
		registered := spec
		// 预组装命令：参数非法时返回空串，由 handler 返回具体错误给模型。
		registered.CommandOf = func(args json.RawMessage) string {
			command, _, err := buildProbeCommand(name, args)
			if err != nil {
				return ""
			}
			return command
		}
		registry.Register(registered, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
			command, timeout, buildErr := buildProbeCommand(name, args)
			if buildErr != nil {
				return "", nil, buildErr
			}
			return h.runProbeCommand(ctx, live, command, timeout)
		})
	}
}

// runProbeCommand 校验目标机 shell 类型后执行探测命令。
//
// 探测命令全部是 POSIX 语法；PowerShell / 网络设备控制台不支持（明确报错，
// 不静默失败——与 capture 包装的语义一致）。
func (h *chatHandlers) runProbeCommand(ctx context.Context, live remote.LiveTerminal, command string, timeoutSeconds int) (string, []llm.Image, error) {
	term := h.orch.deps.Remote.TerminalOf(live.SessionID)
	if term == nil {
		return "", nil, fmt.Errorf("终端会话已断开")
	}
	switch term.ShellKind() {
	case shellkind.POSIX, shellkind.Unknown:
		// Unknown 尚未探测：让包装流程按默认（POSIX）处理。
	default:
		return "该工具目前只支持 POSIX（Linux/Unix）目标机；当前会话是 " +
			term.ShellKind().String() + "，请改用 terminal_exec 或在 Linux 主机上使用。", nil, nil
	}
	return h.terminalExec(ctx, live, command, timeoutSeconds)
}

// buildProbeCommand 按工具名校验参数并组装命令；返回命令与超时秒数。
//
// 参数 Parameters:
//   - name (string): 工具名（tools.ProbeSpecs 清单内）。
//   - args (json.RawMessage): 模型给出的结构化参数。
//
// 返回 Returns:
//   - command (string): 组装好的 POSIX 命令。
//   - timeoutSeconds (int): 执行超时。
//   - err (error): 参数非法时返回非 nil（文案给模型看）。
func buildProbeCommand(name string, args json.RawMessage) (string, int, error) {
	switch name {
	case tools.NameSysOverview:
		return "hostname; uname -r; uptime; echo '--- memory(MB)'; free -m 2>/dev/null | head -2; " +
			"echo '--- rootfs'; df -hP / 2>/dev/null | tail -1; echo '--- users'; " +
			"who 2>/dev/null | head -10; echo '--- processes'; ps aux 2>/dev/null | wc -l", probeTimeout, nil

	case tools.NameListProcesses:
		sortBy := tools.Arg(args, "sortBy")
		if sortBy == "" {
			sortBy = "mem"
		}
		limit := tools.ArgInt(args, "limit", 15)
		if limit < 1 || limit > 50 {
			limit = 15
		}
		key := "-%mem"
		if sortBy == "cpu" {
			key = "-%cpu"
		}
		return fmt.Sprintf("ps aux --sort=%s | head -%d", key, limit+1), probeTimeout, nil

	case tools.NameListPorts:
		limit := tools.ArgInt(args, "limit", 40)
		if limit < 1 || limit > 200 {
			limit = 40
		}
		return fmt.Sprintf("(ss -tulnpH 2>/dev/null || netstat -tulnp 2>/dev/null) | head -%d", limit), probeTimeout, nil

	case tools.NameListDisks:
		return "df -hP 2>/dev/null | grep -vE 'tmpfs|devtmpfs|udev|overlay|squashfs'", probeTimeout, nil

	case tools.NameListNetwork:
		return "(ip -br addr 2>/dev/null || ifconfig 2>/dev/null | head -30); echo '--- routes'; " +
			"ip route 2>/dev/null | head -15 || route -n 2>/dev/null | head -15", probeTimeout, nil

	case tools.NameListServices:
		state := tools.Arg(args, "state")
		switch state {
		case "running", "failed", "all":
		default:
			state = "running"
		}
		limit := tools.ArgInt(args, "limit", 30)
		if limit < 1 || limit > 100 {
			limit = 30
		}
		flag := "--state=" + state
		if state == "all" {
			flag = "--all"
		}
		return fmt.Sprintf("systemctl list-units --type=service %s --no-pager --no-legend 2>/dev/null | head -%d",
			flag, limit), probeTimeout, nil

	case tools.NameDirUsage:
		p, err := probePath(args)
		if err != nil {
			return "", 0, err
		}
		depth := tools.ArgInt(args, "depth", 1)
		if depth < 0 || depth > 4 {
			depth = 1
		}
		return fmt.Sprintf("du -sh -- %s 2>/dev/null; du -h --max-depth=%d -- %s 2>/dev/null | sort -rh | head -25",
			p, depth, p), probeTimeout, nil

	case tools.NameReadFile:
		p, err := probePath(args)
		if err != nil {
			return "", 0, err
		}
		lines := tools.ArgInt(args, "lines", 100)
		if lines < 1 || lines > 400 {
			lines = 100
		}
		return fmt.Sprintf("ls -l -- %s 2>&1 | head -2; echo '---'; head -c 32768 -- %s 2>&1 | head -n %d",
			p, p, lines), probeTimeout, nil

	case tools.NameSearchLogs:
		p, err := probePath(args)
		if err != nil {
			return "", 0, err
		}
		keyword := strings.TrimSpace(tools.Arg(args, "keyword"))
		if keyword != "" && !probeKeywordPattern.MatchString(keyword) {
			return "", 0, fmt.Errorf("关键词包含不支持的字符（仅支持字母数字与 _ . : / @ %% # = , ( ) [ ] - 空格）")
		}
		lines := tools.ArgInt(args, "lines", 50)
		if lines < 1 || lines > 200 {
			lines = 50
		}
		// 固定字符串匹配（grep -F），不解析正则；先 tail 限定窗口避免全文件扫描。
		filter := "cat"
		if keyword != "" {
			filter = fmt.Sprintf("grep -F -i -e %s", strconv.Quote(keyword))
		}
		return fmt.Sprintf("tail -n 5000 -- %s 2>&1 | %s | tail -n %d", p, filter, lines), probeTimeout, nil

	case tools.NameCleanTemp:
		days := tools.ArgInt(args, "days", 7)
		if days < 1 || days > 365 {
			days = 7
		}
		return fmt.Sprintf("find /tmp /var/tmp -xdev -type f -mtime +%d -print -delete 2>/dev/null | wc -l", days),
			probeSlowTimeout, nil

	case tools.NameTruncateLog:
		p, err := probePath(args)
		if err != nil {
			return "", 0, err
		}
		if risk.SensitiveTarget(p) {
			return "", 0, fmt.Errorf("拒绝截断：%s 是凭据 / SSH / 账户类敏感系统文件，可能直接导致无法登录目标机", p)
		}
		keep := tools.ArgInt(args, "keepLines", 1000)
		if keep < 1 || keep > 100000 {
			keep = 1000
		}
		// 先备份再截断；用 cat > 重写保持原文件 inode（持有该文件的进程不会拿 EBADF）。
		return fmt.Sprintf("ls -l -- %s; cp -a -- %s %s.bak.$(date +%%s) && "+
			"tail -n %d -- %s > %s.trunc && cat %s.trunc > %s && rm -f %s.trunc; "+
			"echo '--- after'; ls -l -- %s",
			p, p, p, keep, p, p, p, p, p, p), probeTimeout, nil

	case tools.NameFreezeProc, tools.NameResumeProc:
		pid, err := probePID(args)
		if err != nil {
			return "", 0, err
		}
		signal := "STOP"
		if name == tools.NameResumeProc {
			signal = "CONT"
		}
		return fmt.Sprintf("ps -p %d -o pid,user,comm 2>/dev/null; kill -%s %d && echo 'signal %s sent to %d'",
			pid, signal, pid, signal, pid), probeTimeout, nil

	case tools.NameKillProcess:
		pid, err := probePID(args)
		if err != nil {
			return "", 0, err
		}
		signal := tools.Arg(args, "signal")
		if signal != "SIGKILL" {
			signal = "SIGTERM"
		}
		return fmt.Sprintf("ps -p %d -o pid,user,comm 2>/dev/null; kill -%s %d && echo 'signal %s sent to %d'",
			pid, signal, pid, signal, pid), probeTimeout, nil

	case tools.NameWriteFile:
		p, err := probePath(args)
		if err != nil {
			return "", 0, err
		}
		if risk.SensitiveTarget(p) {
			return "", 0, fmt.Errorf("拒绝写入：%s 是凭据 / SSH / 账户类敏感系统文件，请改用专用工具或人工修改", p)
		}
		content := tools.Arg(args, "content")
		if content == "" {
			return "", 0, fmt.Errorf("content 不能为空")
		}
		mode := tools.Arg(args, "mode")
		op := ">"
		if mode == "append" {
			op = ">>"
		}
		// base64 传输内容：单行安全字符集，经 base64 -d 还原，杜绝任何 shell 注入。
		encoded := base64.StdEncoding.EncodeToString([]byte(content))
		backup := fmt.Sprintf("[ -e %s ] && cp -a -- %s %s.bak.$(date +%%s); ", p, p, p)
		return backup + fmt.Sprintf("printf %%s %s | base64 -d %s %s && wc -c %s",
			strconv.Quote(encoded), op, p, p), probeTimeout, nil

	case tools.NameDeletePath:
		p, err := probePath(args)
		if err != nil {
			return "", 0, err
		}
		// 根目录 / 顶层系统目录 / 家目录等灾难性目标与敏感系统文件直接拒绝
		// （即使开启上帝模式或自动放行也不会执行）；其余路径由 L3 护栏在参数层兜底。
		if why := risk.DangerousTarget(p, true); why != "" {
			return "", 0, fmt.Errorf("拒绝删除：目标 %s（%s）", p, why)
		}
		if risk.SensitiveTarget(p) {
			return "", 0, fmt.Errorf("拒绝删除：%s 是凭据 / SSH / 账户类敏感系统文件", p)
		}
		return fmt.Sprintf("du -sh -- %s 2>/dev/null; rm -rf -- %s && echo 'deleted %s'", p, p, p),
			probeSlowTimeout, nil

	case tools.NameCompressDir:
		p, err := probePath(args)
		if err != nil {
			return "", 0, err
		}
		out := strings.TrimSpace(tools.Arg(args, "output"))
		if out == "" {
			out = fmt.Sprintf("/tmp/%s-%d.tar.gz", path.Base(p), time.Now().Unix())
		}
		if !probePathPattern.MatchString(out) {
			return "", 0, fmt.Errorf("输出路径必须是绝对路径且仅含 [A-Za-z0-9_./-]")
		}
		return fmt.Sprintf("tar -czf %s -- %s 2>&1 | head -5; ls -lh -- %s", out, p, out), probeSlowTimeout, nil

	case tools.NameModifySSHd:
		key := tools.Arg(args, "key")
		value := strings.TrimSpace(tools.Arg(args, "value"))
		switch key {
		case "Port":
			port := tools.ArgInt(args, "portNumber", 0)
			if port == 0 {
				port, _ = strconv.Atoi(value)
			}
			if port < 1 || port > 65535 {
				return "", 0, fmt.Errorf("Port 取值必须是 1-65535")
			}
			value = strconv.Itoa(port)
		case "PermitRootLogin", "PasswordAuthentication":
			if !probeValuePattern.MatchString(value) {
				return "", 0, fmt.Errorf("取值只能包含字母数字与连字符（如 yes / no / prohibit-password）")
			}
		default:
			return "", 0, fmt.Errorf("不支持的 sshd 配置项 %q", key)
		}
		// 备份 → sed 整行替换（含注释行）→ sshd -t 语法校验（不重启服务）。
		return fmt.Sprintf("cp -a /etc/ssh/sshd_config /etc/ssh/sshd_config.bak.$(date +%%s) && "+
			"sed -i -E 's|^#?%s .*$|%s %s|' /etc/ssh/sshd_config && "+
			"grep -nE '^%s[[:space:]]' /etc/ssh/sshd_config; "+
			"sshd -t 2>&1 && echo 'sshd -t OK（尚未重启 sshd，重启后生效）' || echo 'sshd -t 校验失败，请回查备份'",
			key, key, value, key), probeTimeout, nil
	}
	return "", 0, fmt.Errorf("未知探测工具 %s", name)
}

// probePath 取并校验路径参数。
func probePath(args json.RawMessage) (string, error) {
	p := strings.TrimSpace(tools.Arg(args, "path"))
	if p == "" {
		return "", fmt.Errorf("path 不能为空")
	}
	if !probePathPattern.MatchString(p) {
		return "", fmt.Errorf("path 必须是绝对路径且仅含 [A-Za-z0-9_./-]（不允许空格与特殊字符）")
	}
	return p, nil
}

// probePID 取并校验进程 ID 参数；1 号进程（init / systemd）一律拒绝。
func probePID(args json.RawMessage) (int, error) {
	pid := tools.ArgInt(args, "pid", 0)
	if pid < 1 {
		return 0, fmt.Errorf("pid 必须是正整数")
	}
	if pid == 1 {
		return 0, fmt.Errorf("拒绝操作 1 号进程（init / systemd），可能直接导致目标机失联或宕机")
	}
	return pid, nil
}
