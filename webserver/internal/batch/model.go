// Package batch 提供批量运维能力：批量上传文件、批量执行 Shell/Python 脚本，
// 并保留上传记录与执行记录。
//
// 设计要点：
//   - Linux 与 Windows 完全分开：各自有独立的 API 路由（/batch/linux/*、/batch/windows/*）、
//     路径规范化、目录创建命令与脚本执行包装（见 linux_upload.go / windows_upload.go /
//     linux_exec.go / windows_exec.go）；
//   - 传输与执行通道统一走 remote.Service 的路由策略：存在启用中的 SSH 配置走 SSH，
//     否则经 Collector 控制通道在 Agent 本机执行（exec/fs）；
//   - 多线程：按任务配置的并发度用 worker pool 同时处理多台目标机；
//   - 记录：任务表保存整体信息与汇总，明细表保存每台机器（上传为每个文件）的结果。
package batch

import "time"

// 操作系统标识（与 agents.os 的取值对齐，统一小写）。
const (
	// OSLinux Linux 系统。
	OSLinux = "linux"
	// OSWindows Windows 系统。
	OSWindows = "windows"
)

// 任务状态。
const (
	// StatusRunning 执行中。
	StatusRunning = "running"
	// StatusSuccess 全部成功。
	StatusSuccess = "success"
	// StatusPartial 部分成功。
	StatusPartial = "partial"
	// StatusFailed 全部失败。
	StatusFailed = "failed"
)

// 单项结果状态。
const (
	// ItemSuccess 成功。
	ItemSuccess = "success"
	// ItemFailed 失败。
	ItemFailed = "failed"
	// ItemTimeout 执行超时。
	ItemTimeout = "timeout"
)

// 执行通道。
const (
	// ChannelSSH 经 SSH 执行。
	ChannelSSH = "ssh"
	// ChannelAgent 经 Agent 本机控制通道执行（本机 exec/fs）。
	ChannelAgent = "agent"
)

// 脚本类型。
const (
	// ScriptShell Shell 脚本：Linux 为 sh/bash，Windows 为 PowerShell。
	ScriptShell = "shell"
	// ScriptPython Python 脚本。
	ScriptPython = "python"
)

// UploadTask 对应 batch_upload_tasks 表：一次批量上传任务。
//
// Total 是目标机器数；SuccessCount / FailedCount 按机器统计（一台机器的全部文件
// 都成功才算该机器成功）；细粒度的每个文件结果见 UploadItem。
type UploadTask struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// Operator 操作人账号。
	Operator string `gorm:"column:operator;size:128;index" json:"operator"`
	// OS 目标系统：linux / windows。
	OS string `gorm:"column:os;size:16;index" json:"os"`
	// TargetDir 目标目录（已按系统规范化）。
	TargetDir string `gorm:"column:target_dir;size:512" json:"targetDir"`
	// FilesJSON 文件名列表的 JSON 文本（仅内部存储）。
	FilesJSON string `gorm:"column:files_json;type:text" json:"-"`
	// Files 文件名列表（响应时由 FilesJSON 解析）。
	Files []string `gorm:"-" json:"files"`
	// FileCount 文件数量。
	FileCount int `gorm:"column:file_count;default:0" json:"fileCount"`
	// TotalBytes 文件总字节数。
	TotalBytes int64 `gorm:"column:total_bytes;default:0" json:"totalBytes"`
	// Concurrency 并发度。
	Concurrency int `gorm:"column:concurrency;default:1" json:"concurrency"`
	// Total 目标机器数。
	Total int `gorm:"column:total;default:0" json:"total"`
	// SuccessCount 成功机器数。
	SuccessCount int `gorm:"column:success_count;default:0" json:"successCount"`
	// FailedCount 失败机器数。
	FailedCount int `gorm:"column:failed_count;default:0" json:"failedCount"`
	// Status 任务状态：running / success / partial / failed。
	Status string `gorm:"column:status;size:16;index" json:"status"`
	// StartedAt 开始时间。
	StartedAt time.Time `gorm:"column:started_at;index" json:"startedAt"`
	// FinishedAt 结束时间。
	FinishedAt *time.Time `gorm:"column:finished_at" json:"finishedAt"`
	// DurationMs 总耗时（毫秒）。
	DurationMs int64 `gorm:"column:duration_ms;default:0" json:"durationMs"`
	// Items 明细（仅详情接口返回）。
	Items []UploadItem `gorm:"-" json:"items,omitempty"`
}

// TableName 返回 batch_upload_tasks 表名。
func (UploadTask) TableName() string { return "batch_upload_tasks" }

