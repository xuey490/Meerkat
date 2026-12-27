package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/company/monitor-webserver/api/middleware"
	apiRouter "github.com/company/monitor-webserver/api/router"
	v1 "github.com/company/monitor-webserver/api/v1"
	"github.com/company/monitor-webserver/internal/ai"
	"github.com/company/monitor-webserver/internal/batch"
	"github.com/company/monitor-webserver/internal/cache"
	"github.com/company/monitor-webserver/internal/cachestore"
	"github.com/company/monitor-webserver/internal/captcha"
	"github.com/company/monitor-webserver/internal/change"
	"github.com/company/monitor-webserver/internal/eventcenter"
	"github.com/company/monitor-webserver/internal/eventhub"
	"github.com/company/monitor-webserver/internal/iploc"
	"github.com/company/monitor-webserver/internal/job"
	"github.com/company/monitor-webserver/internal/k8s"
	"github.com/company/monitor-webserver/internal/logic"
	"github.com/company/monitor-webserver/internal/loginguard"
	"github.com/company/monitor-webserver/internal/logx"
	"github.com/company/monitor-webserver/internal/monitor"
	"github.com/company/monitor-webserver/internal/notify"
	"github.com/company/monitor-webserver/internal/permission"
	"github.com/company/monitor-webserver/internal/remote"
	"github.com/company/monitor-webserver/internal/resourcealert"
	"github.com/company/monitor-webserver/internal/securitysvc"
	"github.com/company/monitor-webserver/internal/service"
	"github.com/company/monitor-webserver/internal/session"
	"github.com/company/monitor-webserver/pkg/redisx"
)

// App 聚合 webserver 运行期依赖与已装配的 HTTP 处理器。
type App struct {
	// cfg 运行配置。
	cfg Config
	// log zap 日志器（控制台 + logs 目录），由 logx.Setup 装配。
	log *zap.Logger
	// webDB 权限库：PostgreSQL（sa_system_*，与监控库同实例同库）。
	webDB *gorm.DB
	// monitorDB 监控库：PostgreSQL（agents/alerts/...）。
	monitorDB *gorm.DB
	// influx 时序库客户端。
	influx influxdb2.Client
	// router HTTP 路由。
	router *gin.Engine
	// events SSE 事件中心。
	events *eventhub.Hub
	// captcha 登录验证码仓储（进程内或 Redis 实现，评审 P1-9）；nil 表示未初始化。
	captcha captcha.Store
	// sessionRedis 验证码与 WS 票据共用的 Redis 客户端；nil 表示未启用 Redis。
	sessionRedis *redis.Client
	// monitor 监控查询服务（后台推送需要）。
	monitor *monitor.Service
	// remote 远程运维服务（SSH/RDP 连接配置与会话审计）。
	remote *remote.Service
	// batch 批量管理服务（批量上传文件、批量执行脚本与记录）。
	batch *batch.Service
	// k8s 集群登记、状态和 worker 生命周期任务。
	k8s *k8s.Service
	// jobSvc 计划任务服务。
	jobSvc *job.Service
	// aiSvc AI 服务（大模型服务商管理与助手设置）。
	aiSvc *ai.Service
	// caches 缓存管理器（Redis + 进程内缓存，缓存管理模块使用）。
	caches *cache.Manager
	// businessCache 业务缓存（字典、配置、IP 归属地），Redis 不可用时为进程内缓存；可为 nil。
	businessCache *cachestore.Store
	// locations IP 归属地查询器（登录地点、在线用户、操作日志）。
	locations *iploc.Resolver
	// resourceAlert 资源告警服务（CPU/内存/负载/磁盘持续超阈值 → 日志 + 告警中心）。
	resourceAlert *resourcealert.Service
	// alertNotify 告警通知渠道服务（面板/邮件/企微/钉钉/飞书/Webhook 分发）。
	alertNotify *notify.Service
	// changeSvc 变更感知服务（主机变更事实层：6 源采集 → 哈希链存储 → 规则复核）。
	changeSvc *change.Service
	// pushChangeSettings 把采集设置下发给在线 Agent（经 Collector 管理 API）。
	pushChangeSettings func(agentID string, settings change.Settings) (int, int)
	// eventCenter 事件中心服务（信号/事件/策略/处置，移植自 OpsMini 事件中心）。
	eventCenter *eventcenter.Service
	// securitySvc 主机安全中心服务（基线/登录/防火墙/FIM/威胁/评分 + 后台巡检）。
	securitySvc *securitysvc.Service
	// scanTrigger 向 Collector 下发远程安全扫描的客户端；nil 表示未配置 Collector。
	scanTrigger func(string) error
}

// New 构建 App：打开两套数据库、执行权限库迁移与种子、装配服务与路由。
//
// 拆分说明（评审 P2-2）：原 330 行函数按启动阶段拆为语义化子构建函数，
// 本函数只保留顺序编排；各阶段的失败语义（刷盘后返回 / Close 后返回）
// 与拆分前逐行一致，不改变任何初始化顺序。
//
// 参数 Parameters:
//   - cfg (Config): 已规范化的配置。
//
// 返回 Returns:
//   - app (*App): 可直接提供 http.Handler 的应用实例。
//   - err (error): 任一依赖初始化失败时返回非 nil。
func New(cfg Config) (*App, error) {
	// 日志最先装配：后续数据库、迁移、业务的 slog 输出都会落到 logs 目录。
	zapLog, err := logx.Setup(cfg.Log)
	if err != nil {
		return nil, err
	}
	// 备份 / 附件 / 会话录像目录随启动创建；录像目录转绝对路径，
	// 避免进程工作目录变化导致录像丢失。
	recordingDir, err := prepareRuntimeDirs(cfg, zapLog)
	if err != nil {
		return nil, err
	}
	// 权限库与监控库同属一个 PostgreSQL 实例（同一 database，靠表名前缀区分），
	// 但仍保留两个独立的 gorm.DB：连接池可各自调优，将来要物理分离只需改配置。
	webDB, monitorDB, err := openDatabases(cfg, zapLog)
	if err != nil {
		return nil, err
	}

	app := &App{
		cfg:       cfg,
		log:       zapLog,
		webDB:     webDB,
		monitorDB: monitorDB,
		influx:    influxdb2.NewClient(cfg.Influx.URL, cfg.Influx.Token),
		events:    eventhub.New(),
		monitor:   monitor.New(monitorDB, influxdb2.NewClient(cfg.Influx.URL, cfg.Influx.Token), cfg.Influx.Organization, cfg.Influx.Bucket),
	}
	// 远程运维、批量管理与计划任务服务（SSH 主机密钥 TOFU 策略在此装配）。
	// 本阶段失败不回收资源：与拆分前一致，尚无已启动的后台协程需要停止。
	sshHostPins, err := app.setupRemoteAndJobs(recordingDir, zapLog)
	if err != nil {
		return nil, err
	}
	// 数据库迁移与远程桌面遗留会话修正（幂等；失败则启动失败，由本函数 Close）。
	if err := app.runStartupMigrations(zapLog); err != nil {
		app.Close()
		return nil, err
	}
	// 主机安全中心、AI 服务与终端 AI 助手依赖注入。
	if err := app.setupSecurityAndAI(); err != nil {
		app.Close()
		return nil, err
	}
	// 历史回退密钥加密的凭据迁移到当前主密钥：必须在各表迁移之后、jobSvc.Start 之前，
	// 否则启动即触发的 AI 巡检 / 告警分析会因取不到服务商 API Key 而失败。
	app.rewrapLegacyCredentials()
	if err := app.jobSvc.Start(); err != nil {
		app.Close()
		return nil, err
	}
	// 资源告警评估与告警通知渠道（评估协程常驻）。
	alertService, err := app.setupResourceAlerts()
	if err != nil {
		app.Close()
		return nil, err
	}
	// 事件中心（感知管线与后台循环随 RunEventCenter 启动）。
	if err := app.setupEventCenter(sshHostPins); err != nil {
		app.Close()
		return nil, err
	}
	// 变更感知事实层，及其与事件中心 / AI 工具的接线。
	if err := app.setupChangeTracking(); err != nil {
		app.Close()
		return nil, err
	}
	// 告警 AI 分析：把告警详情（归因快照 + 状态流转）映射成 AI 服务的分析上下文。
	// 放在 alertService 建好之后，因为 WireChat 时告警服务还不存在，没法并进 ChatDeps。
	app.wireAlertAnalysis(alertService)
	// 放在 migrate 之后：此后的 New 无错误返回路径，避免清理协程泄漏。
	// 验证码、业务缓存、IP 归属地查询器与 HTTP 路由装配。
	app.setupRuntimeStores()
	return app, nil
}

