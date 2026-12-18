package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"monitor-server/internal/config"
)

type Agent struct {
	ID                   string    `gorm:"primaryKey;size:128"`
	Hostname             string    `gorm:"size:255"`
	CurrentIP            string    `gorm:"size:64"`
	OS                   string    `gorm:"size:64"`
	Architecture         string    `gorm:"size:32"`
	Environment          string    `gorm:"size:64;index"`
	Site                 string    `gorm:"size:64;index"`
	Role                 string    `gorm:"size:64;index"`
	LabelsJSON           string    `gorm:"type:jsonb"`
	AgentVersion         string    `gorm:"size:64"`
	TelegrafVersion      string    `gorm:"size:64"`
	ConfigVersion        string    `gorm:"size:128"`
	BootID               string    `gorm:"size:128;index"`
	OnlineState          string    `gorm:"size:16;index"`
	TelegrafState        string    `gorm:"size:16;index"`
	LastHeartbeatAt      time.Time `gorm:"index"`
	LastMetricAt         time.Time `gorm:"index"`
	LastTelegrafMetric   time.Time `gorm:"index"`
	LastSequence         uint64
	QueueBytes           int64
	DroppedBatches       uint64
	TelegrafRunning      bool
	TelegrafPID          uint32 `gorm:"column:telegraf_pid"`
	AgentStartedAt       time.Time
	AgentMemoryBytes     uint64
	AgentGoroutines      uint64
	QueueCapacityBytes   int64
	QueueUsagePercent    float64
	QueueAlertLevel      string
	OSVersion            string
	SystemTime           time.Time
	MemoryTotalBytes     uint64
	MemoryUsedBytes      uint64
	ProcessCount         uint64
	ListeningPortCount   uint64
	Load1                float64
	SystemUptimeSeconds  uint64
	CPUModel             string  `gorm:"column:cpu_model;size:255"`
	PhysicalCPUCores     uint64  `gorm:"column:physical_cpu_cores"`
	LogicalCPUCores      uint64  `gorm:"column:logical_cpu_cores"`
	HardwareTemperatureC float64 `gorm:"column:hardware_temperature_c"`
	ProcessesJSON        string  `gorm:"column:processes_json;type:jsonb"`
	TemperaturesJSON     string  `gorm:"column:temperatures_json;type:jsonb"`
	// EventMetricsJSON 事件型指标（窗口内发生次数），键为指标标识。
	//
	// 空串表示「本机采不到任何事件指标」，与 `{}`（采到了但全为 0）语义不同，
	// 因此入库前不做 jsonb 兜底——保留 NULL 让下游能区分未知与零。
	EventMetricsJSON string `gorm:"column:event_metrics_json;type:jsonb"`
	// ChangeSourcesJSON 变更采集源存活状态（JSON 对象：kind → bool），由 Agent 心跳上报。
	ChangeSourcesJSON string `gorm:"column:change_sources_json;type:jsonb"`
	// PerceptionCapabilitiesJSON 感知信号能力声明（JSON 数组：[{key,enabled,reason}]），
	// 由 Agent 心跳上报；空值表示旧版 Agent，查询侧回退按平台推断。
	PerceptionCapabilitiesJSON string `gorm:"column:perception_capabilities_json;type:jsonb"`
	CreatedAt                  time.Time
	UpdatedAt                  time.Time
}

// BeforeCreate keeps jsonb columns valid: Postgres rejects empty-string json.
func (a *Agent) BeforeCreate(*gorm.DB) error {
	a.LabelsJSON = jsonbObject(a.LabelsJSON)
	a.ProcessesJSON = jsonbArray(a.ProcessesJSON)
	a.TemperaturesJSON = jsonbArray(a.TemperaturesJSON)
	a.EventMetricsJSON = jsonbNullable(a.EventMetricsJSON)
	a.ChangeSourcesJSON = jsonbNullable(a.ChangeSourcesJSON)
	a.PerceptionCapabilitiesJSON = jsonbNullable(a.PerceptionCapabilitiesJSON)
	return nil
}

// jsonbNullable 把空串归一为 JSON null：事件指标与变更采集源在首次注册时
// 还没有数据，空串会让 PostgreSQL 的 jsonb 列直接拒绝 INSERT（SQLSTATE 22P02）。
func jsonbNullable(raw string) string {
	if raw == "" {
		return "null"
	}
	return raw
}

