/**
 * Cache 缓存管理类型定义
 */

import type { BaseQueryParams } from "@/api/common";

/** 缓存分组 */
export interface CacheGroup {
  /** 分组ID（请求时原样回传） */
  id: string;
  /** 来源：redis / memory */
  source: string;
  /** 分组名（键前缀，如 sys_config:） */
  name: string;
  /** 展示名 */
  label: string;
  /** Redis 库序号；进程内缓存为 -1 */
  db: number;
  /** 键匹配模式 */
  pattern: string;
  /** 键数量 */
  count: number;
  /** 是否可清理 */
  cleanable: boolean;
}

/** 缓存键 */
export interface CacheItem {
  /** 键名 */
  key: string;
  /** 数据类型 */
  type: string;
  /** 剩余有效期（秒）：-1 永久 / -2 已失效 */
  ttl: number;
  /** 占用字节数 */
  size: number;
}

/** 缓存键详情 */
export interface CacheDetail {
  /** 键名 */
  key: string;
  /** 数据类型 */
  type: string;
  /** 剩余有效期（秒） */
  ttl: number;
  /** 占用字节数 */
  size: number;
  /** 值内容 */
  value: string;
  /** 内容是否截断 */
  truncated: boolean;
}

/** 缓存键查询参数 */
export interface CacheQueryParams extends BaseQueryParams {
  /** 分组ID */
  group?: string;
  /** 键名关键字 */
  keywords?: string;
}

/** 单库键统计 */
export interface CacheKeyspace {
  /** 库序号 */
  db: number;
  /** 键数量 */
  keys: number;
  /** 带过期时间的键数量 */
  expires: number;
}

/** 缓存总览 */
export interface CacheOverview {
  /** 是否配置了 Redis */
  enabled: boolean;
  /** 是否连接成功 */
  connected: boolean;
  /** Redis 地址 */
  addr: string;
  /** Redis 版本 */
  version: string;
  /** 已用内存 */
  usedMemory: string;
  /** 当前连接数 */
  clients: number;
  /** 命中率 */
  hitRate: string;
  /** 已处理命令数 */
  totalCommands: number;
  /** 各库键统计 */
  keyspace: CacheKeyspace[];
  /** 进程内缓存分组数 */
  memoryGroups: number;
  /** 未启用或连接失败提示 */
  message: string;
}
