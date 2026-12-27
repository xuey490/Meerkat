package k8s

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/company/monitor-webserver/internal/apperr"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Executor 是 remote.Service 已实现的执行契约；测试可注入纯内存实现。
// AgentExec 必须优先调用；RunCommandWithExit 仅用于启用 SSH 的只读回退。
type Executor interface {
	AgentOSContext(ctx context.Context, agentID string) (string, error)
	AgentExec(agentID, command string, timeout time.Duration) (string, int, error)
	HasEnabledSSHEndpoint(agentID string) bool
	RunCommandWithExit(agentID, command string, timeout time.Duration) (string, int, error)
}

// contextExecutor 是新版 remote.Service 的可取消扩展，保留简单 Executor 测试兼容性。
type contextExecutor interface {
	AgentExecContext(context.Context, string, string, time.Duration) (string, int, error)
	RunCommandWithExitContext(context.Context, string, string, time.Duration) (string, int, error)
}

// Service 保存集群登记并管理可关闭、有持久检查点的节点任务。
type Service struct {
	db       *gorm.DB
	executor Executor
	// metrics 是可选的时序查询能力，仅装配阶段通过 SetMetricsReader 注入。
	metrics MetricsReader
	// k8sEventsMu 保护 k8sReadStates：事件轮询对不可读集群的退避状态。
	k8sEventsMu   sync.Mutex
	k8sReadStates map[uint]*eventReadState
	ctx           context.Context
	cancel        context.CancelFunc
	mu            sync.Mutex
	closed        bool
	wg            sync.WaitGroup
	owner         string
}

// New 创建服务但不启动 worker；db 为监控库，executor 可直接传 *remote.Service。
// 调用方须先检查 Migrate 错误，并在退出时调用 Close。
func New(db *gorm.DB, executor Executor) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{db: db, executor: executor, ctx: ctx, cancel: cancel, owner: rand.Text(),
		k8sReadStates: map[uint]*eventReadState{}}
}

// Migrate 幂等创建登记和任务表；过期中断任务标为 unknown，不重放远端变更。
// 返回数据库或迁移错误；不会将其它实例有效租约误判为进程重启。
func (s *Service) Migrate() error {
	if s.db == nil {
		return apperr.Unavailable("Kubernetes 数据库未配置", nil)
	}
	if err := s.db.AutoMigrate(&Cluster{}, &Operation{}); err != nil {
		return err
	}
	return s.expire(s.db)
}

// Close 停止接收任务、取消 worker 并等待当前有界执行返回；不重放未知变更。
// remote.Service 支持 context 时立即取消桥接；旧执行器最坏等待单次 timeout+宽限。
// 返回持久化错误；未知任务保留锁，须显式 ReconcileOperation。
func (s *Service) Close() error {
	s.mu.Lock()
	s.closed = true
	s.cancel()
	s.mu.Unlock()
	s.wg.Wait()
	if s.db == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.db.WithContext(ctx).Model(&Operation{}).
		Where("owner = ? AND status IN ?", s.owner, []string{"pending", "running"}).
		Updates(map[string]any{"status": "unknown", "error": "服务退出；必须核对远端状态"}).Error
}

// expire 把失去 worker 租约的任务标为 unknown，保留 active 唯一约束；返回数据库错误。
func (s *Service) expire(db *gorm.DB) error {
	return db.Model(&Operation{}).
		Where("status IN ? AND lease_until < ?", []string{"pending", "running"}, time.Now().UTC()).
		Updates(map[string]any{"status": "unknown", "error": "执行被中断或结果未知；请显式核对，不可自动重试"}).Error
}

// List 按登记 ID 返回非 nil 列表；ctx 控制数据库查询，失败返回数据库错误。
func (s *Service) List(ctx context.Context) ([]Cluster, error) {
	rows := []Cluster{}
	if err := s.db.WithContext(ctx).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return rows, nil
	}
	ids := []string{}
	for _, row := range rows {
		ids = append(ids, row.AccessAgentID)
		if row.BackupAccessAgentID != "" {
			ids = append(ids, row.BackupAccessAgentID)
		}
	}
	var agents []agentRow
	if err := s.db.WithContext(ctx).Table("agents").Select("id, os").Where("id IN ?", ids).Find(&agents).Error; err != nil {
		return nil, err
	}
	platforms := make(map[string]string, len(agents))
	for _, agent := range agents {
		platforms[agent.ID] = strings.ToLower(strings.TrimSpace(agent.OS))
	}
	for i := range rows {
		rows[i].AccessOS = platforms[rows[i].AccessAgentID]
		rows[i].BackupAccessOS = platforms[rows[i].BackupAccessAgentID]
	}
	return rows, nil
}

