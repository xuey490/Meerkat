//go:build !windows

package security

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// cmdTimeout 是基线/登录/威胁检查里外部命令（systemctl、tail 等）的统一超时。
// 没有它，一个卡死的辅助命令会把调用方一直挂到 HTTP 超时。
const cmdTimeout = 10 * time.Second

// BaselineItems 返回 Unix 平台的全部基线检查项（基础 14 项 + CIS 风格扩展 33 项）。
// 每一项都是只读纯函数：只解析本地文件与 /proc，或执行只读命令；权重供
// BaselineScore/ComputeScore 使用。返回顺序即执行与展示顺序。
func BaselineItems() []Item {
	return append(baseItems(), extraItems()...)
}

// baseItems 是基础基线 14 项（对应 opsmini baseline.go 的 items 主体）。
func baseItems() []Item {
	return []Item{
		newItem("ssh_root_login", "ssh", "SSH 禁止 root 密码登录", 3, func() (string, string, string) {
			v := sshdValue("PermitRootLogin")
			if v == "" {
				return StatusWarn, "未显式配置 PermitRootLogin（默认可能允许）", "建议在 /etc/ssh/sshd_config 中设置 PermitRootLogin no"
			}
			if strings.EqualFold(v, "no") || strings.EqualFold(v, "prohibit-password") {
				return StatusPass, "PermitRootLogin = " + v, ""
			}
			return StatusFail, "PermitRootLogin = " + v, "建议设为 no 或 prohibit-password，改用普通用户 + sudo"
		}),
		newItem("ssh_password_auth", "ssh", "SSH 关闭密码登录（改用密钥）", 3, func() (string, string, string) {
			v := sshdValue("PasswordAuthentication")
			if strings.EqualFold(v, "no") {
				return StatusPass, "PasswordAuthentication = no", ""
			}
			return StatusWarn, "PasswordAuthentication 未关闭", "建议密钥登录验证通过后设为 PasswordAuthentication no"
		}),
		newItem("ssh_port", "ssh", "SSH 修改默认端口 22", 1, func() (string, string, string) {
			v := sshdValue("Port")
			if v != "" && v != "22" {
				return StatusPass, "SSH 端口 = " + v, ""
			}
			return StatusWarn, "SSH 使用默认端口 22", "建议修改为非常用端口以降低扫描风险"
		}),
		newItem("ssh_protocol", "ssh", "SSH 协议版本为 2", 1, func() (string, string, string) {
			v := sshdValue("Protocol")
			if v == "" || v == "2" {
				return StatusPass, "Protocol = 2（默认）", ""
			}
			return StatusFail, "Protocol = " + v, "应强制使用 Protocol 2"
		}),
		newItem("shadow_empty_pass", "password", "无空密码账户", 3, func() (string, string, string) {
			names := shadowEmptyPasswordAccounts()
			if len(names) == 0 {
				return StatusPass, "未发现空密码账户", ""
			}
			return StatusFail, "存在空密码账户：" + strings.Join(names, ", "), "为空密码账户设置密码或锁定（passwd -l）"
		}),
		newItem("pass_max_days", "password", "密码最大有效期 ≤ 90 天", 2, func() (string, string, string) {
			v := loginDefsValue("PASS_MAX_DAYS")
			n, _ := strconv.Atoi(v)
			if v != "" && n > 0 && n <= 90 {
				return StatusPass, "PASS_MAX_DAYS = " + v, ""
			}
			return StatusWarn, "PASS_MAX_DAYS = " + baselineOrElse(v, "未设置"), "建议在 /etc/login.defs 设置 PASS_MAX_DAYS 90"
		}),
		newItem("uid0_account", "account", "无多余 UID=0 账户", 3, func() (string, string, string) {
			names := uidZeroAccounts()
			if len(names) == 0 {
				return StatusPass, "仅 root 拥有 UID=0", ""
			}
			return StatusFail, "存在 UID=0 的非 root 账户：" + strings.Join(names, ", "), "检查这些账户是否必要，删除或改 UID"
		}),
		newItem("login_no_pass", "account", "无可登录的无密码账户", 2, func() (string, string, string) {
			names := loginNoPasswordAccounts()
			if len(names) == 0 {
				return StatusPass, "未发现可登录且无密码的账户", ""
			}
			return StatusFail, "可登录且无密码账户：" + strings.Join(names, ", "), "设置密码或锁定这些账户"
		}),
		newItem("shadow_perm", "file_perm", "/etc/shadow 权限安全", 2, func() (string, string, string) {
			p, ok := filePerm("/etc/shadow")
			if !ok {
				return StatusWarn, "无法读取 /etc/shadow 权限", "检查文件是否存在"
			}
			if p <= 0o600 {
				return StatusPass, fmt.Sprintf("权限 %04o", p), ""
			}
			return StatusFail, fmt.Sprintf("权限 %04o（过宽）", p), "执行 chmod 600 /etc/shadow"
		}),
		newItem("passwd_perm", "file_perm", "/etc/passwd 权限安全", 2, func() (string, string, string) {
			p, ok := filePerm("/etc/passwd")
			if !ok {
				return StatusWarn, "无法读取 /etc/passwd 权限", "检查文件是否存在"
			}
			if p <= 0o644 {
				return StatusPass, fmt.Sprintf("权限 %04o", p), ""
			}
			return StatusFail, fmt.Sprintf("权限 %04o（过宽）", p), "执行 chmod 644 /etc/passwd"
		}),
		newItem("sshd_perm", "file_perm", "/etc/ssh/sshd_config 权限安全", 1, func() (string, string, string) {
			p, ok := filePerm("/etc/ssh/sshd_config")
			if !ok {
				return StatusPass, "未找到 sshd_config", ""
			}
			if p <= 0o600 {
				return StatusPass, fmt.Sprintf("权限 %04o", p), ""
			}
			return StatusWarn, fmt.Sprintf("权限 %04o", p), "建议 chmod 600 /etc/ssh/sshd_config"
		}),
		newItem("firewall_enabled", "firewall", "防火墙已启用", 3, func() (string, string, string) {
			backend, enabled, _ := detectFirewallState()
			if enabled {
				return StatusPass, "防火墙已启用（" + backend + "）", ""
			}
			return StatusFail, "未检测到启用的防火墙", "启用 ufw / firewalld，或在安全页配置防火墙规则"
		}),
		newItem("highrisk_port", "firewall", "无高危端口监听", 3, func() (string, string, string) {
			risky := []struct {
				port int
				name string
			}{
				{23, "Telnet"}, {445, "SMB"}, {135, "RPC"}, {1433, "MSSQL"}, {3389, "RDP"},
			}
			ports := procListenPorts()
			found := []string{}
			for _, r := range risky {
				if ports[r.port] {
					found = append(found, fmt.Sprintf("%d(%s)", r.port, r.name))
				}
			}
			if len(found) == 0 {
				return StatusPass, "未发现高危端口监听", ""
			}
			return StatusWarn, "高危端口监听：" + strings.Join(found, ", "), "确认是否必要，否则关闭或限制来源 IP"
		}),
		newItem("cron_suspicious", "cron", "无可疑计划任务", 3, func() (string, string, string) {
			sus := suspiciousCronJobs()
			if len(sus) == 0 {
				return StatusPass, "未发现可疑计划任务", ""
			}
			return StatusWarn, "发现可疑计划任务：" + strings.Join(sus, "; "), "检查计划任务，删除不明来源的下载执行命令"
		}),
	}
}

