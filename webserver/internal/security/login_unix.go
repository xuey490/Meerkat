//go:build !windows

package security

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Unix 的登录数据源是文本认证日志：/var/log/auth.log（Debian 系）或
// /var/log/secure（RHEL 系）。只读最后 5000 行，避免大日志把内存打满。

var (
	reFailedPass = regexp.MustCompile(`Failed password for (?:invalid user )?([^\s]+) from ([\d.]+)`)
	reInvalidUsr = regexp.MustCompile(`Invalid user ([^\s]+) from ([\d.]+)`)
	reAccepted   = regexp.MustCompile(`Accepted (?:password|publickey) for ([^\s]+) from ([\d.]+)`)
	reSshdLine   = regexp.MustCompile(`sshd`)
	reTimestamp  = regexp.MustCompile(`^([A-Z][a-z]{2}\s+\d+\s+\d{2}:\d{2}:\d{2})`)
)

// authLogFile 返回实际存在的认证日志路径；两个常见路径都不存在时返回空串。
func authLogFile() string {
	for _, f := range []string{"/var/log/auth.log", "/var/log/secure"} {
		if fi, err := os.Stat(f); err == nil && !fi.IsDir() {
			return f
		}
	}
	return ""
}

// analyzeLogins 解析认证日志，产出暴力破解 / 异常登录统计。
// 日志文件不存在时返回带 Message 的空报告而非错误——"没有日志"是常态，
// 不是故障。
func analyzeLogins() (LoginReport, error) {
	path := authLogFile()
	report := LoginReport{LogFile: path}
	if path == "" {
		report.Message = "未找到认证日志（/var/log/auth.log 或 /var/log/secure）"
		return report, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tail", "-n", "5000", path).Output()
	if err != nil {
		return report, err
	}

	failByIP := map[string]int{}
	failByUser := map[string]map[string]bool{} // user -> set(ip)

	for _, line := range strings.Split(string(out), "\n") {
		if !reSshdLine.MatchString(line) {
			continue
		}
		var ts string
		if m := reTimestamp.FindStringSubmatch(line); m != nil {
			ts = m[1]
		}
		if m := reFailedPass.FindStringSubmatch(line); m != nil {
			recordFailure(&report, failByIP, failByUser, m[1], m[2])
		} else if m := reInvalidUsr.FindStringSubmatch(line); m != nil {
			recordFailure(&report, failByIP, failByUser, m[1], m[2])
		} else if m := reAccepted.FindStringSubmatch(line); m != nil {
			user, ip := m[1], m[2]
			report.SuccessCount++
			if user == "root" {
				report.Anomalies = append(report.Anomalies, LoginAnomaly{
					Time: ts, User: user, IP: ip, Reason: "root 账户直接 SSH 登录",
				})
			}
		}
	}

	report.BruteForce = bruteForceFrom(failByUser, failByIP)
	report.TopFailedIPs = topIPs(failByIP, topFailedIPCount)
	return report, nil
}
