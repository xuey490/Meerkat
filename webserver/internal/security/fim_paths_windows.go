//go:build windows

package security

import (
	"os"
	"path/filepath"
)

// defaultFimPaths 是 Windows 上默认监控的关键文件。
//
// Linux 的默认项（/etc/passwd、/etc/ssh/sshd_config）在这里没有对应物；这些是
// 篡改真正要紧的文件：名称解析、仍会被解析的遗留 INI、以及用户的 PowerShell
// 配置文件（经典持久化落点）。
func fimCandidatePaths() []string {
	sysroot := os.Getenv("SystemRoot")
	if sysroot == "" {
		sysroot = `C:\Windows`
	}
	paths := []string{
		filepath.Join(sysroot, `System32\drivers\etc\hosts`),
		filepath.Join(sysroot, `System32\drivers\etc\networks`),
		filepath.Join(sysroot, "win.ini"),
	}
	if up := os.Getenv("USERPROFILE"); up != "" {
		paths = append(paths,
			filepath.Join(up, `Documents\WindowsPowerShell\Microsoft.PowerShell_profile.ps1`),
			filepath.Join(up, `Documents\PowerShell\Microsoft.PowerShell_profile.ps1`),
		)
	}

	// 计划任务：每个任务就是 Tasks 目录下的一个 XML 文件，是持久化最常用的落点
	// 之一。数量可能上百，只取前 80 个，避免 FIM 首轮哈希把启动拖慢。
	paths = append(paths, listFiles(filepath.Join(sysroot, `System32\Tasks`), 80)...)

	// 启动目录：快捷方式与脚本的实际存放位置（所有用户 + 当前用户）。
	if pd := os.Getenv("ProgramData"); pd != "" {
		paths = append(paths, filepath.Join(pd, `Microsoft\Windows\Start Menu\Programs\StartUp`))
	}
	if ad := os.Getenv("APPDATA"); ad != "" {
		paths = append(paths, filepath.Join(ad, `Microsoft\Windows\Start Menu\Programs\Startup`))
	}

	// 启动目录本身是目录，FIM 只哈希文件，这里展开成具体文件。
	var files []string
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			files = append(files, listFiles(p, 40)...)
			continue
		}
		files = append(files, p)
	}
	return files
}

// listFiles 返回 dir 直属（非递归）的最多 max 个普通文件。
// 目录不存在或无权限时返回空，调用方照常继续。
func listFiles(dir string, max int) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, max)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
		if len(out) >= max {
			break
		}
	}
	return out
}

// defaultFimPaths 是包初始化时确定的全平台默认监控路径表。
var defaultFimPaths = fimCandidatePaths()

// criticalFimPaths 是变更级别划为 critical 的路径模式集合。
// Windows 默认无 critical 路径：上面列出的文件更接近"配置漂移"而非"直接沦陷"。
var criticalFimPaths = map[string]bool{}
