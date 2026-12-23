// Package textx 提供跨模块复用的文本截断工具。
//
// 对字符串直接做字节切片（text[:n]）会把中文、emoji 等多字节字符从中间切断，
// 产生非法 UTF-8：PostgreSQL 以 SQLSTATE 22021 拒绝写入，生成的报告文件也无法
// 按 UTF-8 打开。本包的截断函数保证结果始终是合法 UTF-8。
package textx

import (
	"strings"
	"unicode/utf8"
)

// ellipsis 截断标记（U+2026，1 个字符、UTF-8 占 3 字节）。
const ellipsis = "…"

// Truncate 按字节上限截断文本，发生截断时在末尾补省略号。
//
// 参数 Parameters:
//   - text (string): 原文；本身含非法 UTF-8 字节时先替换为 U+FFFD。
//   - limit (int): 结果的最大字节数（含省略号）；<= 0 时返回空串。
//
// 返回 Returns:
//   - (string): 合法 UTF-8 文本，字节数不超过 limit。
func Truncate(text string, limit int) string {
	text = valid(text)
	if limit <= 0 {
		return ""
	}
	if len(text) <= limit {
		return text
	}
	// 上限小到放不下省略号时只截断、不补省略号。
	if limit < len(ellipsis) {
		return prefixBytes(text, limit)
	}
	return prefixBytes(text, limit-len(ellipsis)) + ellipsis
}

// TruncateRunes 按字符数上限截断文本，发生截断时在末尾补省略号。
//
// PostgreSQL 的 character varying(n) 按字符而不是字节计数，写入前的限长要用本函数。
//
// 参数 Parameters:
//   - text (string): 原文；本身含非法 UTF-8 字节时先替换为 U+FFFD。
//   - limit (int): 结果的最大字符数（含省略号）；<= 0 时返回空串。
//
// 返回 Returns:
//   - (string): 合法 UTF-8 文本，字符数不超过 limit。
func TruncateRunes(text string, limit int) string {
	text = valid(text)
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + ellipsis
}

// valid 把非法 UTF-8 字节替换为 U+FFFD，保证后续按 rune 边界切分是安全的。
func valid(text string) string {
	if utf8.ValidString(text) {
		return text
	}
	return strings.ToValidUTF8(text, "\uFFFD")
}

// prefixBytes 返回 text 不超过 maxBytes 字节的最长前缀，切点回退到 rune 边界。
func prefixBytes(text string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if maxBytes >= len(text) {
		return text
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}
