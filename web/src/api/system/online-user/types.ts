/**
 * OnlineUser 在线用户类型定义
 */

import type { BaseQueryParams } from "@/api/common";

/** 在线用户（登录会话）列表项 */
export interface OnlineUserItem {
  /** 会话编号 */
  id: string;
  /** 登录账号 */
  username?: string;
  /** 用户昵称 */
  nickname?: string;
  /** 所属部门 */
  deptName?: string;
  /** 主机地址 */
  ip?: string;
  /** 登录地点 */
  ipLocation?: string;
  /** 设备类型 */
  device?: string;
  /** 操作系统 */
  os?: string;
  /** 浏览器 */
  browser?: string;
  /** 登录时间 */
  loginTime?: string;
  /** 最近活跃时间 */
  lastActiveTime?: string;
  /** 会话过期时间 */
  expiresTime?: string;
}

/** 在线用户查询参数 */
export interface OnlineUserQueryParams extends BaseQueryParams {
  /** 关键字（账号 / 昵称 / IP） */
  keywords?: string;
  /** 登录账号（精确） */
  username?: string;
  /** 主机地址（精确） */
  ip?: string;
}

/** 在线概览 */
export interface OnlineOverview {
  /** 当前在线会话数 */
  total: number;
  /** 去重后的在线用户数 */
  userTotal: number;
}
