import request from "@/utils/request";
import type { PostQueryParams, PostForm, PostItem } from "./types";
import type { PageResult } from "@/api/common";

const POST_BASE_URL = "/api/v1/posts";

const PostAPI = {
  /** 获取岗位分页数据 */
  getPage(queryParams?: PostQueryParams) {
    return request<unknown, PageResult<PostItem>>({
      url: `${POST_BASE_URL}`,
      method: "get",
      params: queryParams,
    });
  },
  /** 获取岗位下拉数据 */
  getOptions() {
    return request<unknown, { value: string; label: string }[]>({
      url: `${POST_BASE_URL}/options`,
      method: "get",
    });
  },
  /** 获取岗位表单数据 */
  getFormData(id: string) {
    return request<unknown, PostForm>({
      url: `${POST_BASE_URL}/${id}/form`,
      method: "get",
    });
  },
  /** 新增岗位 */
  create(data: PostForm) {
    return request({ url: `${POST_BASE_URL}`, method: "post", data });
  },
  /** 修改岗位 */
  update(id: string, data: PostForm) {
    return request({ url: `${POST_BASE_URL}/${id}`, method: "put", data });
  },
  /** 删除岗位（支持逗号分隔的批量 ID） */
  deleteByIds(ids: string) {
    return request({ url: `${POST_BASE_URL}/${ids}`, method: "delete" });
  },
};

export default PostAPI;

// 重导出类型
export * from "./types";