func jsonbObject(raw string) string {
	if raw == "" {
		return "{}"
	}
	return raw
}

func jsonbArray(raw string) string {
	if raw == "" {
		return "[]"
	}
	return raw
}

type AgentIPHistory struct {
	ID        uint   `gorm:"primaryKey"`
	AgentID   string `gorm:"index;size:128"`
	IPAddress string `gorm:"size:64;index"`
	FirstSeen time.Time
	LastSeen  time.Time
}

type ServiceProbeState struct {
	ID            uint   `gorm:"primaryKey"`
	AgentID       string `gorm:"index;size:128"`
	TargetID      string `gorm:"index;size:128"`
	Name          string `gorm:"size:255"`
	State         string `gorm:"size:16;index"`
	CheckStage    string `gorm:"size:32"`
	LatencyMS     int64
	LastCheckedAt time.Time `gorm:"index"`
	LastError     string    `gorm:"type:text"`
}

type DockerContainerState struct {
	ID          uint   `gorm:"primaryKey"`
	AgentID     string `gorm:"index;size:128"`
	ContainerID string `gorm:"size:128;index"`
	Name        string `gorm:"size:255"`
	Image       string `gorm:"size:255"`
	State       string `gorm:"size:32;index"`
	// 容器异常退出不在这里记退出码：容器崩溃已经由 Agent 的
	// `container_crash` 事件指标（窗口内非 0 退出码容器数）覆盖，
	// 走心跳 → PostgreSQL，比在这里多存一列更快也更准。
	// 这张表本身目前只被「删除主机」与列表读取使用，没有写入方。
	LastSeenAt time.Time `gorm:"index"`
}

