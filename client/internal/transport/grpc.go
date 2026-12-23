package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"monitor-client/internal/config"
	"monitor-client/internal/ids"
	"monitor-client/internal/perception"
	"monitor-client/internal/security"
	"monitor-client/internal/spool"
	"monitor-client/internal/systeminfo"
	"monitor-client/internal/telegraf"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	collectorv1 "monitor-client/collector/v1"
)

var bootID = ids.New()
var backlogMu sync.Mutex
var backlogRateBytesPerSecond int64 = 1 << 20
var backlog backlogBucket

func BootID() string { return bootID }

// StartedAt 是 Agent 进程启动时间（UTC）。原 main.go 与本包各持有一份私有
// var startedAt（P2-3 重复代码），收编为本包导出变量：心跳的
// AgentStartedAtUnixNano 与健康接口的 uptime_seconds 共用同一时间源。
var StartedAt = time.Now().UTC()

// RuntimeMemory 返回当前进程堆内存占用（runtime.MemStats.Alloc，字节）。
// 原 main.go 的 runtimeMem 与本包的 runtimeMemory 双份实现，收编为一处。
func RuntimeMemory() uint64 {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.Alloc
}

func Run(ctx context.Context, cfg config.Config, store *spool.Store, health *telegraf.Monitor, system *systeminfo.Monitor) error {
	backoff := time.Second
	for ctx.Err() == nil {
		err := runSession(ctx, cfg, store, health, system)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			log.Printf("collector %s: %v; retry in %s", cfg.ServerAddress, err, backoff)
			timer := time.NewTimer(jitteredBackoff(backoff, time.Now().UnixNano()))
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
			backoff = growBackoff(backoff, cfg.ReconnectMax)
			continue
		}
		backoff = time.Second
	}
	return nil
}

// growBackoff 指数退避：间隔翻倍，封顶到 max。
func growBackoff(current, max time.Duration) time.Duration {
	current *= 2
	if current > max {
		current = max
	}
	return current
}

// jitteredBackoff 在 base 上叠加 ±25% 抖动：jitter ∈ [-base/4, +base/4)。
// jitterSeed 扮演随机源（原实现取 time.Now().UnixNano()），抽成参数便于
// 单测序列 1s→2s→4s→…→max 与抖动上下界。
func jitteredBackoff(base time.Duration, jitterSeed int64) time.Duration {
	jitter := time.Duration(jitterSeed%int64(base/2+1)) - base/4
	return base + jitter
}

// session 是一次 Connect 流会话的全部状态（P2-2：runSession 原约 200 行，
// 按阶段拆为本结构上的私有方法——注册与配置应用 newSession/register、
// 心跳构建 heartbeatMessage、积压补传 flushBacklogBatch、下行消息处理
// pumpPending/awaitEvent，主循环 loop 只剩 select 编排）。行为与拆分前零变化。
type session struct {
	ctx    context.Context
	cfg    config.Config
	store  *spool.Store
	health *telegraf.Monitor
	system *systeminfo.Monitor

	conn   *grpc.ClientConn
	stream grpc.BidiStreamingClient[collectorv1.AgentMessage, collectorv1.ServerMessage]
	// cancel 对应会话级 sessionCtx：会话结束时让各 worker 协程退出。
	cancel context.CancelFunc
	in     inbound

	// worker 感知采集 worker（未启用为 nil）。
	worker *perception.Worker
	// scanResults / perceptOut / restoreResults 是各 worker 协程回传的结果队列
	//（主循环单协程消费后统一 Send，见 sendAndReceive 的锁步说明）。
	scanResults    chan *collectorv1.AgentMessage
	perceptOut     chan perceptionOut
	restoreResults chan *collectorv1.AgentMessage

	ticker              *time.Ticker
	lastSystemDetailsAt time.Time
}

func runSession(ctx context.Context, cfg config.Config, store *spool.Store, health *telegraf.Monitor, system *systeminfo.Monitor) error {
	s, err := newSession(ctx, cfg, store, health, system)
	if err != nil {
		return err
	}
	defer s.close()
	return s.loop()
}

// close 释放会话资源；顺序与拆分前 defer 的 LIFO 顺序一致：
// ticker.Stop → cancel（worker 协程退出）→ conn.Close。
func (s *session) close() {
	if s.ticker != nil {
		s.ticker.Stop()
	}
	s.cancel()
	_ = s.conn.Close()
}

