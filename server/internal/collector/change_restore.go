package collector

import (
	"context"
	"fmt"
	"time"

	collectorv1 "monitor-server/api/proto/collector/v1"
)

// changeRestoreTimeout 是等待 Agent 执行回滚并回传结果的超时。
const changeRestoreTimeout = 15 * time.Second

// RequestChangeRestore 向在线 Agent 下发一次变更回滚指令，并同步等待执行结果。
//
// 与采集设置不同：回滚是一次性动作且需要把成功/失败如实告诉调用方，
// 因此这里按 request_id 注册等待通道，Agent 执行完经 ChangeRestoreResult 回传。
//
// 参数 Parameters:
//   - agentID (string): 目标主机。
//   - request (*collectorv1.ChangeRestoreRequest): 回滚请求（含快照标识与目标路径）。
//
// 返回 Returns:
//   - result (*collectorv1.ChangeRestoreResult): Agent 回执。
//   - err (error): Agent 离线、投递失败或等待超时时返回非 nil。
func (s *Service) RequestChangeRestore(agentID string, request *collectorv1.ChangeRestoreRequest) (*collectorv1.ChangeRestoreResult, error) {
	if request == nil || request.GetRequestId() == "" {
		return nil, fmt.Errorf("回滚请求缺少 request_id")
	}
	s.mu.Lock()
	ch, ok := s.streams[agentID]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("agent %s 不在线或尚未注册，无法下发回滚指令", agentID)
	}
	resultCh := make(chan *collectorv1.ChangeRestoreResult, 1)
	s.restores[request.GetRequestId()] = resultCh
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.restores, request.GetRequestId())
		s.mu.Unlock()
	}()

	msg := &collectorv1.ServerMessage{ChangeRestoreRequest: request}
	sendCtx, cancelSend := context.WithTimeout(context.Background(), scanSendTimeout)
	defer cancelSend()
	select {
	case ch <- msg:
		s.logger.Info("change restore dispatched", "agent_id", agentID,
			"request_id", request.GetRequestId(), "change_id", request.GetChangeId())
	case <-sendCtx.Done():
		return nil, fmt.Errorf("向 agent %s 投递回滚指令超时", agentID)
	}

	waitCtx, cancelWait := context.WithTimeout(context.Background(), changeRestoreTimeout)
	defer cancelWait()
	select {
	case result := <-resultCh:
		return result, nil
	case <-waitCtx.Done():
		return nil, fmt.Errorf("等待 agent %s 回滚结果超时", agentID)
	}
}

// handleChangeRestoreResult 把 Agent 回传的回滚结果投递给等待方。
func (s *Service) handleChangeRestoreResult(result *collectorv1.ChangeRestoreResult) error {
	if result == nil {
		return nil
	}
	s.mu.Lock()
	ch, ok := s.restores[result.GetRequestId()]
	s.mu.Unlock()
	if ok {
		select {
		case ch <- result:
		default:
		}
	}
	if result.GetOk() {
		s.logger.Info("change restore succeeded", "change_id", result.GetChangeId(),
			"object_key", result.GetObjectKey(), "pre_snapshot_id", result.GetPreSnapshotId())
	} else {
		s.logger.Warn("change restore failed", "change_id", result.GetChangeId(),
			"object_key", result.GetObjectKey(), "error", result.GetError())
	}
	return nil
}
