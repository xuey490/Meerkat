import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 工厂会被提升到文件顶部，被其引用的顶层变量必须经 vi.hoisted 创建
const { elMessageError, redirectToLogin, refreshTokenOnce, refreshPermissions } = vi.hoisted(
  () => ({
    // 拦截器内触发的 Element Plus 提示统一 mock，避免引入组件库运行时
    elMessageError: vi.fn(),
    // 拦截器状态映射依赖的用户/权限 store
    redirectToLogin: vi.fn().mockResolvedValue(undefined),
    refreshTokenOnce: vi.fn().mockResolvedValue(undefined),
    refreshPermissions: vi.fn().mockResolvedValue(undefined),
  })
);

vi.mock("element-plus", () => ({
  ElMessage: { error: elMessageError },
}));

vi.mock("@/stores/user", () => ({
  useUserStoreHook: () => ({ redirectToLogin, refreshTokenOnce }),
}));
vi.mock("@/stores/permission", () => ({
  usePermissionStoreHook: () => ({ refreshPermissions }),
}));

import http, { ApiError } from "@/utils/request";

/** 取出响应拦截器的 fulfilled / rejected 处理函数 */
const responseHandler = http.interceptors.response.handlers[0] as {
  fulfilled: (response: unknown) => unknown;
  rejected: (error: unknown) => Promise<unknown>;
};

const okConfig = { silent: false, headers: new Map() };

function apiResponse(overrides: Record<string, unknown> = {}) {
  return {
    config: { ...okConfig },
    data: { code: "00000", msg: "ok", data: { id: "x" }, ...overrides },
  };
}

beforeEach(() => {
  elMessageError.mockClear();
  redirectToLogin.mockClear();
  refreshTokenOnce.mockClear();
  refreshPermissions.mockClear();
});

describe("ApiError", () => {
  it("保持 Error 语义并携带业务码与 data", () => {
    const err = new ApiError("用户名或密码错误", "A0210", { remaining: 2 });
    expect(err).toBeInstanceOf(Error);
    expect(err.name).toBe("ApiError");
    expect(err.message).toBe("用户名或密码错误");
    expect(err.code).toBe("A0210");
    expect(err.data).toEqual({ remaining: 2 });
  });

  it("code/data 可省略", () => {
    const err = new ApiError("系统出错");
    expect(err.code).toBeUndefined();
    expect(err.data).toBeUndefined();
  });
});

describe("响应拦截器 fulfilled（业务码映射）", () => {
  it("SUCCESS 直接解包 data", async () => {
    const result = await responseHandler.fulfilled(apiResponse());
    expect(result).toEqual({ id: "x" });
    expect(elMessageError).not.toHaveBeenCalled();
  });

  it("业务失败：reject ApiError（message/code/data 透传）并弹全局错误", async () => {
    const response = apiResponse({
      code: "A0210",
      msg: "用户名或密码错误",
      data: { remaining: 1 },
    });
    await expect(responseHandler.fulfilled(response)).rejects.toMatchObject({
      name: "ApiError",
      code: "A0210",
      data: { remaining: 1 },
    });
    expect(elMessageError).toHaveBeenCalledWith("用户名或密码错误");
  });

  it("silent 请求失败不弹全局错误，但仍 reject", async () => {
    const response = apiResponse({ code: "A0400", msg: "次要信息缺失" });
    (response.config as { silent: boolean }).silent = true;
    await expect(responseHandler.fulfilled(response)).rejects.toBeInstanceOf(ApiError);
    expect(elMessageError).not.toHaveBeenCalled();
  });

  it("blob/arraybuffer 二进制响应直接透传", async () => {
    const response = {
      config: { ...okConfig, responseType: "blob" },
      data: new Blob(["x"]),
    };
    expect(await responseHandler.fulfilled(response)).toBe(response);
  });
});

describe("响应拦截器 rejected（异常状态映射）", () => {
  it("无 response（网络层失败）：透传原始错误并提示网络连接失败", async () => {
    const original = new Error("timeout");
    const axiosError = { config: { ...okConfig }, response: undefined, error: original };
    await expect(responseHandler.rejected(axiosError)).rejects.toBe(axiosError);
    expect(elMessageError).toHaveBeenCalledWith("网络连接失败");
  });

  it("无 response 且 silent：不弹提示", async () => {
    const axiosError = { config: { silent: true }, response: undefined };
    await expect(responseHandler.rejected(axiosError)).rejects.toBe(axiosError);
    expect(elMessageError).not.toHaveBeenCalled();
  });

  it("A0230 访问令牌失效（无 config 可重试）：走登录重定向并 reject", async () => {
    await expect(
      responseHandler.rejected({ response: { data: { code: "A0230", msg: "token expired" } } })
    ).rejects.toThrow("Token Invalid");
    expect(redirectToLogin).toHaveBeenCalledWith("登录已过期，请重新登录");
  });

  it("A0231 刷新令牌失效：直接重定向登录（不尝试刷新）", async () => {
    await expect(
      responseHandler.rejected({ response: { data: { code: "A0231", msg: "refresh expired" } } })
    ).rejects.toThrow("Token Invalid");
    expect(refreshTokenOnce).not.toHaveBeenCalled();
    expect(redirectToLogin).toHaveBeenCalledWith("登录已过期，请重新登录", false);
  });

  it("A0301 权限不足：刷新权限后 reject ApiError 并提示", async () => {
    await expect(
      responseHandler.rejected({
        config: { ...okConfig },
        response: { data: { code: "A0301", msg: "权限不足", data: { perm: "x" } } },
      })
    ).rejects.toMatchObject({ name: "ApiError", code: "A0301" });
    expect(refreshPermissions).toHaveBeenCalledTimes(1);
    expect(elMessageError).toHaveBeenCalledWith("权限不足");
  });

  it("其他 HTTP 错误：reject ApiError（message 默认兜底）", async () => {
    await expect(
      responseHandler.rejected({
        config: { ...okConfig },
        response: { data: { code: "A0500", msg: "" } },
      })
    ).rejects.toMatchObject({ name: "ApiError", code: "A0500", message: "请求失败" });
    expect(elMessageError).toHaveBeenCalledWith("请求失败");
  });
});
