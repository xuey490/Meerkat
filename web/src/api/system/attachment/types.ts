/**
 * Attachment 附件类型定义
 */

import type { BaseQueryParams } from "@/api/common";

/** 附件分类树节点 */
export interface CategoryItem {
  /** 分类ID */
  id: string;
  /** 父分类ID，"0" 表示根分类 */
  parentId: string;
  /** 分类名称 */
  name: string;
  /** 排序 */
  sort: number;
  /** 状态(1:启用;0:禁用) */
  status: number;
  /** 备注 */
  remark?: string;
  /** 创建时间 */
  createTime?: string;
  /** 子分类 */
  children?: CategoryItem[];
}

/** 附件分类表单 */
export interface CategoryForm {
  /** 分类ID（新增时为空） */
  id?: string;
  /** 父分类ID，空或 "0" 表示根分类 */
  parentId?: string;
  /** 分类名称 */
  name?: string;
  /** 排序 */
  sort?: number;
  /** 状态(1:启用;0:禁用) */
  status?: number;
  /** 备注 */
  remark?: string;
}

/** 附件列表项 */
export interface AttachmentItem {
  /** 附件ID */
  id: string;
  /** 所属分类ID */
  categoryId?: string;
  /** 所属分类名称 */
  categoryName?: string;
  /** 原文件名 */
  originName?: string;
  /** 存储对象名 */
  objectName?: string;
  /** 资源类型 */
  mimeType?: string;
  /** 文件后缀 */
  suffix?: string;
  /** 字节数 */
  sizeByte?: number;
  /** 可读大小 */
  sizeInfo?: string;
  /** 访问地址 */
  url?: string;
  /** 相对存储路径 */
  storagePath?: string;
  /** 备注 */
  remark?: string;
  /** 上传时间 */
  createTime?: string;
  /** 是否图片 */
  isImage?: boolean;
}

/** 附件分页查询参数 */
export interface AttachmentQueryParams extends BaseQueryParams {
  /** 分类ID */
  categoryId?: string;
  /** 文件名 / 备注关键字 */
  keywords?: string;
}

/** 附件修改表单 */
export interface AttachmentForm {
  /** 附件ID */
  id?: string;
  /** 文件名 */
  originName?: string;
  /** 所属分类ID */
  categoryId?: string;
  /** 备注 */
  remark?: string;
}