// newSession 完成「注册与配置应用」阶段：建立连接、装配 worker 协程通道、
// 发送 Register 并同步消费首帧响应（首帧可能夹带积压速率设置与下行指令）。
func newSession(ctx context.Context, cfg config.Config, store *spool.Store, health *telegraf.Monitor, system *systeminfo.Monitor) (*session, error) {
	creds, err := clientCredentials(cfg)
	if err != nil {
		return nil, err
	}
	conn, err := grpc.NewClient(cfg.ServerAddress, grpc.WithTransportCredentials(creds))
	if err != nil {
		return nil, err
	}
	stream, err := collectorv1.NewCollectorServiceClient(conn).Connect(ctx)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	hostname, _ := os.Hostname()
	reportIP := cfg.ReportIP
	if reportIP == "" {
		reportIP = systeminfo.PrimaryIPv4()
	}
	// 远程安全扫描：接收队列 + 独立执行协程 + 结果队列，主循环单协程 Send
	// （gRPC 流不允许并发 Send）。会话结束时 sessionCancel 让执行协程退出。
	sessionCtx, cancel := context.WithCancel(ctx)
	s := &session{
		ctx:    sessionCtx,
		cancel: cancel,
		cfg:    cfg,
		store:  store, health: health, system: system,
		conn: conn, stream: stream,
		worker: newPerceptWorker(cfg),
	}
	s.startWorkers()
	if err := s.register(hostname, reportIP); err != nil {
		s.close()
		return nil, err
	}
	s.ticker = time.NewTicker(cfg.HeartbeatInterval)
	return s, nil
}

// newPerceptWorker 构建感知采集 worker（v1.6）：独立协程做快照 diff 与登录日志
// 解析，信号落本地队列；本协程只负责把队列头部批次经主循环发出（成功后提交队列）。
//
// P1-13（已知限制，有意为之，保持现状）：perception.NewWorker 在每次会话
// 内创建，即每次重连都会重建一个 Worker。不改为全局单例的理由：
//  1. 重建后的首轮 collectOnce 会重新对照快照：快照文件持久化在
//     StateDir，正常重连只是续用磁盘快照继续 diff；只有快照缺失/损坏时
//     才重建基线。离线期间的「基线重跑」可视为离线后的正确刷新语义。
//  2. 数据不丢：信号落磁盘队列（queue.jsonl），与 Worker 生命周期
//     解耦，新会话的 drain 协程从队列头继续发送，中心按 DedupKey 去重。
//  3. 会话内 worker goroutine 随 sessionCtx 退出，不存在旧会话协程
//     泄漏；改单例需要处理跨会话的 ctx 切换与并发热更新，风险大于收益。
func newPerceptWorker(cfg config.Config) *perception.Worker {
	if !cfg.Perception.Enabled {
		return nil
	}
	opts := perception.DefaultOptions(cfg.StateDirectory)
	opts.Enabled = cfg.Perception.Enabled
	opts.Interval = cfg.Perception.Interval
	opts.ExtraFiles = cfg.Perception.ExtraFiles
	opts.AuthFailBurst = cfg.Perception.AuthFailBurst
	opts.LogPaths = cfg.Perception.LogPaths
	opts.WebRoots = cfg.Perception.WebRoots
	opts.LogGrowthBytesPerMin = cfg.Perception.LogGrowthBytesPerMin
	return perception.NewWorker(opts)
}

// startWorkers 启动会话配套的三类 worker 协程（远程安全扫描、感知采集、
// 变更回滚）。约定同 scanWorker：各协程只往 channel 投递，唯一的
// stream.Send 发生在主循环。
func (s *session) startWorkers() {
	scanRequests := make(chan *collectorv1.SecurityScanRequest, 4)
	s.scanResults = make(chan *collectorv1.AgentMessage, 4)
	go scanWorker(s.ctx, s.cfg.AgentID, scanRequests, s.scanResults)
	changeSettings := make(chan *collectorv1.ChangeSettings, 4)
	restoreRequests := make(chan *collectorv1.ChangeRestoreRequest, 4)
	s.restoreResults = make(chan *collectorv1.AgentMessage, 4)
	s.in = inbound{scans: scanRequests, changeSettings: changeSettings, restores: restoreRequests}
	s.perceptOut = make(chan perceptionOut, 4)
	go perceptionWorker(s.ctx, s.cfg, s.worker, s.perceptOut, changeSettings)
	go restoreWorker(s.ctx, s.worker, restoreRequests, s.restoreResults)
}

// register 发送注册帧并消费首帧响应。
func (s *session) register(hostname, reportIP string) error {
	return sendAndReceive(s.stream, s.in, registerMessage(s.cfg, hostname, reportIP))
}