// cluster 查询一条登记；不存在返回可映射的 NotFound，数据库错误向上传递。
func (s *Service) cluster(ctx context.Context, id uint) (*Cluster, error) {
	var row Cluster
	if id == 0 {
		return nil, apperr.Invalid("集群 ID 无效")
	}
	err := s.db.WithContext(ctx).First(&row, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = apperr.NotFound("集群不存在")
	}
	return &row, err
}

// validText 校验有界文本，不接受控制字符；空值由调用方按字段决定。
func validText(text string, max int) bool {
	return len(text) <= max && utf8.ValidString(text) && !strings.ContainsFunc(text, unicode.IsControl)
}

// validateForm 验证接入配置；备用机使用同一显式绝对路径，禁止隐式默认配置漂移。
func validateForm(f ClusterForm) error {
	if strings.TrimSpace(f.Name) == "" || !validText(f.Name, 128) || !validText(f.Remark, 2048) {
		return apperr.Invalid("集群名称或备注无效")
	}
	if !agentPattern.MatchString(f.AccessAgentID) ||
		(f.BackupAccessAgentID != "" && (!agentPattern.MatchString(f.BackupAccessAgentID) || f.BackupAccessAgentID == f.AccessAgentID)) {
		return apperr.Invalid("接入 Agent 标识无效或主备重复")
	}
	if !validText(f.KubeconfigPath, 1024) ||
		(f.KubeconfigPath != "" && !strings.HasPrefix(f.KubeconfigPath, "/") && !windowsAbsolutePath(f.KubeconfigPath)) ||
		!validText(f.ContextName, 253) || strings.HasPrefix(f.ContextName, "-") {
		return apperr.Invalid("kubeconfig 必须为接入机绝对路径；context 不得含控制字符或以 - 开头")
	}
	if f.BackupAccessAgentID != "" && f.KubeconfigPath == "" {
		return apperr.Invalid("备用接入机必须配置与主机相同的显式 kubeconfig 路径和 context")
	}
	return nil
}

// Save 创建(id=0)或更新登记；验证 Linux/Windows 接入 Agent，活动任务期间拒绝修改。
// 更新保留已固定的集群 UID；更换访问配置不会重置信任，错误时无部分写入。
func (s *Service) Save(ctx context.Context, id uint, form ClusterForm) (*Cluster, error) {
	if err := validateForm(form); err != nil {
		return nil, err
	}
	platforms := make(map[string]string, 2)
	for _, agentID := range []string{form.AccessAgentID, form.BackupAccessAgentID} {
		if agentID != "" {
			agent, err := s.accessAgent(ctx, agentID)
			if err != nil {
				return nil, err
			}
			platforms[agentID] = agent.OS
		}
	}
	if form.BackupAccessAgentID != "" && platforms[form.AccessAgentID] != platforms[form.BackupAccessAgentID] {
		return nil, apperr.Invalid("主备接入机须使用同一操作系统类型，因为当前登记共用一个 kubeconfig 路径")
	}
	if err := validateAccessPath(form.KubeconfigPath, platforms[form.AccessAgentID]); err != nil {
		return nil, err
	}
	var result Cluster
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if id != 0 {
			if err := s.lockIdle(tx, id, &result); err != nil {
				return err
			}
		}
		result.Name, result.AccessAgentID = strings.TrimSpace(form.Name), form.AccessAgentID
		result.BackupAccessAgentID, result.KubeconfigPath = form.BackupAccessAgentID, form.KubeconfigPath
		result.ContextName, result.Remark = form.ContextName, strings.TrimSpace(form.Remark)
		result.ApprovalRequired = form.ApprovalRequired
		result.AccessOS, result.BackupAccessOS = platforms[form.AccessAgentID], platforms[form.BackupAccessAgentID]
		if id == 0 {
			return tx.Create(&result).Error
		}
		return tx.Save(&result).Error
	})
	return &result, err
}

