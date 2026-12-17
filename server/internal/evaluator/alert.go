package evaluator

import (
	"context"
	"log/slog"
	"time"

	"monitor-server/internal/state"
)

type AlertEvaluator struct {
	store  *state.Store
	logger *slog.Logger
}

func NewAlertEvaluator(store *state.Store, logger *slog.Logger) *AlertEvaluator {
	return &AlertEvaluator{store: store, logger: logger}
}

// The first evaluator rule is host offline. Metric threshold rules are added
// after the query layer is available; all alerts still use one persisted model.
func (e *AlertEvaluator) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			agents, err := e.store.ListAgents()
			if err != nil {
				e.logger.Error("list agents for alerts", "error", err)
				continue
			}
			for _, agent := range agents {
				if agent.OnlineState == "offline" {
					now := time.Now().UTC()
					created, err := e.store.UpsertOfflineAlert(agent.ID, now)
					if err != nil {
						e.logger.Error("upsert offline alert", "agent_id", agent.ID, "error", err)
						continue
					}
					// P1-3：UpsertOfflineAlert 返回 true 表示告警是新建或从
					// recovered 迁回 critical（状态迁移）；主机持续离线期间
					// 每分钟返回 false——此时不再重复发布，否则 offline 主机
					// 每分钟都会制造一条重复的 outbox 告警事件。
					if !created {
						continue
					}
					_ = e.store.Publish("alerts", agent.ID, map[string]any{
						"rule": "host_offline", "agent_id": agent.ID,
						"state": "critical", "at": now,
					})
				}
			}
		}
	}
}
