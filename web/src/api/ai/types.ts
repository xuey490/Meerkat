/** AI 模块类型定义：大模型服务商、模型目录与助手设置。 */

/** 服务商协议类型（与后端 internal/ai 的 kind 常量对齐）。 */
export type AiProviderKind = "anthropic" | "openai";

/** Anthropic 鉴权头风格。 */
export type AiAuthStyle = "" | "api_key" | "bearer";

/** OpenAI 兼容端点的请求协议。 */
export type AiAPIFormat = "" | "chat" | "responses";

/** 风险等级（无需确认直接执行的上限；god 为上帝模式，跳过一切人工确认）。 */
export type AiRiskLevel = "low" | "medium" | "high" | "god";

/** 大模型服务商（apiKey 只写不读；hasKey 表示已配置）。 */
export interface AiProvider {
  id: number;
  name: string;
  kind: AiProviderKind;
  baseUrl: string;
  modelsUrl: string;
  proxyUrl: string;
  authStyle: AiAuthStyle;
  apiFormat: AiAPIFormat;
  hasKey: boolean;
  enabled: boolean;
  modelsRefreshedAt: string;
  modelsInvalidated: boolean;
  remark: string;
  createdBy: string;
  createdAt: string;
  updatedBy: string;
  updatedAt: string;
}

/** 服务商表单（apiKey 仅提交，不回显）。 */
export interface AiProviderForm {
  name: string;
  kind: AiProviderKind;
  baseUrl: string;
  modelsUrl?: string;
  proxyUrl?: string;
  authStyle?: AiAuthStyle;
  apiFormat?: AiAPIFormat;
  apiKey?: string;
  enabled?: boolean;
  remark?: string;
}

/** 服务商下的一个模型。 */
export interface AiModel {
  id: number;
  providerId: number;
  name: string;
  displayName: string;
  enabled: boolean;
  manual: boolean;
  reasoningDisabled: boolean;
  reasoningLevels: string;
  reasoningDefault: string;
  createdAt: string;
  updatedAt: string;
}

/** 连通测试结果。 */
export interface AiTestResult {
  ok: boolean;
  models: number;
  latencyMs: number;
  error?: string;
}

/** 助手行为设置。 */
export interface AiSettings {
  "ai.default_provider": string;
  "ai.default_model": string;
  "ai.auto_up_to": AiRiskLevel;
  "ai.max_steps": string;
  "ai.context_lines": string;
  "ai.redact": "on" | "off";
  "ai.keep_history": "on" | "off";
}

/** 助手可选模型（对话面板的数据源）。 */
export interface AiChatModels {
  providers: AiProvider[];
  models: AiModel[];
  defaultProvider: string;
  defaultModel: string;
  autoUpTo: AiRiskLevel;
  maxSteps: string;
}

/** 活跃终端会话（AI 面板目标选择器）。 */
export interface AiTerminalSession {
  id: string;
  sessionId: number;
  agentId: string;
  username: string;
  operator: string;
  kind: "ssh" | "vnc";
}

/** 问答运行的一条 SSE 事件。 */
export interface AiChatEvent {
  type: "text" | "reasoning" | "tool_start" | "tool_done" | "approval_request" | "done" | "error";
  text?: string;
  runId?: string;
  toolCallId?: string;
  tool?: string;
  args?: string;
  isError?: boolean;
  request?: AiApprovalRequest;
}

/** 审批请求（代理模式的高危动作卡片）。 */
export interface AiApprovalRequest {
  id: string;
  tool: string;
  command?: string;
  summary: string;
  target: string;
  level: string;
  reasons?: string[];
}

/** 对话会话汇总（历史记录列表的一行，按终端会话聚合）。 */
export interface AiChatSessionSummary {
  /** 会话标识（ssh:42 / vnc:7）。 */
  sessionKey: string;
  /** 会话类型。 */
  sessionKind: "ssh" | "vnc";
  /** 目标资产 ID（旧数据可能为空）。 */
  agentId: string;
  /** 该会话的消息条数。 */
  messageCount: number;
  /** 最后一条用户提问预览。 */
  preview: string;
  /** 会话第一条消息时间。 */
  createdAt: string;
  /** 会话最近一条消息时间。 */
  lastAt: string;
}

