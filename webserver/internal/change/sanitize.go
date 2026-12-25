package change

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// errEmptyPattern 表示忽略规则为空。
var errEmptyPattern = errors.New("忽略规则不能为空")

// hardBlockedPaths 是**永不读取、永不存储**的路径。
//
// 这份清单刻意写在代码里而不是配置里：配置写错（或面板被攻破）绝不能导致
// 采集器开始收集 /etc/shadow 或私钥。配置只能**追加**模式，不能删除这里任何一条。
//
// 与 OpsMini 的差异：把「自身数据目录」从 `/data/opsmini/` 换成了
// `/opt/meerkat-agent/data/`，否则 agent 自己的 spool/快照会被当成配置变更，
// 形成自激循环（每轮采集都在改自己的数据库）。
var hardBlockedPaths = []string{
	"/etc/shadow",
	"/etc/gshadow",
	"/etc/master.passwd",
	"/etc/ssl/private/",
	"/root/.ssh/",
	"/root/.aws/",
	"/root/.kube/",
	"/root/.docker/config.json",
	"/root/.bash_history",
	"/root/.mysql_history",
	"/proc/",
	"/sys/",
	"/dev/",
	"/opt/meerkat-agent/data/",
	"/opt/monitor/",
}

// hardBlockedExts 是密码学材料后缀。
var hardBlockedExts = []string{".key", ".pem", ".p12", ".pfx", ".jks", ".keystore"}

// hardBlockedNames 是通常存放凭据的路径片段。
var hardBlockedNames = []string{".bash_history", ".ssh/", "id_rsa", "id_ed25519", ".env"}