// extraItems 是 CIS 风格的扩展检查项（对应 opsmini baseline_extra.go，逐项移植）。
// 每一项都必须能只靠本地文件回答：没有网络调用，没有外部扫描器。
func extraItems() []Item {
	return []Item{
		// --- 账号与认证 ---------------------------------------------------
		newItem("uid0_non_root", "account", "除 root 外没有 UID 0 的账号", 3, func() (string, string, string) {
			var bad []string
			for _, line := range passwdLines() {
				f := strings.Split(line, ":")
				if len(f) >= 3 && f[2] == "0" && f[0] != "root" {
					bad = append(bad, f[0])
				}
			}
			if len(bad) == 0 {
				return StatusPass, "只有 root 的 UID 为 0", ""
			}
			return StatusFail, "存在 UID 0 的普通账号：" + strings.Join(bad, ", "), "立即修改这些账号的 UID，UID 0 等同于 root"
		}),
		newItem("pass_min_len", "password", "密码最短长度 ≥ 8", 2, func() (string, string, string) {
			v := loginDefsValue("PASS_MIN_LEN")
			n, err := strconv.Atoi(v)
			if err != nil {
				return StatusWarn, "未配置 PASS_MIN_LEN", "在 /etc/login.defs 设置 PASS_MIN_LEN 8"
			}
			if n >= 8 {
				return StatusPass, fmt.Sprintf("PASS_MIN_LEN = %d", n), ""
			}
			return StatusFail, fmt.Sprintf("PASS_MIN_LEN = %d", n), "建议 ≥ 8，配合 pam_pwquality 使用"
		}),
		newItem("pass_min_days", "password", "密码最短使用期 ≥ 1 天", 1, func() (string, string, string) {
			n := atoiOrZero(loginDefsValue("PASS_MIN_DAYS"))
			if n >= 1 {
				return StatusPass, fmt.Sprintf("PASS_MIN_DAYS = %d", n), ""
			}
			return StatusWarn, "PASS_MIN_DAYS 未设置或为 0", "建议设为 1，防止立即改回旧密码"
		}),
		newItem("pass_warn_age", "password", "密码到期前 7 天提醒", 1, func() (string, string, string) {
			n := atoiOrZero(loginDefsValue("PASS_WARN_AGE"))
			if n >= 7 {
				return StatusPass, fmt.Sprintf("PASS_WARN_AGE = %d", n), ""
			}
			return StatusWarn, "PASS_WARN_AGE 小于 7", "建议设为 7 天，避免密码突然过期"
		}),
		newItem("sudo_nopasswd", "account", "sudo 未配置免密提权", 2, func() (string, string, string) {
			files := []string{"/etc/sudoers"}
			if entries, err := os.ReadDir("/etc/sudoers.d"); err == nil {
				for _, e := range entries {
					files = append(files, "/etc/sudoers.d/"+e.Name())
				}
			}
			var hits []string
			for _, f := range files {
				data, err := os.ReadFile(f)
				if err != nil {
					continue
				}
				for _, line := range strings.Split(string(data), "\n") {
					trimmed := strings.TrimSpace(line)
					if trimmed == "" || strings.HasPrefix(trimmed, "#") {
						continue
					}
					if strings.Contains(trimmed, "NOPASSWD") {
						hits = append(hits, f)
						break
					}
				}
			}
			if len(hits) == 0 {
				return StatusPass, "未发现 NOPASSWD 配置", ""
			}
			return StatusWarn, "存在免密 sudo：" + strings.Join(hits, ", "), "确认这些免密规则是必需的，否则移除"
		}),
		newItem("root_home_perm", "perm", "/root 目录权限 700", 2, func() (string, string, string) {
			perm, ok := filePerm("/root")
			if !ok {
				return StatusWarn, "无法读取 /root 权限", ""
			}
			if perm&0o077 == 0 {
				return StatusPass, fmt.Sprintf("/root 权限 %o", perm), ""
			}
			return StatusFail, fmt.Sprintf("/root 权限 %o", perm), "chmod 700 /root"
		}),
		newItem("system_accounts_login", "account", "系统账号不可交互登录", 2, func() (string, string, string) {
			var bad []string
			for _, line := range passwdLines() {
				f := strings.Split(line, ":")
				if len(f) < 7 {
					continue
				}
				uid := atoiOrZero(f[2])
				shell := f[6]
				if uid > 0 && uid < 1000 && !strings.Contains(shell, "nologin") && !strings.Contains(shell, "false") && shell != "" {
					bad = append(bad, f[0])
				}
			}
			if len(bad) == 0 {
				return StatusPass, "系统账号均为 nologin/false", ""
			}
			return StatusWarn, "可登录的系统账号：" + strings.Join(bad, ", "), "把不用的服务账号 shell 改为 /usr/sbin/nologin"
		}),

		// --- SSH 加固 -----------------------------------------------------
		newItem("ssh_max_auth_tries", "ssh", "SSH MaxAuthTries ≤ 4", 2, sshdNumeric("MaxAuthTries", 4)),
		newItem("ssh_client_alive", "ssh", "SSH 空闲超时 ≤ 300 秒", 1, sshdNumeric("ClientAliveInterval", 300)),
		newItem("ssh_login_grace", "ssh", "SSH 登录宽限 ≤ 60 秒", 1, sshdNumeric("LoginGraceTime", 60)),
		newItem("ssh_permit_empty", "ssh", "SSH 禁止空密码登录", 3, func() (string, string, string) {
			v := sshdValue("PermitEmptyPasswords")
			if strings.EqualFold(v, "yes") {
				return StatusFail, "PermitEmptyPasswords = yes", "改为 no"
			}
			return StatusPass, "PermitEmptyPasswords 未开启", ""
		}),
		newItem("ssh_x11_forward", "ssh", "SSH 关闭 X11 转发", 1, func() (string, string, string) {
			v := sshdValue("X11Forwarding")
			if strings.EqualFold(v, "yes") {
				return StatusWarn, "X11Forwarding = yes", "服务器一般不需要 X11，建议设为 no"
			}
			return StatusPass, "X11Forwarding 未开启", ""
		}),
		newItem("ssh_allow_users", "ssh", "SSH 配置了 AllowUsers/AllowGroups", 1, func() (string, string, string) {
			if v := sshdValue("AllowUsers"); v != "" {
				return StatusPass, "AllowUsers = " + v, ""
			}
			if v := sshdValue("AllowGroups"); v != "" {
				return StatusPass, "AllowGroups = " + v, ""
			}
			return StatusWarn, "未限制可登录用户", "建议用 AllowUsers 或 AllowGroups 收敛入口"
		}),

		// --- 文件权限 -----------------------------------------------------
		newItem("gshadow_perm", "perm", "/etc/gshadow 权限 ≤ 640", 2, permAtMost("/etc/gshadow", 0o640)),
		newItem("group_perm", "perm", "/etc/group 权限 ≤ 644", 1, permAtMost("/etc/group", 0o644)),
		newItem("crontab_perm", "perm", "/etc/crontab 权限 ≤ 600", 2, permAtMost("/etc/crontab", 0o600)),
		newItem("boot_perm", "perm", "/boot 目录权限 ≤ 700", 1, permAtMost("/boot", 0o700)),
		newItem("ssh_host_key_perm", "perm", "SSH 主机私钥权限 ≤ 600", 3, func() (string, string, string) {
			matches, _ := filepath.Glob("/etc/ssh/ssh_host_*_key")
			if len(matches) == 0 {
				return StatusWarn, "未找到 SSH 主机私钥", ""
			}
			var bad []string
			for _, m := range matches {
				if perm, ok := filePerm(m); ok && perm&0o077 != 0 {
					bad = append(bad, fmt.Sprintf("%s(%o)", m, perm))
				}
			}
			if len(bad) == 0 {
				return StatusPass, fmt.Sprintf("%d 个私钥权限正确", len(matches)), ""
			}
			return StatusFail, "私钥权限过宽：" + strings.Join(bad, ", "), "chmod 600 /etc/ssh/ssh_host_*_key"
		}),
		newItem("world_writable_etc", "perm", "/etc 下没有全局可写文件", 2, func() (string, string, string) {
			var bad []string
			entries, err := os.ReadDir("/etc")
			if err != nil {
				return StatusWarn, "无法读取 /etc", ""
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				if info, err := e.Info(); err == nil && info.Mode().Perm()&0o002 != 0 {
					bad = append(bad, e.Name())
					if len(bad) > 5 {
						break
					}
				}
			}
			if len(bad) == 0 {
				return StatusPass, "未发现全局可写配置文件", ""
			}
			return StatusFail, "全局可写：" + strings.Join(bad, ", "), "chmod o-w 去掉全局写权限"
		}),

		// --- 内核参数 -----------------------------------------------------
		newItem("kern_ip_forward", "kernel", "未开启 IP 转发（非路由主机）", 1, sysctlIsZero("net.ipv4.ip_forward")),
		newItem("kern_accept_redirects", "kernel", "忽略 ICMP 重定向", 2, sysctlIsZero("net.ipv4.conf.all.accept_redirects")),
		newItem("kern_accept_source_route", "kernel", "忽略源路由包", 2, sysctlIsZero("net.ipv4.conf.all.accept_source_route")),
		newItem("kern_rp_filter", "kernel", "开启反向路径过滤", 1, sysctlIsOne("net.ipv4.conf.all.rp_filter")),
		newItem("kern_syncookies", "kernel", "开启 SYN Cookie 防护", 2, sysctlIsOne("net.ipv4.tcp_syncookies")),
		newItem("kern_aslr", "kernel", "地址随机化已开启", 2, func() (string, string, string) {
			v := readTrim("/proc/sys/kernel/randomize_va_space")
			if v == "2" {
				return StatusPass, "randomize_va_space = 2", ""
			}
			return StatusFail, "randomize_va_space = " + v, "sysctl -w kernel.randomize_va_space=2"
		}),
		newItem("kern_core_dump", "kernel", "限制核心转储", 1, func() (string, string, string) {
			v := readTrim("/proc/sys/fs/suid_dumpable")
			if v == "0" {
				return StatusPass, "suid_dumpable = 0", ""
			}
			return StatusWarn, "suid_dumpable = " + v, "设为 0，避免 SUID 程序转储泄露内存"
		}),

		// --- 审计与日志 ---------------------------------------------------
		newItem("auditd_active", "audit", "auditd 正在运行", 2, serviceRunning("auditd", "审计缺失时无法追溯越权操作")),
		newItem("rsyslog_active", "audit", "系统日志服务正在运行", 2, serviceRunning("rsyslog", "日志服务停掉后事故现场会丢失")),
		newItem("log_dir_perm", "audit", "/var/log 权限 ≤ 755", 1, permAtMost("/var/log", 0o755)),
		newItem("logrotate_present", "audit", "配置了日志轮转", 1, func() (string, string, string) {
			if _, err := os.Stat("/etc/logrotate.conf"); err == nil {
				return StatusPass, "存在 /etc/logrotate.conf", ""
			}
			return StatusWarn, "未找到 logrotate 配置", "日志不轮转会写满磁盘，进而影响服务"
		}),

		// --- 服务与暴露面 -------------------------------------------------
		newItem("dangerous_services", "service", "未运行 telnet/ftp 等明文服务", 3, func() (string, string, string) {
			var bad []string
			for _, svc := range []string{"telnet", "telnet.socket", "vsftpd", "proftpd", "tftp"} {
				if isServiceActive(svc) {
					bad = append(bad, svc)
				}
			}
			if len(bad) == 0 {
				return StatusPass, "未发现明文传输服务", ""
			}
			return StatusFail, "运行中的明文服务：" + strings.Join(bad, ", "), "停用并改用 SSH/SFTP"
		}),
		newItem("db_exposed", "service", "数据库/缓存端口未对 0.0.0.0 暴露", 3, func() (string, string, string) {
			var exposed []string
			for port, name := range map[int]string{3306: "mysql", 6379: "redis", 27017: "mongodb", 9200: "elasticsearch", 5432: "postgresql"} {
				if listeningOnAll(port) {
					exposed = append(exposed, fmt.Sprintf("%s:%d", name, port))
				}
			}
			if len(exposed) == 0 {
				return StatusPass, "未发现数据库端口对外监听", ""
			}
			return StatusFail, "对外监听：" + strings.Join(exposed, ", "), "改为监听 127.0.0.1 或加防火墙白名单"
		}),
		newItem("docker_socket_perm", "service", "Docker socket 权限受控", 2, func() (string, string, string) {
			perm, ok := filePerm("/var/run/docker.sock")
			if !ok {
				return StatusPass, "未安装 Docker", ""
			}
			if perm&0o006 != 0 {
				return StatusFail, fmt.Sprintf("/var/run/docker.sock 权限 %o", perm), "docker 组成员等同于 root，去掉 others 写权限"
			}
			return StatusPass, fmt.Sprintf("/var/run/docker.sock 权限 %o", perm), ""
		}),
	}
}

