package collector

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	collectorv1 "monitor-server/api/proto/collector/v1"
	"monitor-server/internal/state"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

type Service struct {
	collectorv1.UnimplementedCollectorServiceServer
	collectorv1.UnimplementedHostControlServer
	store  *state.Store
	logger *slog.Logger
	// mu 保护 streams：Connect 注册/注销与 RequestSecurityScan 查找并发。
	mu sync.Mutex
	// streams 是每条已注册 Agent 流的发送队列：单写者 goroutine 从中取消息
	// 调 stream.Send（gRPC 流不允许并发 Send）。
	streams map[string]chan *collectorv1.ServerMessage
	// inflight 是每台主机在途扫描任务（结果异步回传，回传前拒绝重复下发）。
	// 由 s.mu 保护（与 streams 共用一把锁，临界区都很短，避免锁序问题）。
	inflight map[string]scanInFlight
	// restores 是变更回滚请求的等待表：request_id → 结果通道。
	// 由 s.mu 保护；RequestChangeRestore 注册后等待 Agent 回传。
	restores map[string]chan *collectorv1.ChangeRestoreResult
	// ctlMu 保护 controls（Agent 主机控制流注册表）。
	ctlMu sync.Mutex
	// controls 是每条已注册 Agent 控制流（agent_id -> 控制流封装）。
	controls map[string]*agentControl
	// enforceIdentity 是否强制校验对端 client 证书 CN 与 agent_id 一致
	//（P0-4 证书身份绑定）；由 SetEnforceAgentIdentity 在启动时注入。
	enforceIdentity bool
}

func New(store *state.Store, logger *slog.Logger) *Service {
	return &Service{
		store:    store,
		logger:   logger,
		streams:  make(map[string]chan *collectorv1.ServerMessage),
		inflight: make(map[string]scanInFlight),
		restores: make(map[string]chan *collectorv1.ChangeRestoreResult),
		controls: make(map[string]*agentControl),
	}
}

func (s *Service) Register(server *grpc.Server) {
	collectorv1.RegisterCollectorServiceServer(server, s)
	collectorv1.RegisterHostControlServer(server, s)
}

// SetEnforceAgentIdentity 设置是否强制 mTLS 证书身份绑定（在启动时调用一次）。
//
// 关闭时打印安全警告：任意合法 client 证书可冒充任意 agent_id。
func (s *Service) SetEnforceAgentIdentity(enabled bool) {
	s.enforceIdentity = enabled
	if !enabled {
		s.logger.Warn("证书身份绑定未启用：任意合法 client 证书可冒充任意 agent_id")
	}
}

// peerCertCommonName 从 gRPC 上下文提取对端 client 证书的 CN。
//
// mTLS 握手成功且证书已通过 CA 校验时，VerifiedChains[0][0] 即对端证书；
// 提取不到（非 TLS 连接、无已验证链）时返回 found=false，由调用方 fail closed。
func peerCertCommonName(ctx context.Context) (cn string, found bool) {
	pr, ok := peer.FromContext(ctx)
	if !ok || pr == nil || pr.AuthInfo == nil {
		return "", false
	}
	tlsInfo, ok := pr.AuthInfo.(credentials.TLSInfo)
	if !ok {
		return "", false
	}
	chains := tlsInfo.State.VerifiedChains
	if len(chains) == 0 || len(chains[0]) == 0 {
		return "", false
	}
	return chains[0][0].Subject.CommonName, true
}

// verifyAgentIdentity 校验声明的 agentID 是否与对端 client 证书 CN 一致。
// enforceIdentity 未开启时直接放行。
func (s *Service) verifyAgentIdentity(ctx context.Context, agentID, source string) error {
	if !s.enforceIdentity {
		return nil
	}
	cn, found := peerCertCommonName(ctx)
	if !found || strings.TrimSpace(cn) != agentID {
		s.logger.Warn("拒绝注册：证书 CN 与 agent_id 不一致",
			"source", source, "agent_id", agentID, "cert_cn", cn, "cert_found", found)
		return status.Errorf(codes.PermissionDenied,
			"agent_id %q 与客户端证书 CN 不一致，拒绝注册", agentID)
	}
	return nil
}

// agentStreamLimit 是单条 Agent 流发送队列的缓冲深度（防慢消费拖垮调用方）。
const agentStreamLimit = 16

// localConfigVersion 是当前下发的基线配置版本（与 client 侧 config_version 一致）。
// 版本固定为 local-1；未来引入动态配置时，只需改这里并让配置帧随版本变化重发。
const localConfigVersion = "local-1"

