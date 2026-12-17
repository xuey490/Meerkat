package batch

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/apperr"
	"github.com/company/monitor-webserver/internal/remote"
)

// 输入限制常量。
const (
	// MaxUploadFileBytes 单个上传文件大小上限（64MB）。
	MaxUploadFileBytes int64 = 64 << 20
	// MaxUploadTotalBytes 单次批量上传全部文件总大小上限（256MB）。
	MaxUploadTotalBytes int64 = 256 << 20
	// MaxScriptBytes 脚本内容大小上限（256KB）。
	MaxScriptBytes = 256 << 10
	// MaxConcurrency 并发度上限。
	MaxConcurrency = 16
	// DefaultConcurrency 默认并发度。
	DefaultConcurrency = 4
	// DefaultExecTimeoutSeconds 默认单机执行超时（秒）。
	DefaultExecTimeoutSeconds = 60
	// MaxExecTimeoutSeconds 单机执行超时上限（秒）。
	//
	// 与 Collector 控制通道的上限（600 秒）对齐：无 SSH 配置时命令经 Collector
	// 桥接到 Agent，超过 600 秒会被 Collector 侧截断并返回等待超时。
	MaxExecTimeoutSeconds = 600
	// maxStoredOutputBytes 单机输出入库上限（64KB）。
	maxStoredOutputBytes = 64 << 10
	// mkdirTimeout 目标目录创建超时。
	mkdirTimeout = 30 * time.Second
)

// Service 是批量管理服务：上传/执行编排与记录存取。
type Service struct {
	// db 监控库（PostgreSQL / SQLite 测试库）会话。
	db *gorm.DB
	// remote 远程运维服务（SSH 与 Agent 控制通道路由）。
	remote *remote.Service
}

// New 创建批量管理服务。
//
// 参数 Parameters:
//   - db (*gorm.DB): 监控库会话。
//   - remoteSvc (*remote.Service): 远程运维服务。
//
// 返回 Returns:
//   - service (*Service): 批量管理服务。
func New(db *gorm.DB, remoteSvc *remote.Service) *Service {
	return &Service{db: db, remote: remoteSvc}
}

// Migrate 创建批量管理相关表，并把上次服务退出时遗留的 running 任务标记为失败。
//
// 批量任务是同步执行的（请求内等待全部目标机完成），服务异常退出时任务会停在
// running 且没有明细；启动时统一收口，避免记录列表永远显示「执行中」。
//
// 返回 Returns:
//   - err (error): 迁移失败时返回非 nil。
func (s *Service) Migrate() error {
	if err := s.db.AutoMigrate(&UploadTask{}, &UploadItem{}, &ExecTask{}, &ExecItem{}); err != nil {
		return err
	}
	now := time.Now()
	if err := s.db.Model(&UploadTask{}).
		Where("status = ?", StatusRunning).
		Updates(map[string]any{"status": StatusFailed, "finished_at": now}).Error; err != nil {
		return err
	}
	if err := s.db.Model(&ExecTask{}).
		Where("status = ?", StatusRunning).
		Updates(map[string]any{"status": StatusFailed, "finished_at": now}).Error; err != nil {
		return err
	}
	return nil
}

// RecordQuery 是上传/执行记录列表的查询条件。
type RecordQuery struct {
	// OS 系统筛选：linux / windows；空表示全部。
	OS string
	// Status 状态筛选：running / success / partial / failed；空表示全部。
	Status string
	// Keyword 关键字：模糊匹配操作人、目标目录/脚本内容等。
	Keyword string
	// Page 页码，从 1 开始。
	Page int
	// Size 每页条数。
	Size int
}

