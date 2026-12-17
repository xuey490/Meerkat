/** 批量管理：目标系统类型 */
export type BatchOS = "linux" | "windows";

/** 批量管理：脚本类型 */
export type BatchScriptType = "shell" | "python";

/** 批量管理：可选目标机器 */
export interface BatchAgent {
  id: string;
  hostname: string;
  currentIp: string;
  os: string;
  onlineState: string;
}

/** 批量上传：单文件上传结果 */
export interface BatchUploadItem {
  id: number;
  taskId: number;
  agentId: string;
  hostname: string;
  os: BatchOS;
  /** 执行通道：ssh / agent */
  channel: string;
  fileName: string;
  remotePath: string;
  size: number;
  /** 结果：success / failed */
  status: string;
  error: string;
  durationMs: number;
  createdAt: string;
}

/** 批量上传：任务记录 */
export interface BatchUploadTask {
  id: number;
  operator: string;
  os: BatchOS;
  targetDir: string;
  files: string[];
  fileCount: number;
  totalBytes: number;
  concurrency: number;
  total: number;
  successCount: number;
  failedCount: number;
  /** 任务状态：running / success / partial / failed */
  status: string;
  startedAt: string;
  finishedAt: string | null;
  durationMs: number;
  items?: BatchUploadItem[];
}

/** 批量执行：单机执行结果 */
export interface BatchExecItem {
  id: number;
  taskId: number;
  agentId: string;
  hostname: string;
  os: BatchOS;
  /** 执行通道：ssh / agent */
  channel: string;
  /** 结果：success / failed / timeout */
  status: string;
  exitCode: number;
  output: string;
  error: string;
  durationMs: number;
  createdAt: string;
}

/** 批量执行：任务记录 */
export interface BatchExecTask {
  id: number;
  operator: string;
  os: BatchOS;
  scriptType: BatchScriptType;
  script: string;
  timeoutSeconds: number;
  concurrency: number;
  total: number;
  successCount: number;
  failedCount: number;
  /** 任务状态：running / success / partial / failed */
  status: string;
  startedAt: string;
  finishedAt: string | null;
  durationMs: number;
  items?: BatchExecItem[];
}

/** 批量执行请求体 */
export interface BatchExecPayload {
  agentIds: string[];
  scriptType: BatchScriptType;
  script: string;
  timeoutSeconds: number;
  concurrency: number;
}

/** 上传/执行记录列表查询参数 */
export interface BatchRecordQuery {
  pageNum?: number;
  pageSize?: number;
  os?: string;
  status?: string;
  keyword?: string;
}