// UploadItem 对应 batch_upload_items 表：某台机器上某个文件的上传结果。
type UploadItem struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// TaskID 所属上传任务。
	TaskID uint `gorm:"column:task_id;index" json:"taskId"`
	// AgentID 目标资产主键。
	AgentID string `gorm:"column:agent_id;size:128;index" json:"agentId"`
	// Hostname 目标主机名（快照）。
	Hostname string `gorm:"column:hostname;size:255" json:"hostname"`
	// OS 目标系统。
	OS string `gorm:"column:os;size:16" json:"os"`
	// Channel 执行通道：ssh / agent。
	Channel string `gorm:"column:channel;size:16" json:"channel"`
	// FileName 文件名。
	FileName string `gorm:"column:file_name;size:255" json:"fileName"`
	// RemotePath 远端完整路径。
	RemotePath string `gorm:"column:remote_path;size:1024" json:"remotePath"`
	// Size 文件字节数。
	Size int64 `gorm:"column:size;default:0" json:"size"`
	// Status 结果：success / failed。
	Status string `gorm:"column:status;size:16" json:"status"`
	// Error 失败原因（成功为空）。
	Error string `gorm:"column:error;type:text" json:"error"`
	// DurationMs 该文件耗时（毫秒）。
	DurationMs int64 `gorm:"column:duration_ms;default:0" json:"durationMs"`
	// CreatedAt 记录时间。
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回 batch_upload_items 表名。
func (UploadItem) TableName() string { return "batch_upload_items" }

// ExecTask 对应 batch_exec_tasks 表：一次批量命令执行任务。
type ExecTask struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// Operator 操作人账号。
	Operator string `gorm:"column:operator;size:128;index" json:"operator"`
	// OS 目标系统：linux / windows。
	OS string `gorm:"column:os;size:16;index" json:"os"`
	// ScriptType 脚本类型：shell / python。
	ScriptType string `gorm:"column:script_type;size:16" json:"scriptType"`
	// Script 脚本内容。
	Script string `gorm:"column:script;type:text" json:"script"`
	// TimeoutSeconds 单机执行超时（秒）。
	TimeoutSeconds int `gorm:"column:timeout_seconds;default:60" json:"timeoutSeconds"`
	// Concurrency 并发度。
	Concurrency int `gorm:"column:concurrency;default:1" json:"concurrency"`
	// Total 目标机器数。
	Total int `gorm:"column:total;default:0" json:"total"`
	// SuccessCount 成功机器数。
	SuccessCount int `gorm:"column:success_count;default:0" json:"successCount"`
	// FailedCount 失败机器数。
	FailedCount int `gorm:"column:failed_count;default:0" json:"failedCount"`
	// Status 任务状态：running / success / partial / failed。
	Status string `gorm:"column:status;size:16;index" json:"status"`
	// StartedAt 开始时间。
	StartedAt time.Time `gorm:"column:started_at;index" json:"startedAt"`
	// FinishedAt 结束时间。
	FinishedAt *time.Time `gorm:"column:finished_at" json:"finishedAt"`
	// DurationMs 总耗时（毫秒）。
	DurationMs int64 `gorm:"column:duration_ms;default:0" json:"durationMs"`
	// Items 明细（仅详情接口返回）。
	Items []ExecItem `gorm:"-" json:"items,omitempty"`
}

// TableName 返回 batch_exec_tasks 表名。
func (ExecTask) TableName() string { return "batch_exec_tasks" }

// ExecItem 对应 batch_exec_items 表：某台机器上的脚本执行结果。
type ExecItem struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// TaskID 所属执行任务。
	TaskID uint `gorm:"column:task_id;index" json:"taskId"`
	// AgentID 目标资产主键。
	AgentID string `gorm:"column:agent_id;size:128;index" json:"agentId"`
	// Hostname 目标主机名（快照）。
	Hostname string `gorm:"column:hostname;size:255" json:"hostname"`
	// OS 目标系统。
	OS string `gorm:"column:os;size:16" json:"os"`
	// Channel 执行通道：ssh / agent。
	Channel string `gorm:"column:channel;size:16" json:"channel"`
	// Status 结果：success / failed / timeout。
	Status string `gorm:"column:status;size:16" json:"status"`
	// ExitCode 退出码；未执行或异常为 -1。
	//
	// 不加 default 标签：GORM 会把零值当空值套用默认值，导致成功执行的退出码 0
	// 被写成 -1；未执行的 -1 由代码显式赋值。
	ExitCode int `gorm:"column:exit_code" json:"exitCode"`
	// Output 合并输出（超过上限会截断）。
	Output string `gorm:"column:output;type:text" json:"output"`
	// Error 失败原因（成功为空）。
	Error string `gorm:"column:error;type:text" json:"error"`
	// DurationMs 执行耗时（毫秒）。
	DurationMs int64 `gorm:"column:duration_ms;default:0" json:"durationMs"`
	// CreatedAt 记录时间。
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`
}

// TableName 返回 batch_exec_items 表名。
func (ExecItem) TableName() string { return "batch_exec_items" }

// TargetAgent 是批量任务目标机器的精简信息（同时用于列表接口）。
type TargetAgent struct {
	// ID 资产主键。
	ID string `gorm:"column:id" json:"id"`
	// Hostname 主机名。
	Hostname string `gorm:"column:hostname" json:"hostname"`
	// CurrentIP 当前 IP。
	CurrentIP string `gorm:"column:current_ip" json:"currentIp"`
	// OS 操作系统（原始值）。
	OS string `gorm:"column:os" json:"os"`
	// OnlineState 在线状态。
	OnlineState string `gorm:"column:online_state" json:"onlineState"`
}
