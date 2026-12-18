/**
 * 事件中心 API（移植自 OpsMini 事件中心）。
 *
 * 后端路由：/api/v1/eventcenter/*（控制器 api/v1/eventcenter.go）。
 * 读接口 view 权限、处置动作 act、策略/保留/急停 config。
 */
import request from "@/utils/request";
import type { PageResult } from "@/api/common";
import type {
  AgentCapabilities,
  BlockedIP,
  EventAction,
  EventAgentOption,
  EventCampaign,
  EventCenterQuery,
  EventCenterSettings,
  EventCenterStats,
  EventFacets,
  EventIncident,
  EventSignal,
  IncidentDetail,
  NoiseSettings,
  PurgeResult,
  QuarantineItem,
  ResetResult,
  RetentionPolicy,
  TriggerPolicy,
} from "./types";

const BASE_URL = "/api/v1/eventcenter";

/** EventCenterAPI 事件中心接口集合。 */
const EventCenterAPI = {
  /** 看板 KPI（可按主机过滤）。 */
  getStats(agentId?: string) {
    return request<unknown, EventCenterStats>({
      url: `${BASE_URL}/stats`,
      method: "get",
      params: { agentId: agentId || undefined },
    });
  },

  /** 筛选分面与词汇表。 */
  getFacets(agentId?: string) {
    return request<unknown, EventFacets>({
      url: `${BASE_URL}/facets`,
      method: "get",
      params: { agentId: agentId || undefined },
    });
  },

  /** 主机下拉选项（服务器详情入口无需调用）。 */
  getAgents() {
    return request<unknown, { list: EventAgentOption[] }>({
      url: `${BASE_URL}/agents`,
      method: "get",
    });
  },

  /** 感知信号能力表（信号流筛选器据此禁用当前主机不可用的类型）。 */
  getCapabilities(agentId?: string) {
    return request<unknown, { list: AgentCapabilities[] }>({
      url: `${BASE_URL}/capabilities`,
      method: "get",
      params: { agentId: agentId || undefined },
    });
  },

  /** 信号流分页。 */
  getSignals(params: EventCenterQuery) {
    return request<unknown, PageResult<EventSignal>>({
      url: `${BASE_URL}/signals`,
      method: "get",
      params,
    });
  },

  /** 手工/外部投递信号（联调用）。 */
  ingestSignal(data: Partial<EventSignal>) {
    return request<unknown, { accepted: boolean }>({
      url: `${BASE_URL}/signals/ingest`,
      method: "post",
      data,
    });
  },

  /** 批量删除信号流记录（逗号分隔的主键）。 */
  deleteSignals(ids: string[]) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/signals/${ids.join(",")}`,
      method: "delete",
    });
  },

  /** 事件列表分页。 */
  getIncidents(params: EventCenterQuery) {
    return request<unknown, PageResult<EventIncident>>({
      url: `${BASE_URL}/incidents`,
      method: "get",
      params,
    });
  },

  /** 事件详情（关联信号/动作/运行/攻击链/隔离/封禁）。 */
  getIncident(id: string) {
    return request<unknown, IncidentDetail>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}`,
      method: "get",
    });
  },

  /** 批量删除事件（关联信号置为孤立证据，运行记录一并删除）。 */
  deleteIncidents(ids: string[]) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/incidents/${ids.join(",")}`,
      method: "delete",
    });
  },

  /** 聚合成员列表（被折叠信号的 distinct subject）。 */
  getIncidentMembers(id: string) {
    return request<unknown, { members: string[]; total: number }>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}/members`,
      method: "get",
    });
  },

  /** 人工忽略（记误报反馈）。 */
  ignoreIncident(id: string, note: string) {
    return request<unknown, { status: string }>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}/ignore`,
      method: "post",
      data: { note },
    });
  },

  /** 人工接管（后续自动处置不再动作）。 */
  takeoverIncident(id: string) {
    return request<unknown, { status: string }>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}/takeover`,
      method: "post",
    });
  },

  /** 人工判定：true_positive / false_positive。 */
  feedbackIncident(id: string, verdict: "true_positive" | "false_positive", note = "") {
    return request<unknown, { status: string }>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}/feedback`,
      method: "post",
      data: { verdict, note },
    });
  },

  /** 人工标记已处置完成。 */
  resolveIncident(id: string, summary: string) {
    return request<unknown, { status: string }>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}/resolve`,
      method: "post",
      data: { summary },
    });
  },

  /** 隔离目标主机上的文件（可还原）。 */
  quarantineFile(id: string, path: string, reason: string) {
    return request<unknown, QuarantineItem>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}/quarantine`,
      method: "post",
      data: { path, reason },
    });
  },

  /** 临时封禁来源 IP（TTL 分钟，到期自动解封）。 */
  blockIP(id: string, ip: string, ttlMinutes: number, reason: string) {
    return request<unknown, BlockedIP>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}/block`,
      method: "post",
      data: { ip, ttlMinutes, reason },
    });
  },

  /** 冻结进程（SIGSTOP）。 */
  freezeProcess(id: string, pattern: string) {
    return request<unknown, { output: string }>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}/freeze`,
      method: "post",
      data: { pattern },
    });
  },

  /** 恢复冻结的进程（SIGCONT）。 */
  resumeProcess(id: string, pattern: string) {
    return request<unknown, { output: string }>({
      url: `${BASE_URL}/incidents/${encodeURIComponent(id)}/resume`,
      method: "post",
      data: { pattern },
    });
  },

  /** 还原隔离文件。 */
  restoreQuarantine(recordId: number) {
    return request<unknown, QuarantineItem>({
      url: `${BASE_URL}/quarantine/${recordId}/restore`,
      method: "post",
    });
  },

  /** 删除隔离记录（withFile=true 连远端副本一起删，不可逆）。 */
  deleteQuarantine(recordId: number, withFile: boolean) {
    return request<unknown, { deleted: boolean }>({
      url: `${BASE_URL}/quarantine/${recordId}`,
      method: "delete",
      params: { withFile: withFile ? "1" : "0" },
    });
  },

  /** 批量删除隔离记录（逗号分隔的主键）。 */
  deleteQuarantineBatch(ids: number[], withFile: boolean) {
    return request<unknown, { deleted: boolean; removed: number }>({
      url: `${BASE_URL}/quarantine/${ids.join(",")}`,
      method: "delete",
      params: { withFile: withFile ? "1" : "0" },
    });
  },

  /** 隔离记录分页。 */
  getQuarantine(params: EventCenterQuery) {
    return request<unknown, PageResult<QuarantineItem>>({
      url: `${BASE_URL}/quarantine`,
      method: "get",
      params,
    });
  },

  /** 封禁记录分页（active=1 只看生效中的）。 */
  getBlocks(params: EventCenterQuery, active = false) {
    return request<unknown, PageResult<BlockedIP>>({
      url: `${BASE_URL}/blocks`,
      method: "get",
      params: { ...params, active: active ? 1 : undefined },
    });
  },

  /** 解封 IP。 */
  unblockIP(recordId: number) {
    return request<unknown, BlockedIP>({
      url: `${BASE_URL}/blocks/${recordId}`,
      method: "delete",
    });
  },

  /** 批量删除封禁记录（生效中的先解封再删记录）。 */
  deleteBlocks(ids: number[]) {
    return request<unknown, { deleted: boolean; removed: number; failed: number }>({
      url: `${BASE_URL}/blocks/${ids.join(",")}`,
      method: "delete",
    });
  },

  /** 动作审计分页。 */
  getActions(params: EventCenterQuery) {
    return request<unknown, PageResult<EventAction>>({
      url: `${BASE_URL}/actions`,
      method: "get",
      params,
    });
  },

  /** 批量删除动作审计记录。 */
  deleteActions(ids: number[]) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/actions/${ids.join(",")}`,
      method: "delete",
    });
  },

  /** 攻击链分页。 */
  getCampaigns(params: EventCenterQuery) {
    return request<unknown, PageResult<EventCampaign>>({
      url: `${BASE_URL}/campaigns`,
      method: "get",
      params,
    });
  },

  /** 批量删除攻击链（所属事件保留，仅解除归属）。 */
  deleteCampaigns(ids: string[]) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/campaigns/${ids.join(",")}`,
      method: "delete",
    });
  },

  /** 攻击链详情（含所属事件）。 */
  getCampaign(id: string) {
    return request<unknown, { campaign: EventCampaign; incidents: EventIncident[] }>({
      url: `${BASE_URL}/campaigns/${encodeURIComponent(id)}`,
      method: "get",
    });
  },

  /** 策略列表。 */
  getPolicies() {
    return request<unknown, TriggerPolicy[]>({
      url: `${BASE_URL}/policies`,
      method: "get",
    });
  },

  /** 新建策略。 */
  createPolicy(data: Partial<TriggerPolicy>) {
    return request<unknown, TriggerPolicy>({
      url: `${BASE_URL}/policies`,
      method: "post",
      data,
    });
  },

  /** 更新策略。 */
  updatePolicy(id: number, data: Partial<TriggerPolicy>) {
    return request<unknown, TriggerPolicy>({
      url: `${BASE_URL}/policies/${id}`,
      method: "put",
      data,
    });
  },

  /** 删除策略（已产生的事件记录保留）。 */
  deletePolicy(id: number) {
    return request<unknown, { deleted: boolean }>({
      url: `${BASE_URL}/policies/${id}`,
      method: "delete",
    });
  },

  /** 批量删除策略（逗号分隔的主键；已产生的事件记录保留）。 */
  deletePolicies(ids: number[]) {
    return request<unknown, { deleted: boolean; removed: number }>({
      url: `${BASE_URL}/policies/${ids.join(",")}`,
      method: "delete",
    });
  },

  /** 事件中心设置（降噪 + 保留 + 运行状态）。 */
  getSettings() {
    return request<unknown, EventCenterSettings>({
      url: `${BASE_URL}/settings`,
      method: "get",
    });
  },

  /** 保存降噪设置（维护窗口 / 每日触发上限）。 */
  updateNoiseSettings(noise: NoiseSettings) {
    return request<unknown, NoiseSettings>({
      url: `${BASE_URL}/noise-settings`,
      method: "put",
      data: noise,
    });
  },

  /** 保留策略 + 各表统计。 */
  getRetention() {
    return request<unknown, { policy: RetentionPolicy; stats: EventCenterSettings["stats"] }>({
      url: `${BASE_URL}/retention`,
      method: "get",
    });
  },

  /** 保存保留策略。 */
  updateRetention(policy: RetentionPolicy) {
    return request<unknown, { policy: RetentionPolicy }>({
      url: `${BASE_URL}/retention`,
      method: "put",
      data: policy,
    });
  },

  /** 清理过期数据（dryRun 预览可清理量）。 */
  purgeRetention(what: string, dryRun: boolean) {
    return request<unknown, PurgeResult>({
      url: `${BASE_URL}/retention/purge`,
      method: "post",
      data: { what, dryRun },
    });
  },

  /** 清空事件历史（confirm=RESET 才会真正执行；不可撤销）。 */
  resetHistory(scope: "all" | "events", dryRun: boolean, confirm = "") {
    return request<unknown, ResetResult>({
      url: `${BASE_URL}/reset`,
      method: "post",
      data: { scope, dryRun, confirm },
    });
  },

  /** 全局急停：暂停后所有处置动作（含人工执行）一律拒绝。 */
  pause(paused: boolean) {
    return request<unknown, { paused: boolean }>({
      url: `${BASE_URL}/pause`,
      method: "post",
      data: { paused },
    });
  },
};

export default EventCenterAPI;
