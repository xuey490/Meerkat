/**
 * 变更管理 API（对标 OpsMini 变更模块）。
 *
 * 后端路由：/api/v1/monitor/change/*（控制器 api/v1/change.go）。
 * 读接口 view 权限、回滚 act、忽略规则与采集设置 config。
 *
 * 注意事件 ID 只在单个 Agent 内唯一（复合主键），所以详情类接口
 * 必须同时带 agentId。
 */
import request from "@/utils/request";
import type {
  ChainStatus,
  CollectHealth,
  ChangeDetail,
  ChangeEvent,
  ChangePage,
  ChangeSettings,
  ChangeStatsResult,
  ChangeTimeline,
  IgnoreListResult,
  IgnoreRule,
  RestoreResult,
  SaveSettingsResult,
  ScoredChange,
  WindowResult,
} from "./types";

const BASE_URL = "/api/v1/monitor/change";

/** 变更列表查询参数 */
export interface ChangeQuery {
  agentId?: string;
  kind?: string;
  verdict?: string;
  keyword?: string;
  from?: string;
  to?: string;
  pageNum?: number;
  pageSize?: number;
}

export default {
  /** 变更列表（附复核结果） */
  getChanges(params?: ChangeQuery) {
    return request<unknown, ChangePage>({
      url: `${BASE_URL}/events`,
      method: "get",
      params,
    });
  },

  /** 变更详情（事件 + 差异 + 复核 + 关联 + 可回滚性） */
  getChangeDetail(agentId: string, id: string) {
    return request<unknown, ChangeDetail>({
      url: `${BASE_URL}/events/${encodeURIComponent(id)}`,
      method: "get",
      params: { agentId },
    });
  },

  /** 关联变更（30 分钟窗口内） */
  getRelatedChanges(agentId: string, id: string) {
    return request<unknown, ScoredChange[]>({
      url: `${BASE_URL}/events/${encodeURIComponent(id)}/related`,
      method: "get",
      params: { agentId },
    });
  },

  /** 按事件中心事件反查相关变更（最近 30 分钟，关联不是因果） */
  getRelatedByIncident(incidentId: string) {
    return request<unknown, { list: ScoredChange[]; count: number; note: string }>({
      url: `${BASE_URL}/related`,
      method: "get",
      params: { incidentId },
      silent: true,
    });
  },

  /** 前后窗口对比 */
  getChangeWindow(agentId: string, id: string, params?: { before?: string; after?: string }) {
    return request<unknown, WindowResult>({
      url: `${BASE_URL}/events/${encodeURIComponent(id)}/window`,
      method: "get",
      params: { agentId, ...params },
    });
  },

  /**
   * 批量删除变更记录。
   *
   * 事件 ID 只在单个 Agent 内唯一（复合主键），所以按 agentId + id 成对提交；
   * 后端连带删除差异正文、复核结果与快照索引。
   */
  deleteChanges(items: { agentId: string; id: string }[]) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/events`,
      method: "delete",
      data: { items },
    });
  },

  /**
   * 回滚变更。
   *
   * confirm 必须为字面量 "RESTORE"：后端用它作为二次确认，
   * 防止误点一次就把线上配置文件覆盖掉。
   */
  restoreChange(agentId: string, id: string, confirm: string) {
    return request<unknown, RestoreResult>({
      url: `${BASE_URL}/events/${encodeURIComponent(id)}/restore`,
      method: "post",
      params: { agentId },
      data: { confirm },
    });
  },

  /** 统计与采集健康度 */
  getChangeStats(agentId?: string) {
    return request<unknown, ChangeStatsResult>({
      url: `${BASE_URL}/stats`,
      method: "get",
      params: { agentId },
    });
  },

  /** 变更时间轴 */
  getChangeTimeline(params?: { agentId?: string; from?: string; to?: string; bucket?: string }) {
    return request<unknown, ChangeTimeline>({
      url: `${BASE_URL}/timeline`,
      method: "get",
      params,
    });
  },

  /** 哈希链校验 */
  verifyChain(agentId?: string) {
    return request<unknown, ChainStatus>({
      url: `${BASE_URL}/verify`,
      method: "get",
      params: { agentId },
    });
  },

  /** 采集源健康度 */
  getCollectHealth(agentId?: string) {
    return request<unknown, CollectHealth[]>({
      url: `${BASE_URL}/health`,
      method: "get",
      params: { agentId },
    });
  },

  /** 忽略规则列表（含硬屏蔽提示） */
  getIgnoreRules() {
    return request<unknown, IgnoreListResult>({
      url: `${BASE_URL}/ignore`,
      method: "get",
    });
  },

  /** 新增忽略规则（支持 ** 通配） */
  addIgnoreRule(data: { agentId?: string; pattern: string; note?: string }) {
    return request<unknown, IgnoreRule>({
      url: `${BASE_URL}/ignore`,
      method: "post",
      data,
    });
  },

  /** 删除忽略规则 */
  deleteIgnoreRule(id: number) {
    return request({ url: `${BASE_URL}/ignore/${id}`, method: "delete" });
  },

  /** 读取采集设置（agentId 为空时按 platform 读取全局平台默认） */
  getSettings(agentId?: string, platform?: string) {
    return request<unknown, ChangeSettings>({
      url: `${BASE_URL}/settings`,
      method: "get",
      params: { agentId, platform },
    });
  },

  /** 保存采集设置（返回下发成功/失败主机数） */
  saveSettings(data: ChangeSettings) {
    return request<unknown, SaveSettingsResult>({
      url: `${BASE_URL}/settings`,
      method: "put",
      data,
    });
  },
};

/** 变更类型的中文名（前端兜底；后端也会下发 kindLabel）。 */
export const KIND_LABELS: Record<string, string> = {
  config: "配置",
  package: "软件包",
  service: "服务",
  account: "账号",
  firewall: "防火墙",
  cron: "定时任务",
};

/** 判定结果的中文名。 */
export const VERDICT_LABELS: Record<string, string> = {
  normal: "正常",
  unclear: "待观察",
  suspicious: "可疑",
};

/** 事件类型别名（供组件复用）。 */
export type { ChangeEvent };
