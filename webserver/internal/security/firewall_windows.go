//go:build windows

package security

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// Windows 防火墙后端。
//
// 读和写走两条路：
//   - 读：PowerShell Get-NetFirewallRule。netsh 的输出字段名会被本地化
//     （中文系统上是「规则名称 / 操作 / 本地端口」），解析必然出错，而
//     PowerShell 返回的是对象属性，名字不翻译。
//   - 写：netsh advfirewall。增删改各一条命令，比每次 CIM 往返快得多，也不受
//     执行策略影响（netsh 是原生 exe）。

// windowsRulePrefix 标记本面板创建的规则，方便列表里优先展示与区分。
// 只有带该前缀的规则允许删除；内置规则请到系统防火墙里管理。
const windowsRulePrefix = "MonitorWeb-"

// psTimeout 约束一次常规 PowerShell 往返。
//
// 没有它，一次缓慢的模块加载或卡死的组策略脚本会让调用方一直等到浏览器放弃，
// 表现为「面板挂了」而不是「这一页慢」。已知昂贵的查询通过 psJSONWithin 请求
// 更大的超时，而不是为所有调用统一放大。
const psTimeout = 10 * time.Second

// psForceUTF8 把 PowerShell 的输出流从控制台 OEM 代码页（中文 Windows 上是
// CP936）切到 UTF-8。
//
// 这不是美观问题：不设置时 cmdlet 打印的每个非 ASCII 字符都以旧编码字节到达，
// encoding/json 拒收并替换为 U+FFFD，规则名、网卡别名、账户描述到达前端就变成
// "???"。字节在 Go 侧就已经坏了，任何 UI 手段都救不回来。
//
// 包一层 try/catch：setter 底层是 SetConsoleOutputCP，进程没有控制台时（被
// NSSM、CREATE_NO_WINDOW 或 DETACHED_PROCESS 拉起）会抛 "The handle is
// invalid"，不捕获就会让整条命令失败。失败时退回旧行为（可能乱码），至少功能还在。
const psForceUTF8 = `try{[Console]::OutputEncoding=[System.Text.Encoding]::UTF8}catch{};`

// psJSON 运行一个 PowerShell 表达式，把它的 ConvertTo-Json 输出反序列化到 dst，
// 使用默认超时（10 秒）。本包的全部 _windows.go 文件共用这一组辅助。
func psJSON(expr string, dst any) error { return psJSONWithin(expr, dst, psTimeout) }

// psJSONWithin 是带显式超时的 psJSON，供已知较慢的查询使用（防火墙规则枚举、
// 安全事件日志解析）。
//
// 单条结果会以对象而非数组返回，所以解码前把负载归一成数组。
// 错误携带命令 stderr：裸的 "exit status 1" 会让操作者去查权限，而真实原因
// 可能只是事件日志为空或模块缺失。
func psJSONWithin(expr string, dst any, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	script := psForceUTF8 + "@(" + expr + ") | ConvertTo-Json -Depth 4 -Compress"
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("PowerShell 执行超时（%s）", timeout)
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("%w：%s", err, msg)
		}
		return err
	}

	body := bytes.TrimSpace(stdout.Bytes())
	if len(body) == 0 {
		return nil
	}
	if body[0] != '[' {
		body = append(append([]byte("["), body...), ']')
	}
	return json.Unmarshal(body, dst)
}

// firewallQueryTimeout 给防火墙规则枚举 30 秒，而非常规的 10 秒。
//
// 实测（172 条入站规则的桌面机）：Get-NetFirewallRule 取 60 条约 2.9 s，再对每条
// 调一次 Get-NetFirewallPortFilter 约 4.2 s，加上进程启动与 JSON 序列化正好在
// 10 s 上下——默认超时会把一个"慢"的查询变成"完全拿不到数据"。批量取法不可行：
// 非提权进程调用不带管道绑定的 Get-NetFirewallPortFilter 会被拒绝访问，逐条取
// 是唯一可行路径。
const firewallQueryTimeout = 30 * time.Second

