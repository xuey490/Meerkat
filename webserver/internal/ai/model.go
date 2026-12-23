// Package ai 提供大模型服务商管理、助手设置与终端 AI 助手能力。
//
// 服务商模型与协议语义移植自 Motty（https://github.com/t8y2/motty，Apache-2.0）：
// 只有两种 HTTP 协议（anthropic / openai 兼容），各厂商只是 BaseURL 不同的预设；
// API Key 永不落明文，加密后存库（对应 Motty 的 vault 语义）。
package ai

import (
	"time"

	"gorm.io/gorm"
)

// 服务商协议类型（Motty 的 kind 语义；CLI 类服务商在 Web 平台不适用，未引入）。
const (
	KindAnthropic = "anthropic"
	KindOpenAI    = "openai"
)

// Anthropic 专用的鉴权头风格（对应 llm.AuthStyle*）。
const (
	AuthStyleAPIKey = "api_key"
	AuthStyleBearer = "bearer"
)

// OpenAI 兼容端点的请求协议（对应 llm 的 Chat Completions / Responses）。
const (
	APIFormatChat      = "chat"
	APIFormatResponses = "responses"
)

// ValidKind 判断服务商协议类型是否受支持。
func ValidKind(kind string) bool {
	return kind == KindAnthropic || kind == KindOpenAI
}

// ValidAuthStyle 判断鉴权风格是否受支持（仅 Anthropic 有选择；空值为默认）。
func ValidAuthStyle(style string) bool {
	return style == "" || style == AuthStyleAPIKey || style == AuthStyleBearer
}

// ValidAPIFormat 判断请求协议是否受支持（仅 OpenAI 兼容有选择；空值为 chat）。
func ValidAPIFormat(format string) bool {
	return format == "" || format == APIFormatChat || format == APIFormatResponses
}

// Provider 对应 sa_ai_providers 表：一个已配置的大模型服务商。
//
// APIKeyCipher 是加密后的 API Key（json:"-" 永不出后端）；HasKey 只表示「已配置」，
// 语义与 Motty 的 vault HasKey 一致。
type Provider struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// Name 展示名。
	Name string `gorm:"column:name;size:128;not null" json:"name"`
	// Kind 协议类型：anthropic / openai。
	Kind string `gorm:"column:kind;size:32;not null" json:"kind"`
	// BaseURL 服务商 API 基地址。
	BaseURL string `gorm:"column:base_url;size:512;not null;default:''" json:"baseUrl"`
	// ModelsURL 模型列表地址覆盖；空则按 BaseURL 推导。
	ModelsURL string `gorm:"column:models_url;size:512;not null;default:''" json:"modelsUrl"`
	// ProxyURL 出站代理：http/https/socks5/socks5h；空则走环境默认。
	ProxyURL string `gorm:"column:proxy_url;size:512;not null;default:''" json:"proxyUrl"`
	// AuthStyle Anthropic 鉴权头风格；空值 = x-api-key。
	AuthStyle string `gorm:"column:auth_style;size:16;not null;default:''" json:"authStyle"`
	// APIFormat OpenAI 兼容请求协议；空值 = chat。
	APIFormat string `gorm:"column:api_format;size:16;not null;default:''" json:"apiFormat"`
	// APIKeyCipher AES-256-GCM 密文（base64(nonce||ct)），永不下发前端。
	APIKeyCipher string `gorm:"column:api_key_cipher;size:1024;not null;default:''" json:"-"`
	// HasKey 是否已配置 API Key。
	HasKey bool `gorm:"column:has_key;not null;default:false" json:"hasKey"`
	// Enabled 是否启用。
	Enabled bool `gorm:"column:enabled;not null;default:true" json:"enabled"`
	// ModelsRefreshedAt 最近一次模型目录刷新时间。
	ModelsRefreshedAt time.Time `gorm:"column:models_refreshed_at" json:"modelsRefreshedAt"`
	// ModelsInvalidated 连接信息变更后目录待刷新标记。
	ModelsInvalidated bool `gorm:"column:models_invalidated;not null;default:false" json:"modelsInvalidated"`
	// Remark 备注。
	Remark string `gorm:"column:remark;size:500;not null;default:''" json:"remark"`
	// CreatedBy 创建者。
	CreatedBy string `gorm:"column:created_by;size:64;not null;default:''" json:"createdBy"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
	// UpdatedBy 更新者。
	UpdatedBy string `gorm:"column:updated_by;size:64;not null;default:''" json:"updatedBy"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:update_time" json:"updatedAt"`
}

