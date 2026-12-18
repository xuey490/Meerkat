package batch

import (
	"fmt"
	"path"
	"strings"
)

// normalizeLinuxDir 规范化并校验 Linux 目标目录。
//
// Linux 路径使用正斜杠，必须是绝对路径；用 path.Clean 折叠 `.`、`..` 与重复斜杠，
// 避免 `..` 逃逸到非预期目录。
//
// 参数 Parameters:
//   - dir (string): 用户输入的目标目录。
//
// 返回 Returns:
//   - normalized (string): 规范化后的绝对路径。
//   - err (error): 为空、非绝对路径或含 NUL 时返回非 nil。
func normalizeLinuxDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("目标目录不能为空")
	}
	if strings.ContainsRune(dir, '\x00') {
		return "", fmt.Errorf("目标目录包含非法字符")
	}
	if !strings.HasPrefix(dir, "/") {
		return "", fmt.Errorf("Linux 目标目录必须是绝对路径（以 / 开头）")
	}
	return path.Clean(dir), nil
}

// joinLinuxPath 拼接 Linux 远端路径。
func joinLinuxPath(dir, name string) string {
	if dir == "/" {
		return "/" + name
	}
	return strings.TrimRight(dir, "/") + "/" + name
}

// linuxMkdirCommand 生成 Linux 创建目录命令（幂等）。
func linuxMkdirCommand(dir string) string {
	return "mkdir -p -- " + shellSingleQuote(dir)
}

// shellSingleQuote 用单引号包裹 shell 参数并转义内部单引号。
func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
