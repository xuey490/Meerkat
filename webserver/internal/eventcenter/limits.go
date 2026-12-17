package eventcenter

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// 列宽上限（与 model.go 的 gorm size 标签保持一致）。
//
// PostgreSQL 的 varchar(n) 按字符（rune）计数而不是字节，因此统一按 rune
// 截断：中文等多字节字符不会被提前截掉，也不会切坏 UTF-8 编码。
const (
	signalIDMax          = 32
	signalAgentIDMax     = 128
	signalAgentNameMax   = 128
	signalKindMax        = 16
	signalSourceMax      = 64
	signalSubjectMax     = 256
	signalSeverityMax    = 16
	signalFingerprintMax = 128
	signalFamilyMax      = 64
	signalDedupKeyMax    = 192
	signalMessageMax     = 512
	signalTagsMax        = 256
	signalIncidentIDMax  = 32

	incidentAgentNameMax = 128
	incidentTitleMax     = 192
	incidentSubjectMax   = 256
	incidentGroupKeyMax  = 256
)

// clipRunes 把字符串截到 max 个字符以内（不切坏 UTF-8）。
//
// 参数 Parameters:
//   - value (string): 原始字符串。
//   - max (int): 最大字符数。
//
// 返回 Returns:
//   - clipped (string): 截断后的字符串。
func clipRunes(value string, max int) string {
	if max <= 0 || value == "" {
		return ""
	}
	if utf8.RuneCountInString(value) <= max {
		return value
	}
	return string([]rune(value)[:max])
}

// compactKey 把可能超过列宽的键压缩到 max 个字符以内。
//
// 保留前缀便于排查；超长时追加原键 sha256 的前 8 字节（16 位十六进制），
// 保证不同长键截断后不会碰撞——去重键与事件分组键都依赖它保持唯一。
//
// 参数 Parameters:
//   - key (string): 原始键。
//   - max (int): 最大字符数。
//
// 返回 Returns:
//   - compacted (string): 压缩后的键。
func compactKey(key string, max int) string {
	if max <= 0 || key == "" {
		return ""
	}
	if utf8.RuneCountInString(key) <= max {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	suffix := "~" + hex.EncodeToString(sum[:8])
	if max <= len(suffix) {
		return suffix[:max]
	}
	return clipRunes(key, max-len(suffix)) + suffix
}

// normalizeSignal 在信号进入总线/落库前规整字段：
//   - 补齐 ID 与时间戳；
//   - 生成并压缩去重键（Windows 防火墙规则名、计划任务路径等超长对象会让
//     agentId|fingerprint|subject|bucket 远超 dedup_key 的 192 字符）；
//   - 按 ec_signals 列宽截断各文本字段，避免 PostgreSQL 报 SQLSTATE 22001。
//
// 参数 Parameters:
//   - sig (Signal): 原始信号。
//   - now (time.Time): 当前时间（补齐时间戳与 10 分钟桶用）。
//
// 返回 Returns:
//   - normalized (Signal): 规整后的信号。
func normalizeSignal(sig Signal, now time.Time) Signal {
	if sig.ID == "" {
		sig.ID = strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	if sig.ObservedAt.IsZero() {
		sig.ObservedAt = now
	}
	if sig.CreatedAt.IsZero() {
		sig.CreatedAt = now
	}

	if sig.DedupKey == "" {
		// 10 分钟桶（对标 OpsMini change.DedupKey）：同一对象的重复变更
		// 10 分钟后重新成信号，由聚合层折叠计数（×N），而不是在总线层
		// 被整小时吞掉（2026-12-14 同小时连续编辑全部丢失的根因）。
		// 去重键用截断前的原始字段生成，避免超长对象截断后误碰撞。
		sig.DedupKey = strings.Join([]string{sig.AgentID, sig.Fingerprint, sig.Subject,
			now.Truncate(10 * time.Minute).Format("200601021504")}, "|")
	}
	sig.DedupKey = compactKey(sig.DedupKey, signalDedupKeyMax)

	sig.ID = clipRunes(sig.ID, signalIDMax)
	sig.AgentID = clipRunes(sig.AgentID, signalAgentIDMax)
	sig.AgentName = clipRunes(sig.AgentName, signalAgentNameMax)
	sig.Kind = clipRunes(sig.Kind, signalKindMax)
	sig.Source = clipRunes(sig.Source, signalSourceMax)
	sig.Subject = clipRunes(sig.Subject, signalSubjectMax)
	sig.Severity = clipRunes(sig.Severity, signalSeverityMax)
	sig.Fingerprint = clipRunes(sig.Fingerprint, signalFingerprintMax)
	sig.Family = clipRunes(sig.Family, signalFamilyMax)
	sig.Message = clipRunes(sig.Message, signalMessageMax)
	sig.Tags = clipRunes(sig.Tags, signalTagsMax)
	sig.IncidentID = clipRunes(sig.IncidentID, signalIncidentIDMax)
	return sig
}