type AlertRule struct {
	ID                uint   `gorm:"primaryKey"`
	Name              string `gorm:"size:255"`
	Metric            string `gorm:"size:128;index"`
	WarningThreshold  float64
	CriticalThreshold float64
	TriggerCycles     int
	RecoveryCycles    int
	Enabled           bool   `gorm:"index"`
	SelectorJSON      string `gorm:"type:jsonb"`
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type Alert struct {
	ID            uint   `gorm:"primaryKey"`
	RuleID        uint   `gorm:"index"`
	AgentID       string `gorm:"index;size:128"`
	TargetID      string `gorm:"index;size:128"`
	DedupKey      string `gorm:"uniqueIndex;size:384"`
	State         string `gorm:"size:16;index"`
	CurrentValue  float64
	FirstFiredAt  time.Time
	RecoveredAt   *time.Time
	Acknowledged  bool
	SilencedUntil *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type MaintenanceWindow struct {
	ID        uint      `gorm:"primaryKey"`
	AgentID   string    `gorm:"index;size:128"`
	TargetID  string    `gorm:"index;size:128"`
	StartsAt  time.Time `gorm:"index"`
	EndsAt    time.Time `gorm:"index"`
	Reason    string    `gorm:"type:text"`
	CreatedBy string    `gorm:"size:128"`
	CreatedAt time.Time
}

type AuditRecord struct {
	ID          uint      `gorm:"primaryKey"`
	Actor       string    `gorm:"size:128;index"`
	Action      string    `gorm:"size:128;index"`
	Resource    string    `gorm:"size:128;index"`
	ResourceID  string    `gorm:"size:128"`
	DetailsJSON string    `gorm:"type:jsonb"`
	CreatedAt   time.Time `gorm:"index"`
}

type ConfigDocument struct {
	ID           uint   `gorm:"primaryKey"`
	AgentID      string `gorm:"index;size:128"`
	Version      string `gorm:"size:128;index"`
	DocumentJSON string `gorm:"type:jsonb"`
	Signature    string `gorm:"type:text"`
	Active       bool   `gorm:"index"`
	CreatedAt    time.Time
}

type OutboxEvent struct {
	ID          uint      `gorm:"primaryKey"`
	Topic       string    `gorm:"size:64;index"`
	Key         string    `gorm:"size:256;index"`
	PayloadJSON string    `gorm:"type:jsonb"`
	AvailableAt time.Time `gorm:"index"`
	ClaimedAt   *time.Time
	// ClaimedBy 认领方实例标识（hostname:pid），用于多实例部署时诊断事件归属；
	// 仅诊断用，认领/回收逻辑只依赖 claimed_at。
	ClaimedBy string    `gorm:"size:128;index"`
	CreatedAt time.Time `gorm:"index"`
}

type MetricReceipt struct {
	ID        uint   `gorm:"primaryKey"`
	AgentID   string `gorm:"index:idx_metric_receipt,unique;size:128"`
	Sequence  uint64 `gorm:"index:idx_metric_receipt,unique"`
	CreatedAt time.Time
}

type Store struct {
	db *gorm.DB
	// outboxClaimTimeout 认领超时回收时长：claimed_at 超过该时长的 outbox 事件
	// 视为上次 worker 已死，可被重新认领（P1-2）。
	outboxClaimTimeout time.Duration
	// instanceID 本实例标识（hostname:pid），写入 outbox_events.claimed_by，
	// 多实例部署时用于诊断事件被谁认领。
	instanceID string
}

type ProcessSnapshot struct {
	PID         int    `json:"pid"`
	Name        string `json:"name"`
	MemoryBytes uint64 `json:"memoryBytes"`
}

type TemperatureSnapshot struct {
	Name    string  `json:"name"`
	Celsius float64 `json:"celsius"`
}

// slogWriter 把 GORM 的日志桥接到 slog，统一 Collector 的日志出口，
// 使 GORM 的慢查询告警与业务日志共用同一套时间戳格式。
type slogWriter struct{}

// Printf 输出一条 GORM 日志。GORM 在该层只回调已按级别过滤后的消息。
//
// 参数 Parameters:
//   - format (string): 消息模板，由 GORM logger 传入。
//   - args (...any): 模板参数。
func (slogWriter) Printf(format string, args ...any) {
	slog.Warn(strings.TrimSpace(fmt.Sprintf(format, args...)))
}

func Open(cfg config.PostgresConfig, outbox config.OutboxConfig) (*Store, error) {
	dsn := buildDSN(cfg)
	// GORM 默认把 ErrRecordNotFound 记成错误级日志，而 ClaimMetric 用
	// metric_receipts 查询做幂等探测：每个新 sequence 首次到达必然查不到，
	// 属正常路径，却会每个批次刷一行红色 "record not found"。
	// 这里显式关闭 not-found 日志，其余（慢查询、真实错误）照常输出。
	gormLogger := logger.New(slogWriter{}, logger.Config{
		SlowThreshold:             500 * time.Millisecond,
		LogLevel:                  logger.Warn,
		IgnoreRecordNotFoundError: true,
	})
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: gormLogger})
	if err != nil {
		return nil, fmt.Errorf("open PostgreSQL: %w", err)
	}
	// P1-7：连接池上限。Collector 是常驻进程，心跳/指标/告警共享一个池；
	// 不设上限时 GORM/database/sql 允许无限连接，PG 侧会被突发流量打爆。
	if err := configurePool(db, cfg); err != nil {
		return nil, fmt.Errorf("configure PostgreSQL pool: %w", err)
	}
	// Older Collector builds let GORM derive TelegrafPID as telegraf_p_id.
	// Normalize that legacy column before AutoMigrate and heartbeat writes.
	if err := db.Exec(`
DO $$
BEGIN
    IF to_regclass('public.agents') IS NOT NULL
       AND EXISTS (
           SELECT 1 FROM information_schema.columns
           WHERE table_schema = 'public'
             AND table_name = 'agents'
             AND column_name = 'telegraf_p_id'
       )
       AND NOT EXISTS (
           SELECT 1 FROM information_schema.columns
           WHERE table_schema = 'public'
             AND table_name = 'agents'
             AND column_name = 'telegraf_pid'
       ) THEN
        ALTER TABLE public.agents RENAME COLUMN telegraf_p_id TO telegraf_pid;
    END IF;
END $$;
`).Error; err != nil {
		return nil, fmt.Errorf("normalize PostgreSQL Agent schema: %w", err)
	}
	if err := db.AutoMigrate(
		&Agent{}, &AgentIPHistory{}, &ServiceProbeState{}, &DockerContainerState{},
		&AlertRule{}, &Alert{}, &MaintenanceWindow{}, &AuditRecord{},
		&ConfigDocument{}, &OutboxEvent{}, &MetricReceipt{}, &SecurityScan{},
		&PerceptionSignalRow{},
	); err != nil {
		return nil, fmt.Errorf("migrate PostgreSQL schema: %w", err)
	}
	return NewStore(db, outbox), nil
}

