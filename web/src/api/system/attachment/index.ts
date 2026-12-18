import request from "@/utils/request";
import type { PageResult } from "@/api/common";
import type {
  AttachmentForm,
  AttachmentItem,
  AttachmentQueryParams,
  CategoryForm,
  CategoryItem,
} from "./types";

const CATEGORY_BASE_URL = "/api/v1/attachment-categories";
const ATTACHMENT_BASE_URL = "/api/v1/attachments";

const AttachmentAPI = {
  /** 获取附件分类树 */
  getCategoryTree() {
    return request<unknown, CategoryItem[]>({
      url: `${CATEGORY_BASE_URL}`,
      method: "get",
    });
  },

  /** 新增附件分类 */
  createCategory(data: CategoryForm) {
    return request({
      url: `${CATEGORY_BASE_URL}`,
      method: "post",
      data,
    });
  },

  /** 修改附件分类 */
  updateCategory(id: string, data: CategoryForm) {
    return request({
      url: `${CATEGORY_BASE_URL}/${id}`,
      method: "put",
      data,
    });
  },

  /** 删除附件分类 */
  deleteCategory(id: string) {
    return request({
      url: `${CATEGORY_BASE_URL}/${id}`,
      method: "delete",
    });
  },

  /** 获取附件分页数据 */
  getPage(queryParams?: AttachmentQueryParams) {
    return request<unknown, PageResult<AttachmentItem>>({
      url: `${ATTACHMENT_BASE_URL}`,
      method: "get",
      params: queryParams,
    });
  },

  /** 上传附件到指定分类 */
  upload(file: File, categoryId?: string) {
    const formData = new FormData();
    formData.append("file", file);
    if (categoryId) {
      formData.append("categoryId", categoryId);
    }
    return request<unknown, AttachmentItem>({
      url: `${ATTACHMENT_BASE_URL}`,
      method: "post",
      data: formData,
      headers: { "Content-Type": "multipart/form-data" },
    });
  },

  /** 修改附件（重命名 / 调整分类 / 备注） */
  update(id: string, data: AttachmentForm) {
    return request({
      url: `${ATTACHMENT_BASE_URL}/${id}`,
      method: "put",
      data,
    });
  },

  /** 删除附件 */
  deleteById(id: string) {
    return request({
      url: `${ATTACHMENT_BASE_URL}/${id}`,
      method: "delete",
    });
  },
};

export default AttachmentAPI;

// 重导出类型
export * from "./types";
