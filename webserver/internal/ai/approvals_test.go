package ai

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestNormalizeApprovalClipsFields 验证超长命令/摘要按列宽截断，避免 SQLSTATE 22001。
func TestNormalizeApprovalClipsFields(t *testing.T) {
	longCommand := strings.Repeat("echo '体积对比' && ", 200) // 远超 1024 字符
	longSummary := strings.Repeat("摘", 1500)
	a := &Approval{
		ID:       strings.Repeat("i", 200),
		RunID:    strings.Repeat("r", 100),
		Tool:     strings.Repeat("t", 200),
		Command:  longCommand,
		Summary:  longSummary,
		Target:   strings.Repeat("g", 200),
		Level:    strings.Repeat("l", 30),
		Operator: strings.Repeat("o", 100),
	}
	normalizeApproval(a)

	checks := []struct {
		name string
		val  string
		max  int
	}{
		{"ID", a.ID, approvalIDMax},
		{"RunID", a.RunID, approvalRunIDMax},
		{"Tool", a.Tool, approvalToolMax},
		{"Command", a.Command, approvalCommandMax},
		{"Summary", a.Summary, approvalSummaryMax},
		{"Target", a.Target, approvalTargetMax},
		{"Level", a.Level, approvalLevelMax},
		{"Operator", a.Operator, approvalOperatorMax},
	}
	for _, c := range checks {
		if n := utf8.RuneCountInString(c.val); n > c.max {
			t.Errorf("%s 长度 %d 超过列宽 %d", c.name, n, c.max)
		}
	}
	if !utf8.ValidString(a.Command) || !strings.HasPrefix(a.Command, "echo '体积对比'") {
		t.Errorf("Command 截断后内容异常: %q", a.Command[:40])
	}
	if !strings.HasSuffix(a.Command, "…") {
		t.Errorf("Command 超长时应以省略号结尾")
	}
	if utf8.RuneCountInString(a.Summary) != approvalSummaryMax {
		t.Errorf("Summary 应截到 %d 字符，实际 %d", approvalSummaryMax, utf8.RuneCountInString(a.Summary))
	}
}

// TestClipApprovalFieldShort 短字段保持原样；单字符上限也能工作。
func TestClipApprovalFieldShort(t *testing.T) {
	if got := clipApprovalField("terminal_exec", approvalToolMax); got != "terminal_exec" {
		t.Fatalf("短字段不应被改动: %q", got)
	}
	if got := clipApprovalField("abcdef", 4); got != "abc…" {
		t.Fatalf("clip(abcdef,4) = %q", got)
	}
	if got := clipApprovalField("abc", 1); got != "a" {
		t.Fatalf("clip(abc,1) = %q", got)
	}
}
