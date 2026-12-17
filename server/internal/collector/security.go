package collector

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"monitor-server/internal/state"

	collectorv1 "monitor-server/api/proto/collector/v1"
)

// scanSendTimeout 是向单条 Agent 流投递扫描指令的等待上限。
const scanSendTimeout = 5 * time.Second

// scanInFlightTimeout 是在途扫描的宽限时长：超过它仍未收到结果，
// 视为结果丢失（Agent 重启/掉线），允许重新下发。
const scanInFlightTimeout = 10 * time.Minute

// scanInFlight 描述一单在途扫描。
type scanInFlight struct {
	// scanID 下发时生成的批次。
	scanID int64
	// startedAt 下发时间。
	startedAt time.Time
}

// markScanInFlight 记录一单在途扫描；若该主机已有未超期的在途任务则拒绝。
//
// 参数 Parameters:
//   - agentID (string): 目标主机。
//   - scanID (int64): 本次批次。
//
// 返回 Returns:
//   - err (error): 已有在途任务时返回带下发时间的提示（前端直接展示）。
func (s *Service) markScanInFlight(agentID string, scanID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.inflight[agentID]; ok {
		if time.Since(prev.startedAt) < scanInFlightTimeout {
			return fmt.Errorf("主机 %s 有扫描任务尚未完成（下发于 %s，结果异步回传），请稍候刷新；超过 %d 分钟未回传才可重新下发",
				agentID, prev.startedAt.Format("15:04:05"), int(scanInFlightTimeout/time.Minute))
		}
		// 超期：视为结果丢失，允许覆盖。
		slog.Warn("stale in-flight scan replaced", "agent_id", agentID,
			"old_scan_id", prev.scanID, "age", time.Since(prev.startedAt).Round(time.Second))
	}
	s.inflight[agentID] = scanInFlight{scanID: scanID, startedAt: time.Now()}
	return nil
}

// clearScanInFlight 清除主机的在途标记（结果回传即解除；ok=false 同样解除——
// Agent 明确回报失败也允许重新下发）。
func (s *Service) clearScanInFlight(agentID string, scanID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.inflight[agentID]; ok && prev.scanID == scanID {
		delete(s.inflight, agentID)
	}
}

// registerStream 把一条已注册的 Agent 流登记进下发注册表。
// agentID 为空（尚未收到 Register）时不登记。调用方持有独立的 map 锁。
func (s *Service) registerStream(agentID string, sendCh chan *collectorv1.ServerMessage) {
	if agentID == "" {
		return
	}
	s.mu.Lock()
	s.streams[agentID] = sendCh
	s.mu.Unlock()
	s.logger.Info("agent stream registered for push", "agent_id", agentID)
}

// unregisterStream 注销 Agent 流（连接断开时调用）。
func (s *Service) unregisterStream(agentID string, sendCh chan *collectorv1.ServerMessage) {
	if agentID == "" {
		return
	}
	s.mu.Lock()
	if current, ok := s.streams[agentID]; ok && current == sendCh {
		delete(s.streams, agentID)
	}
	s.mu.Unlock()
}

// RequestSecurityScan 向在线 Agent 下发一轮安全扫描指令。
//
// Agent 离线或未注册时返回错误；指令投递成功即返回，
// 结果由 Agent 经 SecurityScanResult 异步回传入库。
//
// 参数 Parameters:
//   - agentID (string): 目标主机 ID。
//   - scanID (int64): 扫描批次（调用方生成，Agent 原样回传）。
//   - kinds ([]string): 期望的检查类型（baseline / threat；空 = 全部）。
//
// 返回 Returns:
//   - err (error): Agent 不在线或投递超时（scanSendTimeout）时返回非 nil。
func (s *Service) RequestSecurityScan(agentID string, scanID int64, kinds []string) error {
	// 在途守卫：同一主机结果回传前不允许重复下发（结果异步回传，重复下发
	// 只会制造重复结果与资源浪费）。超期（scanInFlightTimeout）自动放行。
	if err := s.markScanInFlight(agentID, scanID); err != nil {
		return err
	}
	s.mu.Lock()
	ch, ok := s.streams[agentID]
	s.mu.Unlock()
	if !ok {
		// 主机不在线：本次未进入在途状态，清除标记让下次直接重试。
		s.clearScanInFlight(agentID, scanID)
		return fmt.Errorf("agent %s 不在线或尚未注册，无法下发扫描指令", agentID)
	}
	msg := &collectorv1.ServerMessage{
		SecurityScanRequest: &collectorv1.SecurityScanRequest{ScanId: scanID, Kinds: kinds},
	}
	ctx, cancel := context.WithTimeout(context.Background(), scanSendTimeout)
	defer cancel()
	select {
	case ch <- msg:
		s.logger.Info("security scan dispatched", "agent_id", agentID, "scan_id", scanID, "kinds", kinds)
		return nil
	case <-ctx.Done():
		s.clearScanInFlight(agentID, scanID)
		return fmt.Errorf("向 agent %s 投递扫描指令超时", agentID)
	}
}

// handleSecurityScanResult 处理 Agent 回传的扫描结果：写库并记录日志。
//
// 参数 Parameters:
//   - result (*collectorv1.SecurityScanResult): 回传结果；ok=false 时仅记录失败原因。
//
// 返回 Returns:
//   - err (error): 写库失败时返回非 nil。
func (s *Service) handleSecurityScanResult(result *collectorv1.SecurityScanResult) error {
	// 无论成败，结果已回传即解除在途标记（允许下一次下发）。
	s.clearScanInFlight(result.GetAgentId(), result.GetScanId())
	row := &state.SecurityScan{
		AgentID: result.GetAgentId(), ScanID: result.GetScanId(), Kind: result.GetKind(),
		Score: int(result.GetScore()), PayloadJSON: result.GetPayloadJson(),
	}
	if err := s.store.SaveSecurityScan(context.Background(), row); err != nil {
		return err
	}
	if !result.GetOk() {
		slog.Warn("agent security scan failed", "agent_id", row.AgentID, "error", result.GetError())
	} else {
		slog.Info("security scan result stored", "agent_id", row.AgentID, "kind", row.Kind, "score", row.Score)
	}
	return nil
}
