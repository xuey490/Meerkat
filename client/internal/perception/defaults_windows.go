//go:build windows

// Windows 平台默认采集规则：中心未下发或下发为空时使用，与 webserver 侧
// change.DefaultSettingsForPlatform(PlatformWindows) 保持一致。
package perception

import (
	"os"
	"path/filepath"
)

// defaultWatchDirs 返回 Windows 缺省监视清单。
//
// 与旧版硬编码 windowsWatchDirs 相比改为按环境变量解析真实安装位置：
// SystemRoot / ProgramData / ProgramFiles 不在 C 盘或被重定向时也能找到。
// 没有 /etc 树，只盯高价值配置目录：
//   - drivers/etc：hosts、lmhosts、networks、protocol、services；
//   - ProgramData/ssh：sshd_config、administrators_authorized_keys；
//   - Program Files/OpenSSH：OpenSSH 安装目录下的默认配置。
func defaultWatchDirs() []string {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	programData := os.Getenv("ProgramData")
	if programData == "" {
		programData = `C:\ProgramData`
	}
	programFiles := os.Getenv("ProgramFiles")
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}
	return []string{
		filepath.Join(sysRoot, "System32", "drivers", "etc"),
		filepath.Join(programData, "ssh"),
		filepath.Join(programFiles, "OpenSSH"),
	}
}

// defaultExcludeGlobs 返回 Windows 默认排除的高频噪音。
//
// OpenSSH 的日志目录会被持续追加写入，不排除会每次扫描都报变更。
func defaultExcludeGlobs() []string {
	programData := os.Getenv("ProgramData")
	if programData == "" {
		programData = `C:\ProgramData`
	}
	return []string{
		filepath.ToSlash(filepath.Join(programData, "ssh", "logs")) + "/**",
	}
}