// TableName 返回 sa_ai_providers 表名。
func (Provider) TableName() string { return "sa_ai_providers" }

// Model 对应 sa_ai_models 表：服务商提供的一个模型。
type Model struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// ProviderID 所属服务商。
	ProviderID uint `gorm:"column:provider_id;not null;uniqueIndex:uniq_ai_provider_model" json:"providerId"`
	// Name 模型 ID（服务商 API 里的 model 名）。
	Name string `gorm:"column:name;size:256;not null;uniqueIndex:uniq_ai_provider_model" json:"name"`
	// DisplayName 展示名（服务商未提供时与 Name 相同）。
	DisplayName string `gorm:"column:display_name;size:256;not null;default:''" json:"displayName"`
	// Enabled 是否启用（未启用的模型不出现在助手可选列表）。
	Enabled bool `gorm:"column:enabled;not null;default:true" json:"enabled"`
	// Manual 是否手动添加（true 时目录刷新不会将其冲掉，也可手动删除）。
	Manual bool `gorm:"column:manual;not null;default:false" json:"manual"`
	// ReasoningDisabled 显式关闭该模型的推理输出（对应 Motty reasoning_enabled=-1）。
	ReasoningDisabled bool `gorm:"column:reasoning_disabled;not null;default:false" json:"reasoningDisabled"`
	// ReasoningLevels 推理档位（逗号分隔）；空表示未配置。
	ReasoningLevels string `gorm:"column:reasoning_levels;size:256;not null;default:''" json:"reasoningLevels"`
	// ReasoningDefault 默认推理档位。
	ReasoningDefault string `gorm:"column:reasoning_default;size:64;not null;default:''" json:"reasoningDefault"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:update_time" json:"updatedAt"`
}

// TableName 返回 sa_ai_models 表名。
func (Model) TableName() string { return "sa_ai_models" }

// Setting 对应 sa_ai_settings 表：助手行为设置（key/value，语义同 Motty 的 ai.* 状态键）。
type Setting struct {
	// Key 设置键（ai.default_model 等）。
	Key string `gorm:"column:key;primaryKey;size:64" json:"key"`
	// Value 设置值（字符串存储，数字/布尔由调用方解析）。
	Value string `gorm:"column:value;size:512;not null;default:''" json:"value"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:update_time" json:"updatedAt"`
}

// TableName 返回 sa_ai_settings 表名。
func (Setting) TableName() string { return "sa_ai_settings" }

