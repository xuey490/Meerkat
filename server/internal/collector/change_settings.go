package collector

import (
	"context"
	"fmt"
	"time"

	collectorv1 "monitor-server/api/proto/collector/v1"
)

// RequestChangeSettings 向在线 Agent 下发变更采集设置。
//
// 语义与 RequestSecurityScan 不同：设置是「状态」而不是「一次性指令」——
// 同一份设置重复下发是幂等的，Agent 按 revision 判断新旧。
// 这里不做在途守卫：设置可以随时重发（中心保存一次就下发一次）。
//
// 参数 Parameters:
//   - agentID (string): 目标主机 ID。
//   - settings (*collectorv1.ChangeSettings): 采集设置。
//
// 返回 Returns:
//   - err (error): Agent 不在线或投递超时返回非 nil。
func (s *Service) RequestChangeSettings(agentID string, settings *collectorv1.ChangeSettings) error {
	if settings == nil {
		return fmt.Errorf("变更设置不能为空")
	}
	s.mu.Lock()
	ch, ok := s.streams[agentID]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("agent %s 不在线或尚未注册，无法下发变更设置", agentID)
	}
	msg := &collectorv1.ServerMessage{ChangeSettings: settings}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	select {
	case ch <- msg:
		s.logger.Info("change settings dispatched", "agent_id", agentID, "revision", settings.GetRevision())
		return nil
	case <-ctx.Done():
		return fmt.Errorf("向 agent %s 投递变更设置超时", agentID)
	}
}
