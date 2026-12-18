/**
 * 登录请求参数
 */
export interface LoginRequest {
  /** 用户名 */
  username: string;
  /** 密码 */
  password: string;
  /** 验证码缓存 key */
  captchaId?: string;
  /** 验证码 */
  captchaCode?: string;
  /** 记住我 */
  rememberMe?: boolean;
  /** 租户 ID */
  tenantId?: number;
}

/**
 * 登录结果
 */
export interface LoginResult {
  /** 访问令牌 */
  accessToken: string;
  /** 刷新令牌 */
  refreshToken: string;
  /** 令牌类型 */
  tokenType: string;
  /** 过期时间(单位:秒) */
  expiresIn: number;
}

/**
 * 登录失败提示信息
 *
 * 后端在登录失败响应（HTTP 401 密码错误 / HTTP 423 已锁定）的 data 中返回，
 * 前端据此提示「还可尝试 N 次」「请 N 分钟后重试」。
 */
export interface LoginFailureInfo {
  /** 已累计的连续失败次数 */
  failedAttempts: number;
  /** 锁定前剩余可尝试次数 */
  remainingAttempts: number;
  /** 是否已进入锁定状态 */
  locked: boolean;
  /** 锁定时长（分钟） */
  lockoutMinutes: number;
  /** 距自动解锁的剩余秒数（仅在 locked 时返回） */
  retryAfterSeconds?: number;
}

/**
 * 验证码信息
 */
export interface CaptchaInfo {
  /** 验证码缓存 key */
  captchaId: string;
  /** 验证码图片 Base64 */
  captchaBase64: string;
}
