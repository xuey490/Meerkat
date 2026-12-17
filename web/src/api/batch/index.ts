import request from "@/utils/request";
import type { PageResult } from "@/api/common";
import type {
  BatchAgent,
  BatchExecPayload,
  BatchExecTask,
  BatchOS,
  BatchRecordQuery,
  BatchUploadTask,
} from "./types";

const BASE_URL = "/api/v1/monitor/batch";

/**
 * 批量管理接口。
 *
 * 上传与执行按系统拆成独立端点（/{os}/upload、/{os}/exec），
 * 由服务端按 Linux / Windows 各自的路径与 Shell 规则处理。
 */
const BatchAPI = {
  /** 查询指定系统的可选目标机器 */
  listAgents(os: BatchOS) {
    return request<unknown, { list: BatchAgent[]; total: number }>({
      url: `${BASE_URL}/agents`,
      method: "get",
      params: { os },
    });
  },

  /** 批量上传文件到指定系统的主机（multipart 表单，耗时操作不设超时） */
  upload(os: BatchOS, formData: FormData) {
    return request<unknown, BatchUploadTask>({
      url: `${BASE_URL}/${os}/upload`,
      method: "post",
      data: formData,
      headers: { "Content-Type": "multipart/form-data" },
      timeout: 0,
    });
  },

  /** 批量在指定系统的主机上执行脚本（耗时操作不设超时） */
  exec(os: BatchOS, data: BatchExecPayload) {
    return request<unknown, BatchExecTask>({
      url: `${BASE_URL}/${os}/exec`,
      method: "post",
      data,
      timeout: 0,
    });
  },

  /** 上传记录分页列表 */
  listUploads(params?: BatchRecordQuery) {
    return request<unknown, PageResult<BatchUploadTask>>({
      url: `${BASE_URL}/uploads`,
      method: "get",
      params,
    });
  },

  /** 上传记录详情（含逐文件明细） */
  getUpload(id: number) {
    return request<unknown, BatchUploadTask>({
      url: `${BASE_URL}/uploads/${id}`,
      method: "get",
    });
  },

  /** 批量删除上传记录 */
  deleteUploads(ids: number[]) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/uploads/${ids.join(",")}`,
      method: "delete",
    });
  },

  /** 执行记录分页列表 */
  listExecutions(params?: BatchRecordQuery) {
    return request<unknown, PageResult<BatchExecTask>>({
      url: `${BASE_URL}/executions`,
      method: "get",
      params,
    });
  },

  /** 执行记录详情（含逐机明细与输出） */
  getExecution(id: number) {
    return request<unknown, BatchExecTask>({
      url: `${BASE_URL}/executions/${id}`,
      method: "get",
    });
  },

  /** 批量删除执行记录 */
  deleteExecutions(ids: number[]) {
    return request<unknown, { removed: number }>({
      url: `${BASE_URL}/executions/${ids.join(",")}`,
      method: "delete",
    });
  },
};

export default BatchAPI;
export * from "./types";
