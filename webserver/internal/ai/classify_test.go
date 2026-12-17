package ai

import "testing"

// TestIsChatOrReasoningModel 验证模型名分类：对话/推理保留，其余过滤。
// 用例取自 Motty probe_test 的典型样本。
func TestIsChatOrReasoningModel(t *testing.T) {
	cases := []struct {
		name string
		keep bool
	}{
		{"gpt-4o", true},
		{"deepseek-chat", true},
		{"deepseek-reasoner", true},
		{"qwen-max", true},
		{"claude-3-5-sonnet", true},
		{"o1-mini", true},
		{"o3", true},
		{"r1-7b", true},
		{"qwq-32b", true},
		{"gemini-thinking-preview", true},
		{"text-embedding-3-small", false},
		{"bge-m3", false},
		{"gte-large", false},
		{"e5-base", false},
		{"rerank-v2", false},
		{"whisper-large", false},
		{"tts-1", false},
		{"dall-e-3", false},
		{"stable-diffusion-xl", false},
		{"cogview-3", false},
		{"", true}, // 空名按对话处理（不误删）
	}
	for _, c := range cases {
		if got := IsChatOrReasoningModel(c.name); got != c.keep {
			t.Errorf("IsChatOrReasoningModel(%q) = %v, want %v", c.name, got, c.keep)
		}
	}
}
