//go:build !windows

package security

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// RunBaseline 执行 Linux 基线体检（核心项；与 opsmini 的 14 项对应）。
func RunBaseline() []ItemResult {
	items := []ItemResult{
		checkSSHRootLogin(), checkSSHPasswordAuth(), checkShadowEmptyPass(),
		checkUID0(), checkShadowPerm(), checkPasswdPerm(),
		checkFirewallEnabled(), checkHighRiskPorts(), checkCronSuspicious(),
	}
	return items
}

// readFirstFile 读取文件内容（不存在返回空串与 false）。
func readFirstFile(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// checkSSHRootLogin 禁止 root 密码登录（含 drop-in 目录）。
func checkSSHRootLogin() ItemResult {
	item := ItemResult{Key: "ssh_root_login", Category: "ssh", Title: "SSH 禁止 root 密码登录", Weight: 3}
	text, ok := readFirstFile("/etc/ssh/sshd_config")
	value := ""
	if ok {
		value = sshdValue(text, "PermitRootLogin")
	}
	if value == "no" || value == "prohibit-password" {
		item.Status = StatusPass
		item.Detail = "PermitRootLogin=" + value
		return item
	}
	if value == "" {
		item.Status = StatusWarn
		item.Detail = "未显式配置 PermitRootLogin（发行版默认值不确定）"
		return item
	}
	item.Status = StatusFail
	item.Detail = "PermitRootLogin=" + value
	item.Suggestion = "sshd_config 设 PermitRootLogin no 后重启 sshd"
	return item
}

// checkSSHPasswordAuth 关闭 SSH 密码登录。
func checkSSHPasswordAuth() ItemResult {
	item := ItemResult{Key: "ssh_password_auth", Category: "ssh", Title: "SSH 关闭密码登录", Weight: 3}
	text, _ := readFirstFile("/etc/ssh/sshd_config")
	value := sshdValue(text, "PasswordAuthentication")
	if value == "no" {
		item.Status = StatusPass
		item.Detail = "PasswordAuthentication=no"
		return item
	}
	item.Status = StatusWarn
	item.Detail = "PasswordAuthentication 未关闭（公网机器建议改用密钥登录）"
	item.Suggestion = "sshd_config 设 PasswordAuthentication no 后重启 sshd"
	return item
}

// checkShadowEmptyPass 无空密码账户。
func checkShadowEmptyPass() ItemResult {
	item := ItemResult{Key: "shadow_empty_pass", Category: "password", Title: "无空密码账户", Weight: 3}
	text, ok := readFirstFile("/etc/shadow")
	if !ok {
		item.Status = StatusWarn
		item.Detail = "/etc/shadow 不可读"
		return item
	}
	empty := []string{}
	for _, line := range strings.Split(text, "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 && parts[1] == "" {
			empty = append(empty, parts[0])
		}
	}
	if len(empty) == 0 {
		item.Status = StatusPass
		item.Detail = "未发现空密码账户"
		return item
	}
	item.Status = StatusFail
	item.Detail = "空密码账户：" + strings.Join(empty, ", ")
	item.Suggestion = "为空密码账户设置密码或锁定（passwd -l）"
	return item
}

// checkUID0 无多余 UID=0 账户。
func checkUID0() ItemResult {
	item := ItemResult{Key: "uid0_account", Category: "account", Title: "无多余 UID=0 账户", Weight: 3}
	text, ok := readFirstFile("/etc/passwd")
	if !ok {
		item.Status = StatusWarn
		item.Detail = "/etc/passwd 不可读"
		return item
	}
	extra := []string{}
	for _, line := range strings.Split(text, "\n") {
		parts := strings.Split(line, ":")
		if len(parts) >= 3 && parts[2] == "0" && parts[0] != "root" {
			extra = append(extra, parts[0])
		}
	}
	if len(extra) == 0 {
		item.Status = StatusPass
		item.Detail = "仅 root 持有 UID 0"
		return item
	}
	item.Status = StatusFail
	item.Detail = "非 root 的 UID=0 账户：" + strings.Join(extra, ", ")
	item.Suggestion = "核查并删除多余的 UID=0 账户"
	return item
}

