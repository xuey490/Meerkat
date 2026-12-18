//go:build windows

package security

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Windows 的威胁扫描检查三类落点：Run/RunOnce 自启动键、进程表中的危险工具、
// Defender 实时防护开关。Unix 专属的检查（/proc、crontab、rc.local、systemd）
// 在这里都没有对应物。

// ScanThreats 执行一轮威胁扫描，返回本轮命中的全部 findings。
//
// 功能（Windows）：
//   - Run/RunOnce 自启动项命中加载器特征（编码 PowerShell、下载 cradle 等）
//     → critical；脚本宿主 + 临时目录组合 → warning；
//   - 进程表中出现 mimikatz/psexec/nc 等几乎不可能是合法业务的工具 → critical；
//   - Defender 实时防护被显式关闭（DisableRealtimeMonitoring=1）→ critical。
//
// 返回：findings 与错误。单个数据源失败按"该源无发现"处理。去重与
// FirstSeen/LastSeen 由调用方维护，返回条目的时间字段为零值。
func ScanThreats() ([]ThreatFinding, error) {
	var out []ThreatFinding
	out = append(out, scanRunKeys()...)
	out = append(out, scanProcessNames()...)
	out = append(out, scanDefender()...)
	return out, nil
}

// scanRunKeys 标记命令行长得像加载器的自启动项。
//
// 判定刻意保守：rundll32 和 %TEMP% 被大量正规软件使用——打印机的驱动更新器以
// rundll32 启动、壁纸小工具就住在 %TEMP%。把它们报成 critical 会训练操作者
// 无视整个页面。只有命令带有"没有良性解释"的特征（编码 PowerShell、内存下载
// cradle），或脚本宿主运行在临时目录时才上报；单纯的 rundll32 调用永不上报。
func scanRunKeys() []ThreatFinding {
	keys := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\RunOnce`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\RunOnce`},
	}

	// 任何上下文都属恶意的命令特征。
	strong := []string{
		"-encodedcommand", " -enc ", "downloadstring", "invoke-expression", "iex(",
		"certutil -urlcache", "certutil -decode", "bitsadmin /transfer",
		"mshta http", "mshta javascript", "regsvr32 /s /u /i:http",
	}
	// 只有伴随临时路径才可疑的解释器宿主。
	scriptHosts := []string{"powershell", "pwsh", "wscript", "cscript", "mshta"}
	tempMarkers := []string{`\temp\`, `\tmp\`, `\appdata\local\temp\`}

	var out []ThreatFinding
	for _, k := range keys {
		key, err := registry.OpenKey(k.root, k.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, _ := key.ReadValueNames(0)
		for _, name := range names {
			val, _, verr := key.GetStringValue(name)
			if verr != nil {
				continue
			}
			lower := strings.ToLower(val)

			severity, hit := "", ""
			for _, pat := range strong {
				if strings.Contains(lower, pat) {
					severity, hit = "critical", pat
					break
				}
			}
			if severity == "" {
				hasHost, hasTemp := false, false
				for _, h := range scriptHosts {
					if strings.Contains(lower, h) {
						hasHost = true
						break
					}
				}
				for _, t := range tempMarkers {
					if strings.Contains(lower, t) {
						hasTemp = true
						hit = t
						break
					}
				}
				if hasHost && hasTemp {
					severity = "warning"
				}
			}
			if severity == "" {
				continue
			}
			out = append(out, ThreatFinding{
				Kind:     "startup",
				Name:     name,
				Severity: severity,
				Detail: fmt.Sprintf("自启动项 %s（%s）命中特征 %q：%s",
					name, k.path, strings.TrimSpace(hit), val),
			})
		}
		key.Close()
	}
	return out
}

// scanProcessNames 把进程表与"在业务主机上几乎不可能是合法的"名字表比对：
// 凭据窃取、反弹 shell、横向移动工具。
//
// 进程枚举走 PowerShell Get-Process（只依赖标准库 + x/sys 的约束下最省事的
// 可行路径）。Get-Process 的 Name 不带 .exe 后缀，而名字表沿用完整文件名，
// 所以匹配前补上后缀。
func scanProcessNames() []ThreatFinding {
	known := map[string]string{
		"mimikatz.exe": "凭据窃取工具",
		"procdump.exe": "常被用于导出 lsass 内存",
		"psexec.exe":   "远程执行工具",
		"psexesvc.exe": "远程执行服务端",
		"nc.exe":       "网络工具，常被用作反弹 shell",
		"ncat.exe":     "网络工具，常被用作反弹 shell",
		"netcat.exe":   "网络工具，常被用作反弹 shell",
		"wce.exe":      "凭据窃取工具",
		"gsecdump.exe": "凭据窃取工具",
	}

	var rows []struct {
		Name string `json:"Name"`
		PID  int    `json:"PID"`
		Path string `json:"Path"`
	}
	// Path 逐对象 try/catch：无权限读系统进程主模块时 PowerShell 会抛异常，
	// 不捕获会让整条管道终止。
	const q = `Get-Process | ForEach-Object { $p=''; try { $p=[string]$_.Path } catch {}; ` +
		`[pscustomobject]@{ Name=$_.Name; PID=$_.Id; Path=$p } }`
	if err := psJSON(q, &rows); err != nil {
		return nil
	}

	var out []ThreatFinding
	for _, r := range rows {
		lower := strings.ToLower(strings.TrimSpace(r.Name))
		if lower == "" {
			continue
		}
		if !strings.HasSuffix(lower, ".exe") {
			lower += ".exe"
		}
		desc, hit := known[lower]
		if !hit {
			continue
		}
		out = append(out, ThreatFinding{
			Kind:     "process",
			Name:     r.Name,
			Severity: "critical",
			Detail:   fmt.Sprintf("%s（PID %d）%s，路径：%s", r.Name, r.PID, desc, r.Path),
		})
	}
	return out
}

// scanDefender 报告实时防护被显式关闭的情况。篡改保护会把这个键整个藏起来，
// 而"键不存在"不是被篡改的证据，所以只上报显式的 1。
func scanDefender() []ThreatFinding {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows Defender\Real-Time Protection`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("DisableRealtimeMonitoring")
	if err != nil || v != 1 {
		return nil
	}
	return []ThreatFinding{{
		Kind:     "config",
		Name:     "Defender 实时防护",
		Severity: "critical",
		Detail:   "Windows Defender 实时防护已被关闭，主机失去主要恶意软件拦截能力",
	}}
}
