/**
 * LoginLog 登录日志类型定义
 */

import type { BaseQueryParams } from "@/api/common";

/** 登录日志分页查询参数 */
export interface LoginLogQueryParams extends BaseQueryParams {
  /** 搜索关键字（用户名/IP） */
  keywords?: string;
  /** 登录状态（1 成功 2 失败） */
  status?: number;
  /** 登录时间范围 */
  createTime?: [string, string];
}

/** 登录日志分页对象 */
export interface LoginLogItem {
  /** 日志ID */
  id: number;
  /** 用户名 */
  username?: string;
  /** 登录IP */
  ip?: string;
  /** IP归属地 */
  ipLocation?: string;
  /** 操作系统 */
  os?: string;
  /** 浏览器 */
  browser?: string;
  /** 登录状态（1 成功 2 失败） */
  status?: number;
  /** 提示消息 */
  message?: string;
  /** 登录时间 */
  loginTime?: string;
}
