/**
 * 大模型服务商预设表：与 Motty 的 ai_presets.go 对齐（HTTP 协议服务商）。
 *
 * 只有两种协议：anthropic / openai 兼容；各厂商只是 BaseURL 不同的预设。
 * urlZH 是国内直连端点（Zhipu / MiniMax 双端点），前端语言为中文时优先选用。
 */
import type { AiAPIFormat, AiAuthStyle, AiProviderKind } from "@/api/ai/types";

export interface AiPreset {
  /** 展示名（与 Motty 预设一致）。 */
  label: string;
  kind: AiProviderKind;
  /** 默认 Base URL。 */
  url?: string;
  /** 中文环境优先使用的 Base URL（国内直连）。 */
  urlZH?: string;
  authStyle?: AiAuthStyle;
  apiFormat?: AiAPIFormat;
  /** 品牌主色（彩色首字母徽章用）。 */
  color: string;
  /** 是否自定义项（自定义不预填 URL）。 */
  custom?: boolean;
}

export const AI_PRESETS: AiPreset[] = [
  {
    label: "Claude",
    kind: "anthropic",
    url: "https://api.anthropic.com",
    color: "#d97757",
    authStyle: "api_key",
  },
  { label: "OpenAI", kind: "openai", url: "https://api.openai.com/v1", color: "#10a37f" },
  {
    label: "Gemini",
    kind: "openai",
    url: "https://generativelanguage.googleapis.com/v1beta/openai",
    color: "#3b82f6",
  },
  { label: "DeepSeek", kind: "openai", url: "https://api.deepseek.com/v1", color: "#4d6bfe" },
  { label: "Kimi", kind: "openai", url: "https://api.moonshot.cn/v1", color: "#1b1b1f" },
  {
    label: "Qwen",
    kind: "openai",
    url: "https://dashscope.aliyuncs.com/compatible-mode/v1",
    color: "#615ced",
  },
  {
    label: "Zhipu",
    kind: "openai",
    url: "https://api.z.ai/api/paas/v4",
    urlZH: "https://open.bigmodel.cn/api/paas/v4",
    color: "#3b6cff",
  },
  {
    label: "MiniMax",
    kind: "openai",
    url: "https://api.minimax.io/v1",
    urlZH: "https://api.minimaxi.com/v1",
    color: "#e3236a",
  },
  { label: "Ollama", kind: "openai", url: "http://localhost:11434/v1", color: "#111111" },
  { label: "自定义", kind: "openai", custom: true, color: "#909399" },
];

/** 按前端语言选择预填 URL（中文优先国内直连端点）。 */
export function presetUrl(preset: AiPreset, locale: string): string {
  if (preset.custom) return "";
  if (locale === "zh-cn" && preset.urlZH) return preset.urlZH;
  return preset.url ?? "";
}

/** 官方端点需要 API Key 的预设（Ollama 本地不需要）。 */
export function presetNeedsKey(preset: AiPreset): boolean {
  return preset.label !== "Ollama";
}