// NewStore 用既有的 *gorm.DB 构造 Store（测试与嵌入场景；常规路径走 Open）。
func NewStore(db *gorm.DB, outbox config.OutboxConfig) *Store {
	claimTimeout := time.Duration(outbox.ClaimTimeoutSeconds) * time.Second
	if claimTimeout <= 0 {
		claimTimeout = 5 * time.Minute
	}
	hostname, _ := os.Hostname()
	return &Store{db: db, outboxClaimTimeout: claimTimeout, instanceID: fmt.Sprintf("%s:%d", hostname, os.Getpid())}
}

// buildDSN 用 url.URL 构造 PostgreSQL 连接串（P1-7）：fmt.Sprintf 直接拼接
// keyword/value 形式时，密码里的空格、引号、反斜杠等特殊字符会破坏 DSN 解析；
// url.UserPassword 会按 pgx URL 规则转义，特殊字符密码安全。
func buildDSN(cfg config.PostgresConfig) string {
	port := cfg.Port
	if port == 0 {
		port = 5432
	}
	return (&url.URL{
		Scheme: "postgresql",
		User:   url.UserPassword(cfg.User, cfg.Password),
		Host:   net.JoinHostPort(cfg.Host, strconv.Itoa(port)),
		Path:   "/" + cfg.Database,
		RawQuery: url.Values{
			"sslmode": []string{cfg.SSLMode},
		}.Encode(),
	}).String()
}

// configurePool 设置连接池参数；显式配置的 0 值回退到内置默认（P1-7）。
func configurePool(db *gorm.DB, cfg config.PostgresConfig) error {
	maxOpen := cfg.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = 20
	}
	maxIdle := cfg.MaxIdleConns
	if maxIdle <= 0 {
		maxIdle = 5
	}
	lifetime := time.Duration(cfg.ConnMaxLifetimeSeconds) * time.Second
	if lifetime <= 0 {
		lifetime = 30 * time.Minute
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetMaxIdleConns(maxIdle)
	sqlDB.SetConnMaxLifetime(lifetime)
	return nil
}

type AgentSnapshot struct {
	AgentID         string
	Hostname        string
	CurrentIP       string
	OS              string
	Architecture    string
	Environment     string
	Site            string
	Role            string
	Labels          map[string]string
	AgentVersion    string
	TelegrafVersion string
	ConfigVersion   string
	BootID          string
	OnlineState     string
	TelegrafState   string
	QueueBytes      int64
	DroppedBatches  uint64
}

func (s *Store) UpsertAgent(snapshot AgentSnapshot, at time.Time) error {
	labels, err := json.Marshal(snapshot.Labels)
	if err != nil {
		return err
	}
	if snapshot.Labels == nil {
		labels = []byte("{}")
	}
	fields := map[string]any{
		"hostname": snapshot.Hostname, "current_ip": snapshot.CurrentIP,
		"os": snapshot.OS, "architecture": snapshot.Architecture,
		"environment": snapshot.Environment, "site": snapshot.Site, "role": snapshot.Role,
		"labels_json":   string(labels),
		"agent_version": snapshot.AgentVersion, "telegraf_version": snapshot.TelegrafVersion,
		"config_version": snapshot.ConfigVersion, "boot_id": snapshot.BootID,
		"online_state": snapshot.OnlineState, "telegraf_state": snapshot.TelegrafState,
		"last_heartbeat_at": at,
	}
	agent := Agent{
		ID: snapshot.AgentID, LabelsJSON: "{}", ProcessesJSON: "[]", TemperaturesJSON: "[]",
		EventMetricsJSON: "null", ChangeSourcesJSON: "null",
	}
	return s.db.Where(Agent{ID: snapshot.AgentID}).Assign(fields).FirstOrCreate(&agent).Error
}

