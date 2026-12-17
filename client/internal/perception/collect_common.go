package perception

import (
	"regexp"
	"strings"
)

// 本文件放「文件源」跨平台共用的辅助函数（Linux 与 Windows 都用）：
// 事件标题里的短名、配置键名提取等。真正的扫描逻辑分别在
// collect_files.go（Linux）与 collect_files_windows.go（Windows）。

// baseName 取路径最后一段（对标 OpsMini，事件标题里不需要全路径噪音）。
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 && i < len(p)-1 {
		return p[i+1:]
	}
	return p
}

// maxWalkDepth 目录递归深度上限（防御性；/etc 实际不超过 6 层）。
const maxWalkDepth = 8

// configFieldCap 是单条变更里返回的「变化键名」上限。
//
// 上限存在的意义：一个被整段重写的配置文件可能变几百个键，
// 全塞进证据既超出 8KB 硬帽，也让人读不过来。取前 20 个足够定位。
const configFieldCap = 20

// keyNameRegex 匹配 "key = value" / "key: value" 的键名。
var keyNameRegex = regexp.MustCompile(`^\s*([A-Za-z_][\w.-]{1,48})\s*[=:]`)

// changedConfigFields 返回两段文本之间「值发生变化的键名」。
//
// 只比键集合是不够的：最常见的配置变更是「同一个键、不同的值」
// （worker_processes 4 → 1），只比键集合会恰好在这种情况下给出空列表，
// 而字段名恰恰是最有用的线索。**只取名不取值。**
//
// 参数 Parameters:
//   - before (string): 变更前（已脱敏）。
//   - after (string): 变更后（已脱敏）。
//
// 返回 Returns:
//   - fields ([]string): 变化的键名。
func changedConfigFields(before, after string) []string {
	beforeKeys := collectKeyLines(before)
	afterKeys := collectKeyLines(after)
	fields := make([]string, 0, 8)
	seen := make(map[string]struct{}, 8)
	add := func(key string) {
		if len(fields) >= configFieldCap {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		fields = append(fields, key)
	}
	for key, line := range afterKeys {
		if old, ok := beforeKeys[key]; !ok || old != line {
			add(key)
		}
	}
	for key := range beforeKeys {
		if _, ok := afterKeys[key]; !ok {
			add(key)
		}
	}
	return fields
}

// configFields 返回文本里出现的前若干个键名（新增文件用）。
//
// 参数 Parameters:
//   - text (string): 已脱敏正文。
//
// 返回 Returns:
//   - fields ([]string): 键名列表。
func configFields(text string) []string {
	keys := collectKeyLines(text)
	fields := make([]string, 0, len(keys))
	for key := range keys {
		if len(fields) >= configFieldCap {
			break
		}
		fields = append(fields, key)
	}
	return fields
}

// collectKeyLines 收集文本里每个键对应的整行内容。
//
// 参数 Parameters:
//   - text (string): 已脱敏正文。
//
// 返回 Returns:
//   - keys (map[string]string): 键名到整行内容的映射。
func collectKeyLines(text string) map[string]string {
	keys := make(map[string]string, 64)
	for _, line := range strings.Split(text, "\n") {
		if match := keyNameRegex.FindStringSubmatch(line); match != nil {
			keys[match[1]] = strings.TrimSpace(line)
		}
	}
	return keys
}
