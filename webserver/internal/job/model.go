// Package job 提供计划任务调度与管理能力。
package job

import "time"

// Job 对应 sa_job 表：定时任务配置。
type Job struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// Name 任务名称。
	Name string `gorm:"column:job_name;size:64;not null" json:"name"`
	// Group 任务组名。
	Group string `gorm:"column:job_group;size:64;not null;default:'DEFAULT'" json:"group"`
	// InvokeTarget 调用目标字符串（如 cleanInfluxDB、cleanLoginLog 等）。
	InvokeTarget string `gorm:"column:invoke_target;size:500;not null" json:"invokeTarget"`
	// CronExpression cron 执行表达式。
	CronExpression string `gorm:"column:cron_expression;size:255" json:"cronExpression"`
	// MisfirePolicy 计划执行错误策略（1立即执行 2执行一次 3放弃执行）。
	MisfirePolicy string `gorm:"column:misfire_policy;size:20;default:'3'" json:"misfirePolicy"`
	// Concurrent 是否并发执行（0允许 1禁止）。
	Concurrent string `gorm:"column:concurrent;size:1;default:'1'" json:"concurrent"`
	// Status 状态（0正常 1停用）。
	Status string `gorm:"column:status;size:1;not null;default:'0'" json:"status"`
	// Remark 备注。
	Remark string `gorm:"column:remark;size:500" json:"remark"`
	// AgentPrompt AI 任务的提示词（invoke_target = aiAgentTask 时必填）。
	AgentPrompt string `gorm:"column:agent_prompt;type:text" json:"agentPrompt"`
	// AgentMaxSteps AI 任务最大工具调用步数（0 按助手设置）。
	AgentMaxSteps int `gorm:"column:agent_max_steps;not null;default:12" json:"agentMaxSteps"`
	// AgentTimeoutSeconds AI 任务总超时（秒）；0 按 600 秒处理。
	AgentTimeoutSeconds int `gorm:"column:agent_timeout_seconds;not null;default:600" json:"agentTimeoutSeconds"`
	// FailCount 连续失败次数（成功即清零；连续 3 次自动停用任务）。
	FailCount int `gorm:"column:fail_count;not null;default:0" json:"failCount"`
	// LastReport 最近一次运行的报告相对路径（view/download 端点的 name 参数）。
	LastReport string `gorm:"column:last_report;size:512;not null;default:''" json:"lastReport"`
	// LastStatus 最近一次运行状态：success / failed / 空串（从未运行）。
	LastStatus string `gorm:"column:last_status;size:16;not null;default:''" json:"lastStatus"`
	// LastRunAt 最近一次运行时间。
	LastRunAt *time.Time `gorm:"column:last_run_at" json:"lastRunAt"`
	// SkippedTools 最近一次运行因无人值守被拒绝的工具名（顿号分隔）。
	SkippedTools string `gorm:"column:skipped_tools;size:512;not null;default:''" json:"skippedTools"`
	// DelFlag 删除标志（0正常 1删除）。
	DelFlag string `gorm:"column:del_flag;size:1;not null;default:'0'" json:"delFlag"`
	// CreatedBy 创建者。
	CreatedBy string `gorm:"column:create_by;size:64;not null;default:''" json:"createdBy"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
	// UpdatedBy 更新者。
	UpdatedBy string `gorm:"column:update_by;size:64;not null;default:''" json:"updatedBy"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:update_time" json:"updatedAt"`
}

// TableName 返回 sa_job 表名。
func (Job) TableName() string { return "sa_job" }

// sa_job_log 两个文本列的字符宽度，与下方 gorm size 标签保持一致。
// PostgreSQL 对超长值报 22001（value too long），写入前要按此限长，否则整条日志会丢。
const (
	// jobLogMessageMaxRunes job_message 的最大字符数。
	jobLogMessageMaxRunes = 500
	// jobLogExceptionMaxRunes exception_info 的最大字符数。
	jobLogExceptionMaxRunes = 2000
)

// JobLog 对应 sa_job_log 表：任务执行日志。
type JobLog struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// Name 任务名称。
	Name string `gorm:"column:job_name;size:64;not null" json:"name"`
	// Group 任务组名。
	Group string `gorm:"column:job_group;size:64;not null" json:"group"`
	// InvokeTarget 调用目标字符串。
	InvokeTarget string `gorm:"column:invoke_target;size:500;not null" json:"invokeTarget"`
	// JobMessage 日志信息。
	JobMessage string `gorm:"column:job_message;size:500" json:"jobMessage"`
	// Status 执行状态（0正常 1失败）。
	Status string `gorm:"column:status;size:1;not null;default:'0'" json:"status"`
	// ExceptionInfo 异常信息。
	ExceptionInfo string `gorm:"column:exception_info;size:2000" json:"exceptionInfo"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
}

// TableName 返回 sa_job_log 表名。
func (JobLog) TableName() string { return "sa_job_log" }