// updateAgentJSONColumn 是 JSON 列更新的公共实现：空串写 NULL（jsonb 列
// 拒绝空字符串，SQLSTATE 22P02）。
// P1-8：Agent 上报的 JSON 直通入库，非法 JSON 会让 UPDATE 整条失败并打断
// 心跳流；这里先做 json.Valid 校验，非法记 WARN 并写 NULL（丢弃该字段），
// 不拒绝整条消息。
func (s *Store) updateAgentJSONColumn(db *gorm.DB, agentID, column, raw string) error {
	if strings.TrimSpace(agentID) == "" {
		return nil
	}
	var value any
	if strings.TrimSpace(raw) == "" {
		value = nil
	} else if json.Valid([]byte(raw)) {
		value = raw
	} else {
		slog.Warn("agent 上报的 JSON 字段非法，已丢弃该字段",
			"agent_id", agentID, "column", column, "bytes", len(raw))
		value = nil
	}
	return db.Model(&Agent{}).Where("id = ?", agentID).
		Updates(map[string]any{column: value}).Error
}

func (s *Store) UpdateHeartbeat(agentID, bootID string, sequence uint64, queueBytes, dropped uint64, at time.Time) error {
	return s.db.Model(&Agent{}).Where("id = ?", agentID).Updates(map[string]any{
		"boot_id": bootID, "last_heartbeat_at": at, "last_sequence": sequence,
		"queue_bytes": queueBytes, "dropped_batches": dropped, "online_state": "online",
	}).Error
}

// HeartbeatUpdate 聚合一次心跳要落库的全部字段。原来心跳路径是 4 次独立
// UPDATE（P1-4）：中途失败会留下「详情更新了、telegraf 状态没更新」的半套
// 状态；ApplyHeartbeat 把它们包进单个事务，整体成功或整体回滚。
type HeartbeatUpdate struct {
	AgentID              string
	BootID               string
	Sequence             uint64
	QueueBytes           uint64
	DroppedBatches       uint64
	TelegrafRunning      bool
	TelegrafPID          uint32
	AgentStartedAt       time.Time
	AgentMemoryBytes     uint64
	AgentGoroutines      uint64
	QueueCapacityBytes   uint64
	QueueUsagePercent    float64
	QueueAlertLevel      string
	OSVersion            string
	SystemTime           time.Time
	MemoryTotalBytes     uint64
	MemoryUsedBytes      uint64
	ProcessCount         uint64
	ListeningPortCount   uint64
	Load1                float64
	SystemUptimeSeconds  uint64
	CPUModel             string
	PhysicalCPUCores     uint64
	LogicalCPUCores      uint64
	HardwareTemperatureC float64
	Processes            []ProcessSnapshot
	Temperatures         []TemperatureSnapshot
	// EventMetricsJSON 事件型指标 JSON（Agent 直通上报，入库前校验，见下）。
	EventMetricsJSON string
	// ChangeSourcesJSON 变更采集源存活状态 JSON（Agent 直通上报）。
	ChangeSourcesJSON string
	// PerceptionCapabilitiesJSON 感知信号能力声明 JSON（Agent 直通上报）。
	PerceptionCapabilitiesJSON string
	// Telegraf 状态三件套。
	TelegrafState      string
	TelegrafVersion    string
	TelegrafLastMetric time.Time
	// At 心跳落库时间。
	At time.Time
}

// ApplyHeartbeat 把一次心跳的全部写库操作包进单个事务（P1-4）：
// 任何一步失败整体回滚并返回错误，不会留下半套心跳状态。
func (s *Store) ApplyHeartbeat(update HeartbeatUpdate) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.applyHeartbeatDetails(tx, update); err != nil {
			return err
		}
		if err := s.updateAgentJSONColumn(tx, update.AgentID, "change_sources_json", update.ChangeSourcesJSON); err != nil {
			return err
		}
		if err := s.updateAgentJSONColumn(tx, update.AgentID, "perception_capabilities_json", update.PerceptionCapabilitiesJSON); err != nil {
			return err
		}
		return s.updateTelegrafState(tx, update.AgentID, update.TelegrafState, update.TelegrafVersion, update.TelegrafLastMetric)
	})
}

