import axios, { type InternalAxiosRequestConfig, type AxiosResponse } from "axios";
import qs from "qs";

import { ApiCodeEnum } from "@/enums/api";
import { useUserStoreHook } from "@/stores/user";
import { usePermissionStoreHook } from "@/stores/permission";
import { AuthStorage } from "@/utils/auth";
import type { ApiResult } from "@/api/common";

declare module "axios" {
  export interface AxiosRequestConfig {
    /** 静默请求：失败时不弹全局错误提示（用于详情弹窗的附加信息等次要请求）。 */
    silent?: boolean;
  }
}

// 防止同一请求在 token 刷新后重复进入重试，导致死循环
const retriedRequests = new WeakSet<InternalAxiosRequestConfig>();

/**
 * 业务错误
 *
 * 保持 Error 语义（message 与后端 msg 一致，便于调用方直接展示），
 * 同时携带业务响应码与响应体 data，供调用方按需读取。
 * 典型场景：登录失败时后端在 data 里返回剩余可尝试次数 / 解锁倒计时。
 */
export class ApiError extends Error {
  /** 业务响应码，如 A0210（用户名或密码错误） */
  readonly code?: string;
  /** 响应体的 data 字段 */
  readonly data?: unknown;

  constructor(message: string, code?: string, data?: unknown) {
    super(message);
    this.name = "ApiError";
    this.code = code;
    this.data = data;
  }
}

const http = axios.create({
  baseURL: import.meta.env.VITE_APP_BASE_API,
  timeout: 50000,
  headers: { "Content-Type": "application/json;charset=utf-8" },
  // 数组参数序列化为 ids=1&ids=2，而非 ids[]=1&ids[]=2
  paramsSerializer: (params) => qs.stringify(params, { arrayFormat: "repeat" }),
});

http.interceptors.request.use(
  (config: InternalAxiosRequestConfig) => {
    const token = AuthStorage.getAccessToken();

    // 约定：调用方设置 Authorization 为 "no-auth" 即跳过 token 注入
    if (config.headers.Authorization === "no-auth") {
      delete config.headers.Authorization;
    } else if (token) {
      config.headers.Authorization = `Bearer ${token}`;
    }

    return config;
  },
  (error) => Promise.reject(error)
);

http.interceptors.response.use(
  (response: AxiosResponse<ApiResult>): AxiosResponse | any => {
    const { responseType } = response.config;

    // 二进制数据直接透传
    if (responseType === "blob" || responseType === "arraybuffer") {
      return response;
    }

    const { code, data, msg } = response.data;

    if (code === ApiCodeEnum.SUCCESS) {
      return data;
    }

    if (!response.config.silent) {
      ElMessage.error(msg || "系统出错");
    }
    return Promise.reject(new ApiError(msg || "系统出错", code, data));
  },

  async (error) => {
    const { config, response } = error;

    if (!response) {
      if (!config?.silent) {
        ElMessage.error("网络连接失败");
      }
      return Promise.reject(error);
    }

    const { code, msg } = response.data as ApiResult;

    // Token 过期
    if (code === ApiCodeEnum.ACCESS_TOKEN_INVALID) {
      const userStore = useUserStoreHook();
      if (!config || retriedRequests.has(config)) {
        await userStore.redirectToLogin("登录已过期，请重新登录");
        return Promise.reject(new Error("Token Invalid"));
      }

      retriedRequests.add(config);

      try {
        await userStore.refreshTokenOnce();

        const token = AuthStorage.getAccessToken();
        if (token) {
          config.headers.set("Authorization", `Bearer ${token}`);
        }

        return http(config);
      } catch {
        await userStore.redirectToLogin("登录已过期，请重新登录");
        return Promise.reject(new Error("Token refresh failed"));
      }
    }

    // Refresh token 失效
    if (code === ApiCodeEnum.REFRESH_TOKEN_INVALID) {
      await useUserStoreHook().redirectToLogin("登录已过期，请重新登录", false);
      return Promise.reject(new Error("Token Invalid"));
    }

    // 权限不足
    if (code === ApiCodeEnum.PERMISSION_DENIED) {
      const permissionStore = usePermissionStoreHook();
      await permissionStore.refreshPermissions();
      ElMessage.error(msg || "权限不足");
      return Promise.reject(
        new ApiError(msg || "权限不足", code, (response.data as ApiResult)?.data)
      );
    }

    if (!config?.silent) {
      ElMessage.error(msg || "请求失败");
    }
    // 附带业务码与 data：登录失败（401/423）的剩余尝试次数、解锁倒计时等都在 data 里。
    return Promise.reject(
      new ApiError(msg || "请求失败", code, (response.data as ApiResult)?.data)
    );
  }
);

export default http;
