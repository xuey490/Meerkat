//go:build linux

// 操作者归因：文件变更发生时，推断「此刻谁登录在这台机器上」。
//
// 没有审计子系统（auditd）就不能证明是谁改的文件——这里做的是推断，
// 置信度永远是 inferred：从 utmp（who -u）读当前活跃会话，把最近的
// SSH 会话作为操作者候选写进信号证据，供人工与评分使用。
// 评分规则（webserver review）按 inferred 降权（0.10 而非 0.25），
// 公网来源 IP 会显著加分。
package perception

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// inferActor 返回当前的活跃 SSH 会话（最近使用的一个）。
//
// 选择标准：who -u 输出里 idle 最小的 pts/* 会话（pts 是 SSH/telnet 远程
// 会话；tty1 是本机控制台）。没有活跃远程会话时返回 unknown。
func inferActor() Actor {
	out, err := exec.Command("who", "-u").CombinedOutput()
	if err != nil {
		return Actor{Kind: "unknown", Confidence: "unknown"}
	}
	best := Actor{Kind: "unknown", Confidence: "unknown"}
	bestIdle := -1
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		// 行格式有两种（以 Ubuntu 20.04 为例）：
		//   新: root pts/0 2026-12-14 07:47 00:08 6904 (192.168.1.14)
		//   旧: root pts/0 18:05     .      6904 (192.168.1.14)
		// 统一从行尾倒着解析：末列 (ip)，倒数第二列是数字 pid，pid 前是 idle。
		// pts/* 是远程会话；tty1 是本机控制台，不算 SSH 操作者。
		if len(f) < 4 || !strings.HasPrefix(f[1], "pts/") {
			continue
		}
		user := f[0]
		idle := -1
		var ip string
		i := len(f) - 1
		last := f[i]
		if strings.HasPrefix(last, "(") && strings.HasSuffix(last, ")") {
			ip = strings.TrimSuffix(strings.TrimPrefix(last, "("), ")")
			i--
		}
		// 跳过 pid（纯数字）
		if i >= 0 && isAllDigits(f[i]) {
			i--
		}
		// idle："." 表示正在操作；"old" 表示很久；HH:MM 按分钟计
		if i >= 0 {
			switch {
			case f[i] == ".":
				idle = 0
			case f[i] == "old":
				idle = 999
			case strings.Contains(f[i], ":"):
				parts := strings.Split(f[i], ":")
				if len(parts) == 2 {
					h, e1 := strconv.Atoi(parts[0])
					m, e2 := strconv.Atoi(parts[1])
					if e1 == nil && e2 == nil {
						idle = h*60 + m
					}
				}
			}
		}
		if idle < 0 {
			idle = 999
		}
		// 取最近使用的会话；超过 30 分钟空闲的会话不算「正在操作」。
		if bestIdle == -1 || idle < bestIdle {
			best = Actor{
				Kind: "ssh_session", User: user, IP: ip, How: "ssh",
				Confidence: "inferred", IdleMinutes: idle,
			}
			bestIdle = idle
		}
	}
	if bestIdle > 30 {
		return Actor{Kind: "unknown", Confidence: "unknown"}
	}
	return best
}

// isAllDigits 纯数字判断（pid 列识别用）。
func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// actorActive 报告推断器可用（Linux 上恒可用，失败退化为 unknown）。
func actorActive() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "who", "-u").Run() == nil
}
