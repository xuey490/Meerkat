//go:build windows

package security

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

// scanRunKeys 检查 Run / RunOnce 自启动注册表键的可疑命令。
// 强特征（-enc / iex / certutil 下载等）记 critical；脚本宿主 + 临时目录记 warning；
// 裸 rundll32 不报（正常软件大量使用）。
func scanRunKeys() []Finding {
	findings := []Finding{}
	hives := []struct {
		path  string
		label string
	}{
		{`SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "HKLM Run"},
		{`SOFTWARE\Microsoft\Windows\CurrentVersion\RunOnce`, "HKLM RunOnce"},
	}
	strong := []string{
		"-encodedcommand", " -enc ", "downloadstring", "invoke-expression", "iex(",
		"certutil -urlcache", "certutil -decode", "bitsadmin /transfer",
		"mshta http", "mshta javascript", "regsvr32 /s /u /i:http",
	}
	scriptHosts := []string{"powershell", "pwsh", "wscript", "cscript", "mshta"}
	tempDirs := []string{"\\temp\\", "\\tmp\\", "\\appdata\\local\\temp\\"}
	for _, hive := range hives {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, hive.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, err := k.ReadValueNames(-1)
		if err != nil {
			k.Close()
			continue
		}
		for _, name := range names {
			value, _, err := k.GetStringValue(name)
			if err != nil {
				continue
			}
			lv := strings.ToLower(value)
			severity := ""
			for _, marker := range strong {
				if strings.Contains(lv, marker) {
					severity = "critical"
					break
				}
			}
			if severity == "" {
				isScript := false
				for _, host := range scriptHosts {
					if strings.HasPrefix(lv, host) || strings.Contains(lv, host+".exe") {
						isScript = true
						break
					}
				}
				inTemp := false
				for _, dir := range tempDirs {
					if strings.Contains(lv, dir) {
						inTemp = true
						break
					}
				}
				if isScript && inTemp {
					severity = "warning"
				}
			}
			if severity != "" {
				findings = append(findings, Finding{
					Kind: "startup", Name: hive.label + "\\" + name,
					Detail: value, Severity: severity,
				})
			}
		}
		k.Close()
	}
	return findings
}

// scanDangerousProcesses 用 PowerShell Get-Process 检查已知攻击工具进程名。
func scanDangerousProcesses() []Finding {
	var procs []string
	// Get-Process 输出的 Name 不带 .exe，匹配时补齐。
	if err := psJSON("Get-Process | Select-Object -Unique -ExpandProperty Name", &procs); err != nil {
		return nil
	}
	dangerous := map[string]string{
		"mimikatz.exe": "凭据转储工具",
		"procdump.exe": "进程内存转储工具",
		"psexec.exe":   "远程执行工具",
		"psexesvc.exe": "PsExec 服务端（可能被横向移动利用）",
		"nc.exe":       "netcat（反弹 shell 常用）",
		"ncat.exe":     "ncat（反弹 shell 常用）",
		"netcat.exe":   "netcat（反弹 shell 常用）",
		"wce.exe":      "凭据提取工具",
		"gsecdump.exe": "凭据转储工具",
	}
	findings := []Finding{}
	seen := map[string]bool{}
	for _, raw := range procs {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || seen[name] {
			continue
		}
		if !strings.HasSuffix(name, ".exe") {
			name += ".exe"
		}
		if reason, hit := dangerous[name]; hit {
			seen[name] = true
			findings = append(findings, Finding{
				Kind: "process", Name: name,
				Detail: "检测到攻击工具进程：" + reason, Severity: "critical",
			})
		}
	}
	return findings
}

// scanDefenderConfig Defender 实时防护被显式关闭时记 critical 配置类威胁。
func scanDefenderConfig() []Finding {
	v, ok := regDWORD(`SOFTWARE\Microsoft\Windows Defender\Real-Time Protection`, "DisableRealtimeMonitoring")
	if ok && v == 1 {
		return []Finding{{
			Kind: "config", Name: "defender_realtime_disabled",
			Detail: "Defender 实时防护已被关闭", Severity: "critical",
		}}
	}
	return nil
}

// ScanThreats 执行 Windows 威胁扫描：自启动注册表键 + 危险进程 + Defender 配置。
func ScanThreats() ([]Finding, error) {
	findings := []Finding{}
	findings = append(findings, scanRunKeys()...)
	findings = append(findings, scanDangerousProcesses()...)
	findings = append(findings, scanDefenderConfig()...)
	return findings, nil
}
