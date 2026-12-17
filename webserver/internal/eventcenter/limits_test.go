package eventcenter

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestNormalizeSignalBoundsDedupKey 复现 Windows 长防火墙规则名 / 计划任务路径
// 导致的 dedup_key 超长（SQLSTATE 22001）场景，确认规整后不再超列宽。
func TestNormalizeSignalBoundsDedupKey(t *testing.T) {
	now := time.Date(2026, 12, 15, 17, 43, 0, 0, time.UTC)
	rule := "fw:rule:OpenAI.Codex_2p2nqsd0c76g0S-1-5-21-1572321881-2136906419-1654212341-1002-Out-Allow-AllCapabilities"
	sig := Signal{
		AgentID:     "loca-windows",
		AgentName:   "DESKTOP-PQ5PGJI",
		Kind:        "change",
		Source:      "agent/perception",
		Subject:     rule,
		Severity:    "info",
		Fingerprint: "firewall.removed:" + rule,
		Family:      "change",
	}
	out := normalizeSignal(sig, now)

	if out.ID == "" || len(out.ID) != 32 {
		t.Fatalf("ID 未正确生成: %q", out.ID)
	}
	if got := utf8.RuneCountInString(out.DedupKey); got > signalDedupKeyMax {
		t.Fatalf("dedup_key 超长: %d > %d (%q)", got, signalDedupKeyMax, out.DedupKey)
	}
	// 保留可读前缀并带哈希后缀。
	if !strings.Contains(out.DedupKey, "loca-windows|firewall.removed:") {
		t.Fatalf("dedup_key 应保留可读前缀: %q", out.DedupKey)
	}
	if !strings.Contains(out.DedupKey, "~") {
		t.Fatalf("dedup_key 应带哈希后缀: %q", out.DedupKey)
	}
	// 同一输入再次规整结果稳定。
	again := normalizeSignal(sig, now)
	if again.DedupKey != out.DedupKey {
		t.Fatalf("dedup_key 不稳定: %q vs %q", out.DedupKey, again.DedupKey)
	}
}

// TestNormalizeSignalShortKeyUntouched 短去重键保持原样。
func TestNormalizeSignalShortKeyUntouched(t *testing.T) {
	now := time.Date(2026, 12, 15, 17, 43, 0, 0, time.UTC)
	sig := Signal{
		ID:          "abc123",
		AgentID:     "a1",
		Kind:        "auth",
		Family:      "auth.anomaly",
		Subject:     "203.0.113.9",
		Fingerprint: "auth.failed_burst",
		Severity:    "high",
	}
	out := normalizeSignal(sig, now)
	want := "a1|auth.failed_burst|203.0.113.9|202612151740"
	if out.DedupKey != want {
		t.Fatalf("dedup_key = %q, want %q", out.DedupKey, want)
	}
}

// TestCompactKeyNoCollision 长键截断后不同原键仍得到不同结果。
func TestCompactKeyNoCollision(t *testing.T) {
	prefix := strings.Repeat("x", 300)
	a := compactKey(prefix+"A", 192)
	b := compactKey(prefix+"B", 192)
	if a == b {
		t.Fatalf("不同长键压缩后碰撞: %q", a)
	}
	if utf8.RuneCountInString(a) != 192 || utf8.RuneCountInString(b) != 192 {
		t.Fatalf("压缩后长度应恰为 192: %d / %d", utf8.RuneCountInString(a), utf8.RuneCountInString(b))
	}
}

// TestNormalizeSignalClipsColumns 各文本列按列宽截断且不切坏中文。
func TestNormalizeSignalClipsColumns(t *testing.T) {
	now := time.Date(2026, 12, 15, 17, 43, 0, 0, time.UTC)
	longCN := strings.Repeat("变", 600)
	out := normalizeSignal(Signal{
		AgentID:     strings.Repeat("a", 200),
		AgentName:   strings.Repeat("h", 200),
		Kind:        strings.Repeat("k", 40),
		Source:      strings.Repeat("s", 100),
		Subject:     longCN,
		Severity:    strings.Repeat("v", 40),
		Fingerprint: strings.Repeat("f", 200),
		Family:      strings.Repeat("m", 100),
		Message:     longCN,
		Tags:        strings.Repeat("t", 400),
		DedupKey:    strings.Repeat("d", 300),
	}, now)

	checks := []struct {
		name string
		val  string
		max  int
	}{
		{"ID", out.ID, signalIDMax},
		{"AgentID", out.AgentID, signalAgentIDMax},
		{"AgentName", out.AgentName, signalAgentNameMax},
		{"Kind", out.Kind, signalKindMax},
		{"Source", out.Source, signalSourceMax},
		{"Subject", out.Subject, signalSubjectMax},
		{"Severity", out.Severity, signalSeverityMax},
		{"Fingerprint", out.Fingerprint, signalFingerprintMax},
		{"Family", out.Family, signalFamilyMax},
		{"DedupKey", out.DedupKey, signalDedupKeyMax},
		{"Message", out.Message, signalMessageMax},
		{"Tags", out.Tags, signalTagsMax},
	}
	for _, c := range checks {
		if n := utf8.RuneCountInString(c.val); n > c.max {
			t.Errorf("%s 长度 %d 超过上限 %d", c.name, n, c.max)
		}
	}
	if !utf8.ValidString(out.Message) {
		t.Fatalf("截断后 Message 不是合法 UTF-8")
	}
	if utf8.RuneCountInString(out.Message) != signalMessageMax {
		t.Fatalf("Message 应截到 %d 个字符，实际 %d", signalMessageMax, utf8.RuneCountInString(out.Message))
	}
}