// isPrivileged 报告进程是否持有提权令牌。
// os.Geteuid() 在 Windows 上恒为 -1，Unix 的判断在这里会拒绝一切写操作。
func isPrivileged() bool {
	tok := windows.GetCurrentProcessToken()
	return tok.IsElevated()
}

// remoteAdminPort 是启用防火墙时必须保留的远程管理端口：Windows 上为 RDP 3389。
func remoteAdminPort() int { return 3389 }

// detectFirewallState 通过 Get-NetFirewallProfile 读取每个配置文件的开关状态。
//
// `netsh advfirewall show allprofiles state` 打印的是本地化标签，在中文系统上
// 解析必错；Get-NetFirewallProfile 返回对象属性，属性名不翻译。
// 查询失败时返回 backend="windows"、enabled=false 并带回错误。
func detectFirewallState() (string, bool, error) {
	type profile struct {
		Name    string `json:"Name"`
		Enabled any    `json:"Enabled"`
	}
	var rows []profile
	const q = `Get-NetFirewallProfile | Select-Object Name,Enabled`
	if err := psJSON(q, &rows); err != nil {
		return "windows", false, fmt.Errorf("无法读取 Windows 防火墙状态：%s", err.Error())
	}
	if len(rows) == 0 {
		return "windows", false, errors.New("无法读取 Windows 防火墙状态：未返回任何防火墙配置")
	}
	anyOn := false
	for _, r := range rows {
		if truthy(r.Enabled) {
			anyOn = true
			break
		}
	}
	return "windows", anyOn, nil
}

// firewallRules 枚举防火墙规则；仅 Windows 后端实现，其余后端返回空列表。
func firewallRules(backend string) ([]FirewallRule, error) {
	if backend != "windows" {
		return []FirewallRule{}, nil
	}
	return windowsFirewallRules()
}

// windowsFirewallRules 列出入站规则，面板创建的排在前面的前 60 条。
func windowsFirewallRules() ([]FirewallRule, error) {
	type row struct {
		Name   string `json:"Name"`
		Proto  string `json:"Proto"`
		Port   string `json:"Port"`
		Action string `json:"Action"`
	}

	// 一台桌面机上入站规则有几百条，全量返回既慢又没人看得过来，所以截到 60 条。
	// 截断必须按「面板规则优先」来排：MonitorWeb- 开头的规则多半不在默认顺序的
	// 前 60 条里，用户刚加的规则看不到，会以为没生效。
	//
	// Action 读规则对象自己的属性，不从规则名里猜：名字带 "block" 的放行规则、
	// 名字不带 block 的阻止规则都真实存在，靠名字猜出来的「允许/阻止」是错的。
	const q = `Get-NetFirewallRule -Direction Inbound -Enabled True` +
		` | Sort-Object @{ Expression = { if ($_.DisplayName -like '` + windowsRulePrefix + `*') { 0 } else { 1 } } }, DisplayName` +
		` | Select-Object -First 60` +
		` | ForEach-Object { $p = $_ | Get-NetFirewallPortFilter;` +
		` [pscustomobject]@{ Name=$_.DisplayName; Proto=[string]$p.Protocol; Port=[string]($p.LocalPort -join ','); Action=[string]$_.Action } }`
	var rows []row
	if err := psJSONWithin(q, &rows, firewallQueryTimeout); err != nil {
		return nil, err
	}

	out := make([]FirewallRule, 0, len(rows))
	for _, r := range rows {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		action := "allow"
		if strings.EqualFold(strings.TrimSpace(r.Action), "block") {
			action = "deny"
		}
		out = append(out, FirewallRule{
			Ref:     name,
			Proto:   strings.ToLower(r.Proto),
			Port:    r.Port,
			Action:  action,
			Raw:     fmt.Sprintf("%s %s/%s", name, strings.ToLower(r.Proto), r.Port),
			Managed: strings.HasPrefix(name, windowsRulePrefix),
		})
	}
	return out, nil
}

