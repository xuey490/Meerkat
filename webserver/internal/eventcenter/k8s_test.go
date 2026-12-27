package eventcenter

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestApplyK8sEvents 验证首轮只发布最近事件、之后按 UID 去重、读取失败的集群保持原状态。
func TestApplyK8sEvents(t *testing.T) {
	svc := &Service{opts: Options{Enabled: true}, Bus: NewBus(nil, time.Minute)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	published := make(chan Signal, 32)
	svc.Bus.Subscribe(func(signal Signal) { published <- signal })
	go svc.Bus.Run(ctx)

	now := time.Now()
	recent := K8sEvent{ClusterID: 1, ClusterName: "prod", AccessAgentID: "access", UID: "a", Namespace: "web",
		Kind: "Pod", Name: "api", Reason: "FailedScheduling", Message: "0/3 nodes available", Count: 3, LastAt: now.Add(-time.Minute)}
	stale := K8sEvent{ClusterID: 1, AccessAgentID: "access", UID: "b", Reason: "BackOff", LastAt: now.Add(-2 * time.Hour)}
	oom := K8sEvent{ClusterID: 1, ClusterName: "prod", AccessAgentID: "access", UID: "d", Namespace: "web",
		Kind: "Pod", Name: "api", Reason: "OOMKilling", Message: "out of memory", LastAt: now}
	states := map[uint]*k8sPollState{}

	svc.applyK8sEvents([]K8sEvent{recent, stale, {ClusterID: 1, AccessAgentID: "access"}, {UID: "x"}}, states, now)
	signal := takeSignal(t, published)
	if signal.Kind != SignalKindK8s || signal.Family != FamilyK8s || signal.AgentID != "access" ||
		signal.Fingerprint != "k8s.failedscheduling" || signal.Severity != SeverityMedium ||
		len(signal.ID) != 32 || signal.Subject != "prod/web/Pod/api" || !strings.Contains(signal.Message, "0/3 nodes available") ||
		!strings.Contains(signal.Evidence, `"uid":"a"`) || !strings.Contains(signal.Tags, "cluster:prod") {
		t.Fatalf("unexpected k8s signal: %+v", signal)
	}
	if !states[1].primed || len(states[1].seen) != 2 {
		t.Fatalf("first poll must mark stale events as seen: %+v", states[1])
	}

	svc.applyK8sEvents([]K8sEvent{recent, oom}, states, now)
	if signal = takeSignal(t, published); signal.Fingerprint != "k8s.oomkilling" || signal.Severity != SeverityHigh {
		t.Fatalf("new event not published with high severity: %+v", signal)
	}
	assertSilent(t, published)

	// 集群 1 本轮读取失败（结果里没有它）：状态保持，不会被重新当作首轮。
	svc.applyK8sEvents(nil, states, now)
	svc.applyK8sEvents([]K8sEvent{recent, oom}, states, now)
	assertSilent(t, published)

	later := K8sEvent{ClusterID: 1, AccessAgentID: "access", UID: "d", Reason: "OOMKilling", LastAt: now.Add(time.Minute)}
	svc.applyK8sEvents([]K8sEvent{later}, states, now.Add(time.Minute))
	assertSilent(t, published)
	if len(states[1].seen) != 1 {
		t.Fatalf("expired events must leave the seen set: %+v", states[1].seen)
	}
}

// TestK8sNotPolicyTargetable 守住「集群事件只展示、不触发处置」：k8s 不是可建策略的场景。
func TestK8sNotPolicyTargetable(t *testing.T) {
	if slices.Contains(KnownFamilies(), FamilyK8s) {
		t.Fatal("k8s family must not be policy targetable")
	}
	if k8sSignal(K8sEvent{UID: "u", Reason: "  "}).Fingerprint != "k8s.unknown" {
		t.Fatal("missing reason must fall back to unknown")
	}
}

// takeSignal 读取一条已发布信号，超时视为未发布。
func takeSignal(t *testing.T, published <-chan Signal) Signal {
	t.Helper()
	select {
	case signal := <-published:
		return signal
	case <-time.After(time.Second):
		t.Fatal("expected signal was not published")
		return Signal{}
	}
}

// assertSilent 确认没有新的信号被发布。
func assertSilent(t *testing.T, published <-chan Signal) {
	t.Helper()
	select {
	case signal := <-published:
		t.Fatalf("unexpected signal published: %+v", signal)
	case <-time.After(50 * time.Millisecond):
	}
}