// applyHeartbeatDetails 写入心跳详情（原 UpdateHeartbeatDetails 的 UPDATE 部分）。
func (s *Store) applyHeartbeatDetails(db *gorm.DB, update HeartbeatUpdate) error {
	processesJSON, err := json.Marshal(update.Processes)
	if err != nil {
		return err
	}
	temperaturesJSON, err := json.Marshal(update.Temperatures)
	if err != nil {
		return err
	}
	updates := map[string]any{
		"boot_id": update.BootID, "last_heartbeat_at": update.At, "last_sequence": update.Sequence,
		"queue_bytes": update.QueueBytes, "dropped_batches": update.DroppedBatches, "online_state": "online",
		"telegraf_running": update.TelegrafRunning, "telegraf_pid": update.TelegrafPID,
		"agent_started_at": update.AgentStartedAt, "agent_memory_bytes": update.AgentMemoryBytes,
		"agent_goroutines": update.AgentGoroutines, "queue_capacity_bytes": update.QueueCapacityBytes,
		"queue_usage_percent": update.QueueUsagePercent, "queue_alert_level": update.QueueAlertLevel,
		"os_version": update.OSVersion, "system_time": update.SystemTime,
		"memory_total_bytes": update.MemoryTotalBytes, "memory_used_bytes": update.MemoryUsedBytes,
		"process_count": update.ProcessCount, "listening_port_count": update.ListeningPortCount,
		"load1": update.Load1, "system_uptime_seconds": update.SystemUptimeSeconds,
		"cpu_model": update.CPUModel, "physical_cpu_cores": update.PhysicalCPUCores,
		"logical_cpu_cores": update.LogicalCPUCores, "hardware_temperature_c": update.HardwareTemperatureC,
	}
	if len(update.Processes) > 0 {
		updates["processes_json"] = string(processesJSON)
	}
	if len(update.Temperatures) > 0 {
		updates["temperatures_json"] = string(temperaturesJSON)
	}
	// 事件型指标：空串表示本机当前采不到任何事件指标，必须写成 NULL 而不是沿用旧值。
	// 沿用旧值会让「Docker 被卸载后容器崩溃数仍是 3」这种陈旧事实永久挂着告警。
	// P1-8：非空但非法的 JSON 直通入库会让 jsonb 列拒绝整条 UPDATE（SQLSTATE 22P02）
	// 并打断心跳流——非法时记 WARN 并写 NULL（丢弃字段），不拒绝整条消息。
	if update.EventMetricsJSON == "" {
		updates["event_metrics_json"] = nil
	} else if json.Valid([]byte(update.EventMetricsJSON)) {
		updates["event_metrics_json"] = update.EventMetricsJSON
	} else {
		slog.Warn("agent 上报的事件型指标 JSON 非法，已丢弃该字段",
			"agent_id", update.AgentID, "bytes", len(update.EventMetricsJSON))
		updates["event_metrics_json"] = nil
	}
	return db.Model(&Agent{}).Where("id = ?", update.AgentID).Updates(updates).Error
}

func (s *Store) updateTelegrafState(db *gorm.DB, agentID, state, version string, lastMetric time.Time) error {
	return db.Model(&Agent{}).Where("id = ?", agentID).Updates(map[string]any{
		"telegraf_state": state, "telegraf_version": version, "last_telegraf_metric": lastMetric,
	}).Error
}

// UpdateTelegrafState 更新某主机的 telegraf 状态（管理 API 手动设置入口）。
func (s *Store) UpdateTelegrafState(agentID, state, version string, lastMetric time.Time) error {
	return s.updateTelegrafState(s.db, agentID, state, version, lastMetric)
}

func (s *Store) Publish(topic, key string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return s.db.Create(&OutboxEvent{
		Topic: topic, Key: key, PayloadJSON: string(data), AvailableAt: time.Now().UTC(),
	}).Error
}

