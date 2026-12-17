import request from "@/utils/request";
import type { PageResult } from "@/api/common";
import type {
  CacheDetail,
  CacheGroup,
  CacheItem,
  CacheOverview,
  CacheQueryParams,
} from "./types";

const CACHE_BASE_URL = "/api/v1/cache";

const CacheAPI = {
  /** 获取缓存总览（连接状态与运行指标） */
  getOverview() {
    return request<unknown, CacheOverview>({
      url: `${CACHE_BASE_URL}/overview`,
      method: "get",
    });
  },

  /** 获取缓存分组列表 */
  getGroups() {
    return request<unknown, CacheGroup[]>({
      url: `${CACHE_BASE_URL}/groups`,
      method: "get",
    });
  },

  /** 获取分组下的缓存键（分页） */
  getKeys(queryParams?: CacheQueryParams) {
    return request<unknown, PageResult<CacheItem>>({
      url: `${CACHE_BASE_URL}/keys`,
      method: "get",
      params: queryParams,
    });
  },

  /** 获取缓存键详情 */
  getValue(group: string, key: string) {
    return request<unknown, CacheDetail>({
      url: `${CACHE_BASE_URL}/value`,
      method: "get",
      params: { group, key },
    });
  },

  /** 清理指定缓存键 */
  clearKeys(group: string, keys: string[]) {
    return request<unknown, { deleted: number }>({
      url: `${CACHE_BASE_URL}/keys`,
      method: "delete",
      params: { group, keys: keys.join(",") },
    });
  },

  /** 清理整个分组 */
  clearGroup(group: string) {
    return request<unknown, { deleted: number }>({
      url: `${CACHE_BASE_URL}/groups`,
      method: "delete",
      params: { group },
    });
  },
};

export default CacheAPI;

// 重导出类型
export * from "./types";
