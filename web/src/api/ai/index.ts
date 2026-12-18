import request from "@/utils/request";
import type {
  AiApproval,
  AiModel,
  AiProvider,
  AiProviderForm,
  AiReportFile,
  AiSettings,
  AiTestResult,
  AiChatModels,
  AiChatSessionSummary,
  AiChatHistoryMessage,
  AiTerminalSession,
  McpConnStatus,
  McpServer,
  McpServerConfig,
  ToolPermissionsView,
} from "./types";

const BASE_URL = "/api/v1/ai";

/** AI 模块 API：大模型服务商管理、模型目录与助手设置。 */
const AiAPI = {
  /** 服务商列表（apiKey 不回显，只有 hasKey 标记）。 */
  listProviders() {
    return request<unknown, { list: AiProvider[]; total: number }>({
      url: `${BASE_URL}/providers`,
      method: "get",
    });
  },
  /** 新增服务商。 */
  createProvider(data: AiProviderForm) {
    return request<unknown, AiProvider>({ url: `${BASE_URL}/providers`, method: "post", data });
  },
  /** 编辑服务商（连接信息变更会使模型目录失效）。 */
  updateProvider(id: number, data: AiProviderForm) {
    return request<unknown, null>({
      url: `${BASE_URL}/providers/${id}`,
      method: "put",
      data,
    });
  },
  /** 删除服务商及其模型目录。 */
  deleteProvider(id: number) {
    return request<unknown, null>({ url: `${BASE_URL}/providers/${id}`, method: "delete" });
  },
  /** 启用/停用服务商。 */
  toggleProvider(id: number, enabled: boolean) {
    return request<unknown, null>({
      url: `${BASE_URL}/providers/${id}/toggle`,
      method: "patch",
      data: { enabled },
    });
  },
  /** 写入 API Key。 */
  setProviderKey(id: number, apiKey: string) {
    return request<unknown, null>({
      url: `${BASE_URL}/providers/${id}/key`,
      method: "put",
      data: { apiKey },
    });
  },
  /** 清除 API Key。 */
  clearProviderKey(id: number) {
    return request<unknown, null>({ url: `${BASE_URL}/providers/${id}/key`, method: "delete" });
  },
  /** 连通测试（带密钥请求一次模型列表）。 */
  testProvider(id: number) {
    return request<unknown, AiTestResult>({
      url: `${BASE_URL}/providers/${id}/test`,
      method: "post",
      timeout: 40000,
    });
  },
  /** 模型目录。 */
  listModels(providerId: number) {
    return request<unknown, { list: AiModel[]; total: number }>({
      url: `${BASE_URL}/providers/${providerId}/models`,
      method: "get",
    });
  },
  /** 从服务商 API 拉取模型目录（整体替换，保留手动行与启用状态）。 */
  refreshModels(providerId: number) {
    return request<unknown, { count: number; refreshedAt: string }>({
      url: `${BASE_URL}/providers/${providerId}/models/refresh`,
      method: "post",
      timeout: 40000,
    });
  },
  /** 手动添加模型。 */
  addModel(providerId: number, name: string, displayName?: string) {
    return request<unknown, AiModel>({
      url: `${BASE_URL}/providers/${providerId}/models`,
      method: "post",
      data: { name, displayName },
    });
  },
  /** 更新模型（启用状态/推理配置）。 */
  updateModel(providerId: number, name: string, data: Partial<AiModel>) {
    return request<unknown, null>({
      url: `${BASE_URL}/providers/${providerId}/models/${encodeURIComponent(name)}`,
      method: "put",
      data,
    });
  },
  /** 删除手动添加的模型。 */
  deleteModel(providerId: number, name: string) {
    return request<unknown, null>({
      url: `${BASE_URL}/providers/${providerId}/models/${encodeURIComponent(name)}`,
      method: "delete",
    });
  },
  /** 助手行为设置。 */
  getSettings() {
    return request<unknown, AiSettings>({ url: `${BASE_URL}/settings`, method: "get" });
  },
  /** 部分更新助手设置。 */
  updateSettings(patch: Partial<AiSettings>) {
    return request<unknown, AiSettings>({
      url: `${BASE_URL}/settings`,
      method: "put",
      data: patch,
    });
  },
  /** 清除对话历史（sessionKey 省略时全清）。 */
  clearHistory(sessionKey?: string) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/history`,
      method: "delete",
      params: sessionKey ? { sessionKey } : undefined,
    });
  },
  /** 对话历史会话列表（分页；agentId / kind 过滤，留空看全部）。 */
  chatSessions(params: { agentId?: string; kind?: string; pageNum?: number; pageSize?: number }) {
    return request<
      unknown,
      { list: AiChatSessionSummary[]; total: number; page: number; pageSize: number }
    >({
      url: `${BASE_URL}/chat/sessions`,
      method: "get",
      params,
    });
  },
  /** 某个历史会话的消息明细（分页，按时间正序）。 */
  chatMessages(params: { sessionKey: string; pageNum?: number; pageSize?: number }) {
    return request<
      unknown,
      { list: AiChatHistoryMessage[]; total: number; page: number; pageSize: number }
    >({
      url: `${BASE_URL}/chat/messages`,
      method: "get",
      params,
    });
  },
  /** 助手可选模型（终端 AI 面板数据源）。 */
  chatModels() {
    return request<unknown, AiChatModels>({ url: `${BASE_URL}/chat/models`, method: "get" });
  },
  /** 活跃终端会话列表（AI 面板目标选择器；kind 过滤 ssh/vnc）。 */
  terminalSessionsKind(kind: string) {
    return request<unknown, { list: AiTerminalSession[]; total: number }>({
      url: `${BASE_URL}/terminal/sessions`,
      method: "get",
      params: { kind },
    });
  },

  // -----------------------------------------------------------------------
  // 分级授权：工具权限
  // -----------------------------------------------------------------------

  /** 工具权限视图（工具清单 + 生效策略 + MCP 连接状态 + 覆盖表）。 */
  getToolPermissions() {
    return request<unknown, ToolPermissionsView>({
      url: `${BASE_URL}/tools`,
      method: "get",
    });
  },
  /** 全量替换按工具的覆盖表；键为工具名，值为 auto / confirm / deny。返回保存后的最新视图。 */
  updateToolPolicy(policy: Record<string, string>) {
    return request<unknown, ToolPermissionsView>({
      url: `${BASE_URL}/tools/policy`,
      method: "put",
      data: policy,
    });
  },
  /** 审批留痕（分页，服务端内存分页）。 */
  listApprovals(page: number, pageSize: number) {
    return request<unknown, { list: AiApproval[]; total: number; page: number; pageSize: number }>({
      url: `${BASE_URL}/approvals`,
      method: "get",
      params: { pageNum: page, pageSize },
    });
  },

  // -----------------------------------------------------------------------
  // 对外 MCP 端点 / 外部 MCP 服务
  // -----------------------------------------------------------------------

  /** 对外 MCP 端点配置（含令牌）。 */
  getMcpServerConfig() {
    return request<unknown, McpServerConfig>({
      url: `${BASE_URL}/mcp-server`,
      method: "get",
    });
  },
  /** 更新对外端点配置；regenerateToken 为 true 时吊销并重发令牌。 */
  updateMcpServerConfig(data: {
    enabled: boolean;
    allowHighRisk: boolean;
    regenerateToken: boolean;
  }) {
    return request<unknown, McpServerConfig>({
      url: `${BASE_URL}/mcp-server`,
      method: "put",
      data,
    });
  },
  /** 外部 MCP 服务列表。 */
  listMcpServers() {
    return request<unknown, { list: McpServer[]; total: number }>({
      url: `${BASE_URL}/mcp`,
      method: "get",
    });
  },
  /** 新增外部 MCP 服务（保存后立即尝试连接）。 */
  createMcpServer(data: McpServer) {
    return request<unknown, McpServer>({
      url: `${BASE_URL}/mcp`,
      method: "post",
      data,
    });
  },
  /** 编辑外部 MCP 服务（URL 或请求头变更会触发重连）。 */
  updateMcpServer(id: number, data: McpServer) {
    return request<unknown, null>({
      url: `${BASE_URL}/mcp/${id}`,
      method: "put",
      data,
    });
  },
  /** 删除外部 MCP 服务（其注册的远程工具一并下线）。 */
  deleteMcpServer(id: number) {
    return request<unknown, null>({
      url: `${BASE_URL}/mcp/${id}`,
      method: "delete",
    });
  },
  /** 外部 MCP 服务连接状态（实时拨测）。 */
  getMcpStatuses() {
    return request<unknown, { list: McpConnStatus[]; total: number }>({
      url: `${BASE_URL}/mcp/status`,
      method: "get",
    });
  },

  // -----------------------------------------------------------------------
  // 巡检报告
  // -----------------------------------------------------------------------

  /** 归档报告列表。 */
  listAiReports() {
    return request<unknown, { list: AiReportFile[]; total: number }>({
      url: `${BASE_URL}/reports`,
      method: "get",
    });
  },
  /** 读取报告正文（浏览器内渲染用）；responseType blob，拦截器透传完整响应。 */
  viewAiReport(name: string) {
    return request<Blob>({
      url: `${BASE_URL}/reports/view`,
      method: "get",
      params: { name },
      responseType: "blob",
    });
  },
  /** 下载报告（Content-Disposition: attachment）；responseType blob，拦截器透传完整响应。 */
  downloadAiReport(name: string) {
    return request<Blob>({
      url: `${BASE_URL}/reports/download`,
      method: "get",
      params: { name },
      responseType: "blob",
    });
  },
};

export default AiAPI;

export * from "./types";