// prepareRuntimeDirs 创建备份、附件与会话录像目录，返回录像目录的绝对路径。
//
// 失败时先刷盘日志再返回（与拆分前一致：此时 zap 缓冲可能尚有未落盘内容）。
//
// 参数 Parameters:
//   - cfg (Config): 已规范化的配置。
//   - zapLog (*zap.Logger): 已装配的日志器。
//
// 返回 Returns:
//   - recordingDir (string): 会话录像目录绝对路径。
//   - err (error): 任一目录创建失败时返回非 nil。
func prepareRuntimeDirs(cfg Config, zapLog *zap.Logger) (string, error) {
	// 备份目录随启动创建：计划任务的备份产物落在这里，缺目录会导致备份失败。
	if err := os.MkdirAll(cfg.BackupDir, 0o755); err != nil {
		_ = zapLog.Sync()
		return "", err
	}
	// 附件目录随启动创建，避免首次上传时因目录缺失失败。
	if err := os.MkdirAll(cfg.Upload.Dir, 0o755); err != nil {
		_ = zapLog.Sync()
		return "", err
	}
	// 会话录像目录随启动创建；转绝对路径，避免进程工作目录变化导致录像丢失。
	recordingDir, err := filepath.Abs(cfg.Remote.RecordingDir)
	if err != nil {
		_ = zapLog.Sync()
		return "", err
	}
	if err := os.MkdirAll(recordingDir, 0o755); err != nil {
		_ = zapLog.Sync()
		return "", err
	}
	return recordingDir, nil
}

// openDatabases 打开权限库与监控库两个 gorm 会话，并按配置设置权限库连接池。
//
// 参数 Parameters:
//   - cfg (Config): 已规范化的配置。
//   - zapLog (*zap.Logger): 已装配的日志器。
//
// 返回 Returns:
//   - webDB (*gorm.DB): 权限库会话（sa_system_*，已配置连接池）。
//   - monitorDB (*gorm.DB): 监控库会话（agents/alerts/...）。
//   - err (error): 打开失败时返回非 nil。
func openDatabases(cfg Config, zapLog *zap.Logger) (*gorm.DB, *gorm.DB, error) {
	webDB, err := gorm.Open(postgres.Open(postgresDSN(cfg.Postgres)), &gorm.Config{Logger: gormLogger()})
	if err != nil {
		_ = zapLog.Sync()
		return nil, nil, err
	}
	webSQLDB, err := webDB.DB()
	if err != nil {
		_ = zapLog.Sync()
		return nil, nil, err
	}
	// 并发不再被锁死：原 SQLite 实现把连接数限制为 1，所有请求串行排队，
	// 并发一高就撞 busy_timeout 报 database is locked。PostgreSQL 支持真正的并发连接，
	// 这里按配置放开连接池（默认 20 个连接 / 5 个空闲 / 1800s 存活）。
	webSQLDB.SetMaxOpenConns(cfg.Postgres.MaxOpenConns)
	webSQLDB.SetMaxIdleConns(cfg.Postgres.MaxIdleConns)
	webSQLDB.SetConnMaxLifetime(time.Duration(cfg.Postgres.ConnMaxLifetimeSeconds) * time.Second)

	monitorDB, err := gorm.Open(postgres.Open(postgresDSN(cfg.Postgres)), &gorm.Config{Logger: gormLogger()})
	if err != nil {
		_ = zapLog.Sync()
		return nil, nil, err
	}
	return webDB, monitorDB, nil
}

