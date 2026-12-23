package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/internal/change"
	"github.com/company/monitor-webserver/internal/remote"
)

// ErrKeyUnavailable 表示凭据加密密钥未配置（remote.secret_key / WEBSERVER_SECRET_KEY）。
var ErrKeyUnavailable = remote.ErrSecretUnavailable

// ErrNotFound 表示目标服务商或模型不存在。
var ErrNotFound = errors.New("ai: 目标不存在")

// Service 提供大模型服务商管理、模型目录、助手设置与对话历史能力。
type Service struct {
	// db 权限库（sa_ai_* 表建在这里：服务商配置属于平台级配置数据）。
	db *gorm.DB
	// key API Key 加密密钥（SHA-256 派生，与 remote 凭据加密同源）；nil 表示未配置。
	key []byte

	// mu 保护 chat 装配与运行表。
	mu sync.Mutex
	// chat 终端 AI 助手编排器；WireChat 之后可用。
	chat *chatOrchestrator
	// alertContext 告警分析上下文加载回调；WireAlertAnalysis 之后可用（告警分析）。
	alertContext func(alertID uint) (AlertAnalysisContext, error)
	// mcpClient 外部 MCP 服务连接管理器；WireChat 时创建并绑定共享注册表。
	mcpClient *MCPClientManager
	// externalTools 外部 MCP 工具的共享注册表（无人值守任务与终端会话按需合并）。
	externalTools *tools.Registry
	// platformTools 平台级工具的共享注册表（无人值守任务用，WireChat 时创建）。
	platformTools *tools.Registry
	// changeHistory 变更历史查询（change_history 工具；WireChange 注入）。
	changeHistory func(agentID, kind, object string, since time.Time, limit int) ([]change.ChangeEvent, error)
	// changeDiff 变更详情查询（change_diff 工具；WireChange 注入）。
	changeDiff func(agentID, changeID string) (change.Detail, error)
	// reportsDir 报告归档目录覆盖；空值用默认 data/reports（相对 webserver 工作目录）。
	reportsDir string
	// chatDataDirs 平台数据目录集合（L3 护栏面板自保护用；WireChat 注入）。
	chatDataDirs []string
	// eventDeps 事件响应工具的平台依赖（事件自主处置 Runner 用；WireEventRunner 注入）。
	eventDeps EventRunnerDeps
	// mcpServer 对外 MCP Server 门面（仅令牌变化才重建实例）。
	mcpServer mcpFacade
	// mcpApprovalMu 保护对外 MCP 待审批等待表。
	mcpApprovalMu sync.Mutex
	// mcpApprovals 对外 MCP 审批等待表：approval id -> 决定结果通道。
	mcpApprovals map[string]chan bool
	// mcpLevelMu 保护对外 MCP 访问级别的在途调用上下文。
	mcpLevelMu sync.Mutex
	// mcpLevelCtx 当前访问级别周期上下文；级别降低时取消并重建，中断在途调用。
	mcpLevelCtx context.Context
	// mcpLevelCancel 取消当前级别周期上下文的函数。
	mcpLevelCancel context.CancelFunc
	// mcpToolMu 保护对外 MCP 作业、保留输出与传输管理器状态。
	mcpToolMu sync.Mutex
	// mcpJobs MCP 后台命令作业表：job_id -> 作业。
	mcpJobs map[string]*mcpJob
	// mcpOutputs MCP 保留输出表：output_id -> 输出。
	mcpOutputs map[string]*mcpOutput
	// mcpTransfers MCP 文件传输任务表：transfer_id -> 传输。
	mcpTransfers map[string]*mcpTransfer
}

// New 创建 AI 服务。
//
// 参数 Parameters:
//   - db (*gorm.DB): 权限库连接。
//   - secretText (string): 凭据加密密钥文本；空串时 API Key 读写不可用（与 remote 一致）。
func New(db *gorm.DB, secretText string) *Service {
	s := &Service{
		db:           db,
		mcpJobs:      map[string]*mcpJob{},
		mcpOutputs:   map[string]*mcpOutput{},
		mcpTransfers: map[string]*mcpTransfer{},
	}
	if strings.TrimSpace(secretText) != "" {
		s.key = remote.DeriveKey(secretText)
	}
	return s
}