// ---- 以下为文件解析类辅助函数（全部只读） ----

// readFileTrim 读取文件并返回去首尾空白的全部内容；任何读失败返回空串。
func readFileTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// readTrim 等价于 readFileTrim（保留两个名字以对应 opsmini 的调用习惯）。
func readTrim(path string) string { return readFileTrim(path) }

// sshdValue 解析 sshd_config（含 /etc/ssh/sshd_config.d/*.conf drop-in 目录）中
// 某个指令的值；找不到返回空串。首个命中优先。
func sshdValue(key string) string {
	files := []string{"/etc/ssh/sshd_config"}
	if entries, err := filepath.Glob("/etc/ssh/sshd_config.d/*.conf"); err == nil {
		files = append(files, entries...)
	}
	for _, f := range files {
		for _, line := range strings.Split(readFileTrim(f), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Fields(line)
			if len(parts) >= 2 && strings.EqualFold(parts[0], key) {
				return parts[1]
			}
		}
	}
	return ""
}

// loginDefsValue 解析 /etc/login.defs 中某个键的值；找不到返回空串。
func loginDefsValue(key string) string {
	for _, line := range strings.Split(readFileTrim("/etc/login.defs"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) >= 2 && parts[0] == key {
			return parts[1]
		}
	}
	return ""
}