// configFrame 构造基线配置帧（与扫描下发共用同一发送队列，单写者模型）。
func configFrame() *collectorv1.ServerMessage {
	return &collectorv1.ServerMessage{
		ConfigVersion:            localConfigVersion,
		BacklogMaxBytesPerSecond: 1 << 20,
		BacklogMaxBatches:        10,
		BacklogMaxParallel:       1,
	}
}

func (s *Service) Connect(stream grpc.BidiStreamingServer[collectorv1.AgentMessage, collectorv1.ServerMessage]) error {
	var agentID string
	// 单写者模型：本循环与扫描下发都只往队列投递，唯一的 Send 发生在这里。
	sendCh := make(chan *collectorv1.ServerMessage, agentStreamLimit)
	senderDone := make(chan error, 1)
	go func() {
		for msg := range sendCh {
			if err := stream.Send(msg); err != nil {
				senderDone <- err
				return
			}
		}
		senderDone <- nil
	}()
	defer func() {
		s.unregisterStream(agentID, sendCh)
		close(sendCh)
		if err := <-senderDone; err != nil {
			s.logger.Warn("agent stream sender stopped", "agent_id", agentID, "error", err)
		}
	}()
	// 锁步协议应答（P1-12 修正，2026-12-17 生产回归教训）：Agent 的 sendAndReceive
	// 每发送一条上行消息都会阻塞等待一帧下行应答（transport/grpc.go receiveResponse
	// 的 Recv 无超时）——旧实现里"每条消息回一帧配置帧"不是 spam，而是协议应答帧，
	// 顺带承载基线配置版本与积压限速参数。曾错误地优化为每流一次，导致 Agent 发出
	// 注册后的第一批消息即死等在 Recv 上，心跳/指标全部停摆、面板集体离线。
	// 因此每处理一条上行消息必须恰好回一帧；帧体积仅百余字节，带宽可忽略。
	// 若未来要消除逐帧应答，必须连同 Agent 锁步模型一起重新设计。
	for {
		message, err := stream.Recv()
		if err != nil {
			s.logger.Warn("agent stream closed", "agent_id", agentID, "error", err)
			return err
		}
		if current := messageAgentID(message); current != "" {
			agentID = current
		}
		if payload, ok := message.GetPayload().(*collectorv1.AgentMessage_Register); ok && payload != nil {
			// 证书身份绑定：Register 帧的 agent_id 必须与对端 client 证书 CN 一致，
			// 否则记录 WARN 并返回错误关闭流（defer 会注销未成功注册的队列）。
			if err := s.verifyAgentIdentity(stream.Context(), agentID, "connect"); err != nil {
				return err
			}
			s.registerStream(agentID, sendCh)
		}
		if err := s.handle(message); err != nil {
			s.logger.Warn("reject agent message", "error", err)
			return err
		}
		select {
		case sendCh <- configFrame():
		default:
			// 队列满说明 Agent 侧已停滞，继续收包意义有限。
			return fmt.Errorf("agent %s 发送队列已满，终止会话", agentID)
		}
		printAcceptedMessage(message)
	}
}