// setupRemoteAndJobs 装配远程运维（SSH 终端 / RDP / VNC）、批量管理与计划任务服务。
//
// 返回 SSH 主机密钥 TOFU 的指纹记录器：事件中心处置执行器复用同一份
// （五处 SSH 连接点共用同一份指纹记录与策略）。
//
// 与拆分前一致：本阶段的失败路径只刷盘返回，不调用 Close。
//
// 参数 Parameters:
//   - recordingDir (string): 会话录像目录绝对路径。
//   - zapLog (*zap.Logger): 已装配的日志器。
//
// 返回 Returns:
//   - sshHostPins (*remote.SSHHostPins): 主机指纹记录器；insecure 策略下为 nil。
//   - err (error): 装配失败时返回非 nil。
func (a *App) setupRemoteAndJobs(recordingDir string, zapLog *zap.Logger) (*remote.SSHHostPins, error) {
	cfg := a.cfg
	// 远程运维服务：SSH 终端与会话审计 + RDP/VNC 远程桌面。
	// VNC 与 RDP 各自支持两种承载：native（内置客户端直连目标机，默认，无需
	// guacd）与 guacd（经 guacd 代理）。RDP native 由 rdpcore 承载。
	// 远程桌面完全未启用（guac.enabled=false 且 rdp_mode 非 native）时
	// guac.Client 为 nil，相关入口对前端隐藏。
	vncPinsFile, err := filepath.Abs(cfg.Guac.VncPinsFile)
	if err != nil {
		_ = zapLog.Sync()
		return nil, err
	}
	// SSH 主机密钥 TOFU（评审 P1-4）：默认加载 pins 文件注入 remote 服务与事件中心
	// 处置执行器（五处 SSH 连接点共用同一份指纹记录与策略）；只有显式配置
	// remote.ssh_host_key_policy=insecure（config 归一化后保留原值）才跳过校验。
	var sshHostPins *remote.SSHHostPins
	if cfg.Remote.SSHHostKeyPolicy == remote.SSHHostKeyPolicyInsecure {
		zapLog.Warn("SSH 主机密钥校验已关闭（remote.ssh_host_key_policy=insecure）", zap.String("risk", "MITM"))
	} else {
		sshPinsFile, err := filepath.Abs(cfg.Remote.SSHHostPinsFile)
		if err != nil {
			_ = zapLog.Sync()
			return nil, err
		}
		sshHostPins = remote.NewSSHHostPins(sshPinsFile)
	}
	guacOptions := remote.GuacOptions{
		VNCMode:             cfg.Guac.VNCMode,
		RDPMode:             cfg.Guac.RDPMode,
		RDPStandardFallback: cfg.Guac.RDPStandardFallback != nil && *cfg.Guac.RDPStandardFallback,
		RDPTLSFallback:      cfg.Guac.RDPTLSFallback != nil && *cfg.Guac.RDPTLSFallback,
		VncPinsFile:         vncPinsFile,
		LocalRecordingDir:   cfg.Guac.LocalRecordingDir,
		RecordingEnabled:    cfg.Guac.RecordingEnabled,
		DialTimeout:         time.Duration(cfg.Guac.ConnectTimeoutSeconds) * time.Second,
		HandshakeTimeout:    time.Duration(cfg.Guac.HandshakeTimeoutSeconds) * time.Second,
		IdleTimeout:         time.Duration(cfg.Guac.IdleTimeoutSeconds) * time.Second,
	}
	if cfg.Guac.Enabled {
		guacOptions.Client = remote.NewGuacdClient(
			cfg.Guac.Address,
			time.Duration(cfg.Guac.ConnectTimeoutSeconds)*time.Second,
			cfg.Guac.RecordingEnabled,
			cfg.Guac.RecordingDirInGuacd,
		)
	}
	a.remote = remote.New(a.monitorDB, cfg.Remote.SecretKey, recordingDir, guacOptions)
	// SSH 主机密钥策略注入：pins 为 nil 即 insecure（不校验）。
	a.remote.SetSSHHostPins(sshHostPins)
	// Agent 主机控制通道（SSH 未配置时的降级路径）：经 Collector 管理 API 桥接到 Agent 本机。
	a.remote.SetAgentControl(remote.NewAgentControlClient(
		cfg.Collector.AdminURL, cfg.Collector.InsecureTLS, cfg.Collector.TimeoutSeconds, cfg.Collector.AdminToken))
	// 批量管理服务：复用 remote 的 SSH / Agent 控制通道路由。
	a.batch = batch.New(a.monitorDB, a.remote)
	a.k8s = k8s.New(a.monitorDB, a.remote)
	// Pod 资源使用来自节点 Telegraf 的官方 kubernetes 插件，经既有时序库查询读取。
	a.k8s.SetMetricsReader(a.monitor)
	a.jobSvc = job.New(a.monitorDB, a.webDB, cfg.Influx.URL, cfg.Influx.Token, cfg.Influx.Organization, cfg.Influx.Bucket,
		cfg.BackupDir, job.PostgresConfig{
			Host: cfg.Postgres.Host, Port: cfg.Postgres.Port, User: cfg.Postgres.User,
			Password: cfg.Postgres.Password, Database: cfg.Postgres.Database, SSLMode: cfg.Postgres.SSLMode,
		})
	return sshHostPins, nil
}

// runStartupMigrations 执行权限库与监控库各模块的幂等迁移，修正遗留的远程桌面会话，
// 并注册录像保留清理任务。任一迁移失败即返回错误（调用方负责 Close 后启动失败）。
//
// 参数 Parameters:
//   - zapLog (*zap.Logger): 已装配的日志器。
//
// 返回 Returns:
//   - err (error): 任一迁移失败时返回非 nil。
func (a *App) runStartupMigrations(zapLog *zap.Logger) error {
	if err := a.migrate(); err != nil {
		return err
	}
	// 监控库上的远程运维表迁移（幂等；监控库已连接，失败则启动失败）。
	if err := a.remote.Migrate(); err != nil {
		return err
	}
	// 批量管理表迁移（幂等；同时把上次异常退出遗留的 running 任务标记为失败）。
	if err := a.batch.Migrate(); err != nil {
		return err
	}
	if err := a.k8s.Migrate(); err != nil {
		return err
	}
	// 远程桌面对账：进程被强杀时 defer 不会执行，会把会话永久留在 active，
	// 让审计列表看起来永远有会话在进行中。启动时修正一次。
	if affected, err := a.remote.ReconcileOrphanSessions(); err != nil {
		zapLog.Warn("修正遗留的远程桌面会话失败", zap.Error(err))
	} else if affected > 0 {
		zapLog.Info("已修正遗留的远程桌面会话", zap.Int64("count", affected))
	}
	// 远程桌面录像的保留清理：需要访问 remote 服务，因此在装配阶段以闭包注册。
	// 对应 sa_job 里 invoke_target = cleanGuacRecordings 的记录（可在「计划任务」页配置周期）。
	a.jobSvc.RegisterTask("cleanGuacRecordings", func(_ context.Context, _ *job.Service) (string, error) {
		removed, err := a.remote.CleanupRecordings(a.cfg.Guac.RetentionDays)
		if err != nil {
			return "", err
		}
		if removed == 0 {
			return "没有需要清理的远程桌面录像", nil
		}
		return fmt.Sprintf("已清理过期远程桌面录像 %d 个", removed), nil
	})
	if err := a.jobSvc.Migrate(); err != nil {
		return err
	}
	return nil
}

