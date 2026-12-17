//go:build !windows

package security

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Unix 防火墙后端（firewalld / ufw / iptables）的探测与读写实现。

// detectFirewallState 按特异度顺序探测 Linux/macOS 防火墙后端：
// firewalld（RHEL/CentOS 等）→ ufw（Ubuntu/Debian）→ iptables。
// 返回后端名与启用状态；Unix 探测是只读命令，err 恒为 nil。
func detectFirewallState() (string, bool, error) {
	// firewalld
	if out, ok := probeCmd("firewall-cmd", "--state"); ok && strings.TrimSpace(out) == "running" {
		return "firewalld", true, nil
	}
	// ufw
	if out, ok := probeCmd("ufw", "status"); ok {
		if strings.Contains(out, "Status: active") {
			return "ufw", true, nil
		}
		// ufw 已安装但未启用（Status: inactive），仍识别为 ufw 后端，允许面板内启用
		if strings.Contains(out, "Status: inactive") {
			return "ufw", false, nil
		}
	}
	// iptables：存在任何规则即视为启用
	if out, ok := probeCmd("iptables", "-S"); ok {
		rules := strings.Split(strings.TrimSpace(out), "\n")
		if len(rules) > 0 && strings.TrimSpace(rules[0]) != "" && rules[0] != "-P INPUT ACCEPT" {
			return "iptables", true, nil
		}
	}
	return "none", false, nil
}

// probeCmd 运行一条只读探测命令（10 秒超时），仅当退出码为 0 时返回输出。
func probeCmd(name string, args ...string) (string, bool) {
	out, err := runFirewallCmd(name, args...)
	if err != nil {
		return "", false
	}
	return out, true
}

// firewallRules 按后端枚举规则。Unix 侧全部是读命令输出的尽力解析，
// 解析不出就返回空列表，不报错。
func firewallRules(backend string) ([]FirewallRule, error) {
	var rules []FirewallRule
	switch backend {
	case "ufw":
		rules = ufwRules()
	case "firewalld":
		rules = firewalldRules()
	case "iptables":
		rules = iptablesRules()
	}
	if rules == nil {
		rules = []FirewallRule{}
	}
	return rules, nil
}

// ufwRules 解析 "ufw status" 输出为规则列表（尽力而为）。
func ufwRules() []FirewallRule {
	out, _ := runFirewallCmd("ufw", "status")
	var rules []FirewallRule
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Status") || strings.HasPrefix(line, "To") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			rules = append(rules, FirewallRule{
				Ref: fields[0], Action: strings.ToLower(fields[1]), Port: fields[2], Proto: "", Raw: line,
			})
		}
	}
	return rules
}

// firewalldRules 解析 "firewall-cmd --list-ports" 输出为规则列表（尽力而为）。
func firewalldRules() []FirewallRule {
	out, _ := runFirewallCmd("firewall-cmd", "--list-ports")
	var rules []FirewallRule
	for _, p := range strings.Fields(out) {
		parts := strings.Split(p, "/")
		if len(parts) == 2 {
			rules = append(rules, FirewallRule{Port: parts[0], Proto: parts[1], Action: "allow", Raw: p})
		}
	}
	return rules
}

// iptablesRules 解析 "iptables -L INPUT -n --line-numbers" 输出为规则列表（尽力而为）。
func iptablesRules() []FirewallRule {
	out, _ := runFirewallCmd("iptables", "-L", "INPUT", "-n", "--line-numbers")
	var rules []FirewallRule
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Chain") || strings.HasPrefix(line, "num") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 1 {
			action := "allow"
			if len(fields) >= 4 {
				action = strings.ToLower(fields[len(fields)-2])
			}
			rules = append(rules, FirewallRule{Ref: fields[0], Action: action, Raw: line})
		}
	}
	return rules
}

// enableFirewallFor 在指定 Unix 后端上启用防火墙（防火墙.go 的平台分派点）。
// ufw 为 --force enable；firewalld 为 systemctl enable --now。
func enableFirewallFor(backend string) error {
	switch backend {
	case "ufw":
		_, err := runFirewallCmd("ufw", "--force", "enable")
		return err
	case "firewalld":
		_, err := runFirewallCmd("systemctl", "enable", "--now", "firewalld")
		return err
	default:
		return errors.New("当前后端不支持面板内启用，请手动配置防火墙")
	}
}

// disableFirewallFor 在指定 Unix 后端上停用防火墙（防火墙.go 的平台分派点）。
// iptables 不提供停用——破坏性过高。
func disableFirewallFor(backend string) error {
	switch backend {
	case "ufw":
		_, err := runFirewallCmd("ufw", "disable")
		return err
	case "firewalld":
		_, err := runFirewallCmd("systemctl", "stop", "firewalld")
		return err
	default:
		return errors.New("当前后端不支持面板内停用（iptables 停用破坏性过高）")
	}
}