/** 对话历史消息明细（sa_ai_chat_messages 行）。 */
export interface AiChatHistoryMessage {
  id: number;
  runId: string;
  sessionKind: string;
  sessionKey: string;
  agentId: string;
  role: "user" | "assistant" | "tool";
  content: string;
  meta: string;
  createdAt: string;
}

// ---------------------------------------------------------------------------
// 分级授权：工具权限 / 对外 MCP / 外部 MCP / 审批留痕 / 巡检报告
// ---------------------------------------------------------------------------

/** 工具风险等级。 */
export type ToolRisk = "readonly" | "low_write" | "high_write";

/** 工具权限清单里的一行（含风险推导出的默认动作与人工覆盖）。 */
export interface ToolPolicyEntry {
  name: string;
  risk: ToolRisk;
  kind: string;
  /** 人工覆盖：空串表示未覆盖（按风险默认）。 */
  override: "" | "auto" | "confirm" | "deny";
  /** 当前生效的执行动作。 */
  action: "auto" | "confirm" | "deny";
  /** 生效来源：override（人工覆盖）/ risk（按风险推导）/ external（外部工具默认）。 */
  source: "override" | "risk" | "external";
  /** 是否为转换类工具（参数需模型生成）。 */
  transform: boolean;
}

/** 单个外部 MCP 服务的连接状态。 */
export interface McpConnStatus {
  id: number;
  name: string;
  url: string;
  connected: boolean;
  toolCount: number;
  tools: string[];
  /** 最近一次连接失败原因；空串表示正常。 */
  error: string;
}

/** 工具权限页视图：工具清单 + MCP 状态 + 覆盖表。 */
export interface ToolPermissionsView {
  tools: ToolPolicyEntry[];
  mcpServers: McpConnStatus[];
  overrides: Record<string, string>;
}

/** 对外 MCP 端点配置（token 明文回显，供复制到外部客户端）。 */
export interface McpServerConfig {
  enabled: boolean;
  token: string;
  allowHighRisk: boolean;
  endpoint: string;
}

/** 外部 MCP 服务（客户端方向）。请求头明文只写不读，hasHeaders 表示已配置。 */
export interface McpServer {
  id?: number;
  name: string;
  url: string;
  /** 自定义请求头 JSON，如 [{"name":"Authorization","value":"Bearer x"}]；编辑留空表示保持不变。 */
  headersJson?: string;
  /** 是否已配置自定义请求头。 */
  hasHeaders?: boolean;
  /** 单次请求超时（秒）；0 按 30 秒处理。 */
  timeoutSeconds: number;
  enabled: boolean;
  remark?: string;
}

/** 审批留痕记录（高危动作的审批审计）。 */
export interface AiApproval {
  id: string;
  runId: string;
  tool: string;
  command?: string;
  summary: string;
  target: string;
  level: string;
  status: "pending" | "approved" | "rejected" | "expired";
  operator?: string;
  createdAt: string;
  expiresAt: string;
}

/** 归档的 AI 巡检报告文件。 */
export interface AiReportFile {
  name: string;
  taskSlug: string;
  format: "html" | "md";
  size: number;
  modifiedAt: string;
}

/** 告警 AI 分析报告（sa_ai_reports 行）。 */
export interface AiAnalysisReport {
  id: number;
  alertId: number;
  agentId: string;
  metricKey: string;
  /** 分析时的告警级别（warning / critical）。 */
  severity: string;
  /** 分析来源：manual（人工点击）/ auto（告警触发自动分析）。 */
  source: "manual" | "auto";
  /** 模型输出的分析结论（Markdown）。 */
  summary: string;
  model: string;
  tokensIn: number;
  tokensOut: number;
  createdAt: string;
}
