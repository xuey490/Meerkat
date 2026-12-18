// 模型名能力分类器：从模型名判断是否适合对话/推理。
// 移植自 Motty 的 internal/ai/probe（Apache-2.0，见 NOTICE），按本平台需要裁剪：
// 只保留 ClassifyModel 与 IsChatOrReasoningModel,用于模型目录拉取时过滤
// embedding / rerank / 语音 / 生图等非对话模型。
package ai

import "strings"

// ClassifyModel 根据模型名判断能力类别（音频/媒体/重排/向量/推理/对话）。
func ClassifyModel(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return "chat"
	}

	// 1. 音频 / 语音模型。
	for _, kw := range [...]string{"whisper", "tts", "speech", "cosyvoice", "voice", "audio", "transcribe"} {
		if strings.Contains(lower, kw) {
			return "audio"
		}
	}

	// 2. 图像 / 视频生成模型。
	for _, kw := range [...]string{"dall-e", "midjourney", "flux", "stable-diffusion", "sdxl", "imagen", "cogview", "video"} {
		if strings.Contains(lower, kw) {
			return "media"
		}
	}

	// 3. 重排模型。
	for _, kw := range [...]string{"rerank", "bge-rerank"} {
		if strings.Contains(lower, kw) {
			return "rerank"
		}
	}

	// 4. 向量模型。
	for _, kw := range [...]string{"embed", "bge-", "gte-", "e5-", "text-embedding"} {
		if strings.Contains(lower, kw) {
			return "embedding"
		}
	}

	// 5. 推理 / 深度思考模型。
	for _, kw := range [...]string{"deepseek-reasoner", "reasoning", "qwq", "thinking"} {
		if strings.Contains(lower, kw) {
			return "reasoning"
		}
	}
	// 短词整段匹配，避免误伤（如包含 "o1" 的长名）。
	for _, part := range strings.FieldsFunc(lower, func(r rune) bool {
		return r == '-' || r == '_' || r == '/' || r == ':' || r == '.'
	}) {
		if part == "o1" || part == "o3" || part == "r1" {
			return "reasoning"
		}
	}

	return "chat"
}

// IsChatOrReasoningModel 判断模型是否适合对话/推理（目录拉取时只保留这两类）。
func IsChatOrReasoningModel(name string) bool {
	cat := ClassifyModel(name)
	return cat == "chat" || cat == "reasoning"
}
