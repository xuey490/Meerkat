package batch

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/company/monitor-webserver/internal/remote"
)

// windowsDrivePattern 匹配盘符开头的 Windows 绝对路径（C:\ 或 C:/）。
var windowsDrivePattern = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// windowsInvalidNameChars 是 Windows 文件名禁止包含的字符。
const windowsInvalidNameChars = `<>:"|?*`

// normalizeWindowsDir 规范化并校验 Windows 目标目录。
//
// 统一使用反斜杠与盘符大写；支持盘符绝对路径（C:\dir）与 UNC 路径（\\server\share\dir）。
//
// 参数 Parameters:
//   - dir (string): 用户输入的目标目录。
//
// 返回 Returns:
//   - normalized (string): 规范化后的 Windows 绝对路径。
//   - err (error): 为空、非绝对路径或含非法字符时返回非 nil。
func normalizeWindowsDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("目标目录不能为空")
	}
	if strings.ContainsRune(dir, '\x00') {
		return "", fmt.Errorf("目标目录包含非法字符")
	}
	normalized := strings.ReplaceAll(dir, "/", `\`)
	// 折叠重复反斜杠（保留 UNC 前缀 \\）。
	if strings.HasPrefix(normalized, `\\`) {
		normalized = `\\` + strings.TrimLeft(normalized[2:], `\`)
	} else {
		normalized = strings.TrimLeft(normalized, `\`)
	}
	// 去掉末尾多余反斜杠，但保留盘符根目录（C:\）与 UNC 共享根。
	for len(normalized) > 3 && strings.HasSuffix(normalized, `\`) && !strings.HasPrefix(normalized, `\\`) {
		normalized = strings.TrimSuffix(normalized, `\`)
	}
	if windowsDrivePattern.MatchString(normalized) {
		return strings.ToUpper(normalized[:1]) + normalized[1:], nil
	}
	if strings.HasPrefix(normalized, `\\`) {
		parts := strings.Split(strings.TrimPrefix(normalized, `\\`), `\`)
		if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
			return normalized, nil
		}
	}
	return "", fmt.Errorf(`Windows 目标目录必须是绝对路径（如 C:\meerkat\upload 或 \\server\share\dir）`)
}

// joinWindowsPath 拼接 Windows 远端路径。
func joinWindowsPath(dir, name string) string {
	if strings.HasSuffix(dir, `\`) {
		return dir + name
	}
	return dir + `\` + name
}

// windowsMkdirCommand 生成 Windows 创建目录命令（PowerShell，幂等）。
func windowsMkdirCommand(dir string) string {
	escaped := strings.ReplaceAll(dir, "'", "''")
	script := fmt.Sprintf("$ErrorActionPreference = 'Stop'; New-Item -ItemType Directory -Force -Path '%s' | Out-Null", escaped)
	return remote.WindowsEncodedCommand(script)
}

// windowsSFTPPath 把 Windows 原生路径转换为 OpenSSH SFTP 路径（/C:/...）。
//
// Win32-OpenSSH 的 SFTP 子系统以 `/` 为根，盘符路径需要写成 `/C:/dir/file`。
func windowsSFTPPath(nativePath string) string {
	converted := strings.ReplaceAll(nativePath, `\`, "/")
	if len(converted) >= 2 && converted[1] == ':' {
		return "/" + converted
	}
	return converted
}

// validateWindowsFileName 校验 Windows 文件名合法性。
func validateWindowsFileName(name string) error {
	if strings.ContainsAny(name, windowsInvalidNameChars) {
		return fmt.Errorf("文件名包含 Windows 非法字符（%s）", windowsInvalidNameChars)
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return fmt.Errorf("文件名不能以点或空格结尾")
	}
	return nil
}