// writePortFor 在指定 Unix 后端上执行端口写操作（防火墙.go 的平台分派点）。
// 仅支持 ufw / firewalld / iptables；其余后端返回错误。
func writePortFor(backend, action string, port int, proto string) error {
	switch backend {
	case "ufw", "firewalld", "iptables":
		return unixWritePort(backend, action, port, proto)
	default:
		return errors.New("未检测到防火墙后端（ufw/firewalld/iptables/Windows 防火墙）")
	}
}

// deletePortRuleFor 在指定 Unix 后端上删除该端口/协议对应的规则
// （防火墙.go 的平台分派点）。
func deletePortRuleFor(backend string, port int, proto string) error {
	switch backend {
	case "ufw":
		_, err := runFirewallCmd("ufw", "delete", "allow", fmt.Sprintf("%d/%s", port, proto))
		return err
	case "firewalld":
		if _, err := runFirewallCmd("firewall-cmd", "--permanent", fmt.Sprintf("--remove-port=%d/%s", port, proto)); err != nil {
			return err
		}
		_, err := runFirewallCmd("firewall-cmd", "--reload")
		return err
	case "iptables":
		return iptablesDeletePort(port, proto)
	default:
		return errors.New("当前后端暂不支持按端口删除规则")
	}
}

// unixWritePort 在指定 Unix 后端上放行（allow）或阻止（block）一个端口。
func unixWritePort(backend, action string, port int, proto string) error {
	if action == "allow" {
		switch backend {
		case "ufw":
			_, err := runFirewallCmd("ufw", "allow", fmt.Sprintf("%d/%s", port, proto))
			return err
		case "firewalld":
			if _, err := runFirewallCmd("firewall-cmd", "--permanent", fmt.Sprintf("--add-port=%d/%s", port, proto)); err != nil {
				return err
			}
			_, err := runFirewallCmd("firewall-cmd", "--reload")
			return err
		case "iptables":
			_, err := runFirewallCmd("iptables", "-I", "INPUT", "1", "-p", proto, "--dport", strconv.Itoa(port), "-j", "ACCEPT")
			return err
		}
	}
	// block
	switch backend {
	case "ufw":
		// ufw 默认 deny incoming，「阻止」即删掉之前的放行规则。
		_, err := runFirewallCmd("ufw", "delete", "allow", fmt.Sprintf("%d/%s", port, proto))
		return err
	case "firewalld":
		if _, err := runFirewallCmd("firewall-cmd", "--permanent", fmt.Sprintf("--remove-port=%d/%s", port, proto)); err != nil {
			return err
		}
		_, err := runFirewallCmd("firewall-cmd", "--reload")
		return err
	case "iptables":
		// 真的插入 DROP，而不是删掉之前那条 ACCEPT。
		//
		// 删 ACCEPT 只是撤销「曾经放行」，链尾策略仍是 ACCEPT 时端口照样通，
		// 而 UI 上写的是「阻止」。先删后插保证重复点击不会堆叠多条 DROP；
		// 插到链首则保证它排在既有 ACCEPT 之前生效。
		_, _ = runFirewallCmd("iptables", "-D", "INPUT", "-p", proto, "--dport", strconv.Itoa(port), "-j", "DROP")
		_, err := runFirewallCmd("iptables", "-I", "INPUT", "1", "-p", proto, "--dport", strconv.Itoa(port), "-j", "DROP")
		return err
	}
	return errors.New("未检测到防火墙后端（ufw/firewalld/iptables/Windows 防火墙）")
}

// iptablesDeletePort 删除 INPUT 链上匹配该端口/协议的全部规则（含 ACCEPT 与 DROP）。
// 规则按行号从大到小逐条删除：先删小行号会使后面的行号整体前移而失效。
func iptablesDeletePort(port int, proto string) error {
	out, err := runFirewallCmd("iptables", "-L", "INPUT", "-n", "--line-numbers")
	if err != nil {
		return err
	}
	want := "dpt:" + strconv.Itoa(port)
	var nums []int
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Chain") || strings.HasPrefix(line, "num") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		n, cerr := strconv.Atoi(fields[0])
		if cerr != nil {
			continue
		}
		// 行形如：1 ACCEPT tcp -- 0.0.0.0/0 0.0.0.0/0 tcp dpt:8080
		matchedProto, hasPort := false, false
		for _, f := range fields[1:] {
			if f == proto {
				matchedProto = true
			}
			if f == want {
				hasPort = true
			}
		}
		if n > 0 && matchedProto && hasPort {
			nums = append(nums, n)
		}
	}
	if len(nums) == 0 {
		return fmt.Errorf("未找到端口 %d/%s 对应的 iptables 规则", port, proto)
	}
	sort.Ints(nums)
	var firstErr error
	for i := len(nums) - 1; i >= 0; i-- {
		if _, err := runFirewallCmd("iptables", "-D", "INPUT", strconv.Itoa(nums[i])); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// remoteAdminPort 是启用防火墙时必须保留的远程管理端口：Unix 上为 SSH 22。
func remoteAdminPort() int { return 22 }

// isPrivileged 报告进程是否以 root 运行。
func isPrivileged() bool { return os.Geteuid() == 0 }