// loop 是会话主循环，只剩 select 编排：优先积压补传（有到期批次立即发），
// 没有积压时阻塞等待心跳 tick 与各类下行指令。
func (s *session) loop() error {
	for s.ctx.Err() == nil {
		// 积压补传：有到期批次就立即发一批，节奏只由 waitBacklog 的字节速率令牌桶约束。
		// 不能按心跳周期限流（旧实现每个心跳周期最多 10 批 = 2 批/秒），否则中心离线
		// 几小时后积压追平需要几十分钟，期间新采集的实时指标也会被压在队列后面，
		// 看板/详情页长时间看不到当前数据。
		sent, err := s.flushBacklogBatch()
		if err != nil {
			return err
		}
		if sent {
			// 补传期间也要及时响应心跳与下行指令：每发完一批非阻塞地处理一条待办。
			if err := s.pumpPending(); err != nil {
				return err
			}
			continue
		}
		// 没有积压：阻塞等待心跳与各类下行指令，250ms 兜底轮询一次队列。
		if err := s.awaitEvent(); err != nil {
			return err
		}
	}
	return nil
}

// flushBacklogBatch 是积压补传阶段：取一条到期批次，经字节速率令牌桶限速后
// 发送并等一帧响应，成功才 Ack。返回 false 表示当前没有到期批次。
func (s *session) flushBacklogBatch() (bool, error) {
	batch, err := s.store.NextDue(time.Now().UTC())
	if err != nil {
		return false, err
	}
	if batch == nil {
		return false, nil
	}
	if err := waitBacklog(s.ctx, len(batch.Payload), s.cfg.BacklogRateBytes); err != nil {
		return false, err
	}
	if err := s.stream.Send(metricMessage(s.cfg.AgentID, batch)); err != nil {
		_ = s.store.Retry(batch.ID, s.cfg.RetryBase, s.cfg.RetryMax)
		return false, err
	}
	if err := receiveResponse(s.stream, s.in); err != nil {
		_ = s.store.Retry(batch.ID, s.cfg.RetryBase, s.cfg.RetryMax)
		return false, err
	}
	if err := s.store.Ack(batch.ID); err != nil {
		return false, err
	}
	return true, nil
}

// pumpPending 非阻塞处理一条待办（心跳 tick / 扫描结果 / 感知批次 / 回滚结果）。
func (s *session) pumpPending() error {
	select {
	case <-s.ctx.Done():
		return nil
	case <-s.ticker.C:
		return s.sendHeartbeat()
	case result := <-s.scanResults:
		return s.sendResult(result)
	case out := <-s.perceptOut:
		return s.sendPerception(out)
	case result := <-s.restoreResults:
		return s.sendResult(result)
	default:
		return nil
	}
}

// awaitEvent 阻塞等待心跳与各类下行指令，250ms 兜底轮询一次（驱动一次 Recv，
// 保证中心指令最坏延迟约一个心跳周期）。
func (s *session) awaitEvent() error {
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-s.ctx.Done():
		return nil
	case <-s.ticker.C:
		return s.sendHeartbeat()
	case result := <-s.scanResults:
		return s.sendResult(result)
	case out := <-s.perceptOut:
		return s.sendPerception(out)
	case result := <-s.restoreResults:
		return s.sendResult(result)
	case <-timer.C:
		return nil
	}
}

// sendResult 回传一帧 worker 结果（安全扫描 / 变更回滚）；中心会在响应里
// 夹带基线配置等指令，照常消费。
func (s *session) sendResult(result *collectorv1.AgentMessage) error {
	return sendAndReceive(s.stream, s.in, result)
}

// sendPerception 上报一批感知信号；发送成功才提交本地队列（会话中断则原样保留，
// 下一轮会话重发；中心按信号指纹与 DedupKey 去重，重复无害）。
func (s *session) sendPerception(out perceptionOut) error {
	if err := sendAndReceive(s.stream, s.in, out.batch); err != nil {
		return err
	}
	out.commit()
	return nil
}

// sendHeartbeat 采集并上报一次心跳（队列水位、系统详情、感知源状态等）。
func (s *session) sendHeartbeat() error {
	stats, err := s.store.StatsDetailed()
	if err != nil {
		return err
	}
	var healthState telegraf.Snapshot
	if s.health != nil {
		healthState = s.health.Snapshot()
	}
	var systemState systeminfo.Snapshot
	if s.system != nil {
		systemState = s.system.Snapshot()
	}
	msg, detailsAt := heartbeatMessage(heartbeatInput{
		agentID:       s.cfg.AgentID,
		stats:         stats,
		health:        healthState,
		system:        systemState,
		lastDetailsAt: s.lastSystemDetailsAt,
		now:           time.Now(),
		worker:        s.worker,
	})
	s.lastSystemDetailsAt = detailsAt
	return sendAndReceive(s.stream, s.in, msg)
}

