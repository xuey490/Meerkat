package v1

import (
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/company/monitor-webserver/internal/batch"
	"github.com/company/monitor-webserver/internal/util"
)

// BatchAPI 是批量管理（批量上传文件 / 批量执行脚本 / 上传与执行记录）的 HTTP 控制器。
//
// 路由按目标系统拆分为 /monitor/batch/linux/* 与 /monitor/batch/windows/*：
// 两类系统的路径规范化、目录创建与脚本包装完全不同，由 internal/batch 内各自实现，
// 控制器只负责把请求交给对应系统的入口，避免「传错 OS」造成误执行。
type BatchAPI struct {
	// batch 批量管理服务。
	batch *batch.Service
}

// NewBatchAPI 创建批量管理控制器。
//
// 参数 Parameters:
//   - service (*batch.Service): 批量管理服务。
//
// 返回 Returns:
//   - api (*BatchAPI): 控制器。
func NewBatchAPI(service *batch.Service) *BatchAPI { return &BatchAPI{batch: service} }

// Register 注册批量管理路由（全部挂在已登录组，并按权限标识鉴权）。
//
// 参数 Parameters:
//   - group (*gin.RouterGroup): 已挂载登录鉴权中间件的路由组。
//   - guard (Guard): 按权限标识生成中间件。
func (h *BatchAPI) Register(group *gin.RouterGroup, guard Guard) {
	view := guard("monitor:batch:view")
	upload := guard("monitor:batch:upload")
	exec := guard("monitor:batch:exec")
	del := guard("monitor:batch:delete")

	group.GET("/monitor/batch/agents", view, h.Agents)
	// 批量上传：Linux / Windows 分开。
	group.POST("/monitor/batch/linux/upload", upload, h.UploadLinux)
	group.POST("/monitor/batch/windows/upload", upload, h.UploadWindows)
	// 批量执行：Linux / Windows 分开。
	group.POST("/monitor/batch/linux/exec", exec, h.ExecLinux)
	group.POST("/monitor/batch/windows/exec", exec, h.ExecWindows)
	// 上传记录。
	group.GET("/monitor/batch/uploads", view, h.ListUploads)
	group.GET("/monitor/batch/uploads/:id", view, h.UploadDetail)
	group.DELETE("/monitor/batch/uploads/:ids", del, h.DeleteUploads)
	// 执行记录。
	group.GET("/monitor/batch/executions", view, h.ListExecutions)
	group.GET("/monitor/batch/executions/:id", view, h.ExecDetail)
	group.DELETE("/monitor/batch/executions/:ids", del, h.DeleteExecutions)
}

// Agents 处理 GET /api/v1/monitor/batch/agents：按系统筛选可选目标机器。
func (h *BatchAPI) Agents(c *gin.Context) {
	list, err := h.batch.ListAgents(c.Query("os"))
	if err != nil {
		Fail(c, err, "查询服务器列表失败")
		return
	}
	OK(c, gin.H{"list": list, "total": len(list)})
}

// UploadLinux 处理 POST /api/v1/monitor/batch/linux/upload：批量上传文件到 Linux 主机。
func (h *BatchAPI) UploadLinux(c *gin.Context) { h.handleUpload(c, batch.OSLinux) }

// UploadWindows 处理 POST /api/v1/monitor/batch/windows/upload：批量上传文件到 Windows 主机。
func (h *BatchAPI) UploadWindows(c *gin.Context) { h.handleUpload(c, batch.OSWindows) }

