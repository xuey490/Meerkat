package ai

import (
	"strings"
	"testing"

	"github.com/company/monitor-webserver/internal/ai/risk"
)

// TestValidateAutoUpTo 验证无需确认直接执行设置接受 low / medium / high / god，
// 并拒绝其他取值。
func TestValidateAutoUpTo(t *testing.T) {
	for _, v := range []string{"low", "medium", "high", AutoUpToGod} {
		if err := validateSetting(SettingAutoUpTo, v); err != nil {
			t.Fatalf("validateSetting(auto_up_to, %q) = %v, want nil", v, err)
		}
	}
	for _, v := range []string{"", "critical", "godmode", "GOD"} {
		if err := validateSetting(SettingAutoUpTo, v); err == nil {
			t.Fatalf("validateSetting(auto_up_to, %q) = nil, want error", v)
		}
	}
}

// TestAutoUpToLevel 验证风险上限取值到 risk.Level 的映射（god 的阈值按 High 兜底，
// Critical 由上帝模式策略统一拦截）。
func TestAutoUpToLevel(t *testing.T) {
	cases := map[string]risk.Level{
		"low":        risk.Low,
		"medium":     risk.Medium,
		"high":       risk.High,
		AutoUpToGod:  risk.High,
		"":           risk.Low,
		"unexpected": risk.Low,
	}
	for in, want := range cases {
		if got := autoUpToLevel(in); got != want {
			t.Fatalf("autoUpToLevel(%q) = %v, want %v", in, got, want)
		}
	}
}

// TestSystemPromptGodMode 验证上帝模式会在系统提示词里追加谨慎操作提示。
func TestSystemPromptGodMode(t *testing.T) {
	normal := systemPrompt("ssh", true, false)
	god := systemPrompt("ssh", true, true)
	if normal == god {
		t.Fatalf("上帝模式系统提示词未追加提示")
	}
	if !strings.Contains(god, "上帝模式") {
		t.Fatalf("上帝模式系统提示词缺少提示文案: %q", god)
	}
}