// ListAgents 返回可选的服务器列表（按系统过滤，按主机名排序）。
//
// 参数 Parameters:
//   - osType (string): linux / windows；空表示不过滤。
//
// 返回 Returns:
//   - list ([]TargetAgent): 服务器列表。
//   - err (error): 查询失败时返回非 nil。
func (s *Service) ListAgents(osType string) ([]TargetAgent, error) {
	normalized, err := parseOSOptional(osType)
	if err != nil {
		return nil, err
	}
	query := s.db.Table("agents").Select("id, hostname, current_ip, os, online_state")
	if normalized != "" {
		query = query.Where("LOWER(COALESCE(os, '')) = ?", normalized)
	}
	list := make([]TargetAgent, 0)
	if err := query.Order("hostname ASC, id ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// resolveTargets 校验并解析批量任务的目标机器。
//
// 强校验系统一致性：Linux 任务只能选 Linux 机器、Windows 任务只能选 Windows 机器，
// 不匹配或不存在直接返回参数错误，避免「命令在错误内核上执行」的静默失败。
func (s *Service) resolveTargets(osType string, agentIDs []string) ([]TargetAgent, error) {
	ids := uniqueStrings(agentIDs)
	if len(ids) == 0 {
		return nil, apperr.Invalid("请至少选择一台目标机器")
	}
	var rows []TargetAgent
	if err := s.db.Table("agents").
		Select("id, hostname, current_ip, os, online_state").
		Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]TargetAgent, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	ordered := make([]TargetAgent, 0, len(ids))
	missing := make([]string, 0)
	mismatched := make([]string, 0)
	for _, id := range ids {
		agent, ok := byID[id]
		if !ok {
			missing = append(missing, id)
			continue
		}
		if normalizeOS(agent.OS) != osType {
			mismatched = append(mismatched, fmt.Sprintf("%s(%s)", displayHost(agent), agent.OS))
			continue
		}
		ordered = append(ordered, agent)
	}
	if len(missing) > 0 {
		return nil, apperr.Invalid("以下服务器不存在：" + strings.Join(missing, "、"))
	}
	if len(mismatched) > 0 {
		return nil, apperr.Invalid("以下服务器不是 " + osLabel(osType) + " 系统：" + strings.Join(mismatched, "、"))
	}
	return ordered, nil
}

// ListUploads 分页查询批量上传记录（按开始时间倒序）。
func (s *Service) ListUploads(query RecordQuery) ([]UploadTask, int64, error) {
	statement := s.db.Model(&UploadTask{})
	statement = applyRecordFilters(statement, query, "target_dir", "files_json")
	var total int64
	if err := statement.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, size := normalizePage(query.Page, query.Size)
	rows := make([]UploadTask, 0)
	if err := statement.Order("started_at DESC, id DESC").
		Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	for i := range rows {
		rows[i].Files = parseFilesJSON(rows[i].FilesJSON)
	}
	return rows, total, nil
}

// GetUpload 查询单条上传记录及其明细。
func (s *Service) GetUpload(id uint) (*UploadTask, error) {
	var task UploadTask
	if err := s.db.First(&task, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperr.NotFound("上传记录不存在")
		}
		return nil, err
	}
	task.Files = parseFilesJSON(task.FilesJSON)
	items := make([]UploadItem, 0)
	if err := s.db.Where("task_id = ?", id).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	task.Items = items
	return &task, nil
}

// DeleteUploads 批量删除上传记录及其明细。
func (s *Service) DeleteUploads(ids []uint) (int, error) {
	return s.deleteRecords(ids, &UploadTask{}, &UploadItem{}, "上传记录")
}

// ListExecutions 分页查询批量执行记录（按开始时间倒序）。
func (s *Service) ListExecutions(query RecordQuery) ([]ExecTask, int64, error) {
	statement := s.db.Model(&ExecTask{})
	statement = applyRecordFilters(statement, query, "script")
	var total int64
	if err := statement.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, size := normalizePage(query.Page, query.Size)
	rows := make([]ExecTask, 0)
	if err := statement.Order("started_at DESC, id DESC").
		Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// GetExecution 查询单条执行记录及其明细。
func (s *Service) GetExecution(id uint) (*ExecTask, error) {
	var task ExecTask
	if err := s.db.First(&task, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperr.NotFound("执行记录不存在")
		}
		return nil, err
	}
	items := make([]ExecItem, 0)
	if err := s.db.Where("task_id = ?", id).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	task.Items = items
	return &task, nil
}

// DeleteExecutions 批量删除执行记录及其明细。
func (s *Service) DeleteExecutions(ids []uint) (int, error) {
	return s.deleteRecords(ids, &ExecTask{}, &ExecItem{}, "执行记录")
}

// deleteRecords 在事务内删除任务与明细。
func (s *Service) deleteRecords(ids []uint, taskModel any, itemModel any, label string) (int, error) {
	cleaned := uniqueUints(ids)
	if len(cleaned) == 0 {
		return 0, nil
	}
	var removed int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("task_id IN ?", cleaned).Delete(itemModel).Error; err != nil {
			return err
		}
		result := tx.Where("id IN ?", cleaned).Delete(taskModel)
		if result.Error != nil {
			return result.Error
		}
		removed = result.RowsAffected
		return nil
	})
	if err != nil {
		return 0, err
	}
	if removed == 0 {
		return 0, apperr.NotFound(label + "不存在或已被删除")
	}
	return int(removed), nil
}

// applyRecordFilters 为列表查询追加通用筛选条件。
func applyRecordFilters(statement *gorm.DB, query RecordQuery, extraColumns ...string) *gorm.DB {
	if osType := normalizeOS(query.OS); osType != "" {
		statement = statement.Where("os = ?", osType)
	}
	if status := strings.ToLower(strings.TrimSpace(query.Status)); status != "" {
		statement = statement.Where("status = ?", status)
	}
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		like := "%" + escapeLike(keyword) + "%"
		conds := []string{"operator ILIKE ?"}
		args := []any{like}
		for _, column := range extraColumns {
			conds = append(conds, column+" ILIKE ?")
			args = append(args, like)
		}
		statement = statement.Where("("+strings.Join(conds, " OR ")+")", args...)
	}
	return statement
}