// Migrate 创建 AI 相关表（幂等）。
func (s *Service) Migrate() error {
	return ensureSchema(s.db)
}

// ---------------------------------------------------------------------------
// 服务商 CRUD
// ---------------------------------------------------------------------------

// ListProviders 返回全部服务商（按名称排序），不含密钥明文。
func (s *Service) ListProviders() ([]Provider, error) {
	var rows []Provider
	err := s.db.Order("name ASC, id ASC").Find(&rows).Error
	return rows, err
}

// GetProvider 按 ID 返回服务商。
func (s *Service) GetProvider(id uint) (*Provider, error) {
	var row Provider
	if err := s.db.First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

// CreateProvider 新建服务商；apiKey 非空时一并加密保存。
// 保存后异步拉取模型目录（语义同 Motty 保存服务商后的 aiAutoFetchModels）。
func (s *Service) CreateProvider(p *Provider, apiKey, operator string) error {
	if err := s.saveKey(p, apiKey); err != nil {
		return err
	}
	p.CreatedBy = operator
	p.UpdatedBy = operator
	if err := s.db.Create(p).Error; err != nil {
		return err
	}
	if apiKey != "" && p.Enabled {
		s.triggerAutoRefresh(p.ID)
	}
	return nil
}

// UpdateProvider 更新服务商连接信息；apiKey 非空时替换密钥。
// 连接信息变化会使模型目录失效（语义同 Motty 的 UpdateProviderConnection），
// 并触发一次后台目录刷新。
func (s *Service) UpdateProvider(id uint, form *Provider, apiKey, operator string) error {
	current, err := s.GetProvider(id)
	if err != nil {
		return err
	}
	if err := s.saveKey(form, apiKey); err != nil {
		return err
	}
	connectionChanged := current.BaseURL != form.BaseURL ||
		current.ModelsURL != form.ModelsURL ||
		current.ProxyURL != form.ProxyURL ||
		current.AuthStyle != form.AuthStyle ||
		current.APIFormat != form.APIFormat ||
		(apiKey != "")
	current.Name = form.Name
	current.Kind = form.Kind
	current.BaseURL = form.BaseURL
	current.ModelsURL = form.ModelsURL
	current.ProxyURL = form.ProxyURL
	current.AuthStyle = form.AuthStyle
	current.APIFormat = form.APIFormat
	current.Enabled = form.Enabled
	current.Remark = form.Remark
	current.UpdatedBy = operator
	if connectionChanged {
		current.ModelsInvalidated = true
	}
	if err := s.db.Save(current).Error; err != nil {
		return err
	}
	if current.Enabled && (connectionChanged || current.ModelsRefreshedAt.IsZero()) {
		s.triggerAutoRefresh(current.ID)
	}
	return nil
}

// DeleteProvider 删除服务商及其模型目录。
func (s *Service) DeleteProvider(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("provider_id = ?", id).Delete(&Model{}).Error; err != nil {
			return err
		}
		result := tx.Delete(&Provider{}, id)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ToggleProvider 启用/停用服务商。
func (s *Service) ToggleProvider(id uint, enabled bool) error {
	result := s.db.Model(&Provider{}).Where("id = ?", id).
		Updates(map[string]any{"enabled": enabled, "update_time": time.Now()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// SetProviderKey 写入（替换）服务商 API Key：AES-256-GCM 加密后存库。
// 保存后异步拉取模型目录（语义同 Motty：有了密钥即可发现模型）。
func (s *Service) SetProviderKey(id uint, apiKey string) error {
	if strings.TrimSpace(apiKey) == "" {
		return fmt.Errorf("API Key 不能为空")
	}
	current, err := s.GetProvider(id)
	if err != nil {
		return err
	}
	if err := s.saveKey(current, apiKey); err != nil {
		return err
	}
	current.ModelsInvalidated = true
	if err := s.db.Save(current).Error; err != nil {
		return err
	}
	if current.Enabled {
		s.triggerAutoRefresh(current.ID)
	}
	return nil
}

// ClearProviderKey 清除服务商 API Key。
func (s *Service) ClearProviderKey(id uint) error {
	current, err := s.GetProvider(id)
	if err != nil {
		return err
	}
	current.APIKeyCipher = ""
	current.HasKey = false
	return s.db.Save(current).Error
}

// ProviderKey 解密并返回服务商 API Key（代理模式对话等内部场景使用）。
func (s *Service) ProviderKey(p *Provider) (string, error) {
	if !p.HasKey {
		return "", nil
	}
	if s.key == nil {
		return "", ErrKeyUnavailable
	}
	return remote.DecryptSecret(s.key, p.APIKeyCipher)
}

// saveKey 把明文 API Key 加密写入 provider（空串视为不修改）。
func (s *Service) saveKey(p *Provider, apiKey string) error {
	if strings.TrimSpace(apiKey) == "" {
		return nil
	}
	if s.key == nil {
		return ErrKeyUnavailable
	}
	cipher, err := remote.EncryptSecret(s.key, apiKey)
	if err != nil {
		return err
	}
	p.APIKeyCipher = cipher
	p.HasKey = true
	return nil
}

// ---------------------------------------------------------------------------
// LLM 客户端工厂（协议语义同 Motty aiProvider()）
// ---------------------------------------------------------------------------

// Client 按服务商配置构建对应的协议客户端；密钥从库中解密。
func (s *Service) Client(ctx context.Context, p *Provider) (llm.Provider, error) {
	key, err := s.ProviderKey(p)
	if err != nil {
		return nil, err
	}
	return NewClient(p, key), nil
}

// NewClient 按服务商配置构建协议客户端（apiKey 由调用方解密提供）。
// 公开导出供终端 AI 助手等模块复用。
func NewClient(p *Provider, apiKey string) llm.Provider {
	cfg := llm.Config{
		BaseURL:   p.BaseURL,
		ModelsURL: p.ModelsURL,
		APIKey:    apiKey,
		ProxyURL:  p.ProxyURL,
		AuthStyle: p.AuthStyle,
	}
	if p.Kind == KindAnthropic {
		return llm.NewAnthropic(cfg)
	}
	if p.APIFormat == APIFormatResponses {
		return llm.NewOpenAIResponses(cfg)
	}
	return llm.NewOpenAI(cfg)
}

// DefaultProviderModel 返回设置里的默认服务商与模型（不存在时返回 nil）。
func (s *Service) DefaultProviderModel() (*Provider, string, error) {
	values, err := s.Settings()
	if err != nil {
		return nil, "", err
	}
	id := parseUint(values[SettingDefaultProvider])
	if id == 0 {
		return nil, "", nil
	}
	provider, err := s.GetProvider(id)
	if err != nil {
		return nil, "", nil
	}
	return provider, values[SettingDefaultModel], nil
}

// parseUint 宽松解析非负整数，非法返回 0。
func parseUint(v string) uint {
	var n uint
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + uint(c-'0')
	}
	return n
}

// autoRefreshInflight 防止同一服务商并发重复的后台目录刷新
// （语义同 Motty 的 aiAutoRefreshAttempted，一次保存只发起一次）。
var autoRefreshInflight sync.Map

// triggerAutoRefresh 异步拉取服务商模型目录（best-effort：失败静默，不打断保存流程；
// 用户可随时在前端手动「从服务商刷新」重试）。
func (s *Service) triggerAutoRefresh(providerID uint) {
	if _, busy := autoRefreshInflight.LoadOrStore(providerID, struct{}{}); busy {
		return
	}
	go func() {
		defer autoRefreshInflight.Delete(providerID)
		ctx, cancel := context.WithTimeout(context.Background(), catalogTimeout+5*time.Second)
		defer cancel()
		if _, _, err := s.RefreshProviderModels(ctx, providerID); err != nil {
			// 首次自动拉取失败不打扰用户：目录失效标记保留，前端展示可手动重试。
			return
		}
	}()
}

// durationForTest 保留给目录刷新/连通测试的超时控制。
const catalogTimeout = 30 * time.Second

// WireChange 注入变更类只读工具的数据源（app 装配阶段调用）。
func (s *Service) WireChange(
	history func(agentID, kind, object string, since time.Time, limit int) ([]change.ChangeEvent, error),
	diff func(agentID, changeID string) (change.Detail, error),
) {
	s.changeHistory = history
	s.changeDiff = diff
}
