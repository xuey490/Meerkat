import request from "@/utils/request";
import type { LoginLogQueryParams, LoginLogItem } from "./types";
import type { PageResult } from "@/api/common";

const LOGIN_LOG_BASE_URL = "/api/v1/logs/login";

const LoginLogAPI = {
  /** 获取登录日志分页数据 */
  getPage(queryParams?: LoginLogQueryParams) {
    return request<unknown, PageResult<LoginLogItem>>({
      url: `${LOGIN_LOG_BASE_URL}`,
      method: "get",
      params: queryParams,
    });
  },
  /** 删除登录日志（支持逗号分隔的批量 ID） */
  deleteByIds(ids: string) {
    return request({ url: `${LOGIN_LOG_BASE_URL}/${ids}`, method: "delete" });
  },
};

export default LoginLogAPI;

// 重导出类型
export * from "./types";