// baselineOrElse 返回 v；v 为空时返回 def。
func baselineOrElse(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// filePerm 返回文件的权限位；无法 stat 时 ok=false。
func filePerm(path string) (uint32, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	return uint32(fi.Mode().Perm()), true
}

// shadowEmptyPasswordAccounts 返回密码字段为空的账户列表。
func shadowEmptyPasswordAccounts() []string {
	var out []string
	for _, line := range strings.Split(readFileTrim("/etc/shadow"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) >= 2 && fields[1] == "" {
			out = append(out, fields[0])
		}
	}
	return out
}

// uidZeroAccounts 返回 UID=0 的非 root 账户列表。
func uidZeroAccounts() []string {
	var out []string
	for _, line := range strings.Split(readFileTrim("/etc/passwd"), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) >= 3 && fields[2] == "0" && fields[0] != "root" {
			out = append(out, fields[0])
		}
	}
	return out
}

// loginNoPasswordAccounts 返回"可登录且无密码"的账户：shell 是常规 shell，
// 且 shadow 中密码字段为空或被锁定。
func loginNoPasswordAccounts() []string {
	shells := map[string]bool{"/bin/bash": true, "/bin/sh": true, "/bin/zsh": true, "/usr/bin/bash": true}
	noPass := map[string]bool{}
	for _, line := range strings.Split(readFileTrim("/etc/shadow"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) >= 2 && (fields[1] == "" || strings.HasPrefix(fields[1], "!")) {
			noPass[fields[0]] = true
		}
	}
	var out []string
	for _, line := range strings.Split(readFileTrim("/etc/passwd"), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) >= 7 && shells[fields[6]] && noPass[fields[0]] {
			out = append(out, fields[0])
		}
	}
	return out
}