// Delete 删除登记但保留历史任务；活动或 unknown 任务存在时拒绝，返回数据库/冲突错误。
func (s *Service) Delete(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row Cluster
		if err := s.lockIdle(tx, id, &row); err != nil {
			return err
		}
		return tx.Delete(&row).Error
	})
}

// GuardAgentPurge 在删除主机前保护集群接入关系：主接入机仍被引用时拒绝删除，备用接入机则解除绑定。
// 表尚未创建时跳过；数据库错误向上返回，不清理主机。
func (s *Service) GuardAgentPurge(ctx context.Context, agentID string) error {
	if s == nil || s.db == nil {
		return nil
	}
	if !agentPattern.MatchString(agentID) {
		return apperr.Invalid("Agent 标识无效")
	}
	var names []string
	err := s.db.WithContext(ctx).Model(&Cluster{}).Where("access_agent_id = ?", agentID).Order("id").Pluck("name", &names).Error
	if err != nil {
		if undefinedTable(err) {
			return nil
		}
		return err
	}
	if len(names) > 0 {
		return apperr.Conflict("该主机仍是 Kubernetes 集群「" + strings.Join(names, "、") + "」的接入机，请先改绑或注销登记")
	}
	result := s.db.WithContext(ctx).Model(&Cluster{}).Where("backup_access_agent_id = ?", agentID).
		Update("backup_access_agent_id", "")
	if result.Error != nil && !undefinedTable(result.Error) {
		return result.Error
	}
	return nil
}

// undefinedTable 判断监控库尚未创建 Kubernetes 表，删除主机时跳过接入保护。
func undefinedTable(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "42p01") || strings.Contains(text, "does not exist")
}

// lockIdle 串行化同一集群的配置和变更，返回 NotFound、Conflict 或数据库错误。
func (s *Service) lockIdle(tx *gorm.DB, id uint, cluster *Cluster) error {
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(cluster, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperr.NotFound("集群不存在")
		}
		return err
	}
	var count int64
	if err := tx.Model(&Operation{}).Where("active_cluster = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return apperr.Conflict("集群存在活动或结果未知的任务，请先核对")
	}
	return nil
}

// agentRow 仅读取 Collector 维护的必要资产列，不迁移 agents 表。
type agentRow struct {
	ID        string
	Hostname  string
	CurrentIP string
	OS        string
}

// accessAgent 校验显式接入 Agent 存在且为 Linux/Windows；不满足或数据库失败返回错误。
func (s *Service) accessAgent(ctx context.Context, id string) (*agentRow, error) {
	if !agentPattern.MatchString(id) {
		return nil, apperr.Invalid("Agent 标识无效")
	}
	var row agentRow
	if err := s.db.WithContext(ctx).Table("agents").Select("id, hostname, current_ip, os").Where("id = ?", id).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperr.NotFound("目标 Agent 不存在")
		}
		return nil, err
	}
	row.OS = strings.ToLower(strings.TrimSpace(row.OS))
	if row.OS != "linux" && row.OS != "windows" {
		return nil, apperr.Invalid("Kubernetes 接入机须为 Linux 或 Windows Agent")
	}
	return &row, nil
}

// agent 校验 kubeadm 剧本目标为 Linux；Windows 接入能力不意味着支持 Windows 节点重置。
// 不满足条件或数据库失败时返回错误，不执行远端命令。
func (s *Service) agent(ctx context.Context, id string) (*agentRow, error) {
	row, err := s.accessAgent(ctx, id)
	if err != nil {
		return nil, err
	}
	if row.OS != "linux" {
		return nil, apperr.Invalid("kubeadm 加入/移出剧本的目标必须是 Linux Agent；Windows 可作为 kubectl 接入机")
	}
	return row, nil
}

// Probe 同 Overview 执行完整只读探测；失败返回错误，不把不可访问显示为健康。
func (s *Service) Probe(ctx context.Context, id uint) (*Overview, error) {
	return s.Overview(ctx, id)
}