// ClaimEvents 原子认领一批 outbox 事件（P1-2）。
//
// 旧实现是「事务内 Find + Update claimed_at」，存在两个问题：
//  1. Find 不加锁，多实例并发认领会选中同一批事件（双发）；
//  2. 只认领 claimed_at IS NULL 的事件，worker 崩溃后事件永久卡在 claimed
//     状态（丢失）。
//
// 现改为单条 UPDATE ... WHERE id IN (SELECT ... FOR UPDATE SKIP LOCKED) RETURNING：
//   - SKIP LOCKED 让并发认领方拿到互不相交的事件集合，消除双发；
//   - claimed_at IS NULL OR claimed_at < now()-回收时长 让「认领超时」的事件
//     可被重新认领——上次 worker 崩溃没来得及 Ack，事件不会永久卡死。
//
// 单条 SQL 天然原子，无需外层事务。AckEvents（删除）与 ReleaseEvents
// （claimed_at 置 NULL + available_at 退避 5s 重试）语义不变。
func (s *Store) ClaimEvents(topic string, limit int) ([]OutboxEvent, error) {
	now := time.Now().UTC()
	reclaimBefore := now.Add(-s.outboxClaimTimeout)
	var events []OutboxEvent
	err := s.db.Raw(`
UPDATE outbox_events AS o
SET claimed_at = ?, claimed_by = ?
WHERE o.id IN (
    SELECT id FROM outbox_events
    WHERE topic = ?
      AND available_at <= ?
      AND (claimed_at IS NULL OR claimed_at < ?)
    ORDER BY id
    LIMIT ?
    FOR UPDATE SKIP LOCKED
)
RETURNING id, topic, key, payload_json, available_at, claimed_at, claimed_by, created_at`,
		now, s.instanceID, topic, now, reclaimBefore, limit).
		Scan(&events).Error
	if err != nil {
		return nil, err
	}
	return events, nil
}

func (s *Store) AckEvents(ids []uint) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.Where("id IN ?", ids).Delete(&OutboxEvent{}).Error
}

func (s *Store) ReleaseEvents(ids []uint) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.Model(&OutboxEvent{}).Where("id IN ?", ids).
		Updates(map[string]any{"claimed_at": nil, "available_at": time.Now().UTC().Add(5 * time.Second)}).Error
}

// EvaluateOnlineStates 用一条集合 UPDATE 刷新全部主机的在线状态（P1-4）。
// 旧实现是全表 Find + 逐条 Update（每秒一次的 N+1）；现在单条 SQL 完成，
// IS DISTINCT FROM 保证只写状态真正变化的行，避免每秒全表重写。
func (s *Store) EvaluateOnlineStates(now time.Time) error {
	offlineBefore := now.Add(-15 * time.Second)
	suspectBefore := now.Add(-10 * time.Second)
	statement := `
UPDATE agents
SET online_state = CASE
    WHEN last_heartbeat_at <= ? THEN 'offline'
    WHEN last_heartbeat_at <= ? THEN 'suspect'
    ELSE 'online'
END
WHERE online_state IS DISTINCT FROM (CASE
    WHEN last_heartbeat_at <= ? THEN 'offline'
    WHEN last_heartbeat_at <= ? THEN 'suspect'
    ELSE 'online'
END)`
	return s.db.Exec(statement, offlineBefore, suspectBefore, offlineBefore, suspectBefore).Error
}

func (s *Store) ListAgents() ([]Agent, error) {
	var agents []Agent
	return agents, s.db.Order("id").Find(&agents).Error
}

func (s *Store) GetAgent(agentID string) (Agent, error) {
	var agent Agent
	return agent, s.db.Where("id = ?", agentID).First(&agent).Error
}

func (s *Store) DeleteAgent(agentID string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("agent_id = ?", agentID).Delete(&Alert{}).Error; err != nil {
			return err
		}
		if err := tx.Where("agent_id = ?", agentID).Delete(&ServiceProbeState{}).Error; err != nil {
			return err
		}
		if err := tx.Where("agent_id = ?", agentID).Delete(&DockerContainerState{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", agentID).Delete(&Agent{}).Error
	})
}

func (s *Store) ListAlerts() ([]Alert, error) {
	var alerts []Alert
	return alerts, s.db.Order("updated_at DESC").Limit(500).Find(&alerts).Error
}

func (s *Store) ActiveConfig(agentID string) (ConfigDocument, error) {
	var document ConfigDocument
	return document, s.db.Where("agent_id = ? AND active = ?", agentID, true).
		Order("created_at DESC").First(&document).Error
}

func (s *Store) CreateAlertRule(rule *AlertRule) error {
	return s.db.Create(rule).Error
}

func (s *Store) ListAlertRules() ([]AlertRule, error) {
	var rules []AlertRule
	return rules, s.db.Order("id").Find(&rules).Error
}

func (s *Store) CreateMaintenance(window *MaintenanceWindow) error {
	return s.db.Create(window).Error
}

func (s *Store) ListMaintenance(now time.Time) ([]MaintenanceWindow, error) {
	var windows []MaintenanceWindow
	return windows, s.db.Where("ends_at >= ?", now).Order("starts_at").Find(&windows).Error
}