// heartbeatInput 聚合一次心跳需要的各路快照（时钟由调用方注入 now，纯逻辑可单测）。
type heartbeatInput struct {
	agentID string
	stats   spool.QueueStats
	health  telegraf.Snapshot
	system  systeminfo.Snapshot
	// lastDetailsAt 上次上报系统明细（进程/温度）的时间；零值表示本会话还没报过。
	lastDetailsAt time.Time
	now           time.Time
	worker        *perception.Worker
}

// heartbeatMessage 组装一帧心跳。第二个返回值是更新后的「上次明细上报时间」：
// 本次带明细则为 now（明细 30s 节流，见下方分支），否则原样返回。
func heartbeatMessage(in heartbeatInput) (*collectorv1.AgentMessage, time.Time) {
	processes := processMessages(in.system.Processes)
	temperatures := temperatureMessages(in.system.Temperatures)
	detailsAt := in.lastDetailsAt
	if !detailsAt.IsZero() && in.now.Sub(detailsAt) < 30*time.Second {
		processes = nil
		temperatures = nil
	} else {
		detailsAt = in.now
	}
	return &collectorv1.AgentMessage{
		Payload: &collectorv1.AgentMessage_Heartbeat{Heartbeat: &collectorv1.Heartbeat{
			AgentId: in.agentID, BootId: bootID,
			SentAtUnixNano: in.now.UTC().UnixNano(), AgentStartedAtUnixNano: StartedAt.UnixNano(),
			TelegrafState:   map[bool]string{true: "healthy", false: "down"}[in.health.Running],
			TelegrafVersion: in.health.Version, TelegrafRunning: in.health.Running,
			TelegrafPid: in.health.PID, TelegrafLastMetricUnixNano: in.health.LastMetricAt.UnixNano(),
			QueueBytes: uint64(in.stats.Bytes), DroppedMetricBatches: in.stats.Dropped,
			QueueCapacityBytes: uint64(in.stats.Capacity), QueueUsagePercent: in.stats.Usage,
			QueueAlertLevel: in.stats.AlertLevel, AgentMemoryBytes: RuntimeMemory(),
			AgentGoroutines: uint64(runtime.NumGoroutine()),
			OsVersion:       in.system.OSVersion, SystemTimeUnixNano: in.system.SystemTime.UnixNano(),
			MemoryTotalBytes: in.system.MemoryTotalBytes, MemoryUsedBytes: in.system.MemoryUsedBytes,
			ProcessCount: in.system.ProcessCount, ListeningPortCount: in.system.ListeningPortCount,
			Load1: in.system.Load1, SystemUptimeSeconds: in.system.UptimeSeconds,
			CpuModel: in.system.CPUModel, PhysicalCpuCores: in.system.PhysicalCPUCores,
			LogicalCpuCores:            in.system.LogicalCPUCores,
			HardwareTemperatureC:       in.system.HardwareTempC,
			Processes:                  processes,
			Temperatures:               temperatures,
			EventMetricsJson:           encodeEventMetrics(in.system.EventMetrics),
			ChangeSourcesJson:          changeSourcesJSON(in.worker),
			PerceptionCapabilitiesJson: perceptionCapabilitiesJSON(in.worker),
		}},
	}, detailsAt
}

// registerMessage 组装 Register 帧（纯函数，便于单测字段映射）。
//
// P0-8：明文传输（insecure_tls: true）时在 Register.capabilities 中向中心
// 声明 "insecure-transport"，让服务端/运维能识别哪些 Agent 走的是明文链路；
// 已有能力（如 hostctl）保留，追加不覆盖。
func registerMessage(cfg config.Config, hostname, reportIP string) *collectorv1.AgentMessage {
	capabilities := AgentCapabilities(cfg)
	if cfg.InsecureTLS {
		capabilities = append(capabilities, "insecure-transport")
	}
	return &collectorv1.AgentMessage{
		Payload: &collectorv1.AgentMessage_Register{Register: &collectorv1.Register{
			AgentId: cfg.AgentID, BootId: bootID, Hostname: hostname,
			IpAddress: reportIP,
			Os:        runtime.GOOS, Architecture: runtime.GOARCH,
			AgentVersion: cfg.AgentVersion, ConfigVersion: cfg.ConfigVersion,
			Labels: cfg.Labels, Capabilities: capabilities,
		}},
	}
}

