package transport

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"monitor-client/internal/config"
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

var bootID = newBootID()
var backlogMu sync.Mutex
var backlogRateBytesPerSecond int64 = 1 << 20
var backlogTokens float64
var backlogLastRefill time.Time

func BootID() string { return bootID }

func Run(ctx context.Context, cfg config.Config, store *spool.Store, health *telegraf.Monitor, system *systeminfo.Monitor) error {
	backoff := time.Second
	for ctx.Err() == nil {
		err := runSession(ctx, cfg, store, health, system)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			log.Printf("collector %s: %v; retry in %s", cfg.ServerAddress, err, backoff)
			jitter := time.Duration(time.Now().UnixNano()%int64(backoff/2+1)) - backoff/4
			timer := time.NewTimer(backoff + jitter)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
			backoff *= 2
			if backoff > cfg.ReconnectMax {
				backoff = cfg.ReconnectMax
			}
			continue
		}
		backoff = time.Second
	}
	return nil
}

func runSession(ctx context.Context, cfg config.Config, store *spool.Store, health *telegraf.Monitor, system *systeminfo.Monitor) error {
	creds, err := clientCredentials(cfg)
	if err != nil {
		return err
	}
	conn, err := grpc.NewClient(cfg.ServerAddress, grpc.WithTransportCredentials(creds))
	if err != nil {
		return err
	}
	defer conn.Close()
	stream, err := collectorv1.NewCollectorServiceClient(conn).Connect(ctx)
	if err != nil {
		return err
	}
	hostname, _ := os.Hostname()
	reportIP := cfg.ReportIP
	if reportIP == "" {
		reportIP = systeminfo.PrimaryIPv4()
	}
	// 远程安全扫描：接收队列 + 独立执行协程 + 结果队列，主循环单协程 Send
	// （gRPC 流不允许并发 Send）。会话结束时 sessionCancel 让执行协程退出。
	sessionCtx, sessionCancel := context.WithCancel(ctx)
	defer sessionCancel()
	scanRequests := make(chan *collectorv1.SecurityScanRequest, 4)
	scanResults := make(chan *collectorv1.AgentMessage, 4)
	go scanWorker(sessionCtx, cfg.AgentID, scanRequests, scanResults)
	changeSettings := make(chan *collectorv1.ChangeSettings, 4)
	restoreRequests := make(chan *collectorv1.ChangeRestoreRequest, 4)
	restoreResults := make(chan *collectorv1.AgentMessage, 4)
	in := inbound{scans: scanRequests, changeSettings: changeSettings, restores: restoreRequests}
	// 感知采集（v1.6）：独立协程做快照 diff 与登录日志解析，信号落本地队列；
	// 本协程只负责把队列头部批次经主循环发出（成功后提交队列）。
	//
	// P1-13（已知限制，有意为之，保持现状）：perception.NewWorker 在 runSession
	// 内创建，即每次重连都会重建一个 Worker。不改为全局单例的理由：
	//   1. 重建后的首轮 collectOnce 会重新对照快照：快照文件持久化在
	//      StateDir，正常重连只是续用磁盘快照继续 diff；只有快照缺失/损坏时
	//      才重建基线。离线期间的「基线重跑」可视为离线后的正确刷新语义。
	//   2. 数据不丢：信号落磁盘队列（queue.jsonl），与 Worker 生命周期
	//      解耦，新会话的 drain 协程从队列头继续发送，中心按 DedupKey 去重。
	//   3. 会话内 worker goroutine 随 sessionCtx 退出，不存在旧会话协程
	//      泄漏；改单例需要处理跨会话的 ctx 切换与并发热更新，风险大于收益。
	var perceptWorker *perception.Worker
	if cfg.Perception.Enabled {
		opts := perception.DefaultOptions(cfg.StateDirectory)
		opts.Enabled = cfg.Perception.Enabled
		opts.Interval = cfg.Perception.Interval
		opts.ExtraFiles = cfg.Perception.ExtraFiles
		opts.AuthFailBurst = cfg.Perception.AuthFailBurst
		opts.LogPaths = cfg.Perception.LogPaths
		opts.WebRoots = cfg.Perception.WebRoots
		opts.LogGrowthBytesPerMin = cfg.Perception.LogGrowthBytesPerMin
		perceptWorker = perception.NewWorker(opts)
	}
	perceptOut := make(chan perceptionOut, 4)
	go perceptionWorker(sessionCtx, cfg, perceptWorker, perceptOut, changeSettings)
	go restoreWorker(sessionCtx, perceptWorker, restoreRequests, restoreResults)
	// P0-8：明文传输（insecure_tls: true）时在 Register.capabilities 中向中心
	// 声明 "insecure-transport"，让服务端/运维能识别哪些 Agent 走的是明文链路；
	// 已有能力（如 hostctl）保留，追加不覆盖。
	capabilities := AgentCapabilities(cfg)
	if cfg.InsecureTLS {
		capabilities = append(capabilities, "insecure-transport")
	}
	if err := sendAndReceive(stream, in, &collectorv1.AgentMessage{
		Payload: &collectorv1.AgentMessage_Register{Register: &collectorv1.Register{
			AgentId: cfg.AgentID, BootId: bootID, Hostname: hostname,
			IpAddress: reportIP,
			Os:        runtime.GOOS, Architecture: runtime.GOARCH,
			AgentVersion: cfg.AgentVersion, ConfigVersion: cfg.ConfigVersion,
			Labels: cfg.Labels, Capabilities: capabilities,
		}},
	}); err != nil {
		return err
	}
	ticker := time.NewTicker(cfg.HeartbeatInterval)
	defer ticker.Stop()
	lastSystemDetailsAt := time.Time{}

	// sendHeartbeat 采集并上报一次心跳（队列水位、系统详情、感知源状态等）。
	sendHeartbeat := func() error {
		stats, statsErr := store.StatsDetailed()
		if statsErr != nil {
			return statsErr
		}
		var healthState telegraf.Snapshot
		if health != nil {
			healthState = health.Snapshot()
		}
		var systemState systeminfo.Snapshot
		if system != nil {
			systemState = system.Snapshot()
		}
		processes := processMessages(systemState.Processes)
		temperatures := temperatureMessages(systemState.Temperatures)
		if !lastSystemDetailsAt.IsZero() && time.Since(lastSystemDetailsAt) < 30*time.Second {
			processes = nil
			temperatures = nil
		} else {
			lastSystemDetailsAt = time.Now()
		}
		return sendAndReceive(stream, in, &collectorv1.AgentMessage{
			Payload: &collectorv1.AgentMessage_Heartbeat{Heartbeat: &collectorv1.Heartbeat{
				AgentId: cfg.AgentID, BootId: bootID,
				SentAtUnixNano: time.Now().UTC().UnixNano(), AgentStartedAtUnixNano: startedAt.UnixNano(),
				TelegrafState:   map[bool]string{true: "healthy", false: "down"}[healthState.Running],
				TelegrafVersion: healthState.Version, TelegrafRunning: healthState.Running,
				TelegrafPid: healthState.PID, TelegrafLastMetricUnixNano: healthState.LastMetricAt.UnixNano(),
				QueueBytes: uint64(stats.Bytes), DroppedMetricBatches: stats.Dropped,
				QueueCapacityBytes: uint64(stats.Capacity), QueueUsagePercent: stats.Usage,
				QueueAlertLevel: stats.AlertLevel, AgentMemoryBytes: runtimeMemory(),
				AgentGoroutines: uint64(runtime.NumGoroutine()),
				OsVersion:       systemState.OSVersion, SystemTimeUnixNano: systemState.SystemTime.UnixNano(),
				MemoryTotalBytes: systemState.MemoryTotalBytes, MemoryUsedBytes: systemState.MemoryUsedBytes,
				ProcessCount: systemState.ProcessCount, ListeningPortCount: systemState.ListeningPortCount,
				Load1: systemState.Load1, SystemUptimeSeconds: systemState.UptimeSeconds,
				CpuModel: systemState.CPUModel, PhysicalCpuCores: systemState.PhysicalCPUCores,
				LogicalCpuCores:            systemState.LogicalCPUCores,
				HardwareTemperatureC:       systemState.HardwareTempC,
				Processes:                  processes,
				Temperatures:               temperatures,
				EventMetricsJson:           encodeEventMetrics(systemState.EventMetrics),
				ChangeSourcesJson:          changeSourcesJSON(perceptWorker),
				PerceptionCapabilitiesJson: perceptionCapabilitiesJSON(perceptWorker),
			}},
		})
	}
	// handleScanResult 回传一轮安全检查结果；中心会在响应里夹带基线配置，照常消费。
	handleScanResult := func(result *collectorv1.AgentMessage) error {
		return sendAndReceive(stream, in, result)
	}
	// handlePerceptOut 上报一批感知信号；发送成功才提交本地队列（会话中断则原样保留，
	// 下一轮会话重发；中心按信号指纹与 DedupKey 去重，重复无害）。
	handlePerceptOut := func(out perceptionOut) error {
		if err := sendAndReceive(stream, in, out.batch); err != nil {
			return err
		}
		out.commit()
		return nil
	}
	// handleRestoreResult 回传变更回滚执行结果。
	handleRestoreResult := func(result *collectorv1.AgentMessage) error {
		return sendAndReceive(stream, in, result)
	}

	for {
		// 积压补传：有到期批次就立即发一批，节奏只由 waitBacklog 的字节速率令牌桶约束。
		// 不能按心跳周期限流（旧实现每个心跳周期最多 10 批 = 2 批/秒），否则中心离线
		// 几小时后积压追平需要几十分钟，期间新采集的实时指标也会被压在队列后面，
		// 看板/详情页长时间看不到当前数据。
		batch, batchErr := store.NextDue(time.Now().UTC())
		if batchErr != nil {
			return batchErr
		}
		if batch != nil {
			if err := waitBacklog(ctx, len(batch.Payload), cfg.BacklogRateBytes); err != nil {
				return err
			}
			if err := stream.Send(metricMessage(cfg.AgentID, batch)); err != nil {
				_ = store.Retry(batch.ID, cfg.RetryBase, cfg.RetryMax)
				return err
			}
			if err := receiveResponse(stream, in); err != nil {
				_ = store.Retry(batch.ID, cfg.RetryBase, cfg.RetryMax)
				return err
			}
			if err := store.Ack(batch.ID); err != nil {
				return err
			}
			// 补传期间也要及时响应心跳与下行指令：每发完一批非阻塞地处理一条待办。
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
				if err := sendHeartbeat(); err != nil {
					return err
				}
			case result := <-scanResults:
				if err := handleScanResult(result); err != nil {
					return err
				}
			case out := <-perceptOut:
				if err := handlePerceptOut(out); err != nil {
					return err
				}
			case result := <-restoreResults:
				if err := handleRestoreResult(result); err != nil {
					return err
				}
			default:
			}
			continue
		}
		// 没有积压：阻塞等待心跳与各类下行指令，250ms 兜底轮询一次队列。
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := sendHeartbeat(); err != nil {
				return err
			}
		case result := <-scanResults:
			if err := handleScanResult(result); err != nil {
				return err
			}
		case out := <-perceptOut:
			if err := handlePerceptOut(out); err != nil {
				return err
			}
		case result := <-restoreResults:
			if err := handleRestoreResult(result); err != nil {
				return err
			}
		case <-time.After(250 * time.Millisecond):
		}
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

	drain := time.NewTicker(10 * time.Second)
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
	if backlogLastRefill.IsZero() {
		backlogLastRefill = now
		backlogTokens = float64(effectiveRate)
	}
	elapsed := now.Sub(backlogLastRefill).Seconds()
	backlogTokens += elapsed * float64(effectiveRate)
	burst := float64(effectiveRate)
	if backlogTokens > burst {
		backlogTokens = burst
	}
	backlogLastRefill = now
	waitSeconds := 0.0
	if backlogTokens < float64(size) {
		waitSeconds = (float64(size) - backlogTokens) / float64(effectiveRate)
		backlogTokens = 0
		backlogLastRefill = now.Add(time.Duration(waitSeconds * float64(time.Second)))
	} else {
		backlogTokens -= float64(size)
	}
	target := now.Add(time.Duration(waitSeconds * float64(time.Second)))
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

var startedAt = time.Now().UTC()

func runtimeMemory() uint64 {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.Alloc
}

func newBootID() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)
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