// escapeLike 转义 LIKE 通配符（PostgreSQL 默认转义符为反斜杠）。
func escapeLike(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

// normalizePage 收敛分页参数。
func normalizePage(page, size int) (int, int) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 200 {
		size = 10
	}
	return page, size
}

// parseOSOptional 解析可选系统参数：空串放行，非法取值报错。
func parseOSOptional(osType string) (string, error) {
	normalized := normalizeOS(osType)
	if strings.TrimSpace(osType) != "" && normalized == "" {
		return "", apperr.Invalid("系统类型仅支持 linux 或 windows")
	}
	return normalized, nil
}

// normalizeOS 归一化系统标识；无法识别时返回空串。
func normalizeOS(osType string) string {
	switch strings.ToLower(strings.TrimSpace(osType)) {
	case OSLinux:
		return OSLinux
	case OSWindows:
		return OSWindows
	default:
		return ""
	}
}

// osLabel 返回系统展示名。
func osLabel(osType string) string {
	if osType == OSWindows {
		return "Windows"
	}
	return "Linux"
}

// displayHost 返回主机展示名（主机名为空时回退到 ID）。
func displayHost(agent TargetAgent) string {
	if strings.TrimSpace(agent.Hostname) != "" {
		return agent.Hostname
	}
	return agent.ID
}

// uniqueStrings 去重并保持顺序，过滤空串。
func uniqueStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		item := strings.TrimSpace(value)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	return result
}

// uniqueUints 去重并过滤 0 值主键。
func uniqueUints(values []uint) []uint {
	result := make([]uint, 0, len(values))
	seen := make(map[uint]struct{}, len(values))
	for _, value := range values {
		if value == 0 {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

// parseFilesJSON 解析上传任务的文件名 JSON。
func parseFilesJSON(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	files := make([]string, 0)
	if err := json.Unmarshal([]byte(raw), &files); err != nil {
		return []string{}
	}
	return files
}

// runPool 用固定并发度并行执行 fn(0..total-1)，等待全部完成。
func runPool(total, concurrency int, fn func(index int)) {
	if total <= 0 {
		return
	}
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency > total {
		concurrency = total
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			fn(index)
		}(i)
	}
	wg.Wait()
}

// computeTaskStatus 根据成功/失败数量计算任务整体状态。
func computeTaskStatus(success, failed int) string {
	switch {
	case failed == 0 && success > 0:
		return StatusSuccess
	case success == 0 && failed > 0:
		return StatusFailed
	case success > 0 && failed > 0:
		return StatusPartial
	default:
		return StatusFailed
	}
}

// clampConcurrency 收敛并发度到 [1, MaxConcurrency]。
func clampConcurrency(value int) int {
	if value <= 0 {
		return DefaultConcurrency
	}
	if value > MaxConcurrency {
		return MaxConcurrency
	}
	return value
}

// clampTimeoutSeconds 收敛单机执行超时（秒）。
func clampTimeoutSeconds(value int) int {
	if value <= 0 {
		return DefaultExecTimeoutSeconds
	}
	if value > MaxExecTimeoutSeconds {
		return MaxExecTimeoutSeconds
	}
	return value
}

// truncateOutput 截断超长输出（按 UTF-8 字符边界截断），避免大日志撑爆记录表。
func truncateOutput(output string) string {
	if len(output) <= maxStoredOutputBytes {
		return output
	}
	cut := maxStoredOutputBytes
	for cut > 0 && !utf8.RuneStart(output[cut]) {
		cut--
	}
	return output[:cut] + "\n…（输出过长，已截断，仅保留前 64KB）"
}

// decodeOutput 规整命令输出：Windows 上部分环境输出 GBK 字节，非法 UTF-8 时尝试按 GBK 解码。
func decodeOutput(output, osType string) string {
	if utf8.ValidString(output) {
		return output
	}
	if osType == OSWindows {
		if decoded, _, err := transform.Bytes(simplifiedchinese.GBK.NewDecoder(), []byte(output)); err == nil {
			return string(decoded)
		}
	}
	return strings.ToValidUTF8(output, "\uFFFD")
}

// resolveChannel 返回目标机器的执行通道（与 remote.Service 的路由策略保持一致）。
func (s *Service) resolveChannel(agentID string) string {
	if s.remote.HasEnabledSSHEndpoint(agentID) {
		return ChannelSSH
	}
	return ChannelAgent
}