// handleUpload 解析 multipart 表单并执行批量上传。
//
// 表单字段：agentIds（可多个或逗号分隔）、targetDir、concurrency、files（可多个）。
func (h *BatchAPI) handleUpload(c *gin.Context, osType string) {
	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		BadRequest(c, "解析上传表单失败: "+err.Error())
		return
	}
	form := c.Request.MultipartForm
	if form == nil {
		BadRequest(c, "上传表单不能为空")
		return
	}
	defer func() { _ = form.RemoveAll() }()

	headers := form.File["files"]
	if len(headers) == 0 {
		headers = form.File["file"]
	}
	if len(headers) == 0 {
		BadRequest(c, "请至少选择一个上传文件")
		return
	}
	files := make([]batch.UploadFile, 0, len(headers))
	var totalBytes int64
	for _, header := range headers {
		if header.Size > batch.MaxUploadFileBytes {
			BadRequest(c, fmt.Sprintf("文件 %s 超过单文件上限（%d MB）", header.Filename, batch.MaxUploadFileBytes>>20))
			return
		}
		reader, err := header.Open()
		if err != nil {
			BadRequest(c, "读取上传文件失败: "+err.Error())
			return
		}
		data, err := io.ReadAll(io.LimitReader(reader, batch.MaxUploadFileBytes+1))
		_ = reader.Close()
		if err != nil {
			BadRequest(c, "读取上传文件失败: "+err.Error())
			return
		}
		if int64(len(data)) > batch.MaxUploadFileBytes {
			BadRequest(c, fmt.Sprintf("文件 %s 超过单文件上限（%d MB）", header.Filename, batch.MaxUploadFileBytes>>20))
			return
		}
		totalBytes += int64(len(data))
		if totalBytes > batch.MaxUploadTotalBytes {
			BadRequest(c, fmt.Sprintf("上传文件总大小超过上限（%d MB）", batch.MaxUploadTotalBytes>>20))
			return
		}
		files = append(files, batch.UploadFile{Name: header.Filename, Data: data})
	}

	task, err := h.batch.Upload(batch.UploadRequest{
		OS:          osType,
		AgentIDs:    collectFormValues(form.Value["agentIds"]),
		TargetDir:   firstFormValue(form.Value["targetDir"]),
		Concurrency: util.AtoiSafe(firstFormValue(form.Value["concurrency"]), batch.DefaultConcurrency),
		Files:       files,
		Operator:    operatorName(c),
	})
	if err != nil {
		slog.Error("批量上传失败", "os", osType, "operator", operatorName(c), "err", err)
		Fail(c, err, "批量上传失败")
		return
	}
	slog.Info("批量上传完成", "task_id", task.ID, "os", osType, "operator", task.Operator,
		"targets", task.Total, "success", task.SuccessCount, "failed", task.FailedCount)
	OK(c, task)
}

// ExecLinux 处理 POST /api/v1/monitor/batch/linux/exec：在 Linux 主机批量执行脚本。
func (h *BatchAPI) ExecLinux(c *gin.Context) { h.handleExec(c, batch.OSLinux) }

// ExecWindows 处理 POST /api/v1/monitor/batch/windows/exec：在 Windows 主机批量执行脚本。
func (h *BatchAPI) ExecWindows(c *gin.Context) { h.handleExec(c, batch.OSWindows) }

// handleExec 解析 JSON 请求体并执行批量脚本。
func (h *BatchAPI) handleExec(c *gin.Context, osType string) {
	var body struct {
		AgentIDs       []string `json:"agentIds"`
		ScriptType     string   `json:"scriptType"`
		Script         string   `json:"script"`
		TimeoutSeconds int      `json:"timeoutSeconds"`
		Concurrency    int      `json:"concurrency"`
	}
	if !BindJSON(c, &body) {
		return
	}
	task, err := h.batch.Exec(batch.ExecRequest{
		OS:             osType,
		AgentIDs:       body.AgentIDs,
		ScriptType:     body.ScriptType,
		Script:         body.Script,
		TimeoutSeconds: body.TimeoutSeconds,
		Concurrency:    body.Concurrency,
		Operator:       operatorName(c),
	})
	if err != nil {
		slog.Error("批量执行失败", "os", osType, "operator", operatorName(c), "err", err)
		Fail(c, err, "批量执行失败")
		return
	}
	slog.Info("批量执行完成", "task_id", task.ID, "os", osType, "operator", task.Operator,
		"targets", task.Total, "success", task.SuccessCount, "failed", task.FailedCount)
	OK(c, task)
}