func printAcceptedMessage(message *collectorv1.AgentMessage) {
	const reset = "\x1b[0m"
	color := "\x1b[37m"
	detail := "unknown"
	switch payload := message.GetPayload().(type) {
	case *collectorv1.AgentMessage_Register:
		color = "\x1b[32m"
		detail = fmt.Sprintf("REGISTER host=%s ip=%s os=%s/%s agent=%s labels=%v",
			payload.Register.GetHostname(), payload.Register.GetIpAddress(),
			payload.Register.GetOs(),
			payload.Register.GetArchitecture(), payload.Register.GetAgentVersion(),
			payload.Register.GetLabels())
	case *collectorv1.AgentMessage_Heartbeat:
		color = "\x1b[36m"
		heartbeat := payload.Heartbeat
		detail = fmt.Sprintf(
			"HEARTBEAT agent=%s os=%s time=%s memory=%s/%s processes=%d ports=%d telegraf=%s/%s queue=%s %.1f%%",
			heartbeat.GetAgentId(), heartbeat.GetOsVersion(),
			time.Unix(0, heartbeat.GetSystemTimeUnixNano()).UTC().Format(time.RFC3339),
			formatBytes(heartbeat.GetMemoryUsedBytes()), formatBytes(heartbeat.GetMemoryTotalBytes()),
			heartbeat.GetProcessCount(), heartbeat.GetListeningPortCount(),
			heartbeat.GetTelegrafState(), heartbeat.GetTelegrafVersion(),
			heartbeat.GetQueueAlertLevel(), heartbeat.GetQueueUsagePercent())
	case *collectorv1.AgentMessage_Metrics:
		color = "\x1b[33m"
		metrics := payload.Metrics
		detail = fmt.Sprintf("METRICS agent=%s sequence=%d collected=%s bytes=%d",
			metrics.GetAgentId(), metrics.GetSequence(),
			time.Unix(0, metrics.GetCollectedAtUnixNano()).UTC().Format(time.RFC3339),
			len(metrics.GetGzipLineProtocol()))
	case *collectorv1.AgentMessage_Event:
		color = "\x1b[35m"
		detail = fmt.Sprintf("EVENT agent=%s type=%s", payload.Event.GetAgentId(), payload.Event.GetEventType())
	case *collectorv1.AgentMessage_SecurityScanResult:
		color = "\x1b[33m"
		scan := payload.SecurityScanResult
		detail = fmt.Sprintf("SECURITY agent=%s kind=%s score=%d ok=%v bytes=%d",
			scan.GetAgentId(), scan.GetKind(), scan.GetScore(), scan.GetOk(), len(scan.GetPayloadJson()))
	case *collectorv1.AgentMessage_Perception:
		color = "\x1b[35m"
		perception := payload.Perception
		detail = fmt.Sprintf("PERCEPTION agent=%s signals=%d", perception.GetAgentId(), len(perception.GetSignals()))
	}
	fmt.Printf("%s[%s] accepted %s%s\n", color, time.Now().Format("2006-01-02 15:04:05"), detail, reset)
}

func formatBytes(value uint64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	div, exp := uint64(unit), 0
	for value >= div*unit && exp < 6 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(div), "KMGTPE"[exp])
}

func (s *Service) handle(message *collectorv1.AgentMessage) error {
	switch payload := message.GetPayload().(type) {
	case *collectorv1.AgentMessage_Register:
		register := payload.Register
		return s.store.UpsertAgent(state.AgentSnapshot{
			AgentID: register.GetAgentId(), BootID: register.GetBootId(),
			Hostname: register.GetHostname(), CurrentIP: register.GetIpAddress(),
			OS: register.GetOs(), Architecture: register.GetArchitecture(),
			AgentVersion: register.GetAgentVersion(), TelegrafVersion: register.GetTelegrafVersion(),
			ConfigVersion: register.GetConfigVersion(), Labels: register.GetLabels(),
			Environment: register.GetLabels()["environment"],
			Site:        register.GetLabels()["site"], Role: register.GetLabels()["role"],
			OnlineState: "online", TelegrafState: "unknown",
		}, time.Now().UTC())
	case *collectorv1.AgentMessage_Heartbeat:
		heartbeat := payload.Heartbeat
		// P1-4：心跳的 4 类写库（详情/变更源/感知能力/telegraf 状态）原来
		// 是 4 次独立 UPDATE，中途失败会留下半套心跳状态；现在包进单个
		// 事务（ApplyHeartbeat），整体成功或整体回滚，失败终止该流由 Agent 重连重报。
		return s.store.ApplyHeartbeat(state.HeartbeatUpdate{
			AgentID:                    heartbeat.GetAgentId(),
			BootID:                     heartbeat.GetBootId(),
			Sequence:                   heartbeat.GetSequence(),
			QueueBytes:                 heartbeat.GetQueueBytes(),
			DroppedBatches:             heartbeat.GetDroppedMetricBatches(),
			TelegrafRunning:            heartbeat.GetTelegrafRunning(),
			TelegrafPID:                heartbeat.GetTelegrafPid(),
			AgentStartedAt:             time.Unix(0, heartbeat.GetAgentStartedAtUnixNano()).UTC(),
			AgentMemoryBytes:           heartbeat.GetAgentMemoryBytes(),
			AgentGoroutines:            heartbeat.GetAgentGoroutines(),
			QueueCapacityBytes:         heartbeat.GetQueueCapacityBytes(),
			QueueUsagePercent:          heartbeat.GetQueueUsagePercent(),
			QueueAlertLevel:            heartbeat.GetQueueAlertLevel(),
			OSVersion:                  heartbeat.GetOsVersion(),
			SystemTime:                 time.Unix(0, heartbeat.GetSystemTimeUnixNano()).UTC(),
			MemoryTotalBytes:           heartbeat.GetMemoryTotalBytes(),
			MemoryUsedBytes:            heartbeat.GetMemoryUsedBytes(),
			ProcessCount:               heartbeat.GetProcessCount(),
			ListeningPortCount:         heartbeat.GetListeningPortCount(),
			Load1:                      heartbeat.GetLoad1(),
			SystemUptimeSeconds:        heartbeat.GetSystemUptimeSeconds(),
			CPUModel:                   heartbeat.GetCpuModel(),
			PhysicalCPUCores:           heartbeat.GetPhysicalCpuCores(),
			LogicalCPUCores:            heartbeat.GetLogicalCpuCores(),
			HardwareTemperatureC:       heartbeat.GetHardwareTemperatureC(),
			Processes:                  processSnapshots(heartbeat.GetProcesses()),
			Temperatures:               temperatureSnapshots(heartbeat.GetTemperatures()),
			EventMetricsJSON:           heartbeat.GetEventMetricsJson(),
			ChangeSourcesJSON:          heartbeat.GetChangeSourcesJson(),
			PerceptionCapabilitiesJSON: heartbeat.GetPerceptionCapabilitiesJson(),
			TelegrafState:              heartbeat.GetTelegrafState(),
			TelegrafVersion:            heartbeat.GetTelegrafVersion(),
			TelegrafLastMetric:         time.Unix(0, heartbeat.GetTelegrafLastMetricUnixNano()).UTC(),
			At:                         time.Now().UTC(),
		})
	case *collectorv1.AgentMessage_Metrics:
		return s.recordMetrics(payload.Metrics)
	case *collectorv1.AgentMessage_Event:
		event := payload.Event
		return s.store.Publish("agent_events", event.GetAgentId(), event)
	case *collectorv1.AgentMessage_SecurityScanResult:
		return s.handleSecurityScanResult(payload.SecurityScanResult)
	case *collectorv1.AgentMessage_Perception:
		return s.handlePerception(payload.Perception)
	case *collectorv1.AgentMessage_ChangeRestoreResult:
		return s.handleChangeRestoreResult(payload.ChangeRestoreResult)
	default:
		return fmt.Errorf("empty AgentMessage payload")
	}
}

