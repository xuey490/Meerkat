package textx

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateKeepsWholeCharacters(t *testing.T) {
	// 20 个汉字，每个 3 字节。
	text := strings.Repeat("巡", 20)
	got := Truncate(text, 10)
	if !utf8.ValidString(got) {
		t.Fatalf("Truncate 截断了多字节字符: %q", got)
	}
	if len(got) > 10 {
		t.Fatalf("长度 = %d, 上限 10: %q", len(got), got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("截断结果应以省略号结尾: %q", got)
	}
	// 10 字节上限减去省略号的 3 字节，只能再放下 2 个汉字。
	if want := "巡巡…"; got != want {
		t.Fatalf("Truncate = %q, want %q", got, want)
	}
}

func TestTruncateReturnsOriginalWhenItFits(t *testing.T) {
	text := "执行成功；结论：磁盘 94%"
	if got := Truncate(text, len(text)); got != text {
		t.Fatalf("未超限时不应改动文本: %q", got)
	}
	if got := Truncate(text, 0); got != "" {
		t.Fatalf("上限 0 应返回空串, got %q", got)
	}
}

func TestTruncateRepairsBrokenUTF8(t *testing.T) {
	// 模拟旧版本按字节截断留下的残缺字符（"巡" 的前两个字节）。
	broken := "巡检" + string([]byte{0xe5, 0xb7}) + "结论"
	got := Truncate(broken, 64)
	if !utf8.ValidString(got) {
		t.Fatalf("含非法字节的输入应被修复: %q", got)
	}
	if strings.Contains(got, "\uFFFD\uFFFD") || !strings.Contains(got, "巡检") {
		t.Fatalf("合法部分应保持原样: %q", got)
	}
}

func TestTruncateTinyLimitOmitsEllipsis(t *testing.T) {
	got := Truncate("巡检", 2)
	if got != "" {
		t.Fatalf("上限 2 放不下任何完整汉字，应为空串: %q", got)
	}
	if got := Truncate("abc", 2); got != "ab" {
		t.Fatalf("上限 2 = %q, want ab", got)
	}
}

func TestTruncateRunesCountsCharactersNotBytes(t *testing.T) {
	text := strings.Repeat("巡", 300)
	got := TruncateRunes(text, 10)
	if n := utf8.RuneCountInString(got); n != 10 {
		t.Fatalf("字符数 = %d, want 10: %q", n, got)
	}
	if want := strings.Repeat("巡", 9) + "…"; got != want {
		t.Fatalf("TruncateRunes = %q, want %q", got, want)
	}
	if got := TruncateRunes("巡检", 5); got != "巡检" {
		t.Fatalf("未超限时不应改动文本: %q", got)
	}
	if got := TruncateRunes("巡检", 1); got != "…" {
		t.Fatalf("上限 1 = %q, want …", got)
	}
}
