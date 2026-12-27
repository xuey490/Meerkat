package eventcenter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// K8sEvent is one Kubernetes Warning event observed in a registered cluster.
type K8sEvent struct {
	ClusterID     uint
	ClusterName   string
	AccessAgentID string
	UID           string
	Namespace     string
	Kind          string
	Name          string
	Reason        string
	Message       string
	Source        string
	Count         int32
	FirstAt       time.Time
	LastAt        time.Time
}

// K8sEventSource reads Warning events from every registered cluster.
//
// Implementations must be read-only and must never mutate a cluster. A cluster
// that cannot be reached is reported in the returned error while the clusters
// that were read still contribute their events.
type K8sEventSource interface {
	WarningEvents(ctx context.Context) ([]K8sEvent, error)
}

// Reading cluster events goes through a remote kubectl on the access host, so
// it runs on its own slower ticker and must never block the fast local sources.
const (
	k8sPollInterval   = 60 * time.Second
	k8sPollFirstDelay = 20 * time.Second
	k8sPollTimeout    = 2 * time.Minute
	// k8sRecentWindow bounds what the first poll after a restart may publish,
	// so events that are hours old are not replayed as fresh signals.
	k8sRecentWindow = 15 * time.Minute
	// k8sFailLogEvery 持续失败期间每隔多少轮重申一次告警；进入失败与恢复各记一次。
	k8sFailLogEvery = 10
)

// k8sHighSeverityReasons are the Warning reasons that mean a node or workload
// is actively losing capacity or work.
var k8sHighSeverityReasons = map[string]bool{
	"OOMKilling":           true,
	"SystemOOM":            true,
	"NodeNotReady":         true,
	"EvictionThresholdMet": true,
}

// k8sPollState is the per-cluster bookkeeping of the poller.
type k8sPollState struct {
	primed bool
	seen   map[string]bool
}

// SetK8sEventSource attaches the Kubernetes Warning event source (call before Run).
//
// 参数 Parameters:
//   - source (K8sEventSource): 事件来源；传 nil 关闭轮询。
func (s *Service) SetK8sEventSource(source K8sEventSource) { s.k8sSource = source }

// pollK8sEvents 周期读取各集群的 Warning 事件并发布为 k8s 信号。
//
// 行为约束：随 ctx 取消退出；每轮读取有独立超时。按事件 UID 去重：同一 UID 在其
// 保留期内只发布一次；不可读集群由来源侧按退避跳过。日志只在状态变化时记录
// （进入失败、恢复，以及持续失败每 k8sFailLogEvery 轮重申一次），
// 内容是来源侧归纳的单行原因，不包含 kubectl 的多行原始输出。
func (s *Service) pollK8sEvents(ctx context.Context) {
	ticker := time.NewTicker(k8sPollInterval)
	defer ticker.Stop()
	first := time.After(k8sPollFirstDelay)
	states := map[uint]*k8sPollState{}
	consecutiveFailures := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
		case <-ticker.C:
		}
		pollCtx, cancel := context.WithTimeout(ctx, k8sPollTimeout)
		events, err := s.k8sSource.WarningEvents(pollCtx)
		cancel()
		s.applyK8sEvents(events, states, time.Now())
		if err != nil {
			consecutiveFailures++
			if consecutiveFailures == 1 || consecutiveFailures%k8sFailLogEvery == 0 {
				slog.Warn("eventcenter: kubernetes warning events unavailable",
					"error", err, "consecutive_failures", consecutiveFailures)
			}
			continue
		}
		if consecutiveFailures > 0 {
			slog.Info("eventcenter: kubernetes warning events recovered",
				"after_failures", consecutiveFailures)
			consecutiveFailures = 0
		}
	}
}

// applyK8sEvents 把一轮读取结果并入轮询状态，发布尚未见过的事件。
//
// 首轮只发布最近 k8sRecentWindow 内的事件，避免把历史事件当作新信号；未发布的历史
// 事件同样记为已见。没有出现在本轮结果中的集群保持原状态。
//
// 参数 Parameters:
//   - events ([]K8sEvent): 本轮读到的全部事件。
//   - states (map[uint]*k8sPollState): 各集群的轮询状态，就地更新。
//   - now (time.Time): 本轮的参考时间。
func (s *Service) applyK8sEvents(events []K8sEvent, states map[uint]*k8sPollState, now time.Time) {
	current := map[uint]map[string]bool{}
	for _, event := range events {
		if event.UID == "" || event.ClusterID == 0 || event.AccessAgentID == "" {
			continue
		}
		state := states[event.ClusterID]
		if state == nil {
			state = &k8sPollState{}
			states[event.ClusterID] = state
		}
		if current[event.ClusterID] == nil {
			current[event.ClusterID] = map[string]bool{}
		}
		current[event.ClusterID][event.UID] = true
		stale := !state.primed && (event.LastAt.IsZero() || now.Sub(event.LastAt) > k8sRecentWindow)
		if state.seen[event.UID] || stale {
			continue
		}
		s.Publish(k8sSignal(event))
	}
	for id, uids := range current {
		states[id].seen, states[id].primed = uids, true
	}
}

// k8sSignal 把一条集群事件转成管线信号。
//
// 信号固定在该集群的接入主机上（它是能为该集群执行 kubectl 的机器）；ID 由集群与
// 事件 UID 确定，重复投递时靠主键幂等落库。
//
// 参数 Parameters:
//   - event (K8sEvent): 集群事件。
//
// 返回 Returns:
//   - signal (Signal): kind/family 为 k8s 的信号。
func k8sSignal(event K8sEvent) Signal {
	reason := strings.ToLower(strings.TrimSpace(event.Reason))
	if reason == "" {
		reason = "unknown"
	}
	severity := SeverityMedium
	if k8sHighSeverityReasons[event.Reason] {
		severity = SeverityHigh
	}
	evidence, err := json.Marshal(map[string]any{
		"clusterId": event.ClusterID, "uid": event.UID, "count": event.Count,
		"firstAt": event.FirstAt.UTC().Format(time.RFC3339), "lastAt": event.LastAt.UTC().Format(time.RFC3339),
		"source": event.Source, "reason": event.Reason, "kind": event.Kind,
		"namespace": event.Namespace, "name": event.Name,
	})
	if err != nil {
		// 内容只有基础类型与字符串，实际不会失败；失败时保留空证据而不是中断发布。
		evidence = []byte("{}")
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("k8s|%d|%s", event.ClusterID, event.UID)))
	return Signal{
		ID:          hex.EncodeToString(sum[:16]),
		AgentID:     event.AccessAgentID,
		Kind:        SignalKindK8s,
		Source:      "kubernetes",
		Subject:     strings.Join([]string{event.ClusterName, event.Namespace, event.Kind, event.Name}, "/"),
		Family:      FamilyK8s,
		Fingerprint: "k8s." + reason,
		Severity:    severity,
		Message:     fmt.Sprintf("K8s 集群 %s：%s/%s %s：%s", event.ClusterName, event.Namespace, event.Kind, event.Name, event.Message),
		Evidence:    string(evidence),
		Tags:        "source:k8s,cluster:" + event.ClusterName,
		ObservedAt:  event.LastAt,
	}
}