// setupSecurityAndAI 装配 AI 服务与主机安全中心，并注入终端 AI 助手的平台依赖。
//
// 参数 Parameters:
//   - err (error): 任一模块迁移失败时返回非 nil。
func (a *App) setupSecurityAndAI() error {
	cfg := a.cfg
	// AI 服务：大模型服务商配置与助手设置（表建在权限库；密钥加密与 remote 同源）。
	a.aiSvc = ai.New(a.webDB, cfg.Remote.SecretKey)
	if err := a.aiSvc.Migrate(); err != nil {
		return err
	}
	// 主机安全中心：表建在监控库，后台巡检循环随 RunSecurityLoop 启动。
	// OnSignal 把中心本机的 FIM 变更与威胁发现接进事件中心（对齐 OpsMini
	// SecurityMonitor → sentinel 的接线）；闭包在信号发生时才解引用
	// a.eventCenter，装配顺序无要求。
	a.securitySvc = securitysvc.New(a.monitorDB, securitysvc.Options{
		PanelPort: panelPortFromAddr(cfg.HTTPAddress),
		DataDir:   cfg.ReportsDir,
		OnSignal: func(sig securitysvc.SecuritySignal) {
			if a.eventCenter == nil {
				return
			}
			a.eventCenter.Publish(eventcenter.Signal{
				Kind:        sig.Kind,
				Source:      sig.Source,
				Subject:     sig.Subject,
				Family:      eventcenter.FamilySecurity,
				Fingerprint: sig.Fingerprint,
				Severity:    sig.Severity,
				Message:     sig.Message,
				Evidence:    sig.Evidence,
				Tags:        "source:" + sig.Source + ",scenario:host-security",
				AgentName:   "本机",
				ObservedAt:  time.Now(),
			})
		},
	})
	if err := a.securitySvc.Migrate(); err != nil {
		return err
	}
	// 远程扫描触发客户端（未配置 collector.admin_url 时为 nil，端点明确提示）。
	a.scanTrigger = newScanTrigger(cfg.Collector.AdminURL, cfg.Collector.AdminToken, cfg.Collector.InsecureTLS, cfg.Collector.TimeoutSeconds)
	// AI 报告归档目录。
	a.aiSvc.SetReportsDir(cfg.ReportsDir)
	// AI 巡检任务运行器：job 服务经闭包调用 AI 无人值守巡检（批次 1c）。
	registerAgentRunner(a.jobSvc, a.aiSvc)
	// 终端 AI 助手：注入平台依赖（SSH 终端注册表 + 监控查询 + VNC 截图/操作）。
	// DataDirs 是平台自身落盘目录的集合，L3 护栏据此启用面板自保护。
	a.aiSvc.WireChat(ai.ChatDeps{
		Remote:   a.remote,
		Monitor:  a.monitor,
		K8s:      a.k8s,
		DataDirs: platformDataDirs(cfg),
		SecurityStatus: func() (string, error) {
			return a.securitySvc.SecurityStatusMarkdown(context.Background())
		},
		AgentsSecurity: func() (string, error) {
			return a.securitySvc.AgentsSecuritySummary(context.Background())
		},
		AgentSecurity: func(agentID string) (string, error) {
			return a.securitySvc.AgentSecurityMarkdown(context.Background(), agentID)
		},
		DesktopScreenshot: func(sessionID uint) ([]byte, int, int, error) {
			session, ok := a.remote.VNCSessionByID(sessionID)
			if !ok {
				return nil, 0, 0, fmt.Errorf("VNC 会话不可用或已断开")
			}
			return session.ScreenshotPNG()
		},
		DesktopAct: func(sessionID uint, action, text, key string, x, y int) error {
			handle, ok := a.remote.VNCSessionByID(sessionID)
			if !ok {
				return fmt.Errorf("VNC 会话不可用或已断开")
			}
			return ai.RunDesktopAct(handle, action, text, key, x, y)
		},
	})
	return nil
}

// setupResourceAlerts 装配资源告警评估与告警通知渠道（评估协程常驻）。
//
// 参数 Parameters:
//
// 返回 Returns:
//   - alertService (*resourcealert.Service): 资源告警评估服务（告警 AI 分析接线用）。
//   - err (error): 任一迁移失败时返回非 nil。
func (a *App) setupResourceAlerts() (*resourcealert.Service, error) {
	cfg := a.cfg
	// 资源告警：规则表与告警表建在监控库上（与 collector 同库），评估协程常驻。
	alertStore := resourcealert.NewStore(a.monitorDB)
	alertService, err := resourcealert.New(alertStore, a.influx,
		cfg.Influx.Organization, cfg.Influx.Bucket, a.events, cfg.Alert.ToOptions(), slog.Default())
	if err != nil {
		return nil, err
	}
	a.resourceAlert = alertService
	if err := a.resourceAlert.Migrate(); err != nil {
		return nil, err
	}
	// 告警通知：渠道表与发送日志建在监控库（与告警同库，便于一次查询拿到「告警 + 发了没」）。
	// 凭据加密密钥复用 remote.secret_key（未配置时回退 jwt.secret），与 SSH 凭据同一套。
	notifyStore := notify.NewStore(a.monitorDB)
	if err := notifyStore.Migrate(); err != nil {
		return nil, err
	}
	a.alertNotify = notify.New(notifyStore, notify.Options{SecretKey: cfg.Remote.SecretKey}, slog.Default())
	a.resourceAlert.SetNotifier(a.alertNotify)
	a.resourceAlert.Start()
	return alertService, nil
}

// setupEventCenter 装配事件中心，并把 SSH 主机指纹记录复用给处置执行器。
//
// 参数 Parameters:
//   - sshHostPins (*remote.SSHHostPins): 主机指纹记录器；insecure 策略下为 nil（不注入）。
//
// 返回 Returns:
//   - err (error): 迁移失败时返回非 nil。
func (a *App) setupEventCenter(sshHostPins *remote.SSHHostPins) error {
	// 事件中心：ec_* 表建在监控库，审批镜像读权限库，处置动作经 remote 的 SSH 凭据。
	// 感知管线（总线/聚合/策略引擎）与后台循环随 RunEventCenter 启动。
	a.eventCenter = eventcenter.New(a.monitorDB, a.webDB, eventcenter.Options{
		Enabled:   true,
		Learning:  false,
		Creds:     a.remote,
		AgentExec: a.remote,
	})
	// Kubernetes Warning 事件作为只读信号来源进入事件中心；该场景不可建处置策略。
	if a.k8s != nil {
		a.eventCenter.SetK8sEventSource(a.k8s)
	}
	// 事件中心处置动作的 SSH 连接复用同一份主机指纹记录（TOFU，评审 P1-4）；
	// insecure 策略下 sshHostPins 为 nil，不注入即保留旧行为（不校验）。
	if a.eventCenter.Exec != nil && sshHostPins != nil {
		a.eventCenter.Exec.SetHostKeyCallback(sshHostPins.HostKeyCallback())
	}
	if err := eventcenter.Migrate(a.monitorDB); err != nil {
		return err
	}
	a.eventCenter.SyncEngineSettings()
	// 事件中心通知：等待人工确认 / 处置完成时广播到全部启用的通知渠道
	//（面板渠道始终可见；外部渠道按「告警通知」页已启用的配置发送）。
	if a.alertNotify != nil && a.eventCenter.Engine != nil {
		a.eventCenter.Engine.Notify = func(inc eventcenter.Incident, text string) {
			level := "warning"
			if inc.Severity == eventcenter.SeverityCritical {
				level = "critical"
			}
			host := inc.AgentName
			if host == "" {
				host = inc.AgentID
			}
			a.alertNotify.Broadcast(resourcealert.NotifyMessage{
				Level: level,
				Event: "eventcenter",
				Title: "自主处置：" + inc.Title,
				Body:  text,
				Text:  text,
				Agent: host,
			})
		}
	}
	if a.eventCenter.Camp != nil && a.alertNotify != nil {
		a.eventCenter.Camp.Notify = func(camp eventcenter.Campaign, incidents []eventcenter.Incident) {
			a.alertNotify.Broadcast(resourcealert.NotifyMessage{
				Level: "critical",
				Event: "eventcenter",
				Title: "疑似攻击链：" + camp.Title,
				Body:  camp.Narrative,
				Text:  camp.Narrative,
			})
		}
	}
	// 自主处置 Runner：事件按策略唤醒 AI Agent（shadow 调查 / assist 挂起 /
	// auto 白名单自动），运行产物归档 HTML 报告并写回事件（report_rel）。
	a.wireEventRunner()
	return nil
}

