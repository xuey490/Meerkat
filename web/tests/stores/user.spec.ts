import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 工厂会被提升到文件顶部，被其引用的顶层变量必须经 vi.hoisted 创建
const { authApi } = vi.hoisted(() => ({
  authApi: {
    login: vi.fn().mockResolvedValue({ accessToken: "a-new", refreshToken: "r-new" }),
    qrLogin: vi.fn().mockResolvedValue({ accessToken: "qr", refreshToken: "qr-r" }),
    logout: vi.fn().mockResolvedValue(undefined),
    refreshToken: vi.fn().mockResolvedValue({ accessToken: "a2", refreshToken: "r2" }),
  },
}));

// user.ts 的模块级依赖全部 mock：只测 store 自身逻辑（登录/刷新单飞/状态重置）
vi.mock("@/stores", async () => {
  const { createPinia } = await import("pinia");
  return {
    store: createPinia(),
    useTagsViewStore: () => ({ delAllViews: vi.fn() }),
  };
});

vi.mock("@/api/auth", () => ({ default: authApi }));

vi.mock("@/api/system/user", () => ({
  default: { getInfo: vi.fn().mockResolvedValue({ nickname: "tester" }) },
}));

vi.mock("@/stores/permission", () => ({
  usePermissionStoreHook: () => ({ resetRouter: vi.fn() }),
}));

vi.mock("@/stores/dict", () => ({
  useDictStoreHook: () => ({
    clearDictCache: vi.fn(),
    teardownDictSync: vi.fn(),
    setupDictSync: vi.fn(),
  }),
}));

vi.mock("@/utils/sse", () => ({
  cleanupSse: vi.fn(),
  useSse: () => ({ connect: vi.fn() }),
}));

vi.mock("@/router", () => ({
  default: {
    currentRoute: { value: { fullPath: "/current" } },
    push: vi.fn().mockResolvedValue(undefined),
  },
}));

const { elNotification } = vi.hoisted(() => ({ elNotification: vi.fn() }));
vi.mock("element-plus", () => ({
  ElMessage: { error: vi.fn() },
  ElNotification: elNotification,
}));

import { createPinia } from "pinia";

import { AuthStorage } from "@/utils/auth";
import { useUserStoreHook, useUserStore } from "@/stores/user";

beforeEach(async () => {
  localStorage.clear();
  sessionStorage.clear();
  authApi.login.mockClear().mockResolvedValue({ accessToken: "a-new", refreshToken: "r-new" });
  authApi.refreshToken
    .mockClear()
    .mockImplementation(
      () =>
        new Promise((resolve) =>
          setTimeout(() => resolve({ accessToken: "a2", refreshToken: "r2" }), 20)
        )
    );
});

describe("useUserStore", () => {
  it("登录成功：token 按记住我写入本地并更新状态", async () => {
    const store = useUserStoreHook();
    await store.login({ username: "admin", password: "x", rememberMe: true });

    expect(authApi.login).toHaveBeenCalledWith({
      username: "admin",
      password: "x",
      rememberMe: true,
    });
    expect(AuthStorage.getAccessToken()).toBe("a-new");
    expect(AuthStorage.getRefreshToken()).toBe("r-new");
    expect(AuthStorage.getRememberMe()).toBe(true);
    expect(store.rememberMe).toBe(true);
    expect(store.isLoggedIn()).toBe(true);
  });

  it("isLoggedIn 无 token 时为 false", () => {
    const store = useUserStoreHook();
    expect(store.isLoggedIn()).toBe(false);
  });

  it("refreshTokenOnce 单飞：并发多次调用只发一次刷新请求", async () => {
    const store = useUserStoreHook();
    AuthStorage.setTokens("a-old", "r-old", true);

    const [p1, p2, p3] = [
      store.refreshTokenOnce(),
      store.refreshTokenOnce(),
      store.refreshTokenOnce(),
    ];
    await Promise.all([p1, p2, p3]);

    expect(authApi.refreshToken).toHaveBeenCalledTimes(1);
    expect(authApi.refreshToken).toHaveBeenCalledWith("r-old");
    expect(AuthStorage.getAccessToken()).toBe("a2");
    expect(AuthStorage.getRefreshToken()).toBe("r2");

    // 单飞结束后重新可发起刷新
    await store.refreshTokenOnce();
    expect(authApi.refreshToken).toHaveBeenCalledTimes(2);
  });

  it("resetUserState：清空凭证与用户信息", async () => {
    const store = useUserStoreHook();
    AuthStorage.setTokens("a", "r", true);
    await store.resetUserState();

    expect(AuthStorage.getAccessToken()).toBe("");
    expect(AuthStorage.getRefreshToken()).toBe("");
    expect(store.isLoggedIn()).toBe(false);
  });

  it("独立 pinia 实例上同一 store 状态一致（useUserStore(store) 语义）", async () => {
    const pinia = createPinia();
    const store = useUserStore(pinia);
    await store.login({ username: "u", password: "p", rememberMe: false });
    expect(AuthStorage.getAccessToken()).toBe("a-new");
  });
});