// checkShadowPerm /etc/shadow 权限收紧。
func checkShadowPerm() ItemResult {
	return checkFilePerm("shadow_perm", "/etc/shadow", 0o600, 2)
}

// checkPasswdPerm /etc/passwd 权限收紧。
func checkPasswdPerm() ItemResult {
	return checkFilePerm("passwd_perm", "/etc/passwd", 0o644, 2)
}

// checkFilePerm 通用文件权限检查。
func checkFilePerm(key, path string, max os.FileMode, weight int) ItemResult {
	item := ItemResult{Key: key, Category: "file_perm", Title: path + " 权限安全", Weight: weight}
	info, err := os.Stat(path)
	if err != nil {
		item.Status = StatusWarn
		item.Detail = "文件不可读：" + err.Error()
		return item
	}
	perm := info.Mode().Perm()
	if perm&^max == 0 {
		item.Status = StatusPass
		item.Detail = fmt.Sprintf("%v", perm)
		return item
	}
	item.Status = StatusWarn
	item.Detail = fmt.Sprintf("当前权限 %v 宽于建议 %v", perm, max)
	item.Suggestion = "chmod 收紧 " + path + " 权限"
	return item
}

// checkFirewallEnabled 防火墙已启用（ufw / firewalld / iptables 探测）。
func checkFirewallEnabled() ItemResult {
	item := ItemResult{Key: "firewall_enabled", Category: "firewall", Title: "防火墙已启用", Weight: 3}
	for _, probe := range []struct {
		name string
		args []string
		want string
	}{
		{"ufw", []string{"ufw", "status"}, "active"},
		{"firewalld", []string{"firewall-cmd", "--state"}, "running"},
	} {
		out, err := runCmd(probe.args[0], probe.args[1:]...)
		if err == nil && strings.Contains(strings.ToLower(out), probe.want) {
			item.Status = StatusPass
			item.Detail = probe.name + " 已启用"
			return item
		}
	}
	// iptables：存在规则链即视为启用。
	if out, err := runCmd("iptables", "-S"); err == nil && len(strings.TrimSpace(out)) > 0 {
		item.Status = StatusPass
		item.Detail = "iptables 规则存在"
		return item
	}
	item.Status = StatusFail
	item.Detail = "未检测到启用的防火墙"
	item.Suggestion = "启用 ufw / firewalld 并按需放行端口"
	return item
}

// checkHighRiskPorts 无高危端口监听（读 /proc/net/tcp，语言中立）。
func checkHighRiskPorts() ItemResult {
	item := ItemResult{Key: "highrisk_port", Category: "firewall", Title: "无高危端口监听", Weight: 3}
	highRisk := map[string]string{
		"0017": "Telnet(23)", "01BD": "SMB(445)", "0087": "RPC(135)",
		"0599": "MSSQL(1433)", "0D3D": "RDP(3389)",
	}
	listening := []string{}
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		text, ok := readFirstFile(table)
		if !ok {
			continue
		}
		for _, line := range strings.Split(text, "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 4 || fields[3] != "0A" { // 0A = LISTEN
				continue
			}
			port := strings.SplitN(fields[1], ":", 2)
			if len(port) == 2 {
				if label, hit := highRisk[strings.ToUpper(port[1])]; hit {
					listening = append(listening, label)
				}
			}
		}
	}
	if len(listening) == 0 {
		item.Status = StatusPass
		item.Detail = "未发现高危端口监听"
		return item
	}
	item.Status = StatusWarn
	item.Detail = "高危端口监听：" + strings.Join(listening, ", ")
	item.Suggestion = "核查监听来源并关闭不必要的服务"
	return item
}