// setupChangeTracking 装配变更感知事实层（7+1 张 change_* 表），
// 并接线事件中心的信号分发、攻击链关联与变更类只读 AI 工具。
//
// 返回 Returns:
//   - err (error): 构建或迁移失败时返回非 nil。
func (a *App) setupChangeTracking() error {
	cfg := a.cfg
	// 变更感知：事实层建在监控库（与告警、事件中心同库，便于一次查询拿到
	// 「变更 → 复核 → 关联事件」）。7+1 张 change_* 表由 Migrate 幂等创建。
	var restoreRemote func(change.RestoreSpec, change.ChangeEvent, change.ChangeSnapshot) (change.RestoreResult, error)
	if restorer := newChangeRestorePusher(cfg.Collector.AdminURL, cfg.Collector.AdminToken, cfg.Collector.InsecureTLS, cfg.Collector.TimeoutSeconds); restorer != nil {
		restoreRemote = restorer.Restore
	}
	changeSvc, err := change.New(a.monitorDB, change.Options{
		DataDir:             changeDataRoot(cfg),
		DiffQuotaBytes:      change.DefaultDiffQuotaBytes,
		Incidents:           &changeIncidentCounter{db: a.monitorDB},
		IncidentFinder:      &changeIncidentFinder{db: a.monitorDB},
		Metrics:             &changeMetricSource{monitor: a.monitor, db: a.monitorDB},
		MaintenanceInterval: 6 * time.Hour,
		RestoreRemote:       restoreRemote,
		Logger:              slog.Default(),
	})
	if err != nil {
		return err
	}
	if err := changeSvc.Migrate(); err != nil {
		return err
	}
	a.changeSvc = changeSvc
	if pusher := newChangeSettingsPusher(cfg.Collector.AdminURL, cfg.Collector.AdminToken, cfg.Collector.InsecureTLS, cfg.Collector.TimeoutSeconds, a.monitorDB); pusher != nil {
		a.pushChangeSettings = pusher.Push
	}
	// 订阅事件中心的感知队列：变更信号在读干时分发一份给事实层。
	// 不让 change 自己读队列，是因为 drainQueue 读完即删，双消费者会互相抢数据。
	a.eventCenter.SetChangeSink(newChangeSink(changeSvc))
	// 攻击链关联：可疑变更（复核 suspicious + 持久化路径）在链上已有 execution/c2
	// 时可作为 persistence 阶段并入（对齐 OpsMini 的「已并入攻击链」）。
	if a.eventCenter.Camp != nil {
		a.eventCenter.Camp.ChangeStage = func(inc eventcenter.Incident) (string, bool) {
			if inc.Family != eventcenter.FamilyChange || strings.TrimSpace(inc.Subject) == "" {
				return "", false
			}
			ev := changeSvc.Store().LatestByObject(inc.AgentID, inc.Subject, "")
			if ev.ID == "" {
				return "", false
			}
			verdict := ""
			if rev := changeSvc.Store().ReviewFor(inc.AgentID, ev.ID); rev != nil {
				verdict = rev.Verdict
			}
			return change.ChainStage(ev.Kind, ev.ObjectKey, verdict)
		}
	}
	// 事件分析证据注入相关变更（仅元数据 Brief，不含配置正文）。
	if a.eventCenter.Engine != nil {
		a.eventCenter.Engine.RelatedChanges = func(inc eventcenter.Incident) []string {
			return changeSvc.RelatedForIncidentBrief(inc.ID)
		}
	}
	// 变更类只读 AI 工具（change_history / change_diff）。
	a.aiSvc.WireChange(
		func(agentID, kind, object string, since time.Time, limit int) ([]change.ChangeEvent, error) {
			events, _, err := changeSvc.Store().List(change.Filter{
				AgentID: agentID, Kind: kind, Keyword: object, Since: since, Page: 1, PageSize: limit,
			})
			return events, err
		},
		func(agentID, changeID string) (change.Detail, error) {
			return changeSvc.Detail(agentID, changeID)
		},
	)
	changeSvc.Start()
	return nil
}

// wireAlertAnalysis 把告警详情（归因快照 + 状态流转）映射成 AI 服务的分析上下文，
// 并在资源告警首次触发时自动发起分析（按 dedup_key 限流，复用同一条分析管线）。
//
// 参数 Parameters:
//   - alertService (*resourcealert.Service): 资源告警评估服务。
func (a *App) wireAlertAnalysis(alertService *resourcealert.Service) {
	// 告警 AI 分析：把告警详情（归因快照 + 状态流转）映射成 AI 服务的分析上下文。
	// 放在 alertService 建好之后，因为 WireChat 时告警服务还不存在，没法并进 ChatDeps。
	a.aiSvc.WireAlertAnalysis(func(alertID uint) (ai.AlertAnalysisContext, error) {
		detail, err := alertService.Store().AlertDetail(alertID)
		if err != nil {
			return ai.AlertAnalysisContext{}, err
		}
		ctx := ai.AlertAnalysisContext{
			AlertID:      detail.Alert.ID,
			AgentID:      detail.Alert.AgentID,
			MetricKey:    detail.Alert.MetricKey,
			TargetID:     detail.Alert.TargetID,
			DedupKey:     detail.Alert.DedupKey,
			State:        detail.Alert.State,
			Level:        detail.Alert.Level,
			CurrentValue: detail.Alert.CurrentValue,
			FirstFiredAt: ai.FormatAlertTime(detail.Alert.FirstFiredAt),
			RepeatCount:  detail.Alert.RepeatCount,
			DetailsJSON:  detail.Alert.DetailsJSON,
		}
		for _, ev := range detail.Events {
			ctx.Events = append(ctx.Events, ai.AlertAnalysisEvent{
				Event:     ev.Event,
				FromState: ev.FromState,
				ToState:   ev.ToState,
				Value:     ev.Value,
				CreatedAt: ai.FormatAlertTime(ev.CreatedAt),
			})
		}
		return ctx, nil
	})
	// 告警自动 AI 分析：资源告警首次触发（fired）时自动发起分析，
	// 按 dedup_key 限流（未闭合前不重复分析）；复用同一条分析管线。
	wireAlertAutoAnalysis(a.resourceAlert, a.aiSvc)
}