// ListUploads 处理 GET /api/v1/monitor/batch/uploads：上传记录分页列表。
func (h *BatchAPI) ListUploads(c *gin.Context) {
	rows, total, err := h.batch.ListUploads(h.recordQuery(c))
	if err != nil {
		Fail(c, err, "查询上传记录失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": total})
}

// UploadDetail 处理 GET /api/v1/monitor/batch/uploads/:id：上传记录详情（含明细）。
func (h *BatchAPI) UploadDetail(c *gin.Context) {
	id, ok := parseBatchID(c)
	if !ok {
		return
	}
	task, err := h.batch.GetUpload(id)
	if err != nil {
		Fail(c, err, "查询上传记录详情失败")
		return
	}
	OK(c, task)
}

// DeleteUploads 处理 DELETE /api/v1/monitor/batch/uploads/:ids：批量删除上传记录。
func (h *BatchAPI) DeleteUploads(c *gin.Context) {
	ids := uintIDs(util.ParseIDList(c.Param("ids")))
	if len(ids) == 0 {
		BadRequest(c, "上传记录 ID 无效")
		return
	}
	removed, err := h.batch.DeleteUploads(ids)
	if err != nil {
		Fail(c, err, "删除上传记录失败")
		return
	}
	OK(c, gin.H{"removed": removed})
}

// ListExecutions 处理 GET /api/v1/monitor/batch/executions：执行记录分页列表。
func (h *BatchAPI) ListExecutions(c *gin.Context) {
	rows, total, err := h.batch.ListExecutions(h.recordQuery(c))
	if err != nil {
		Fail(c, err, "查询执行记录失败")
		return
	}
	OK(c, gin.H{"list": rows, "total": total})
}

// ExecDetail 处理 GET /api/v1/monitor/batch/executions/:id：执行记录详情（含明细）。
func (h *BatchAPI) ExecDetail(c *gin.Context) {
	id, ok := parseBatchID(c)
	if !ok {
		return
	}
	task, err := h.batch.GetExecution(id)
	if err != nil {
		Fail(c, err, "查询执行记录详情失败")
		return
	}
	OK(c, task)
}

// DeleteExecutions 处理 DELETE /api/v1/monitor/batch/executions/:ids：批量删除执行记录。
func (h *BatchAPI) DeleteExecutions(c *gin.Context) {
	ids := uintIDs(util.ParseIDList(c.Param("ids")))
	if len(ids) == 0 {
		BadRequest(c, "执行记录 ID 无效")
		return
	}
	removed, err := h.batch.DeleteExecutions(ids)
	if err != nil {
		Fail(c, err, "删除执行记录失败")
		return
	}
	OK(c, gin.H{"removed": removed})
}

// recordQuery 从查询参数构造记录列表查询条件。
func (h *BatchAPI) recordQuery(c *gin.Context) batch.RecordQuery {
	page, size := PageParams(c)
	return batch.RecordQuery{
		OS:      c.Query("os"),
		Status:  c.Query("status"),
		Keyword: c.Query("keyword"),
		Page:    page,
		Size:    size,
	}
}

// parseBatchID 解析路径上的记录主键；非法时写出 400 并返回 false。
func parseBatchID(c *gin.Context) (uint, bool) {
	value, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || value == 0 {
		BadRequest(c, "记录 ID 无效")
		return 0, false
	}
	return uint(value), true
}

// collectFormValues 展开表单多值字段：兼容多个同名值与逗号分隔两种提交方式。
func collectFormValues(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if item := strings.TrimSpace(part); item != "" {
				result = append(result, item)
			}
		}
	}
	return result
}

// firstFormValue 返回表单字段的第一个值；缺失时返回空串。
func firstFormValue(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
