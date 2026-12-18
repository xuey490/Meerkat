package change

import (
	"path"
	"path/filepath"
	"strings"
)

// MatchGlob 用通配符匹配路径，比 filepath.Match 多支持 "**"（跨目录）。
//
// 为什么要加 "**"：filepath.Match 的 "*" 永不跨 "/"，且它根本没有 "**"。
// 而运维人员按 rsync / gitignore / 各日志轮转工具的惯例写 "/var/log/**"，
// 在原生语义下会静默匹配不到任何东西，然后得出结论「忽略规则坏了」。
// 支持这个语法比教用户换一种写法便宜得多。
//
// 语义："*" 只匹配单个路径段，"**" 匹配零个或多个路径段。
//
// 参数 Parameters:
//   - pattern (string): 通配模式。
//   - target (string): 待匹配路径。
//
// 返回 Returns:
//   - matched (bool): 是否匹配。
func MatchGlob(pattern, target string) bool {
	// 反斜杠只在 Windows 上是分隔符：Unix 上它是合法的文件名字符，
	// 也是 path.Match 的转义符，无条件替换会改变 Unix 的匹配语义。
	return matchGlobFor(pattern, target, filepath.Separator == '\\')
}

// matchGlobFor 是 MatchGlob 的显式分隔符版本（便于跨平台测试）。
//
// 参数 Parameters:
//   - pattern (string): 通配模式。
//   - target (string): 待匹配路径。
//   - windows (bool): 是否按 Windows 分隔符归一化。
//
// 返回 Returns:
//   - matched (bool): 是否匹配。
func matchGlobFor(pattern, target string, windows bool) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	if windows {
		// "C:\a\b" → "C:/a/b"。不归一化的话整串会被当成一个路径段，
		// "C:/proj/**" 永不命中；而 "**/*.tmp" 又会因为 "*" 能吞掉反斜杠
		// 而「碰巧」命中 —— 两种结果都不对。
		pattern = strings.ReplaceAll(pattern, `\`, "/")
		target = strings.ReplaceAll(target, `\`, "/")
	}
	// 两个平台都按 "/" 分段匹配。
	//
	// 不能用 filepath.Match：Windows 上分隔符是 "\\"，"/" 只是普通字符，
	// 于是 "*" 会跨目录匹配，"/var/log/*.log" 会命中 "/var/log/nginx/error.log"。
	// 面板里的规则与路径都是 POSIX 风格，用 path.Match 语义才一致。
	return matchSegments(splitGlobPath(pattern), splitGlobPath(target))
}

// splitGlobPath 按 "/" 切分路径段。
//
// 参数 Parameters:
//   - p (string): 路径。
//
// 返回 Returns:
//   - segments ([]string): 路径段。
func splitGlobPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// matchSegments 递归匹配路径段序列。
//
// 参数 Parameters:
//   - pat ([]string): 模式段。
//   - seg ([]string): 路径段。
//
// 返回 Returns:
//   - matched (bool): 是否匹配。
func matchSegments(pat, seg []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			if len(pat) == 1 {
				// 结尾的 "**" 吞掉剩余全部（包括空）。
				return true
			}
			for i := 0; i <= len(seg); i++ {
				if matchSegments(pat[1:], seg[i:]) {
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

// ValidateGlob 校验通配模式语法（新增忽略规则时用）。
//
// 参数 Parameters:
//   - pattern (string): 通配模式。
//
// 返回 Returns:
//   - err (error): 语法非法时返回非 nil。
func ValidateGlob(pattern string) error {
	trimmed := strings.TrimSpace(pattern)
	if trimmed == "" {
		return errEmptyPattern
	}
	// 逐段校验：只有 "**" 之外的段才需要符合 path.Match 的语法。
	for _, segment := range splitGlobPath(trimmed) {
		if segment == "**" {
			continue
		}
		if _, err := path.Match(segment, "probe"); err != nil {
			return err
		}
	}
	return nil
}
