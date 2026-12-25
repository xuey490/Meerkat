package perception

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// 本文件对标 OpsMini internal/change/sanitize.go：
// 危险路径在代码级硬拒绝（配置不能放开），正文先脱敏再 diff。

// hardBlockedPaths 永不读取、永不落库。这份清单写在代码里是有意为之：
// 配置错误（或被攻破的面板）不能让它开始收集 /etc/shadow 或私钥。
// 用户配置只能向名单里“加”，永远不能减。
var hardBlockedPaths = []string{
	"/etc/shadow",
	"/etc/gshadow-",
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
}

// hardBlockedExts 表明是密码学材料的后缀。
var hardBlockedExts = []string{".key", ".pem", ".p12", ".pfx", ".jks", ".keystore"}

// hardBlockedNames 通常是凭据所在文件的路径片段。
var hardBlockedNames = []string{".bash_history", ".ssh/", "id_rsa", "id_ed25519", ".env"}

// IsBlocked 报告一个路径是否必须整体跳过。
func IsBlocked(path string) bool {
	p := filepath.ToSlash(filepath.Clean(path))
	for _, b := range hardBlockedPaths {
		if p == strings.TrimSuffix(b, "/") || strings.HasPrefix(p, b) {
			return true
		}
	}
	lower := strings.ToLower(p)
	for _, ext := range hardBlockedExts {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	for _, n := range hardBlockedNames {
		if strings.Contains(lower, n) {
			return true
		}
	}
	return false
}

// IsBinaryBytes 报告内容是否不能当文本 diff。含 NUL 或非法 UTF-8 即视为二进制：
// PostgreSQL text 拒绝 0x00，面板上也会显示成乱码。
func IsBinaryBytes(raw []byte) bool {
	return bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw)
}

// IsBinaryText 是 IsBinaryBytes 的字符串形式。空串视为文本。
func IsBinaryText(s string) bool {
	return IsBinaryBytes([]byte(s))
}

// secretPatterns 把配置行里内嵌的凭据打码。
//
// 顺序有意为之：PEM 块先匹配，多行私钥先折叠，行级规则才不会把
// 已删除的密钥又从上下文带出来。
var secretPatterns = []struct {
	re   *regexp.Regexp
	repl string
}{
	// PEM / 证书体（多行）
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]+-----.*?-----END [A-Z0-9 ]+-----`), "-----BEGIN <redacted:key>-----"},
	// key = value（password/secret/token/api key …）。(?m) 必须有：
	// SanitizeText 处理的是整份文件正文，行首行尾锚点要按行匹配。
	{regexp.MustCompile(`(?im)^(\s*["']?[\w.-]*(?:pass|passwd|password|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|credential|auth)[\w.-]*["']?\s*[=:]\s*)(\S.*)$`), "${1}<redacted>"},
	// scheme://user:password@host
	{regexp.MustCompile(`(\b[a-zA-Z][a-zA-Z0-9+.-]*://[^:@/\s]+):[^@/\s]+@`), "${1}:<redacted>@"},
	// 常见 token 形态
	{regexp.MustCompile(`\b(AKIA|ASIA)[A-Z0-9]{16}\b`), "<redacted:aws-key>"},
	{regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{16,}|ghp_[A-Za-z0-9]{20,}|xox[baprs]-[A-Za-z0-9-]{10,})`), "<redacted:token>"},
	// mysql/redis 风格命令行
	{regexp.MustCompile(`(?i)(-p)[^\s]+`), "${1}<redacted>"},
}

// injectionPatterns 中和试图冒充指令的文本（对标 OpsMini sanitize.go）。
//
// 这是纵深防御：主防线是「变更正文默认不进 Agent 提示词」，但正文仍可能
// 被人工/AI 工具读取，先把明显的提示注入形状替换为 <filtered> 更稳妥。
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

// SanitizeText 对文件正文脱敏，返回 (脱敏后文本, 是否发生过打码)。
//
// 保留旧签名兼容调用方；需要统计注入中和次数时用 SanitizeTextFiltered。
func SanitizeText(raw string) (string, bool) {
	clean, redacted, _ := SanitizeTextFiltered(raw)
	return clean, redacted
}

// SanitizeTextFiltered 对文件正文脱敏并中和提示注入，返回 (处理后文本, 是否打码, 过滤片段数)。
//
// 铁律：diff 必须在脱敏之后做——先 diff 后脱敏，三行上下文就会把
// 打码想删掉的密码原样带出来。
func SanitizeTextFiltered(raw string) (string, bool, int) {
	redacted := false
	filtered := 0
	clean := raw
	for _, p := range secretPatterns {
		newText := p.re.ReplaceAllString(clean, p.repl)
		if newText != clean {
			redacted = true
			clean = newText
		}
	}
	for _, re := range injectionPatterns {
		if re.MatchString(clean) {
			clean = re.ReplaceAllString(clean, "<filtered>")
			filtered++
		}
	}
	return clean, redacted, filtered
}