func processSnapshots(processes []*collectorv1.ProcessInfo) []state.ProcessSnapshot {
	result := make([]state.ProcessSnapshot, 0, len(processes))
	for _, process := range processes {
		if process == nil {
			continue
		}
		result = append(result, state.ProcessSnapshot{
			PID: int(process.GetPid()), Name: process.GetName(), MemoryBytes: process.GetMemoryBytes(),
		})
	}
	return result
}

func temperatureSnapshots(temperatures []*collectorv1.TemperatureReading) []state.TemperatureSnapshot {
	result := make([]state.TemperatureSnapshot, 0, len(temperatures))
	for _, temperature := range temperatures {
		if temperature == nil {
			continue
		}
		result = append(result, state.TemperatureSnapshot{
			Name: temperature.GetName(), Celsius: temperature.GetCelsius(),
		})
	}
	return result
}

func (s *Service) recordMetrics(batch *collectorv1.MetricBatch) error {
	if batch.GetAgentId() == "" || batch.GetBootId() == "" || batch.GetSequence() == 0 {
		return fmt.Errorf("agent_id, boot_id, and sequence are required")
	}
	payload := batch.GetGzipLineProtocol()
	if len(payload) == 0 || len(payload) > 8<<20 {
		return fmt.Errorf("metric payload size is invalid")
	}
	claimed, err := s.store.ClaimMetric(batch.GetAgentId(), batch.GetSequence(), time.Now().UTC())
	if err != nil {
		return err
	}
	if !claimed {
		return nil
	}
	if err := s.store.Publish("metrics", batch.GetAgentId(), map[string]any{
		"agent_id": batch.GetAgentId(), "boot_id": batch.GetBootId(),
		"sequence": batch.GetSequence(), "payload": payload,
	}); err != nil {
		_ = s.store.ReleaseMetric(batch.GetAgentId(), batch.GetSequence())
		return err
	}
	return nil
}

func messageAgentID(message *collectorv1.AgentMessage) string {
	switch payload := message.GetPayload().(type) {
	case *collectorv1.AgentMessage_Register:
		return payload.Register.GetAgentId()
	case *collectorv1.AgentMessage_Heartbeat:
		return payload.Heartbeat.GetAgentId()
	case *collectorv1.AgentMessage_Metrics:
		return payload.Metrics.GetAgentId()
	case *collectorv1.AgentMessage_Event:
		return payload.Event.GetAgentId()
	case *collectorv1.AgentMessage_Perception:
		return payload.Perception.GetAgentId()
	default:
		return ""
	}
}