// ChatMessage 对应 sa_ai_chat_messages 表：终端 AI 助手的对话历史。
type ChatMessage struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// RunID 本次问答运行 ID（一次代理运行的多条消息共享）。
	RunID string `gorm:"column:run_id;size:64;not null;default:'';index" json:"runId"`
	// SessionKind 会话类型：ssh / vnc。
	SessionKind string `gorm:"column:session_kind;size:16;not null;default:''" json:"sessionKind"`
	// SessionKey 会话标识（如 ssh:42 / vnc:7），用于按终端回溯历史。
	SessionKey string `gorm:"column:session_key;size:128;not null;default:'';index" json:"sessionKey"`
	// AgentID 目标资产主键（ssh_sessions.agent_id / rdp_sessions.agent_id），
	// 支持按机器直接检索历史；历史遗留行允许为空（查询侧回表补齐）。
	AgentID string `gorm:"column:agent_id;size:128;not null;default:'';index" json:"agentId"`
	// Role 消息角色：user / assistant / tool。
	Role string `gorm:"column:role;size:16;not null" json:"role"`
	// Content 消息正文。
	Content string `gorm:"column:content;type:text" json:"content"`
	// Meta 附加信息（工具调用、截图引用等），JSON 文本。
	Meta string `gorm:"column:meta;type:text" json:"meta"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
}

// TableName 返回 sa_ai_chat_messages 表名。
func (ChatMessage) TableName() string { return "sa_ai_chat_messages" }

// AnalysisReport 对应 sa_ai_reports 表：一次告警 AI 分析的持久化产物。
//
// 分析结论与对话历史分开存：历史是过程（含追问），报告是结论——告警详情页
// 直接展示最近一次分析，不必翻消息流；同一告警可多次分析，按时间倒序保留。
type AnalysisReport struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// AlertID 告警主键（alerts.id）。
	AlertID uint `gorm:"column:alert_id;not null;index" json:"alertId"`
	// AgentID 主机标识（分析时的告警归属）。
	AgentID string `gorm:"column:agent_id;size:128;not null;default:''" json:"agentId"`
	// MetricKey 指标标识（离线告警可能为空）。
	MetricKey string `gorm:"column:metric_key;size:64;not null;default:''" json:"metricKey"`
	// Severity 分析时的告警级别（warning / critical）。
	Severity string `gorm:"column:severity;size:16;not null;default:''" json:"severity"`
	// Source 分析来源：manual（人工点击）/ auto（告警触发自动分析）。
	Source string `gorm:"column:source;size:16;not null;default:'manual'" json:"source"`
	// Summary 模型输出的分析结论（Markdown 文本）。
	Summary string `gorm:"column:summary;type:text" json:"summary"`
	// Model 生成该报告的模型名。
	Model string `gorm:"column:model;size:256;not null;default:''" json:"model"`
	// TokensIn 输入 token 用量（服务商未上报时为 0）。
	TokensIn int `gorm:"column:tokens_in;not null;default:0" json:"tokensIn"`
	// TokensOut 输出 token 用量（服务商未上报时为 0）。
	TokensOut int `gorm:"column:tokens_out;not null;default:0" json:"tokensOut"`
	// CreatedAt 分析完成时间。
	CreatedAt time.Time `gorm:"column:create_time;index" json:"createdAt"`
}

// TableName 返回 sa_ai_reports 表名。
func (AnalysisReport) TableName() string { return "sa_ai_reports" }

// ValidateProvider 校验服务商表单，返回用户可读的错误信息（空串表示通过）。
// CLI 类校验语义移植自 Motty：anthropic/openai 之外不收；鉴权风格只在 Anthropic
// 上有意义，请求协议只在 OpenAI 兼容上有意义，其余一律清空（与 Motty saveProvider
// 的归一化一致，保证同一取值只有一种写法）。
func ValidateProvider(p *Provider) string {
	switch {
	case p.Name == "":
		return "服务商名称不能为空"
	case !ValidKind(p.Kind):
		return "服务商协议类型不支持"
	case p.BaseURL == "":
		return "Base URL 不能为空"
	case !ValidAuthStyle(p.AuthStyle):
		return "鉴权风格不支持"
	case !ValidAPIFormat(p.APIFormat):
		return "请求协议不支持"
	}
	if p.Kind != KindAnthropic {
		p.AuthStyle = ""
	}
	if p.Kind != KindOpenAI || p.APIFormat == APIFormatChat {
		p.APIFormat = ""
	}
	return ""
}

// AINote 对应 sa_ai_notes 表：平台 AI 笔记库（对齐 Motty note_query/note_edit）。
type AINote struct {
	// ID 主键。
	ID string `gorm:"column:id;primaryKey;size:64" json:"id"`
	// Title 标题。
	Title string `gorm:"column:title;size:255;not null" json:"title"`
	// Body 正文（Markdown 文本）。
	Body string `gorm:"column:body;type:text" json:"body"`
	// Tags 标签列表（JSON 数组文本）。
	Tags string `gorm:"column:tags;type:text" json:"tags"`
	// Folder 所属文件夹（空表示根）。
	Folder string `gorm:"column:folder;size:255;not null;default:'';index" json:"folder"`
	// HostIDs 关联的主机标识列表（JSON 数组文本）。
	HostIDs string `gorm:"column:host_ids;type:text" json:"hostIds"`
	// Version 版本号（乐观锁，每次修改 +1）。
	Version int `gorm:"column:version;not null;default:1" json:"version"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:update_time" json:"updatedAt"`
}

// TableName 返回 sa_ai_notes 表名。
func (AINote) TableName() string { return "sa_ai_notes" }

// AINoteFolder 对应 sa_ai_note_folders 表：笔记文件夹（支持空文件夹）。
type AINoteFolder struct {
	// Name 文件夹名称（主键）。
	Name string `gorm:"column:name;primaryKey;size:255" json:"name"`
	// CreatedAt 创建时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
}

// TableName 返回 sa_ai_note_folders 表名。
func (AINoteFolder) TableName() string { return "sa_ai_note_folders" }

// ensureSchema 供 Service.Migrate 使用：建表（幂等）。
func ensureSchema(db *gorm.DB) error {
	return db.AutoMigrate(
		&Provider{}, &Model{}, &Setting{}, &ChatMessage{}, &Approval{},
		&MCPServer{}, &AnalysisReport{}, &MCPCall{}, &MCPHostGrant{},
		&AINote{}, &AINoteFolder{},
	)
}