// setupRuntimeStores 装配验证码 / WS 票据存储、业务缓存、IP 归属地查询器与 HTTP 路由。
// 调用前提：全部迁移已完成——此后无错误返回路径，避免清理协程泄漏。
func (a *App) setupRuntimeStores() {
	cfg := a.cfg
	// 验证码与 WS 票据（评审 P1-9）：Redis 启用且可达时两个存储都走 Redis
	// （多实例部署共享「一次性」语义）；否则退化为进程内实现，接口不变。
	a.sessionRedis = a.newSessionRedisClient()
	if a.sessionRedis != nil {
		a.captcha = captcha.NewRedisStore(a.sessionRedis, cfg.Cache.Prefix,
			cfg.Captcha.Length, time.Duration(cfg.Captcha.TTLSeconds)*time.Second)
		a.remote.SetTicketStore(remote.NewRedisTicketStore(a.sessionRedis, cfg.Cache.Prefix))
		a.log.Info("验证码与连接票据已启用 Redis 存储（多实例共享）", zap.String("prefix", cfg.Cache.Prefix))
	} else {
		a.captcha = captcha.NewMemoryStore(cfg.Captcha.Length,
			time.Duration(cfg.Captcha.TTLSeconds)*time.Second, cfg.Captcha.MaxItems)
	}
	a.businessCache = a.newBusinessCache()
	a.locations = a.newIPLocator()
	a.router = a.newRouter()
}