// IsBlocked 判断路径是否必须整条跳过。
//
// extra 可包含用户自定义模式（glob），它只能**追加**屏蔽项，永远不能移除内置项。
//
// 参数 Parameters:
//   - target (string): 待判断路径。
//   - extra ([]string): 用户追加的 glob 模式。
//
// 返回 Returns:
//   - blocked (bool): 是否屏蔽。
func IsBlocked(target string, extra []string) bool {
	// 统一成 "/" 分隔符再比对：filepath.Clean 在 Windows 上会把 "/etc/shadow"
	// 变成 "\\etc\\shadow"，与黑名单里的 POSIX 路径前缀对不上，硬黑名单会整体失效。
	// 生产环境是 Linux，但「测试在 Windows 跑」同样会踩到，且一旦失效是安全漏洞。
	p := filepath.ToSlash(filepath.Clean(target))
	for _, blocked := range hardBlockedPaths {
		if p == strings.TrimSuffix(blocked, "/") || strings.HasPrefix(p, blocked) {
			return true
		}
	}
	lower := strings.ToLower(p)
	for _, ext := range hardBlockedExts {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	for _, name := range hardBlockedNames {
		if strings.Contains(lower, name) {
			return true
		}
	}
	for _, pattern := range extra {
		if MatchGlob(pattern, p) {
			return true
		}
	}
	return false
}

// IsHardBlocked 判断路径是否命中**代码级**硬黑名单（不含用户规则）。
//
// 用途：新增忽略规则时拒绝这类模式，避免用户以为「我把它从屏蔽列表里删掉了」。
//
// 参数 Parameters:
//   - pattern (string): 用户提交的 glob 模式。
//
// 返回 Returns:
//   - blocked (bool): 是否命中硬黑名单。
func IsHardBlocked(pattern string) bool {
	// 用模式本身当路径探测：模式里没有通配符时能直接命中；
	// 含通配符时退化为前缀判断（保守，宁可多拒一次）。
	probe := strings.TrimSpace(pattern)
	if probe == "" {
		return false
	}
	for _, blocked := range hardBlockedPaths {
		trimmed := strings.TrimSuffix(blocked, "/")
		if strings.HasPrefix(probe, trimmed) || strings.HasPrefix(trimmed, strings.TrimSuffix(probe, "**")) {
			return true
		}
	}
	return false
}

// secretPatterns 脱敏配置行里内嵌的凭据。
//
// 顺序有意义：PEM 块必须最先匹配，否则一段跨多行的私钥会先被行级规则改得
// 面目全非，然后才轮到块级规则——结果反而漏掉中间几行。
var secretPatterns = []struct {
	re   *regexp.Regexp
	repl string
}{
	// PEM / 证书正文（跨行）
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]+-----.*?-----END [A-Z0-9 ]+-----`), "-----BEGIN <redacted:key>-----"},
	// key = value（password/secret/token/api key …）
	{regexp.MustCompile(`(?i)^(\s*["']?[\w.-]*(?:pass|passwd|password|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credential|auth)[\w.-]*["']?\s*[=:]\s*)(\S.*)$`), "${1}<redacted>"},
	// scheme://user:password@host
	{regexp.MustCompile(`(\b[a-zA-Z][a-zA-Z0-9+.-]*://[^:@/\s]+):[^@/\s]+@`), "${1}:<redacted>@"},
	// 常见 token 形态
	{regexp.MustCompile(`\b(AKIA|ASIA)[A-Z0-9]{16}\b`), "<redacted:aws-key>"},
	{regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{16,}|ghp_[A-Za-z0-9]{20,}|xox[baprs]-[A-Za-z0-9-]{10,})`), "<redacted:token>"},
	// mysql/redis 命令行
	{regexp.MustCompile(`(?i)(-p)[^\s]+`), "${1}<redacted>"},
}

// injectionPatterns 中和试图冒充指令的文本。
//
// 这是纵深防御而不是保证：主防线是「变更正文默认不交给模型」。
var injectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bignore\s+(all\s+)?(the\s+)?(previous|above|prior)\b`),
	regexp.MustCompile(`(?i)\bdisregard\s+(all\s+)?(previous|above|prior)\b`),
	regexp.MustCompile(`(?i)\byou\s+(must|should|are\s+now|will\s+now)\b`),
	regexp.MustCompile(`(?i)\b(system|assistant|user)\s*:\s*`),
	regexp.MustCompile(`(?i)\bexecute\s+(the\s+following|this)\b`),
	regexp.MustCompile(`(?i)\brun\s+(the\s+following|this)\s+command\b`),
	regexp.MustCompile(`忽略(以上|之前|前面|所有)`),
	regexp.MustCompile(`立即执行|马上执行|必须执行`),
	regexp.MustCompile(`你现在是|你的新角色`),
}

// SanitizeLine 对单行做脱敏与注入中和。
//
// 返回的标记用于统计「过滤了多少片段」，面板上可以显示「已过滤 N 处敏感内容」。
//
// 参数 Parameters:
//   - line (string): 原始行。
//
// 返回 Returns:
//   - out (string): 处理后的行。
//   - redacted (bool): 是否发生了脱敏。
//   - filtered (int): 中和的注入片段数。
func SanitizeLine(line string) (out string, redacted bool, filtered int) {
	out = line
	for _, p := range secretPatterns {
		if p.re.MatchString(out) {
			out = p.re.ReplaceAllString(out, p.repl)
			redacted = true
		}
	}
	for _, re := range injectionPatterns {
		if re.MatchString(out) {
			out = re.ReplaceAllString(out, "<filtered>")
			filtered++
		}
	}
	return out, redacted, filtered
}

// SanitizeText 逐行脱敏。**必须在 diff 之前调用**：先 diff 后脱敏会让
// diff 的三行上下文把刚刚被删掉的密钥原样带出来。
//
// 参数 Parameters:
//   - text (string): 原始正文。
//
// 返回 Returns:
//   - out (string): 处理后正文。
//   - redacted (bool): 是否发生脱敏。
//   - filtered (int): 中和的注入片段数。
func SanitizeText(text string) (string, bool, int) {
	lines := strings.Split(text, "\n")
	redacted := false
	filtered := 0
	for i, line := range lines {
		var r bool
		var f int
		lines[i], r, f = SanitizeLine(line)
		if r {
			redacted = true
		}
		filtered += f
	}
	return strings.Join(lines, "\n"), redacted, filtered
}

const binaryDiffPlaceholder = "(二进制内容，不展示差异正文)"

// StoreableDiffBody 保证差异正文可写入 PostgreSQL text。
// NUL 与非法 UTF-8 会触发 SQLSTATE 22021，并把乱码打进运行日志。
func StoreableDiffBody(body string) string {
	if body == "" || (utf8.ValidString(body) && !strings.ContainsRune(body, 0)) {
		return body
	}
	return binaryDiffPlaceholder
}

// keyNamePattern 提取 "key = value" 的键名，用于生成 Fields（「哪些设置变了」）。
var keyNamePattern = regexp.MustCompile(`^\s*([A-Za-z_][\w.-]{1,48})\s*[=:]`)

// ExtractFields 返回值发生变化的键名（最多 max 个）。
//
// 只比较键集合是不够的：最常见的配置变更是「同一个键、不同的值」
// （worker_processes 4 → 1），只比键集合会恰好在这种情况下给出空字段列表，
// 而字段名恰恰是最有用的线索。**只取名不取值。**
//
// 参数 Parameters:
//   - before (string): 变更前正文。
//   - after (string): 变更后正文。
//   - max (int): 返回键名上限。
//
// 返回 Returns:
//   - fields ([]string): 变化的键名。
func ExtractFields(before, after string, max int) []string {
	keysOf := func(text string) map[string]string {
		values := make(map[string]string, 64)
		for _, line := range strings.Split(text, "\n") {
			if match := keyNamePattern.FindStringSubmatch(line); match != nil {
				values[match[1]] = strings.TrimSpace(line)
			}
		}
		return values
	}
	kb, ka := keysOf(before), keysOf(after)
	var out []string
	seen := make(map[string]struct{}, 8)
	add := func(key string) {
		if len(out) >= max {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, key)
	}
	for key, va := range ka {
		vb, ok := kb[key]
		if !ok || vb != va {
			add(key)
		}
	}
	for key := range kb {
		if _, ok := ka[key]; !ok {
			add(key)
		}
	}
	return out
}