// enableFirewallFor 启用 Windows 防火墙（防火墙.go 的平台分派点）。
// 仅支持 "windows" 后端；其余返回错误。
func enableFirewallFor(backend string) error {
	if backend != "windows" {
		return errors.New("当前后端不支持面板内启用，请手动配置防火墙")
	}
	return windowsEnableFirewall()
}

// disableFirewallFor 停用 Windows 防火墙（防火墙.go 的平台分派点）。
func disableFirewallFor(backend string) error {
	if backend != "windows" {
		return errors.New("当前后端不支持面板内停用（iptables 停用破坏性过高）")
	}
	return windowsDisableFirewall()
}

// writePortFor 在 Windows 后端上执行端口写操作（防火墙.go 的平台分派点）。
// 仅支持 "windows" 后端；其余返回错误。
func writePortFor(backend, action string, port int, proto string) error {
	if backend != "windows" {
		return errors.New("未检测到防火墙后端（ufw/firewalld/iptables/Windows 防火墙）")
	}
	if action == "allow" {
		return windowsAllowPort(port, proto)
	}
	return windowsBlockPort(port, proto)
}

// deletePortRuleFor 在 Windows 后端上删除该端口/协议对应的面板规则
// （防火墙.go 的平台分派点）。
func deletePortRuleFor(backend string, port int, proto string) error {
	if backend != "windows" {
		return errors.New("当前后端暂不支持按端口删除规则")
	}
	return windowsDeletePortRule(port, proto)
}

// windowsRuleName 拼出某端口/协议、某动作的面板规则名（固定命名、覆盖式写入）。
func windowsRuleName(action string, port int, proto string) string {
	return fmt.Sprintf("%s%s %d/%s", windowsRulePrefix, action, port, proto)
}

// windowsAllowPort 创建（或刷新）一条入站放行规则。
func windowsAllowPort(port int, proto string) error {
	return windowsWriteRule("allow", port, proto)
}

// windowsBlockPort 创建（或刷新）一条入站阻止规则。
func windowsBlockPort(port int, proto string) error {
	return windowsWriteRule("block", port, proto)
}

// windowsWriteRule 用固定规则名覆盖式写入：先删同名再加，避免同名规则越积越多。
func windowsWriteRule(action string, port int, proto string) error {
	name := windowsRuleName(action, port, proto)
	_, _ = runFirewallCmd("netsh", "advfirewall", "firewall", "delete", "rule", "name="+name)
	_, err := runFirewallCmd("netsh", "advfirewall", "firewall", "add", "rule",
		"name="+name, "dir=in", "action="+action,
		"protocol="+strings.ToUpper(proto),
		"localport="+strconv.Itoa(port),
		"profile=any", "enable=yes")
	return err
}

// windowsDeletePortRule 删除本面板为该端口/协议创建的规则（放行与阻止变体都尝试）。
// 按名删除内置规则既容易误触又难以复原，所以只删带面板前缀的固定命名规则；
// 两个变体都不存在时返回其中一个错误。
func windowsDeletePortRule(port int, proto string) error {
	var firstErr error
	for _, action := range []string{"allow", "block"} {
		name := windowsRuleName(action, port, proto)
		if _, err := runFirewallCmd("netsh", "advfirewall", "firewall", "delete", "rule", "name="+name); err == nil {
			return nil
		} else if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = fmt.Errorf("未找到端口 %d/%s 对应的面板规则", port, proto)
	}
	return firstErr
}

// windowsEnableFirewall 打开全部配置文件的防火墙。
func windowsEnableFirewall() error {
	_, err := runFirewallCmd("netsh", "advfirewall", "set", "allprofiles", "state", "on")
	return err
}

// windowsDisableFirewall 关闭全部配置文件的防火墙。
func windowsDisableFirewall() error {
	_, err := runFirewallCmd("netsh", "advfirewall", "set", "allprofiles", "state", "off")
	return err
}

// truthy 归一化 Enabled 属性：ConvertTo-Json 在较新构建上渲染为 bool，
// 在某些旧构建上是 0/1。
func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case string:
		return strings.EqualFold(t, "true") || t == "1"
	}
	return false
}
