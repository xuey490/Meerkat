package perception

import (
	"path"
	"path/filepath"
	"strings"
)

// 默认排除 + 用户排除的匹配。
//
// 与 OpsMini 的 IgnoreGlobs 语义一致：支持 "*"（单段）与 "**"（跨目录）。
// 默认排除表 defaultExcludeGlobs 是「噪音文件」（mtab/resolv.conf 这类
// 被系统频繁改写的文件），用户规则只能在其上追加，不能移除硬黑名单。

// matchGlob 匹配路径与模式（支持 ** 跨目录）。
//
// 参数 Parameters:
//   - pattern (string): 通配模式。
//   - target (string): 待匹配路径。
//
// 返回 Returns:
//   - matched (bool): 是否匹配。
func matchGlob(pattern, target string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	return matchGlobSegments(splitGlobPath(pattern), splitGlobPath(target))
}

// splitGlobPath 按 "/" 切分路径。
//
// 参数 Parameters:
//   - p (string): 路径。
//
// 返回 Returns:
//   - segments ([]string): 路径段。
func splitGlobPath(p string) []string {
	p = strings.Trim(filepath.ToSlash(p), "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// matchGlobSegments 递归匹配路径段。
//
// 参数 Parameters:
//   - pat ([]string): 模式段。
//   - seg ([]string): 路径段。
//
// 返回 Returns:
//   - matched (bool): 是否匹配。
func matchGlobSegments(pat, seg []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			if len(pat) == 1 {
				return true
			}
			for i := 0; i <= len(seg); i++ {
				if matchGlobSegments(pat[1:], seg[i:]) {
					return true
				}
			}
			return false
		}
		if len(seg) == 0 {
			return false
		}
		ok, err := path.Match(pat[0], seg[0])
		if err != nil || !ok {
			return false
		}
		pat, seg = pat[1:], seg[1:]
	}
	return len(seg) == 0
}

// normalizeExcludePath 归一化待匹配路径：统一 "/" 分隔；Windows 盘符路径统一
// 小写（Windows 文件系统不区分大小写，C:/Windows 与 C:\WINDOWS 应视为同一路径）。
func normalizeExcludePath(p string) string {
	cleaned := filepath.ToSlash(filepath.Clean(strings.TrimSpace(p)))
	if len(cleaned) >= 2 && cleaned[1] == ':' {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

// isExcluded 判断路径是否命中排除规则（默认噪音 + 用户追加）。
//
// 参数 Parameters:
//   - target (string): 待判断路径。
//   - extra ([]string): 用户追加的 glob。
//
// 返回 Returns:
//   - excluded (bool): 是否排除。
func isExcluded(target string, extra []string) bool {
	clean := normalizeExcludePath(target)
	for _, pattern := range defaultExcludeGlobs() {
		if matchGlob(normalizeExcludePath(pattern), clean) {
			return true
		}
	}
	for _, pattern := range extra {
		if matchGlob(normalizeExcludePath(pattern), clean) {
			return true
		}
	}
	return false
}