// passwdLines 按行返回 /etc/passwd 内容；文件不存在返回 nil。
func passwdLines() []string {
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// atoiOrZero 把字符串转 int，失败返回 0。
func atoiOrZero(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

// sshdNumeric 生成一个"指令值 ≤ max"形式的 SSH 检查函数。
// LoginGraceTime 可能带单位后缀（60s、1m），统一剥掉后再比较。
func sshdNumeric(key string, max int) func() (string, string, string) {
	return func() (string, string, string) {
		v := sshdValue(key)
		if v == "" {
			return StatusWarn, key + " 未显式配置", fmt.Sprintf("建议在 sshd_config 设置 %s %d", key, max)
		}
		n := atoiOrZero(strings.TrimRight(v, "smh"))
		if n == 0 {
			return StatusWarn, key + " = " + v, ""
		}
		if n <= max {
			return StatusPass, fmt.Sprintf("%s = %s", key, v), ""
		}
		return StatusWarn, fmt.Sprintf("%s = %s（建议 ≤ %d）", key, v, max), fmt.Sprintf("设置 %s %d", key, max)
	}
}

// permAtMost 检查路径的权限位是否不超过 want；读不到权限时给 warn。
func permAtMost(path string, want uint32) func() (string, string, string) {
	return func() (string, string, string) {
		perm, ok := filePerm(path)
		if !ok {
			return StatusWarn, "无法读取 " + path + " 权限", ""
		}
		if perm&^want == 0 {
			return StatusPass, fmt.Sprintf("%s 权限 %o", path, perm), ""
		}
		return StatusFail, fmt.Sprintf("%s 权限 %o（应 ≤ %o）", path, perm, want), fmt.Sprintf("chmod %o %s", want, path)
	}
}

// sysctlIsZero 检查一个内核参数是否为 0（键名点分，自动映射到 /proc/sys 路径）。
func sysctlIsZero(key string) func() (string, string, string) {
	return func() (string, string, string) {
		v := readTrim("/proc/sys/" + strings.ReplaceAll(key, ".", "/"))
		if v == "" {
			return StatusWarn, key + " 不可读", ""
		}
		if v == "0" {
			return StatusPass, key + " = 0", ""
		}
		return StatusWarn, key + " = " + v, fmt.Sprintf("sysctl -w %s=0", key)
	}
}

// sysctlIsOne 检查一个内核参数是否为 1（键名点分，自动映射到 /proc/sys 路径）。
func sysctlIsOne(key string) func() (string, string, string) {
	return func() (string, string, string) {
		v := readTrim("/proc/sys/" + strings.ReplaceAll(key, ".", "/"))
		if v == "" {
			return StatusWarn, key + " 不可读", ""
		}
		if v == "1" {
			return StatusPass, key + " = 1", ""
		}
		return StatusWarn, key + " = " + v, fmt.Sprintf("sysctl -w %s=1", key)
	}
}

// serviceRunning 生成一个"systemd 服务是否在运行"的检查函数，why 是未运行时
// 的修复建议。
func serviceRunning(name, why string) func() (string, string, string) {
	return func() (string, string, string) {
		if isServiceActive(name) {
			return StatusPass, name + " 运行中", ""
		}
		return StatusWarn, name + " 未运行", why
	}
}

// isServiceActive 检查一个 systemd 服务当前是否 active。
// systemctl 对非 active 状态返回非零退出码，与 opsmini 一致按"未运行"处理。
func isServiceActive(name string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "is-active", name).Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "active"
}

// suspiciousCronJobs 在系统与用户 crontab 中检测可疑的下载执行命令，最多返回 5 条。
func suspiciousCronJobs() []string {
	all := cronAllJobs()
	patterns := []string{"curl", "wget", "base64 -d", "/tmp/", "/dev/shm"}
	var out []string
	for _, job := range all {
		cmd := strings.ToLower(job.Command)
		for _, p := range patterns {
			if strings.Contains(cmd, p) {
				out = append(out, job.Command)
				break
			}
		}
	}
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// cronJob 是一条只读解析出来的 crontab 任务。
type cronJob struct {
	Source   string // 来源文件路径
	User     string // 归属用户
	Schedule string // cron 时间表达式（5 个字段或 @reboot 等）
	Command  string // 要执行的命令
}

// cronSystemJobs 读取系统级 crontab（/etc/crontab + /etc/cron.d/*）。
func cronSystemJobs() []cronJob {
	out := []cronJob{}
	// /etc/crontab：5 个时间字段 + 用户 + 命令
	if jobs := parseCronFile("/etc/crontab", true); jobs != nil {
		out = append(out, jobs...)
	}
	if entries, err := os.ReadDir("/etc/cron.d"); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			p := filepath.Join("/etc/cron.d", e.Name())
			if jobs := parseCronFile(p, true); jobs != nil {
				out = append(out, jobs...)
			}
		}
	}
	return out
}