// newSessionRedisClient 创建验证码与 WS 票据共用的 Redis 客户端。
//
// 装配策略（评审 P1-9）：redis.enabled=true 且启动时 PING 可达才返回客户端
// （登录验证码与票据是关键路径，启动期就确认可用性，避免「配了 Redis 却在
// 静默降级」）；未启用或不可达时返回 nil，两个存储退化为进程内实现。
//
// 返回 Returns:
//   - client (*redis.Client): Redis 客户端；未启用或不可达时为 nil。
func (a *App) newSessionRedisClient() *redis.Client {
	if !a.cfg.Redis.Enabled {
		return nil
	}
	client := redisx.NewClient(redisx.Config{
		Addr:     a.cfg.Redis.Addr,
		Username: a.cfg.Redis.Username,
		Password: a.cfg.Redis.Password,
		DB:       a.cfg.Redis.DB,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		slog.Warn("Redis 不可达，验证码与连接票据退化为进程内存储（多实例部署时请修复 redis 配置，"+
			"否则登录验证码/票据会随机失败）", "addr", a.cfg.Redis.Addr, "error", err)
		_ = client.Close()
		return nil
	}
	return client
}

// newBusinessCache 创建业务缓存：配置了 Redis 就走 Redis，否则退化为进程内 TTL 缓存。
//
// 返回 Returns:
//   - store (*cachestore.Store): 业务缓存；cache.enabled=false 时返回 nil（直连数据库）。
func (a *App) newBusinessCache() *cachestore.Store {
	if !a.cfg.CacheEnabled() {
		return nil
	}
	var client *redis.Client
	if a.cfg.Redis.Enabled {
		client = redisx.NewClient(redisx.Config{
			Addr:     a.cfg.Redis.Addr,
			Username: a.cfg.Redis.Username,
			Password: a.cfg.Redis.Password,
			DB:       a.cfg.Redis.DB,
		})
	}
	return cachestore.New(client, a.cfg.Cache.Prefix,
		time.Duration(a.cfg.Cache.TTLSeconds)*time.Second)
}

// newLoginGuard 创建登录失败锁定守卫：账号与来源 IP 两个维度的失败计数存缓存，
// 计数键 TTL 即锁定时长，到期自动解锁（无需巡检任务）。
//
// 存储优先级：业务缓存（cache.enabled=true）→ 单独的 Redis / 进程内缓存。
// 即 cache.enabled=false 但 redis.enabled=true 时，锁定仍存 Redis（多实例共享）。
//
// 返回 Returns:
//   - guard (*loginguard.Guard): 登录锁定守卫。
func (a *App) newLoginGuard() *loginguard.Guard {
	lockout := time.Duration(a.cfg.Protection.LockoutMinutes) * time.Minute
	store := a.businessCache
	if store == nil {
		var client *redis.Client
		if a.cfg.Redis.Enabled {
			client = redisx.NewClient(redisx.Config{
				Addr:     a.cfg.Redis.Addr,
				Username: a.cfg.Redis.Username,
				Password: a.cfg.Redis.Password,
				DB:       a.cfg.Redis.DB,
			})
		}
		store = cachestore.New(client, a.cfg.Cache.Prefix, lockout)
	}
	return loginguard.New(store, loginguard.Options{
		Limit:   a.cfg.Protection.LoginFailureLimit,
		Lockout: lockout,
		LockIP:  a.cfg.ProtectionLockoutIP(),
	})
}

// newIPLocator 创建 IP 归属地查询器（结果写入业务缓存，便于在缓存管理页查看与清理）。
//
// 返回 Returns:
//   - resolver (*iploc.Resolver): 归属地查询器。
func (a *App) newIPLocator() *iploc.Resolver {
	cfg := a.cfg
	return iploc.New(iploc.Config{
		Enabled:       cfg.IPLocationEnabled(),
		Provider:      cfg.IPLocation.Provider,
		Endpoint:      cfg.IPLocation.Endpoint,
		Timeout:       time.Duration(cfg.IPLocation.TimeoutSeconds) * time.Second,
		SyncWait:      time.Duration(cfg.IPLocation.SyncWaitMs) * time.Millisecond,
		CacheTTL:      time.Duration(cfg.IPLocation.CacheTTLHours) * time.Hour,
		PrivateLabel:  cfg.IPLocation.PrivateLabel,
		DisabledLabel: cfg.IPLocation.DisabledLabel,
		UnknownLabel:  cfg.IPLocation.UnknownLabel,
	}, a.businessCache)
}

// newRouter 装配全部控制器与中间件。
//
// 依赖方向：app 构造 service 与控制器并注入 router；router 只依赖 api 层与 permission。
//
// 返回 Returns:
//   - engine (*gin.Engine): 已完成中间件与路由注册的 Gin 引擎。
func (a *App) newRouter() *gin.Engine {
	// 领域操作层
	userLogic := logic.NewUserLogic(a.webDB)
	roleLogic := logic.NewRoleLogic(a.webDB)
	deptLogic := logic.NewDeptLogic(a.webDB)
	menuLogic := logic.NewMenuLogic(a.webDB)
	postLogic := logic.NewPostLogic(a.webDB)
	dictLogic := logic.NewDictLogic(a.webDB)
	configLogic := logic.NewConfigLogic(a.webDB)
	noticeLogic := logic.NewNoticeLogic(a.webDB)
	logLogic := logic.NewLogLogic(a.webDB)
	authLogic := logic.NewAuthLogic(a.webDB)
	attachmentLogic := logic.NewAttachmentLogic(a.webDB)

	// 权限服务
	perms := permission.New(a.webDB)

	// 缓存管理：进程内缓存 +（可选）Redis
	a.caches = a.newCacheManager(perms)
	cacheService := service.NewCacheService(a.caches)

	// 应用服务层
	// 会话失效登记：强退后让 access token 立即失效（Redis 可用时跨实例共享）。
	sessionGuard := session.NewGuard(a.businessCache)
	authService := service.NewAuthService(authLogic, perms, service.TokenConfig{
		Secret:        a.cfg.JWT.Secret,
		AccessSeconds: a.cfg.JWT.AccessSeconds,
		RefreshDays:   a.cfg.JWT.RefreshDays,
	}, a.locations, sessionGuard, a.newLoginGuard())
	userService := service.NewUserService(userLogic, deptLogic, perms)
	roleService := service.NewRoleService(roleLogic, perms)
	deptService := service.NewDeptService(deptLogic)
	menuService := service.NewMenuService(menuLogic, roleLogic, userLogic, perms)
	postService := service.NewPostService(postLogic)
	dictService := service.NewDictService(dictLogic, a.events, a.businessCache)
	configService := service.NewConfigService(configLogic, a.businessCache)
	noticeService := service.NewNoticeService(noticeLogic)
	logService := service.NewLogService(logLogic)
	onlineService := service.NewOnlineService(authLogic, authService)
	// 启动预热：把全量系统配置写入缓存（失败只告警，不影响启动）。
	if err := configService.PrimeCache(context.Background()); err != nil {
		slog.Warn("webserver 配置缓存预热失败", "error", err)
	}
	attachmentService := service.NewAttachmentService(attachmentLogic, service.UploadConfig{
		Dir:               a.cfg.Upload.Dir,
		URLPrefix:         a.cfg.Upload.URLPrefix,
		MaxSizeMB:         a.cfg.Upload.MaxSizeMB,
		BlockedExtensions: a.cfg.Upload.BlockedExtensions,
	})

	// 控制器层
	authAPI := v1.NewAuthAPI(authService, a.captcha, v1.CaptchaConfig{
		Enabled: a.cfg.CaptchaEnabled(),
		Width:   a.cfg.Captcha.Width,
		Height:  a.cfg.Captcha.Height,
	})
	// 对外 MCP 端点处理器：动态按当前设置取用，配置保存后无需重启即生效。
	mcpHandler := a.aiSvc.MCPHTTPHandler()
	return apiRouter.New(apiRouter.Deps{
		Protection: middleware.ProtectionConfig{
			Enabled:           a.cfg.Protection.Enabled,
			APIRequests:       a.cfg.Protection.APIRequests,
			APIWindow:         time.Duration(a.cfg.Protection.APIWindowSeconds) * time.Second,
			LoginRequests:     a.cfg.Protection.LoginRequests,
			LoginWindow:       time.Duration(a.cfg.Protection.LoginWindowSeconds) * time.Second,
			Blacklist:         a.cfg.Protection.Blacklist,
			Whitelist:         a.cfg.Protection.Whitelist,
			TrustProxyHeaders: a.cfg.Protection.TrustProxyHeaders,
		},
		Auth:             authAPI,
		Users:            v1.NewUserAPI(userService),
		Roles:            v1.NewRoleAPI(roleService),
		Depts:            v1.NewDeptAPI(deptService),
		Menus:            v1.NewMenuAPI(menuService),
		Posts:            v1.NewPostAPI(postService),
		Dicts:            v1.NewDictAPI(dictService),
		Configs:          v1.NewConfigAPI(configService),
		Notices:          v1.NewNoticeAPI(noticeService),
		Logs:             v1.NewLogAPI(logService),
		Attachments:      v1.NewAttachmentAPI(attachmentService),
		Caches:           v1.NewCacheAPI(cacheService),
		Online:           v1.NewOnlineAPI(onlineService),
		UploadDir:        a.cfg.Upload.Dir,
		UploadURLPrefix:  a.cfg.Upload.URLPrefix,
		Monitor:          v1.NewMonitorAPI(a.monitor, a.events).WithAgentPurger(a.PurgeAgent).WithDocker(a.remote),
		Remote:           v1.NewRemoteAPI(a.remote),
		Batch:            v1.NewBatchAPI(a.batch),
		K8s:              v1.NewK8sAPI(a.k8s),
		AlertRules:       v1.NewAlertRuleAPI(a.resourceAlert).WithNotify(a.alertNotify),
		AlertNotify:      v1.NewNotifyAPI(a.alertNotify),
		Changes:          v1.NewChangeAPI(a.changeSvc, a.pushChangeSettings),
		DangerousCommand: v1.NewDangerousCommandAPI(a.remote),
		Job:              v1.NewJobAPI(a.jobSvc),
		JobLog:           v1.NewJobLogAPI(a.jobSvc),
		Ai:               v1.NewAiAPI(a.aiSvc),
		Security:         v1.NewSecurityAPI(a.securitySvc, a.scanTrigger),
		EventCenter:      v1.NewEventCenterAPI(a.eventCenter),
		AuthService:      authService,
		Perms:            perms,
		OperateLog:       middleware.OperateLog(a.webDB, a.locations),
		AccessLog:        a.cfg.AccessLog,
		Print:            a.printAccessLog,
		// 安全中间件：CORS 复用 pkg/middleware 的原版组件。
		MCPHandler:    mcpHandler,
		CORSConfig:    a.cfg.Middleware.CORS,
		CSRFConfig:    middleware.CSRFConfig{Enabled: a.cfg.XSRFEnabled(), AllowOrigins: a.cfg.XSRFAllowOrigins()},
		XSSEnabled:    a.cfg.XSSEnabled(),
		DemoEnabled:   a.cfg.DemoEnabled,
		DemoWhitelist: a.cfg.DemoWhitelist,
	})
}

// printAccessLog 输出一条访问日志：控制台保持原有彩色格式，同时落一份到 zap（logs 目录）。
//
// 参数 Parameters:
//   - message (string): 已格式化的访问日志内容。
func (a *App) printAccessLog(message string) {
	printAccessLog(message)
	if a.log != nil {
		a.log.Info("http access", zap.String("line", message))
	}
}

// newCacheManager 装配缓存管理器：Redis（可配置启用）与进程内缓存（权限快照、登录验证码）。
//
// 参数 Parameters:
//   - perms (*permission.Service): 权限服务，用于暴露权限快照缓存。
//
// 返回 Returns:
//   - manager (*cache.Manager): 缓存管理器。
func (a *App) newCacheManager(perms *permission.Service) *cache.Manager {
	var redisSource *cache.RedisSource
	if a.cfg.Redis.Enabled {
		// 复用 pkg/redisx 的 go-redis 客户端装配；每个库一个客户端。
		redisSource = cache.NewRedisSource(redisx.Config{
			Addr:     a.cfg.Redis.Addr,
			Username: a.cfg.Redis.Username,
			Password: a.cfg.Redis.Password,
			DB:       a.cfg.Redis.DB,
		}, a.cfg.Redis.Databases, a.cfg.Redis.ScanLimit,
			time.Duration(a.cfg.Redis.TimeoutSeconds)*time.Second, a.customCacheGroups())
	}
	sources := newCacheSources(perms, a.captcha)
	// 业务缓存走 Redis 时其键由 Redis 来源展示，只有进程内后端才需要单独挂载。
	if a.businessCache != nil && a.businessCache.Backend() == cachestore.BackendMemory {
		sources = append(sources, businessCacheSource{store: a.businessCache})
	}
	return cache.NewManager(redisSource, sources...)
}

// customCacheGroups 把配置里的自定义缓存分组转换为缓存模块的分组定义。
//
// 返回 Returns:
//   - groups ([]cache.CustomGroup): 自定义分组。
func (a *App) customCacheGroups() []cache.CustomGroup {
	groups := make([]cache.CustomGroup, 0, len(a.cfg.Redis.Groups))
	for _, group := range a.cfg.Redis.Groups {
		name := strings.TrimSpace(group.Name)
		pattern := strings.TrimSpace(group.Pattern)
		if name == "" || pattern == "" {
			continue
		}
		groups = append(groups, cache.CustomGroup{Name: name, Pattern: pattern})
	}
	return groups
}

// slogWriter 把 GORM 的日志桥接到 slog，统一 webserver 的日志出口。
type slogWriter struct{}

// Printf 输出一条 GORM 日志（GORM 已在内部按级别过滤）。
//
// 参数 Parameters:
//   - format (string): 消息模板，由 GORM logger 传入。
//   - args (...any): 模板参数。
func (slogWriter) Printf(format string, args ...any) {
	slog.Warn(strings.TrimSpace(fmt.Sprintf(format, args...)))
}

// gormLogger 返回统一配置的 GORM 日志器。
//
// 关键点：忽略 ErrRecordNotFound。系统大量使用「查询未命中即回源/新建」的模式
// （如按用户名探测用户是否存在、按 token_hash 校验刷新令牌），未命中属于正常路径，
// 若保留 GORM 默认行为会在滚动日志里刷出大量红色 record not found。
//
// 返回 Returns:
//   - logger (logger.Interface): 已关闭 not-found 日志、保留慢查询与错误输出的日志器。
func gormLogger() logger.Interface {
	return logger.New(slogWriter{}, logger.Config{
		SlowThreshold:             500 * time.Millisecond,
		LogLevel:                  logger.Warn,
		IgnoreRecordNotFoundError: true,
	})
}

// postgresDSN 拼装 PostgreSQL 连接串。
//
// 参数 Parameters:
//   - cfg (PostgresConfig): 连接配置。
//
// 返回 Returns:
//   - dsn (string): 供 gorm.io/driver/postgres 使用的连接串。
func postgresDSN(cfg PostgresConfig) string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s TimeZone=%s",
		cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.Database, cfg.SSLMode, cfg.TimeZone)
}

