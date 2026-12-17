package security

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// ErrNeedRoot 表示防火墙写操作需要更高权限（Unix 为 root，Windows 为提权令牌）。
var ErrNeedRoot = errors.New("需要 root 权限执行防火墙操作")

// firewallCmdTimeout 是单条防火墙命令的超时。
const firewallCmdTimeout = 10 * time.Second

// GetFirewallState 返回防火墙后端、启用状态与规则列表。
//
// 功能：探测本机防火墙后端（firewalld / ufw / iptables / Windows 防火墙），
// 并按后端枚举规则（Windows 截取前 60 条、面板规则优先）。
// 返回：状态与错误。Unix 后端的规则解析是尽力而为，不会报错；Windows 的规则
// 枚举要走一次 PowerShell 往返，失败时 err 非空、Rules 为空列表。
// 状态缓存由调用方自行处理，本包每次都实时探测。
func GetFirewallState() (FirewallState, error) {
	backend, enabled, detectErr := detectFirewallState()
	rules, listErr := firewallRules(backend)
	if rules == nil {
		rules = []FirewallRule{}
	}
	state := FirewallState{Backend: backend, Enabled: enabled, Rules: rules}
	if detectErr != nil {
		return state, detectErr
	}
	return state, listErr
}

// AllowPort 放行一个端口。
//
// 参数：port 取值 1-65535；proto 仅支持 tcp/udp；opts 携带权限判断与面板端口。
// 返回：无受支持后端、权限不足或参数非法时返回错误。
func AllowPort(port int, proto string, opts Options) error {
	if err := guard(port, proto, opts); err != nil {
		return err
	}
	return writePort("allow", port, proto)
}

// BlockPort 阻止（关闭）一个端口。
//
// 面板自身监听端口（opts.PanelPort，tcp）受保护，禁止关闭——否则一次误点就
// 把面板与主机的联系切断。iptables 后端插入的是链首 DROP 而不是删掉 ACCEPT。
// 参数与返回值同 AllowPort。
func BlockPort(port int, proto string, opts Options) error {
	if err := guard(port, proto, opts); err != nil {
		return err
	}
	if opts.PanelPort > 0 && proto == "tcp" && port == opts.PanelPort {
		return errors.New("禁止关闭面板自身监听端口")
	}
	return writePort("block", port, proto)
}

// EnableFirewall 启用防火墙。
//
// 启用前必须先放行面板端口（opts.PanelPort，tcp）与远程管理端口
// （Unix 为 SSH 22，Windows 为 RDP 3389），避免启用后把操作者锁死在门外。
// 仅 ufw / firewalld / Windows 后端支持面板内启用；iptables 启用过于破坏性，
// 返回错误要求手动配置。
// 返回：权限不足、后端不支持或任一放行/启用命令失败时返回错误。
func EnableFirewall(opts Options) error {
	if err := requirePrivileged(opts); err != nil {
		return err
	}
	backend, _, _ := detectFirewallState()
	if backend != "ufw" && backend != "firewalld" && backend != "windows" {
		return errors.New("当前后端不支持面板内启用，请手动配置防火墙")
	}
	// 启用前先放行面板端口 + 远程管理端口，避免启用后无法访问面板。
	if opts.PanelPort > 0 {
		if err := AllowPort(opts.PanelPort, "tcp", opts); err != nil {
			return err
		}
	}
	if err := AllowPort(remoteAdminPort(), "tcp", opts); err != nil {
		return err
	}
	return enableFirewallFor(backend)
}

// DisableFirewall 停用防火墙。
//
// iptables 后端不提供停用——清空/关闭整个 iptables 破坏性过高，返回错误；
// 其余后端分别执行 ufw disable / systemctl stop firewalld / netsh 关闭全部
// 配置文件。权限不足时返回 ErrNeedRoot。
func DisableFirewall(opts Options) error {
	if err := requirePrivileged(opts); err != nil {
		return err
	}
	backend, _, _ := detectFirewallState()
	return disableFirewallFor(backend)
}

// DeleteRule 删除指定端口/协议对应的规则。
//
// 各后端的删除对象：ufw 删除该端口的 allow 规则；firewalld 永久移除端口并
// reload；iptables 按行号从大到小删除 INPUT 链上匹配该端口/协议的全部规则
// （含 ACCEPT 与 DROP）；Windows 仅删除本面板创建的规则（放行与阻止变体都尝试）。
// 返回：权限不足、参数非法、后端不支持或删除命令失败时返回错误。
func DeleteRule(port int, proto string, opts Options) error {
	if err := guard(port, proto, opts); err != nil {
		return err
	}
	backend, _, _ := detectFirewallState()
	return deletePortRuleFor(backend, port, proto)
}

// writePort 按动作（allow/block）把端口写操作分派到具体后端（平台实现见
// firewall_unix.go / firewall_windows.go）。
func writePort(action string, port int, proto string) error {
	backend, _, _ := detectFirewallState()
	return writePortFor(backend, action, port, proto)
}

// guard 校验端口/协议合法性并确认执行权限。
// 端口须在 1-65535，协议仅支持 tcp/udp；权限不足返回 ErrNeedRoot。
func guard(port int, proto string, opts Options) error {
	if err := requirePrivileged(opts); err != nil {
		return err
	}
	if port < 1 || port > 65535 {
		return errors.New("端口范围须在 1-65535")
	}
	if proto != "tcp" && proto != "udp" {
		return errors.New("协议仅支持 tcp/udp")
	}
	return nil
}

// requirePrivileged 确认进程具备防火墙管理权限：优先使用 opts.Privileged 注入
// 的判断（便于调用方与测试注入），为 nil 时回退到平台默认判断
// （Unix uid 0 / Windows 提权令牌）。
func requirePrivileged(opts Options) error {
	if opts.Privileged != nil {
		if !opts.Privileged() {
			return ErrNeedRoot
		}
		return nil
	}
	if !isPrivileged() {
		return ErrNeedRoot
	}
	return nil
}

// runFirewallCmd 执行一条防火墙命令并返回 trim 后的输出。
//
// 一律 exec.CommandContext + 参数数组（不经 shell）+ 10 秒超时。失败时错误里
// 携带命令输出：裸的 "exit status 1" 会让操作者去查权限，而真实原因往往是
// 规则不存在。已知局限：netsh 这类原生程序在中文 Windows 上按本地代码页写
// 输出，非 UTF-8 报错文本会保留原字节（显示为替换符）；成功/失败判断不受影响，
// 为遵守"仅标准库 + golang.org/x/sys"的依赖约束，这里不做代码页转换。
func runFirewallCmd(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), firewallCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s %s 失败：%s", name, strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(string(out)), nil
}
