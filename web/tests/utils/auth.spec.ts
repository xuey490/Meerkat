import { beforeEach, describe, expect, it, vi } from "vitest";

import { STORAGE_KEYS, ROLE_ROOT } from "@/constants";

// hasPerm 依赖 useUserStoreHook().userInfo —— mock 用户 store，专注权限判定逻辑本身
const userInfoMock = { roles: [] as string[], perms: [] as string[], isSuperAdmin: false };
vi.mock("@/stores/user", () => ({
  useUserStoreHook: () => ({ userInfo: userInfoMock }),
}));

import { AuthStorage, hasPerm } from "@/utils/auth";

const { ACCESS_TOKEN, REFRESH_TOKEN, REMEMBER_ME } = STORAGE_KEYS;

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  userInfoMock.roles = [];
  userInfoMock.perms = [];
  userInfoMock.isSuperAdmin = false;
});

describe("AuthStorage", () => {
  it("记住我：token 写入 localStorage 并可读回", () => {
    AuthStorage.setTokens("at-1", "rt-1", true);
    expect(JSON.parse(localStorage.getItem(ACCESS_TOKEN)!)).toBe("at-1");
    expect(JSON.parse(localStorage.getItem(REFRESH_TOKEN)!)).toBe("rt-1");
    expect(AuthStorage.getAccessToken()).toBe("at-1");
    expect(AuthStorage.getRefreshToken()).toBe("rt-1");
  });

  it("不记住我：token 写入 sessionStorage，localStorage 不留副本", () => {
    AuthStorage.setTokens("at-2", "rt-2", false);
    expect(sessionStorage.getItem(ACCESS_TOKEN)).not.toBeNull();
    expect(localStorage.getItem(ACCESS_TOKEN)).toBeNull();
    expect(AuthStorage.getAccessToken()).toBe("at-2");
    expect(AuthStorage.getRememberMe()).toBe(false);
  });

  it("clearAuth 同时清理两种存储", () => {
    AuthStorage.setTokens("at-3", "rt-3", true);
    sessionStorage.setItem(ACCESS_TOKEN, JSON.stringify("stale"));
    AuthStorage.clearAuth();
    expect(localStorage.getItem(ACCESS_TOKEN)).toBeNull();
    expect(localStorage.getItem(REFRESH_TOKEN)).toBeNull();
    expect(sessionStorage.getItem(ACCESS_TOKEN)).toBeNull();
    expect(AuthStorage.getAccessToken()).toBe("");
  });

  it("getRememberMe 默认 false", () => {
    expect(AuthStorage.getRememberMe()).toBe(false);
    localStorage.setItem(REMEMBER_ME, JSON.stringify(true));
    expect(AuthStorage.getRememberMe()).toBe(true);
  });
});

describe("hasPerm（v-hasPerm 指令共用的权限判定）", () => {
  it("超级管理员直接放行", () => {
    userInfoMock.isSuperAdmin = true;
    expect(hasPerm("sys:user:create")).toBe(true);
    expect(hasPerm(["sys:any:thing", "sys:other:thing"])).toBe(true);
  });

  it(`${ROLE_ROOT} 角色放行任意权限`, () => {
    userInfoMock.roles = [ROLE_ROOT];
    expect(hasPerm("sys:user:delete")).toBe(true);
  });

  it("要求通配权限 *:*:* 时直接放行", () => {
    userInfoMock.perms = ["sys:user:list"];
    expect(hasPerm("*:*:*")).toBe(true);
  });

  it("拥有指定权限：单个或数组部分命中", () => {
    userInfoMock.roles = ["admin"];
    userInfoMock.perms = ["sys:user:list", "sys:user:create", "monitor:agent:restart"];
    expect(hasPerm("sys:user:create")).toBe(true);
    expect(hasPerm(["sys:role:delete", "monitor:agent:restart"])).toBe(true);
  });

  it("缺少权限返回 false", () => {
    userInfoMock.roles = ["admin"];
    userInfoMock.perms = ["sys:user:list"];
    expect(hasPerm("sys:user:delete")).toBe(false);
    expect(hasPerm(["sys:role:delete", "monitor:agent:restart"])).toBe(false);
  });

  it("roles/perms 缺失（未加载用户信息）时返回 false", () => {
    (userInfoMock as { roles?: string[]; perms?: string[] }).roles = undefined;
    (userInfoMock as { roles?: string[]; perms?: string[] }).perms = undefined;
    expect(hasPerm("sys:user:list")).toBe(false);
  });
});