// Close 释放时序库客户端、验证码清理协程、Redis 连接与计划任务调度器（幂等）。
func (a *App) Close() {
	if a.k8s != nil {
		if err := a.k8s.Close(); err != nil {
			slog.Error("Kubernetes 任务退出状态持久化失败", "error", err)
		}
	}
	if a.changeSvc != nil {
		a.changeSvc.Stop()
	}
	if a.resourceAlert != nil {
		a.resourceAlert.Stop()
	}
	if a.jobSvc != nil {
		a.jobSvc.Stop()
	}
	if a.influx != nil {
		a.influx.Close()
		a.influx = nil
	}
	if a.captcha != nil {
		a.captcha.Close()
		a.captcha = nil
	}
	if a.sessionRedis != nil {
		// RedisStore.Close 已关过同一连接，这里兜底幂等关闭（MemoryStore 后端也走这里）。
		_ = a.sessionRedis.Close()
		a.sessionRedis = nil
	}
	if a.caches != nil {
		a.caches.Close()
		a.caches = nil
	}
	if a.log != nil {
		// 退出前刷盘：lumberjack 在 Sync 时关闭当前文件句柄。
		_ = a.log.Sync()
		a.log = nil
	}
}

// Router 返回装配完成的 HTTP 处理器。
//
// 返回 Returns:
//   - handler (http.Handler): Gin 引擎。
func (a *App) Router() http.Handler { return a.router }

// RunSecurityLoop 启动主机安全中心的后台巡检循环（FIM 60s / 威胁 5m）。
//
// 参数 Parameters:
//   - ctx (context.Context): 上层生命周期；取消后协程退出。
func (a *App) RunSecurityLoop(ctx context.Context) {
	if a.securitySvc != nil {
		a.securitySvc.Run(ctx)
	}
}

// RunEventCenter 启动事件中心的后台循环：信号总线消费、每小时保留清理、
// 资源告警 → metric 信号（60s）、AI 审批 → 动作审计镜像（60s）、封禁到期解封（1m）。
//
// 参数 Parameters:
//   - ctx (context.Context): 上层生命周期；取消后协程退出。
func (a *App) RunEventCenter(ctx context.Context) {
	if a.eventCenter != nil {
		a.eventCenter.Run(ctx)
	}
}

// RunEventPublisher 周期性推送监控概览事件，供前端 SSE 订阅方刷新。
//
// 参数 Parameters:
//   - ctx (context.Context): 上层生命周期；取消后协程退出。
func (a *App) RunEventPublisher(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			overview, err := a.monitor.Overview()
			if err != nil {
				slog.Warn("webserver 监控概览推送失败", "error", err)
				continue
			}
			a.events.Publish(eventhub.TopicMonitorAgentStatus, overview)
		}
	}
}
