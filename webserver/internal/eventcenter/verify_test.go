// verify 断言解析与参数清洗的表驱动单测（纯函数，不依赖数据库）。
package eventcenter

import (
	"strings"
	"testing"
	"time"
)

func TestParseVerifyAssertions(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  int
		first verifyAssertion
	}{
		{"空串返回空", "", 0, verifyAssertion{}},
		{"非法 JSON 返回空", `{bad`, 0, verifyAssertion{}},
		{
			"单条断言",
			`[{"type":"no_new_signal","family":"webshell","window":"30m"}]`,
			1,
			verifyAssertion{Type: "no_new_signal", Family: "webshell", Window: "30m"},
		},
		{
			"多条断言",
			`[{"type":"process_absent","pattern":"minerd"},{"type":"disk_usage_lt","path":"/var","value":85}]`,
			2,
			verifyAssertion{Type: "process_absent", Pattern: "minerd"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseVerifyAssertions(tt.input)
			if len(got) != tt.want {
				t.Fatalf("parseVerifyAssertions(%q) 条数 = %d, 期望 %d", tt.input, len(got), tt.want)
			}
			if tt.want > 0 && got[0].Type != tt.first.Type {
				t.Fatalf("第一条 Type = %q, 期望 %q", got[0].Type, tt.first.Type)
			}
		})
	}
}

func TestSanitizeShellArg(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"普通路径保留", "/var/log/app.log", "/var/log/app.log"},
		{"分号注入清空", "/tmp/x; rm -rf /", ""},
		{"反引号注入清空", "`id`", ""},
		{"管道注入清空", "/var | cat /etc/shadow", ""},
		{"换行注入清空", "/var\n/etc/passwd", ""},
		{"空白清空", "   ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitizeShellArg(tt.input); got != tt.want {
				t.Fatalf("sanitizeShellArg(%q) = %q, 期望 %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestExtractFirstIP(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"封禁参数带说明", "block 203.0.113.7 (SSH brute force)", "203.0.113.7"},
		{"无 IP 返回空", "no address here", ""},
		{"带引号逗号分隔", "10.0.0.1,\"8.8.8.8\"", "10.0.0.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractFirstIP(tt.input); got != tt.want {
				t.Fatalf("extractFirstIP(%q) = %q, 期望 %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestParseDurationOr(t *testing.T) {
	if got := parseDurationOr("15m", time.Minute); got != 15*time.Minute {
		t.Fatalf("parseDurationOr(15m) = %v, 期望 15m", got)
	}
	if got := parseDurationOr("bogus", 30*time.Minute); got != 30*time.Minute {
		t.Fatalf("parseDurationOr(bogus) = %v, 期望默认 30m", got)
	}
	if got := parseDurationOr("", time.Hour); got != time.Hour {
		t.Fatalf("parseDurationOr() = %v, 期望默认 1h", got)
	}
}

func TestKnownFamiliesIncludeChangeAndFileIntegrity(t *testing.T) {
	joined := strings.Join(KnownFamilies(), ",")
	for _, family := range []string{FamilyChange, "file.integrity", "webshell", FamilySecurity} {
		if !strings.Contains(joined, family) {
			t.Fatalf("KnownFamilies 缺少 %q（自定义策略应可命中）: %s", family, joined)
		}
	}
}