// cronUserJobs 读取各用户的 crontab（/var/spool/cron/* 与 crontabs 子目录）。
func cronUserJobs() []cronJob {
	out := []cronJob{}
	for _, dir := range []string{"/var/spool/cron", "/var/spool/cron/crontabs"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			p := filepath.Join(dir, e.Name())
			if jobs := parseCronFile(p, false); jobs != nil {
				out = append(out, jobs...)
			}
		}
	}
	return out
}

// cronAllJobs 返回系统级与用户级 crontab 任务的合集。
func cronAllJobs() []cronJob {
	return append(cronSystemJobs(), cronUserJobs()...)
}

// parseCronFile 解析一个 crontab 文件。hasUserField 表示时间字段后是否带用户列
// （/etc/crontab 与 /etc/cron.d/* 有，/var/spool/cron/* 没有）。
func parseCronFile(path string, hasUserField bool) []cronJob {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []cronJob
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// 跳过环境变量行（SHELL=/bin/bash 等）
		if eq := strings.IndexByte(line, '='); eq > 0 && !strings.Contains(line[:eq], " ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		job := cronJob{
			Source:   path,
			Schedule: strings.Join(fields[:5], " "),
		}
		if hasUserField {
			job.User = fields[5]
			job.Command = strings.Join(fields[6:], " ")
		} else {
			job.User = filepath.Base(path)
			job.Command = strings.Join(fields[5:], " ")
		}
		if job.Command == "" {
			continue
		}
		out = append(out, job)
	}
	return out
}

