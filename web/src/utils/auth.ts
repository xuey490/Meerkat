import { Storage } from "./storage";
import { STORAGE_KEYS, ROLE_ROOT } from "@/constants";
import { useUserStoreHook } from "@/stores/user";

// 负责本地凭证与偏好的读写
export const AuthStorage = {
  getAccessToken(): string {
    const isRememberMe = Storage.get<boolean>(STORAGE_KEYS.REMEMBER_ME, false);
    return isRememberMe
      ? Storage.get(STORAGE_KEYS.ACCESS_TOKEN, "")
      : Storage.sessionGet(STORAGE_KEYS.ACCESS_TOKEN, "");
  },

  getRefreshToken(): string {
    const isRememberMe = Storage.get<boolean>(STORAGE_KEYS.REMEMBER_ME, false);
    return isRememberMe
      ? Storage.get(STORAGE_KEYS.REFRESH_TOKEN, "")
      : Storage.sessionGet(STORAGE_KEYS.REFRESH_TOKEN, "");
  },

  setTokens(accessToken: string, refreshToken: string, rememberMe: boolean): void {
    Storage.set(STORAGE_KEYS.REMEMBER_ME, rememberMe);
    if (rememberMe) {
      Storage.set(STORAGE_KEYS.ACCESS_TOKEN, accessToken);
      Storage.set(STORAGE_KEYS.REFRESH_TOKEN, refreshToken);
    } else {
      Storage.sessionSet(STORAGE_KEYS.ACCESS_TOKEN, accessToken);
      Storage.sessionSet(STORAGE_KEYS.REFRESH_TOKEN, refreshToken);
      Storage.remove(STORAGE_KEYS.ACCESS_TOKEN);
      Storage.remove(STORAGE_KEYS.REFRESH_TOKEN);
    }
  },

  clearAuth(): void {
    Storage.remove(STORAGE_KEYS.ACCESS_TOKEN);
    Storage.remove(STORAGE_KEYS.REFRESH_TOKEN);
    Storage.sessionRemove(STORAGE_KEYS.ACCESS_TOKEN);
    Storage.sessionRemove(STORAGE_KEYS.REFRESH_TOKEN);
  },

  getRememberMe(): boolean {
    return Storage.get<boolean>(STORAGE_KEYS.REMEMBER_ME, false);
  },
};

/**
 * 权限判断（v-hasPerm 指令共用本实现）
 */
export function hasPerm(value: string | string[]): boolean {
  const { roles, perms, isSuperAdmin } = useUserStoreHook().userInfo;

  // 超级管理员直接放行：以后端 isSuperAdmin 为准。
  // 角色编码由数据库配置（本项目的内置管理员是 super_admin，并不是 ROLE_ROOT="ROOT"），
  // 只比 ROLE_ROOT 会让超管在「权限项缺失或改名」时被误判成无权限——而接口其实是放行的。
  if (isSuperAdmin) {
    return true;
  }

  if (!roles || !perms) {
    return false;
  }

  const requiredPerms = Array.isArray(value) ? value : [value];

  // ROOT 角色或通配权限也直接放行（兼容角色码就叫 ROOT 的部署）
  if (roles.includes(ROLE_ROOT) || requiredPerms.includes("*:*:*")) {
    return true;
  }

  return requiredPerms.some((perm) => perms.includes(perm));
}
