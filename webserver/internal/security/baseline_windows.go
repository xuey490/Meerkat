//go:build windows

package security

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// regDWORD 读取一个注册表 DWORD 值；键或值不存在时 ok=false。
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

// BaselineItems 返回 Windows 平台的全部基线检查项（8 项）。
//
// 每一项都是注册表读取或 LocalAccounts 查询，因为这两者是语言中立的。`net
// accounts` 和 `netsh advfirewall show` 被刻意避开：它们的输出会本地化，解析
// 在中文 Windows 上必然出错——而这正是这份基线存在的目标平台。
func BaselineItems() []Item {
	return []Item{
		newItem("uac_enabled", "account", "用户账户控制（UAC）已启用", 3, func() (string, string, string) {
			v, ok := regDWORD(`SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, "EnableLUA")
			if !ok {
				return StatusWarn, "无法读取 UAC 配置", "确认注册表 EnableLUA 存在且为 1"
			}
			if v == 1 {
				return StatusPass, "EnableLUA=1", ""
			}
			return StatusFail, "EnableLUA=0", "设置 → 账户 → 更改用户账户控制设置，调到默认级别后重启"
		}),
		newItem("smb1_disabled", "network", "SMBv1 协议已禁用", 3, func() (string, string, string) {
			v, ok := regDWORD(`SYSTEM\CurrentControlSet\Services\LanmanServer\Parameters`, "SMB1")
			if !ok {
				// 值不存在即系统默认；Win10 1709+ 上该功能默认关闭。
				return StatusWarn, "未显式配置 SMB1（系统默认可能已禁用）", "禁用 SMBv1 功能：Disable-WindowsOptionalFeature -Online -FeatureName SMB1Protocol"
			}
			if v == 0 {
				return StatusPass, "SMB1=0", ""
			}
			return StatusFail, "SMB1=1", "Disable-WindowsOptionalFeature -Online -FeatureName SMB1Protocol -NoRestart"
		}),
		newItem("firewall_enabled", "network", "Windows 防火墙已启用", 3, func() (string, string, string) {
			profiles := []struct{ path, name string }{
				{`SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\DomainProfile`, "域"},
				{`SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\StandardProfile`, "专用"},
				{`SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\PublicProfile`, "公用"},
			}
			var on, total int
			var detail []string
			for _, p := range profiles {
				v, ok := regDWORD(p.path, "EnableFirewall")
				total++
				if ok && v == 1 {
					on++
				}
				state := "未启用"
				if ok && v == 1 {
					state = "已启用"
				}
				detail = append(detail, p.name+"："+state)
			}
			d := strings.Join(detail, "，")
			if on == total {
				return StatusPass, d, ""
			}
			if on == 0 {
				return StatusFail, d, "Set-NetFirewallProfile -Profile Domain,Public,Private -Enabled True"
			}
			return StatusWarn, d, "部分配置文件未启用，建议全部开启"
		}),
		newItem("rdp_nla", "network", "远程桌面已关闭或强制网络级认证", 2, func() (string, string, string) {
			deny, ok := regDWORD(`SYSTEM\CurrentControlSet\Control\Terminal Server`, "fDenyTSConnections")
			if ok && deny == 1 {
				return StatusPass, "远程桌面已关闭", ""
			}
			nla, ok := regDWORD(`SYSTEM\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp`, "UserAuthentication")
			if ok && nla == 1 {
				return StatusPass, "远程桌面已开启，且强制 NLA", ""
			}
			return StatusWarn, "远程桌面已开启但未强制 NLA", "系统属性 → 远程 → 仅允许运行使用网络级别身份验证的远程桌面连接"
		}),
		newItem("defender_realtime", "malware", "Defender 实时防护已开启", 3, func() (string, string, string) {
			v, ok := regDWORD(`SOFTWARE\Microsoft\Windows Defender\Real-Time Protection`, "DisableRealtimeMonitoring")
			if !ok {
				// 篡改保护会隐藏该键；键不存在不代表被关闭。
				return StatusWarn, "无法读取实时防护状态（可能启用了篡改保护）", "在 Windows 安全中心确认「实时保护」为开启"
			}
			if v == 0 {
				return StatusPass, "实时防护已开启", ""
			}
			return StatusFail, "实时防护已关闭", "Windows 安全中心 → 病毒和威胁防护 → 管理设置 → 开启实时保护"
		}),
		newItem("auto_update", "patch", "Windows 自动更新未被禁用", 2, func() (string, string, string) {
			v, ok := regDWORD(`SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate\AU`, "NoAutoUpdate")
			if ok && v == 1 {
				return StatusFail, "组策略已禁用自动更新", "删除 NoAutoUpdate 策略，或在设置中启用自动更新"
			}
			return StatusPass, "自动更新未被策略禁用", ""
		}),
		newItem("guest_disabled", "account", "Guest 账户已禁用", 2, func() (string, string, string) {
			var raw []struct {
				Name    string `json:"Name"`
				Enabled bool   `json:"Enabled"`
			}
			if err := psJSON(`Get-LocalUser -Name Guest -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{ Name=$_.Name; Enabled=$_.Enabled } }`, &raw); err != nil || len(raw) == 0 {
				return StatusWarn, "无法读取 Guest 账户状态", "账户管理：net user guest 查看"
			}
			if raw[0].Enabled {
				return StatusFail, "Guest 账户已启用", "net user guest /active:no"
			}
			return StatusPass, "Guest 账户已禁用", ""
		}),
		newItem("admin_group_size", "account", "本地管理员组成员不超过 3 个", 2, func() (string, string, string) {
			var raw []struct {
				Name string `json:"Name"`
			}
			if err := psJSON(`Get-LocalGroupMember -Group Administrators -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{ Name=$_.Name } }`, &raw); err != nil {
				return StatusWarn, "无法读取管理员组成员", "在「计算机管理 → 本地用户和组」中检查"
			}
			n := len(raw)
			if n == 0 {
				return StatusWarn, "未读取到管理员组成员", "在「计算机管理 → 本地用户和组」中检查"
			}
			if n <= 3 {
				return StatusPass, fmt.Sprintf("管理员组 %d 个成员", n), ""
			}
			return StatusWarn, fmt.Sprintf("管理员组 %d 个成员，偏多", n), "按最小权限原则收敛管理员组成员"
		}),
	}
}
