package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"

	"github.com/company/monitor-webserver/internal/monitor"
)

// PurgeAgent 删除一台服务器及其全部关联数据（服务器列表「删除服务器」入口）。
//
// 顺序：
//  1. 若该主机仍是已登记 Kubernetes 集群的主接入机则拒绝删除；备用接入关系会被解除；
//  2. 再删 InfluxDB 中该主机的全部指标（失败直接中止，不动数据库，避免半清理状态）；
//  3. PostgreSQL 单事务删除告警/事件中心/变更/主机安全/AI 助手/远程运维/采集回执与服务器记录；
//  4. 删除会话录像文件（best effort）；
//  5. 清掉变更模块的链尾缓存，并通知 Collector 清理采集侧状态（best effort）。
//
// 注意：若该主机的 Agent 仍在线，它会在重连后重新注册成一台新主机（历史数据不会回来）。
//
// 参数 Parameters:
//   - ctx (context.Context): 请求上下文。
//   - agentID (string): 主机标识。
//
// 返回 Returns:
//   - result (*monitor.PurgeAgentDataResult): 各表删除行数与清理结果。
//   - err (error): 时序库或数据库清理失败时返回非 nil。
func (a *App) PurgeAgent(ctx context.Context, agentID string) (*monitor.PurgeAgentDataResult, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, errors.New("主机标识不能为空")
	}
	if a.k8s != nil {
		if err := a.k8s.GuardAgentPurge(ctx, agentID); err != nil {
			return nil, err
		}
	}
	if err := a.monitor.DeleteAgentMetrics(ctx, agentID); err != nil {
		return nil, err
	}
	result, err := a.monitor.PurgeAgentData(agentID)
	if err != nil {
		return nil, err
	}
	result.InfluxCleared = true
	// 会话录像文件：路径相对录像目录；文件可能已不存在，忽略 not-exist。
	for _, rel := range result.RecordingPaths {
		abs := a.remote.AbsRecordingPath(rel)
		if abs == "" {
			continue
		}
		if removeErr := os.Remove(abs); removeErr != nil && !os.IsNotExist(removeErr) {
			slog.Warn("删除会话录像失败", "agent_id", agentID, "path", abs, "error", removeErr)
		}
	}
	if a.changeSvc != nil {
		a.changeSvc.Store().ForgetAgent(agentID)
	}
	if err := a.remote.DeleteAgentState(ctx, agentID); err != nil {
		slog.Warn("通知 Collector 清理主机状态失败", "agent_id", agentID, "error", err)
	}
	return result, nil
}
