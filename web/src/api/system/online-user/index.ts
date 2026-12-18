import request from "@/utils/request";
import type { PageResult } from "@/api/common";
import type { OnlineOverview, OnlineUserItem, OnlineUserQueryParams } from "./types";

const ONLINE_BASE_URL = "/api/v1/online-users";

const OnlineUserAPI = {
  /** 获取在线用户分页数据 */
  getPage(queryParams?: OnlineUserQueryParams) {
    return request<unknown, PageResult<OnlineUserItem>>({
      url: `${ONLINE_BASE_URL}`,
      method: "get",
      params: queryParams,
    });
  },

  /** 获取在线概览（会话数与用户数） */
  getOverview() {
    return request<unknown, OnlineOverview>({
      url: `${ONLINE_BASE_URL}/overview`,
      method: "get",
    });
  },

  /** 强制指定会话下线 */
  kick(id: string) {
    return request({
      url: `${ONLINE_BASE_URL}/${id}`,
      method: "delete",
    });
  },
};

export default OnlineUserAPI;

// 重导出类型
export * from "./types";
