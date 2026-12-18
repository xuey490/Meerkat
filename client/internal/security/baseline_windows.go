//go:build windows

package security

import (
	"fmt"
	"golang.org/x/sys/windows/registry"
)

// regDWORD 读取一个 DWORD 注册表值；键或值不存在时返回 ok=false。
// 全部检查刻意走注册表与 PowerShell JSON（语言中立），不解析
// `net accounts` / `netsh` 等本地化输出，中文 Windows 上不会解析失败。
func regDWORD(path, name string) (uint32, bool) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

// RunBaseline 执行 Windows 基线体检（8 项，与 opsmini 一致）。
func RunBaseline() []ItemResult {
	items := []ItemResult{
		checkUAC(), checkSMB1(), checkFirewall(), checkRDPNLA(),
		checkDefender(), checkAutoUpdate(), checkGuest(), checkAdminGroup(),
	}
	return items
}

// checkUAC 用户账户控制（UAC）已启用。
func checkUAC() ItemResult {
	item := ItemResult{Key: "uac_enabled", Category: "account", Title: "用户账户控制（UAC）已启用", Weight: 3}
	v, ok := regDWORD(`SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, "EnableLUA")
	if !ok {
		item.Status = StatusWarn
		item.Detail = "无法读取 UAC 配置"
		item.Suggestion = "确认注册表 EnableLUA 存在且为 1"
		return item
	}
	if v == 1 {
		item.Status = StatusPass
		item.Detail = "EnableLUA=1"
		return item
	}
	item.Status = StatusFail
	item.Detail = "EnableLUA=0"
	item.Suggestion = "设置 → 账户 → 更改用户账户控制设置，调到默认级别后重启"
	return item
}

// checkSMB1 SMBv1 协议已禁用。
func checkSMB1() ItemResult {
	item := ItemResult{Key: "smb1_disabled", Category: "network", Title: "SMBv1 协议已禁用", Weight: 3}
	v, ok := regDWORD(`SYSTEM\CurrentControlSet\Services\LanmanServer\Parameters`, "SMB1")
	if !ok {
		item.Status = StatusWarn
		item.Detail = "未显式配置 SMB1（系统默认可能已禁用）"
		item.Suggestion = "Disable-WindowsOptionalFeature -Online -FeatureName SMB1Protocol"
		return item
	}
	if v == 0 {
		item.Status = StatusPass
		item.Detail = "SMB1=0"
		return item
	}
	item.Status = StatusFail
	item.Detail = "SMB1=1"
	item.Suggestion = "Disable-WindowsOptionalFeature -Online -FeatureName SMB1Protocol -NoRestart"
	return item
}

// checkFirewall 三个配置文件的防火墙全部启用。
func checkFirewall() ItemResult {
	item := ItemResult{Key: "firewall_enabled", Category: "network", Title: "Windows 防火墙已启用", Weight: 3}
	profiles := []struct{ path, name string }{
		{`SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\DomainProfile`, "域"},
		{`SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\StandardProfile`, "专用"},
		{`SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\PublicProfile`, "公用"},
	}
	on, total := 0, 0
	detail := ""
	for _, p := range profiles {
		v, ok := regDWORD(p.path, "EnableFirewall")
		total++
		enabled := ok && v == 1
		if enabled {
			on++
		}
		state := "未启用"
		if enabled {
			state = "已启用"
		}
		if detail != "" {
			detail += "，"
		}
		detail += p.name + "：" + state
	}
	item.Detail = detail
	switch {
	case on == total:
		item.Status = StatusPass
	case on == 0:
		item.Status = StatusFail
		item.Suggestion = "Set-NetFirewallProfile -Profile Domain,Public,Private -Enabled True"
	default:
		item.Status = StatusWarn
		item.Suggestion = "部分配置文件未启用，建议全部开启"
	}
	return item
}

// checkRDPNLA 远程桌面已关闭或强制网络级认证。
func checkRDPNLA() ItemResult {
	item := ItemResult{Key: "rdp_nla", Category: "network", Title: "远程桌面已关闭或强制网络级认证", Weight: 2}
	deny, ok := regDWORD(`SYSTEM\CurrentControlSet\Control\Terminal Server`, "fDenyTSConnections")
	if ok && deny == 1 {
		item.Status = StatusPass
		item.Detail = "远程桌面已关闭"
		return item
	}
	nla, ok := regDWORD(`SYSTEM\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp`, "UserAuthentication")
	if ok && nla == 1 {
		item.Status = StatusPass
		item.Detail = "远程桌面已开启，且强制 NLA"
		return item
	}
	item.Status = StatusWarn
	item.Detail = "远程桌面已开启但未强制 NLA"
	item.Suggestion = "系统属性 → 远程 → 仅允许使用网络级别身份验证的远程桌面连接"
	return item
}

// checkDefender Defender 实时防护已开启。
func checkDefender() ItemResult {
	item := ItemResult{Key: "defender_realtime", Category: "malware", Title: "Defender 实时防护已开启", Weight: 3}
	v, ok := regDWORD(`SOFTWARE\Microsoft\Windows Defender\Real-Time Protection`, "DisableRealtimeMonitoring")
	if !ok {
		item.Status = StatusWarn
		item.Detail = "无法读取实时防护状态（可能启用了篡改保护）"
		item.Suggestion = "在 Windows 安全中心确认「实时保护」为开启"
		return item
	}
	if v == 0 {
		item.Status = StatusPass
		item.Detail = "实时防护已开启"
		return item
	}
	item.Status = StatusFail
	item.Detail = "实时防护已关闭"
	item.Suggestion = "Windows 安全中心 → 病毒和威胁防护 → 开启实时保护"
	return item
}

// checkAutoUpdate Windows 自动更新未被组策略禁用。
func checkAutoUpdate() ItemResult {
	item := ItemResult{Key: "auto_update", Category: "patch", Title: "Windows 自动更新未被禁用", Weight: 2}
	v, ok := regDWORD(`SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate\AU`, "NoAutoUpdate")
	if ok && v == 1 {
		item.Status = StatusFail
		item.Detail = "组策略已禁用自动更新"
		item.Suggestion = "删除 NoAutoUpdate 策略，或在设置中启用自动更新"
		return item
	}
	item.Status = StatusPass
	item.Detail = "自动更新未被策略禁用"
	return item
}

// checkGuest Guest 账户已禁用（PowerShell JSON，语言中立）。
func checkGuest() ItemResult {
	item := ItemResult{Key: "guest_disabled", Category: "account", Title: "Guest 账户已禁用", Weight: 2}
	var raw []struct {
		Name    string `json:"Name"`
		Enabled bool   `json:"Enabled"`
	}
	query := `Get-LocalUser -Name Guest -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{ Name=$_.Name; Enabled=$_.Enabled } }`
	if err := psJSON(query, &raw); err != nil || len(raw) == 0 {
		item.Status = StatusWarn
		item.Detail = "无法读取 Guest 账户状态"
		item.Suggestion = "net user guest 查看"
		return item
	}
	if raw[0].Enabled {
		item.Status = StatusFail
		item.Detail = "Guest 账户已启用"
		item.Suggestion = "net user guest /active:no"
		return item
	}
	item.Status = StatusPass
	item.Detail = "Guest 账户已禁用"
	return item
}

// checkAdminGroup 本地管理员组成员不超过 3 个。
func checkAdminGroup() ItemResult {
	item := ItemResult{Key: "admin_group_size", Category: "account", Title: "本地管理员组成员不超过 3 个", Weight: 2}
	var raw []struct {
		Name string `json:"Name"`
	}
	query := `Get-LocalGroupMember -Group Administrators -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{ Name=$_.Name } }`
	if err := psJSON(query, &raw); err != nil {
		item.Status = StatusWarn
		item.Detail = "无法读取管理员组成员"
		item.Suggestion = "在「计算机管理 → 本地用户和组」中检查"
		return item
	}
	item.Detail = fmt.Sprintf("管理员组 %d 个成员", len(raw))
	if len(raw) <= 3 {
		item.Status = StatusPass
		return item
	}
	item.Status = StatusWarn
	item.Detail += "，偏多"
	item.Suggestion = "按最小权限原则收敛管理员组成员"
	return item
}