func (s *Store) ListServiceProbes(agentID string) ([]ServiceProbeState, error) {
	var probes []ServiceProbeState
	return probes, s.db.Where("agent_id = ?", agentID).Order("name").Find(&probes).Error
}

func (s *Store) ListContainers(agentID string) ([]DockerContainerState, error) {
	var containers []DockerContainerState
	return containers, s.db.Where("agent_id = ?", agentID).Order("name").Find(&containers).Error
}

func (s *Store) AddAudit(record *AuditRecord) error {
	return s.db.Create(record).Error
}

func (s *Store) UpsertOfflineAlert(agentID string, now time.Time) (bool, error) {
	const dedupKeyPrefix = "host_offline:"
	var alert Alert
	err := s.db.Where("dedup_key = ?", dedupKeyPrefix+agentID).First(&alert).Error
	if err == gorm.ErrRecordNotFound {
		alert = Alert{
			RuleID: 0, AgentID: agentID, TargetID: agentID,
			DedupKey: dedupKeyPrefix + agentID, State: "critical",
			FirstFiredAt: now, CurrentValue: 1,
		}
		return true, s.db.Create(&alert).Error
	}
	if err != nil {
		return false, err
	}
	if alert.State == "critical" {
		return false, nil
	}
	return true, s.db.Model(&alert).Updates(map[string]any{
		"state": "critical", "recovered_at": nil, "updated_at": now,
	}).Error
}

func (s *Store) Register(agentID, hostname string, at time.Time) error {
	agent := Agent{ID: agentID, LabelsJSON: "{}", ProcessesJSON: "[]", TemperaturesJSON: "[]"}
	return s.db.Where(Agent{ID: agentID}).Assign(map[string]any{
		"hostname": hostname, "last_heartbeat_at": at,
	}).FirstOrCreate(&agent).Error
}

func (s *Store) RecordHeartbeat(agentID string, sequence uint64, at time.Time) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		agent := Agent{ID: agentID}
		if err := tx.FirstOrCreate(&agent, Agent{ID: agentID}).Error; err != nil {
			return err
		}
		return tx.Model(&Agent{}).Where("id = ?", agentID).Updates(map[string]any{
			"last_heartbeat_at": at,
			"last_sequence":     sequence,
		}).Error
	})
}

// ClaimMetric makes agent_id + sequence idempotent for the local Collector.
func (s *Store) ClaimMetric(agentID string, sequence uint64, at time.Time) (bool, error) {
	var existing MetricReceipt
	err := s.db.Where("agent_id = ? AND sequence = ?", agentID, sequence).Take(&existing).Error
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	receipt := MetricReceipt{AgentID: agentID, Sequence: sequence}
	if err := s.db.Create(&receipt).Error; err != nil {
		if isUniqueViolation(err) {
			// Stale SERIAL on id (metric_receipts_pkey) rejects new sequences.
			if strings.Contains(err.Error(), "metric_receipts_pkey") {
				if err := s.resyncMetricReceiptSerial(); err != nil {
					return false, err
				}
				if err := s.db.Create(&receipt).Error; err != nil {
					if isUniqueViolation(err) {
						return false, nil
					}
					return false, err
				}
			} else {
				return false, nil
			}
		} else {
			return false, err
		}
	}
	if err := s.db.FirstOrCreate(&Agent{ID: agentID, LabelsJSON: "{}", ProcessesJSON: "[]", TemperaturesJSON: "[]"}, Agent{ID: agentID}).Error; err != nil {
		return false, err
	}
	if err := s.db.Model(&Agent{}).Where("id = ?", agentID).Updates(map[string]any{
		"last_metric_at":    at,
		"last_heartbeat_at": at,
		"last_sequence":     sequence,
		"online_state":      "online",
	}).Error; err != nil {
		return false, err
	}
	return true, nil
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "23505")
}

func (s *Store) resyncMetricReceiptSerial() error {
	return s.db.Exec(`
SELECT setval(
  pg_get_serial_sequence('metric_receipts', 'id'),
  GREATEST(COALESCE((SELECT MAX(id) FROM metric_receipts), 1), 1)
)`).Error
}

func (s *Store) ReleaseMetric(agentID string, sequence uint64) error {
	return s.db.Where("agent_id = ? AND sequence = ?", agentID, sequence).Delete(&MetricReceipt{}).Error
}