// scanWorker 是远程安全扫描的执行协程：从队列取指令，逐个执行检查
// （串行执行，避免资源争用），把结果推给主循环发送。
//
// 参数 Parameters:
//   - ctx (context.Context): 会话生命周期；取消即退出（结果队列可能丢弃）。
//   - agentID (string): 上报主机 ID。
//   - requests (<-chan *collectorv1.SecurityScanRequest): 扫描指令队列。
//   - results (chan<- *collectorv1.AgentMessage): 结果队列（主循环消费）。
func scanWorker(ctx context.Context, agentID string,
	requests <-chan *collectorv1.SecurityScanRequest, results chan<- *collectorv1.AgentMessage) {
	for {
		select {
		case <-ctx.Done():
			return
		case request := <-requests:
			if request == nil {
				continue
			}
			kinds := request.GetKinds()
			if len(kinds) == 0 {
				kinds = security.CheckKinds
			}
			for _, kind := range kinds {
				payload, err := security.Run(agentID, request.GetScanId(), kind)
				if err != nil {
					log.Printf("security scan %s failed: %v", kind, err)
					continue
				}
				payloadJSON, marshalErr := payload.Marshal()
				if marshalErr != nil {
					log.Printf("security scan %s marshal failed: %v", kind, marshalErr)
					continue
				}
				message := &collectorv1.AgentMessage{
					Payload: &collectorv1.AgentMessage_SecurityScanResult{SecurityScanResult: &collectorv1.SecurityScanResult{
						ScanId: request.GetScanId(), AgentId: agentID, Ok: true,
						Kind: payload.Kind, Score: int32(payload.Score), PayloadJson: payloadJSON,
					}},
				}
				select {
				case results <- message:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}

// inbound 是中心下发的指令通道集合（主循环单协程接收，按类型分发）。
//
// 用一个结构体而不是多个参数：每加一种下发指令只需在结构体里加字段，
// 不必改 sendAndReceive / receiveResponse 的签名（调用点有 5 处）。
type inbound struct {
	// scans 安全扫描指令（由 scanWorker 消费）。
	scans chan *collectorv1.SecurityScanRequest
	// changeSettings 变更采集设置（由 perceptionWorker 消费，热更新配置）。
	changeSettings chan *collectorv1.ChangeSettings
	// restores 变更回滚指令（由 restoreWorker 消费，执行后回传结果）。
	restores chan *collectorv1.ChangeRestoreRequest
}

// perceptionOut 是一批待上报的感知信号：batch 供主循环发送，
// commit 在发送成功后调用（移除本地队列已发送部分）。
type perceptionOut struct {
	batch  *collectorv1.AgentMessage
	commit func()
}

// perceptionWorker 驱动感知采集：周期快照对比落队列，并把队列头部批次推给主循环。
//
// 与 scanWorker 同款约定：本协程只往 channel 投递，唯一的 stream.Send 发生在
// 主循环；会话取消（sessionCtx）时协程退出，未发送的队列内容原样保留，
// 下一次会话继续发送。
//
// 参数 Parameters:
//   - ctx (context.Context): 会话生命周期。
//   - cfg (config.Config): Agent 配置（感知开关、周期、状态目录）。
//   - out (chan<- perceptionOut): 待发送批次队列。
func perceptionWorker(ctx context.Context, cfg config.Config, worker *perception.Worker, out chan<- perceptionOut, changeSettings <-chan *collectorv1.ChangeSettings) {
	if !cfg.Perception.Enabled || worker == nil {
		return
	}
	go worker.Run(ctx)

	// 5s 一轮（对齐 OpsMini 的秒级感知）：队列 Peek 是纯内存操作，高频空转
	// 开销可忽略；收益是感知信号从采集到上报的等待从平均 5s 降到 2.5s。
	drain := time.NewTicker(5 * time.Second)
	defer drain.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case settings := <-changeSettings:
			// 中心下发的采集设置：热更新，不重建 goroutine（避免重建期间漏采）。
			applyChangeSettings(worker, settings)
		case <-drain.C:
			signals, err := worker.Queue().Peek(200)
			if err != nil || len(signals) == 0 {
				continue
			}
			count := len(signals)
			batch := &collectorv1.PerceptionBatch{AgentId: cfg.AgentID, BootId: bootID}
			for i := range signals {
				batch.Signals = append(batch.Signals, &collectorv1.PerceptionSignal{
					Id:                 signals[i].ID,
					Kind:               signals[i].Kind,
					Family:             signals[i].Family,
					Fingerprint:        signals[i].Fingerprint,
					Subject:            signals[i].Subject,
					Severity:           signals[i].Severity,
					Message:            signals[i].Message,
					EvidenceJson:       signals[i].Evidence,
					Tags:               signals[i].Tags,
					ObservedAtUnixNano: signals[i].ObservedAt.UnixNano(),
				})
			}
			outStruct := perceptionOut{
				batch: &collectorv1.AgentMessage{
					Payload: &collectorv1.AgentMessage_Perception{Perception: batch},
				},
				commit: func() {
					if err := worker.Queue().Commit(count); err != nil {
						log.Printf("perception queue commit failed: %v", err)
					}
				},
			}
			select {
			case out <- outStruct:
			case <-ctx.Done():
				return
			}
		}
	}
}

// changeSourcesJSON 返回六源存活状态 JSON（worker 未启用时返回空串）。
func changeSourcesJSON(worker *perception.Worker) string {
	if worker == nil {
		return ""
	}
	return worker.SourceStatusJSON()
}

// perceptionCapabilitiesJSON 返回感知信号能力表 JSON（对齐 OpsMini 的
// Capabilities：平台不支持 / 管理员关闭 / 环境不满足都要说出来，而不是
// 让「0 信号」被读成「一切正常」）。worker 未启用时返回空串，中心回退
// 按平台推断。
func perceptionCapabilitiesJSON(worker *perception.Worker) string {
	return worker.CapabilitiesJSON()
}

// restoreWorker 执行中心下发的变更回滚指令并回传结果。
//
// 参数 Parameters:
//   - ctx (context.Context): 会话生命周期。
//   - worker (*perception.Worker): 感知 worker（持有本机快照存储）。
//   - requests (<-chan *collectorv1.ChangeRestoreRequest): 回滚请求队列。
//   - results (chan<- *collectorv1.AgentMessage): 结果队列（主循环发送）。
func restoreWorker(ctx context.Context, worker *perception.Worker,
	requests <-chan *collectorv1.ChangeRestoreRequest, results chan<- *collectorv1.AgentMessage) {
	for {
		select {
		case <-ctx.Done():
			return
		case req := <-requests:
			if req == nil {
				continue
			}
			result := &collectorv1.ChangeRestoreResult{
				RequestId: req.GetRequestId(), ChangeId: req.GetChangeId(), ObjectKey: req.GetObjectKey(),
			}
			if worker == nil {
				result.Error = "感知采集未启用，无法回滚"
			} else if req.GetConfirm() != "RESTORE" {
				result.Error = "回滚需要 confirm=\"RESTORE\" 确认"
			} else {
				preID, err := worker.RestoreChange(req.GetObjectKey(), req.GetSnapshotId(), req.GetConfirm())
				if err != nil {
					result.Error = err.Error()
				} else {
					result.Ok = true
					result.PreSnapshotId = preID
				}
			}
			message := &collectorv1.AgentMessage{
				Payload: &collectorv1.AgentMessage_ChangeRestoreResult{ChangeRestoreResult: result},
			}
			select {
			case results <- message:
			case <-ctx.Done():
				return
			}
		}
	}
}

func processMessages(processes []systeminfo.Process) []*collectorv1.ProcessInfo {
	result := make([]*collectorv1.ProcessInfo, 0, len(processes))
	for _, process := range processes {
		result = append(result, &collectorv1.ProcessInfo{
			Pid: int32(process.PID), Name: process.Name, MemoryBytes: process.Memory,
		})
	}
	return result
}

func temperatureMessages(temperatures []systeminfo.Temperature) []*collectorv1.TemperatureReading {
	result := make([]*collectorv1.TemperatureReading, 0, len(temperatures))
	for _, temperature := range temperatures {
		result = append(result, &collectorv1.TemperatureReading{
			Name: temperature.Name, Celsius: temperature.Celsius,
		})
	}
	return result
}

// encodeEventMetrics 把事件型指标序列化为心跳里的 JSON 字段。
//
// 空映射返回空串而不是 "{}"：空串在 proto 里不占位，中心侧能据此区分
// 「本机采不到任何事件指标」与「采到了但全是 0」。
func encodeEventMetrics(metrics map[string]float64) string {
	if len(metrics) == 0 {
		return ""
	}
	encoded, err := json.Marshal(metrics)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// sendAndReceive 是锁步（lockstep）收发原语：Send 一帧后立刻 Recv 一帧。
//
// P1-12（已知限制，不做架构重构，仅文档化行为边界）：
// gRPC 双向流不允许多个 goroutine 并发 Send，因此本 agent 把 stream.Send
// 收敛到会话主循环单协程（scanWorker / perceptionWorker / restoreWorker 都
// 只往 channel 投递，由主循环统一发出），且每次 Send 后同步 Recv 一帧。
// 由此产生的行为边界：
//   - 上行：主循环发一帧就阻塞等一帧响应，上行吞吐由中心响应速度决定；
//     心跳/指标批不会流水线式并发外发。
//   - 下行：中心指令（扫描、改采集设置、回滚）只在主循环 Recv 时分发到
//     各 worker 协程。中心下发指令后，最坏要等 agent 的下一个主动动作
//     （心跳 tick / 补传批次 / 250ms 兜底轮询）触发 Recv 才被执行 —— 即
//     指令最坏延迟约一个心跳周期，而不是立刻送达。
//
// 不改成「独立 Recv 协程 + Send 信箱」的并发模型：涉及主循环全部时序、
// 错误处理与队列提交语义的重写，回归风险高；当前边界对心跳级延迟不敏感，
// 指令下发的及时性已由 250ms 兜底轮询 + 心跳周期兜底。
func sendAndReceive(stream grpc.BidiStreamingClient[collectorv1.AgentMessage, collectorv1.ServerMessage], in inbound, request *collectorv1.AgentMessage) error {
	if err := stream.Send(request); err != nil {
		return err
	}
	return receiveResponse(stream, in)
}

// receiveResponse 接收一帧 ServerMessage 并按类型分发中心指令。
//
// 队列满时丢弃并告警：扫描与设置都是幂等的，中心可重新下发。
// 旧版中心不会填这些字段（nil），分支直接跳过，行为与改造前一致。
func receiveResponse(stream grpc.BidiStreamingClient[collectorv1.AgentMessage, collectorv1.ServerMessage], in inbound) error {
	response, err := stream.Recv()
	if err != nil {
		return err
	}
	if rate := response.GetBacklogMaxBytesPerSecond(); rate > 0 {
		backlogMu.Lock()
		backlogRateBytesPerSecond = int64(rate)
		backlogMu.Unlock()
	}
	if request := response.GetSecurityScanRequest(); request != nil && in.scans != nil {
		select {
		case in.scans <- request:
		default:
			log.Printf("security scan request dropped: queue full")
		}
	}
	if settings := response.GetChangeSettings(); settings != nil && in.changeSettings != nil {
		select {
		case in.changeSettings <- settings:
		default:
			log.Printf("change settings dropped: queue full")
		}
	}
	if request := response.GetChangeRestoreRequest(); request != nil && in.restores != nil {
		select {
		case in.restores <- request:
		default:
			log.Printf("change restore request dropped: queue full")
		}
	}
	return nil
}

// applyChangeSettings 把中心下发的采集设置应用到本地 worker。
//
// 只覆盖中心能管的字段（目录、排除、实时、周期、源开关、单文件上限）；
// StateDir / ExtraFiles / AuthFailBurst 仍以本地 agent.yaml 为准。
//
// 参数 Parameters:
//   - worker (*perception.Worker): 感知采集 worker。
//   - settings (*collectorv1.ChangeSettings): 下发的设置。
func applyChangeSettings(worker *perception.Worker, settings *collectorv1.ChangeSettings) {
	if worker == nil || settings == nil {
		return
	}
	next := worker.Options()
	if len(settings.GetWatchDirs()) > 0 {
		next.WatchDirs = append([]string{}, settings.GetWatchDirs()...)
	}
	if settings.GetExcludeGlobs() != nil {
		next.ExcludeGlobs = append([]string{}, settings.GetExcludeGlobs()...)
	}
	next.Realtime = settings.GetRealtime()
	// 忽略规则：始终以中心下发为准（空列表表示清空用户规则）。
	next.IgnorePatterns = append([]string{}, settings.GetIgnorePatterns()...)
	if seconds := settings.GetScanIntervalSeconds(); seconds > 0 {
		next.Interval = time.Duration(seconds) * time.Second
	}
	if maxBytes := settings.GetMaxFileBytes(); maxBytes > 0 {
		next.MaxFileBytes = maxBytes
	}
	// 源开关：disabled_sources 里列出的视为关闭，其余启用。
	disabled := make(map[string]bool, len(settings.GetDisabledSources()))
	for _, kind := range settings.GetDisabledSources() {
		disabled[kind] = true
	}
	next.Sources = map[string]bool{
		perception.ChangeKindConfig:   !disabled[perception.ChangeKindConfig],
		perception.ChangeKindPackage:  !disabled[perception.ChangeKindPackage],
		perception.ChangeKindService:  !disabled[perception.ChangeKindService],
		perception.ChangeKindAccount:  !disabled[perception.ChangeKindAccount],
		perception.ChangeKindFirewall: !disabled[perception.ChangeKindFirewall],
		perception.ChangeKindCron:     !disabled[perception.ChangeKindCron],
		// 安全信号源（事件中心六类信号的采集端）：中心设置里未列出的键
		// 视为启用，与六源同语义。
		perception.SignalKindProc: !disabled[perception.SignalKindProc],
		perception.SignalKindLog:  !disabled[perception.SignalKindLog],
		perception.SignalKindFile: !disabled[perception.SignalKindFile],
		perception.SignalKindNet:  !disabled[perception.SignalKindNet],
		perception.SignalKindAuth: !disabled[perception.SignalKindAuth],
	}
	worker.UpdateOptions(next)
	log.Printf("perception: applied change settings (revision=%d realtime=%v sources=%v)",
		settings.GetRevision(), next.Realtime, next.Sources)
}

func metricMessage(agentID string, batch *spool.Batch) *collectorv1.AgentMessage {
	boot := batch.BootID
	if boot == "" {
		boot = bootID
	}
	return &collectorv1.AgentMessage{
		Payload: &collectorv1.AgentMessage_Metrics{Metrics: &collectorv1.MetricBatch{
			AgentId: agentID, BootId: boot, Sequence: batch.Sequence,
			CollectedAtUnixNano: batch.CreatedAt.UnixNano(),
			GzipLineProtocol:    batch.Payload,
		}},
	}
}

// backlogBucket 是积压补传的字节速率令牌桶（纯逻辑，时钟由调用方注入 now，
// 便于单测速率行为）：容量（突发上限）= rate 字节，按经过时间补充令牌。
// take 返回取走 size 字节前需要等待的时长（0 表示立即可发），并推进桶状态。
type backlogBucket struct {
	tokens     float64
	lastRefill time.Time
}

func (b *backlogBucket) take(now time.Time, size int, rate int64) time.Duration {
	if b.lastRefill.IsZero() {
		b.lastRefill = now
		b.tokens = float64(rate)
	}
	b.tokens += now.Sub(b.lastRefill).Seconds() * float64(rate)
	if burst := float64(rate); b.tokens > burst {
		b.tokens = burst
	}
	b.lastRefill = now
	var waitSeconds float64
	if b.tokens < float64(size) {
		waitSeconds = (float64(size) - b.tokens) / float64(rate)
		b.tokens = 0
		b.lastRefill = now.Add(time.Duration(waitSeconds * float64(time.Second)))
	} else {
		b.tokens -= float64(size)
	}
	return time.Duration(waitSeconds * float64(time.Second))
}

func waitBacklog(ctx context.Context, size int, rate int64) error {
	if rate <= 0 {
		rate = 1 << 20
	}
	backlogMu.Lock()
	effectiveRate := rate
	if backlogRateBytesPerSecond > 0 {
		effectiveRate = backlogRateBytesPerSecond
	}
	if effectiveRate <= 0 {
		effectiveRate = 1 << 20
	}
	now := time.Now()
	wait := backlog.take(now, size, effectiveRate)
	target := now.Add(wait)
	backlogMu.Unlock()
	timer := time.NewTimer(time.Until(target))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// clientCredentials 构建 gRPC 传输凭据。Connect（遥测流，runSession）与
// HostControl（控制流，runHostControlSession）两条链路都调用本函数，因此
// 下面的降级提示与 TLS 校验对两条链路同时生效。
//
// P0-8（禁止 TLS 静默降级）：
//   - insecure_tls: true 是用户显式的本地调试开关：功能保持可用，但每次建立
//     连接（进程启动/重连）打一条 WARN，且 Register.capabilities 会声明
//     "insecure-transport"（见 runSession），便于中心识别明文链路。
//   - TLS 模式（默认）下 ca_file / cert_file / key_file 任一未配置或文件不存在
//     直接返回错误：服务端 RequireAndVerifyClientCert 下无客户端证书必然握手
//     失败，与其让用户面对难懂的握手报错，不如连接建立前即失败并指出缺哪个键。
func clientCredentials(cfg config.Config) (credentials.TransportCredentials, error) {
	if cfg.InsecureTLS {
		log.Printf("[WARN] INSECURE TRANSPORT: gRPC 加密已关闭（agent.yaml: insecure_tls: true），指标与控制指令明文传输，仅限本地调试")
		return insecure.NewCredentials(), nil
	}
	var missing []string
	for _, item := range []struct{ key, path string }{
		{"ca_file", cfg.CAFile}, {"cert_file", cfg.CertFile}, {"key_file", cfg.KeyFile},
	} {
		if item.path == "" {
			missing = append(missing, item.key)
			continue
		}
		if _, err := os.Stat(item.path); err != nil {
			missing = append(missing, item.key)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("TLS 已启用但缺少客户端证书：请在 agent.yaml 配置 cert_file/key_file/ca_file（当前缺 %s）", strings.Join(missing, "/"))
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	pem, err := os.ReadFile(cfg.CAFile)
	if err != nil {
		return nil, fmt.Errorf("read CA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("parse CA certificate")
	}
	tlsConfig.RootCAs = pool
	cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("load client certificate: %w", err)
	}
	tlsConfig.Certificates = []tls.Certificate{cert}
	return credentials.NewTLS(tlsConfig), nil
}