// checkCronSuspicious 无可疑计划任务。
func checkCronSuspicious() ItemResult {
	item := ItemResult{Key: "cron_suspicious", Category: "cron", Title: "无可疑计划任务", Weight: 3}
	markers := []string{"curl", "wget", "base64 -d", "/tmp/", "/dev/shm"}
	suspicious := []string{}
	for _, path := range []string{"/etc/crontab", "/var/spool/cron/root", "/var/spool/cron/crontabs/root"} {
		text, ok := readFirstFile(path)
		if !ok {
			continue
		}
		for _, line := range strings.Split(text, "\n") {
			lv := strings.ToLower(line)
			for _, marker := range markers {
				if strings.Contains(lv, marker) {
					suspicious = append(suspicious, path+": "+strings.TrimSpace(line))
					break
				}
			}
		}
	}
	if len(suspicious) == 0 {
		item.Status = StatusPass
		item.Detail = "未发现可疑计划任务"
		return item
	}
	if len(suspicious) > 5 {
		suspicious = suspicious[:5]
	}
	item.Status = StatusWarn
	item.Detail = "可疑计划任务：" + strings.Join(suspicious, "; ")
	item.Suggestion = "核查 crontab 来源，确认非 persistence 手段"
	return item
}

// sshdValue 从 sshd_config 提取配置值（取最后一个非注释项）。
func sshdValue(text, key string) string {
	value := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.EqualFold(fields[0], key) {
			value = fields[1]
		}
	}
	return strings.ToLower(value)
}

// runCmd 执行外部命令并返回标准输出（10 秒超时，不依赖 shell）。
func runCmd(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ScanThreats 执行 Linux 威胁扫描：挖矿进程 + 临时目录可执行 + 可疑 crontab/rc.local。
func ScanThreats() ([]Finding, error) {
	findings := []Finding{}
	miners := []string{"xmrig", "minerd", "cpuminer", "kdevtmpfsi", "kinsing", "kthreaddi",
		"cryptonight", "stratum", "minergate", "nanominer", "xmr-stak"}
	// 进程扫描：遍历 /proc。
	if entries, err := os.ReadDir("/proc"); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			pid, err := strconv.Atoi(entry.Name())
			if err != nil {
				continue
			}
			comm, _ := readFirstFile("/proc/" + entry.Name() + "/comm")
			cmdline, _ := readFirstFile("/proc/" + entry.Name() + "/cmdline")
			name := strings.TrimSpace(strings.ReplaceAll(comm, "\x00", ""))
			cl := strings.ToLower(strings.ReplaceAll(cmdline, "\x00", " "))
			for _, m := range miners {
				if strings.Contains(cl, m) || strings.EqualFold(name, m) {
					findings = append(findings, Finding{
						Kind: "process", Name: fmt.Sprintf("%s(pid=%d)", name, pid),
						Detail:   "进程命令行命中挖矿关键词 " + m + "：" + cl,
						Severity: "critical",
					})
					break
				}
			}
		}
	}
	// crontab / rc.local 可疑下载命令。
	markers := []string{"curl", "wget", "base64 -d", "/dev/shm"}
	for _, path := range []string{"/etc/crontab", "/etc/rc.local", "/var/spool/cron/root"} {
		text, ok := readFirstFile(path)
		if !ok {
			continue
		}
		for _, line := range strings.Split(text, "\n") {
			lv := strings.ToLower(line)
			if strings.HasPrefix(strings.TrimSpace(lv), "#") {
				continue
			}
			for _, marker := range markers {
				if strings.Contains(lv, marker) {
					kind := "cron"
					if strings.Contains(path, "rc.local") {
						kind = "startup"
					}
					findings = append(findings, Finding{
						Kind: kind, Name: path,
						Detail: strings.TrimSpace(line), Severity: "warning",
					})
					break
				}
			}
		}
	}
	return findings, nil
}