// procListenPorts 解析 /proc/net/{tcp,tcp6,udp,udp6}，返回处于监听（TCP）或在用
// （UDP，无监听状态）的端口集合；/proc 不可读（如 macOS）时返回空集合。
func procListenPorts() map[int]bool {
	out := map[int]bool{}
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6"} {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		isTCP := strings.Contains(f, "tcp")
		for _, line := range strings.Split(string(data), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 4 {
				continue
			}
			// TCP 的状态 0A 即 LISTEN；UDP 出现即在用。
			if isTCP && fields[3] != "0A" {
				continue
			}
			// fields[1] 为 local_address（HEXIP:HEXPORT）
			parts := strings.Split(fields[1], ":")
			if len(parts) != 2 {
				continue
			}
			if p, err := strconv.ParseInt(parts[1], 16, 32); err == nil {
				out[int(p)] = true
			}
		}
	}
	return out
}

// listeningOnAll 检查端口是否绑定在 0.0.0.0（或 ::）上——这正是把本机数据库
// 变成对公网开放的条件。
func listeningOnAll(port int) bool {
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 4 {
				continue
			}
			// local_address 为 HEXIP:HEXPORT；状态 0A = LISTEN
			parts := strings.Split(fields[1], ":")
			if len(parts) != 2 {
				continue
			}
			p, err := strconv.ParseInt(parts[1], 16, 32)
			if err != nil || int(p) != port {
				continue
			}
			if fields[3] != "0A" {
				continue
			}
			if strings.HasSuffix(parts[0], "00000000") || parts[0] == "00000000000000000000000000000000" {
				return true
			}
		}
	}
	return false
}
