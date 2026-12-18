/**
 * Post 岗位类型定义
 */

import type { BaseQueryParams } from "@/api/common";

/** 岗位分页查询参数 */
export interface PostQueryParams extends BaseQueryParams {
  /** 搜索关键字（岗位名称/岗位编码） */
  keywords?: string;
  /** 岗位状态（1 正常 0 停用） */
  status?: number;
}

/** 岗位分页对象 */
export interface PostItem {
  /** 岗位ID */
  id: string;
  /** 岗位名称 */
  name: string;
  /** 岗位编码 */
  code: string;
  /** 排序 */
  sort: number;
  /** 岗位状态（1 正常 0 停用） */
  status: number;
  /** 备注 */
  remark?: string;
  /** 创建时间 */
  createTime?: string;
}

/** 岗位表单对象 */
export interface PostForm {
  /** 岗位ID */
  id?: string;
  /** 岗位名称 */
  name?: string;
  /** 岗位编码 */
  code?: string;
  /** 排序 */
  sort?: number;
  /** 岗位状态（1 正常 0 停用） */
  status?: number;
  /** 备注 */
  remark?: string;
}
