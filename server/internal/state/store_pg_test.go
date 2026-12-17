package state

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"monitor-server/internal/config"
	"monitor-server/internal/testutil/pgtest"
)

// newTestStore 在独立 schema 里迁移测试所需表并构造 Store。
// 无 COLLECTOR_TEST_PG_DSN 时跳过（见 pgtest 包注释）。
func newTestStore(t *testing.T, claimTimeoutSeconds int) *Store {
	t.Helper()
	db := pgtest.Open(t)
	if err := db.AutoMigrate(
		&Agent{}, &OutboxEvent{}, &MetricReceipt{}, &PerceptionSignalRow{},
	); err != nil {
		t.Fatalf("migrate test schema: %v", err)
	}
	return NewStore(db, config.OutboxConfig{ClaimTimeoutSeconds: claimTimeoutSeconds})
}

// TestClaimEventsAtomicDedup 验证原子认领：
// 同一批事件不会被并发/连续两次认领（SKIP LOCKED 语义），Ack 后删除。
func TestClaimEventsAtomicDedup(t *testing.T) {
	store := newTestStore(t, 300)
	for i := 0; i < 3; i++ {
		if err := store.Publish("metrics", "agent-1", map[string]any{"sequence": i}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := store.ClaimEvents("metrics", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 3 {
		t.Fatalf("first claim got %d events, want 3", len(first))
	}
	for _, event := range first {
		if event.ClaimedAt == nil {
			t.Fatalf("event %d claimed_at should be set", event.ID)
		}
		if event.ClaimedBy == "" {
			t.Fatalf("event %d claimed_by should be set", event.ID)
		}
	}
	// 已认领且未超时的事件不允许被二次认领（旧实现的双发根因）。
	second, err := store.ClaimEvents("metrics", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 0 {
		t.Fatalf("second claim got %d events, want 0 (已认领事件不得重复认领)", len(second))
	}
	ids := make([]uint, len(first))
	for i, event := range first {
		ids[i] = event.ID
	}
	if err := store.AckEvents(ids); err != nil {
		t.Fatal(err)
	}
	var remaining int64
	if err := store.db.Model(&OutboxEvent{}).Count(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("after ack %d events remain, want 0", remaining)
	}
}

// TestClaimEventsReclaimTimeout 验证认领超时回收：
// claimed_at 超过回收时长的事件视为上次 worker 已死，可被重新认领。
func TestClaimEventsReclaimTimeout(t *testing.T) {
	store := newTestStore(t, 2) // 2 秒回收，缩短测试等待
	if err := store.Publish("metrics", "agent-1", map[string]any{"sequence": 1}); err != nil {
		t.Fatal(err)
	}
	first, err := store.ClaimEvents("metrics", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 {
		t.Fatalf("first claim got %d events, want 1", len(first))
	}
	if again, err := store.ClaimEvents("metrics", 10); err != nil || len(again) != 0 {
		t.Fatalf("claim before reclaim timeout got %d events (err=%v), want 0", len(again), err)
	}
	time.Sleep(2100 * time.Millisecond)
	reclaimed, err := store.ClaimEvents("metrics", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(reclaimed) != 1 {
		t.Fatalf("claim after reclaim timeout got %d events, want 1 (认领超时应回收)", len(reclaimed))
	}
	if reclaimed[0].ID != first[0].ID {
		t.Fatalf("reclaimed event id = %d, want %d", reclaimed[0].ID, first[0].ID)
	}
}

// TestReleaseEventsBackoff 验证 ReleaseEvents 语义不变：
// claimed_at 清空 + available_at 退避 5s，退避期内不可再认领。
func TestReleaseEventsBackoff(t *testing.T) {
	store := newTestStore(t, 300)
	if err := store.Publish("metrics", "agent-1", map[string]any{"sequence": 1}); err != nil {
		t.Fatal(err)
	}
	first, err := store.ClaimEvents("metrics", 10)
	if err != nil || len(first) != 1 {
		t.Fatalf("claim: %d events, err=%v", len(first), err)
	}
	before := time.Now().UTC()
	if err := store.ReleaseEvents([]uint{first[0].ID}); err != nil {
		t.Fatal(err)
	}
	var released OutboxEvent
	if err := store.db.First(&released, first[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if released.ClaimedAt != nil {
		t.Fatal("released event claimed_at should be nil")
	}
	if delta := released.AvailableAt.Sub(before); delta < 4*time.Second || delta > 6*time.Second {
		t.Fatalf("released available_at = %v, want ~5s after now (%v)", released.AvailableAt, before)
	}
	if again, err := store.ClaimEvents("metrics", 10); err != nil || len(again) != 0 {
		t.Fatalf("claim during backoff got %d events (err=%v), want 0", len(again), err)
	}
}

// TestEvaluateOnlineStatesSetUpdate 验证集合 UPDATE 的状态判定与逐条版一致。
func TestEvaluateOnlineStatesSetUpdate(t *testing.T) {
	store := newTestStore(t, 300)
	now := time.Now().UTC()
	agents := []Agent{
		{ID: "fresh", LastHeartbeatAt: now.Add(-1 * time.Second)},
		{ID: "suspect-age", LastHeartbeatAt: now.Add(-11 * time.Second)},
		{ID: "offline-age", LastHeartbeatAt: now.Add(-20 * time.Second)},
		// 已是目标状态：集合 UPDATE 不应报错，状态保持不变。
		{ID: "already-offline", LastHeartbeatAt: now.Add(-30 * time.Second), OnlineState: "offline"},
		{ID: "already-online", LastHeartbeatAt: now.Add(-2 * time.Second), OnlineState: "online"},
	}
	for i := range agents {
		if err := store.db.Create(&agents[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := store.EvaluateOnlineStates(now); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"fresh": "online", "suspect-age": "suspect", "offline-age": "offline",
		"already-offline": "offline", "already-online": "online",
	}
	for id, expected := range want {
		var agent Agent
		if err := store.db.Where("id = ?", id).First(&agent).Error; err != nil {
			t.Fatal(err)
		}
		if agent.OnlineState != expected {
			t.Fatalf("agent %s online_state = %q, want %q", id, agent.OnlineState, expected)
		}
	}
}

// TestApplyHeartbeatJSONValidation 验证 P1-8：心跳直通 JSON 非法时丢弃该字段
// 而不是让整条 UPDATE 失败（心跳流不断）。
func TestApplyHeartbeatJSONValidation(t *testing.T) {
	store := newTestStore(t, 300)
	if err := store.UpsertAgent(AgentSnapshot{AgentID: "agent-1", Hostname: "h1"}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	// 非法 event_metrics_json：丢弃字段但不报错。
	if err := store.ApplyHeartbeat(HeartbeatUpdate{
		AgentID: "agent-1", BootID: "b1", Sequence: 1,
		EventMetricsJSON:  `{"oom_count":`, // 截断的非法 JSON
		ChangeSourcesJSON: `{"config":true`,
		TelegrafState:     "running", TelegrafVersion: "1.0", TelegrafLastMetric: at, At: at,
	}); err != nil {
		t.Fatalf("invalid JSON heartbeat should not fail: %v", err)
	}
	var agent Agent
	if err := store.db.Where("id = ?", "agent-1").First(&agent).Error; err != nil {
		t.Fatal(err)
	}
	// GORM 把 jsonb NULL 扫描回空串。
	if agent.EventMetricsJSON != "" {
		t.Fatalf("event_metrics_json = %q, want NULL after dropping invalid JSON", agent.EventMetricsJSON)
	}
	if agent.ChangeSourcesJSON != "" {
		t.Fatalf("change_sources_json = %q, want NULL after dropping invalid JSON", agent.ChangeSourcesJSON)
	}
	// 合法 JSON 正常入库。
	if err := store.ApplyHeartbeat(HeartbeatUpdate{
		AgentID: "agent-1", BootID: "b1", Sequence: 2,
		EventMetricsJSON:  `{"oom_count":0}`,
		ChangeSourcesJSON: `{"config":true}`,
		TelegrafState:     "running", TelegrafVersion: "1.0", TelegrafLastMetric: at, At: at,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.db.Where("id = ?", "agent-1").First(&agent).Error; err != nil {
		t.Fatal(err)
	}
	var eventMetrics map[string]any
	if err := json.Unmarshal([]byte(agent.EventMetricsJSON), &eventMetrics); err != nil {
		t.Fatalf("event_metrics_json = %q, want valid JSON: %v", agent.EventMetricsJSON, err)
	}
}

// TestPerceptionEvidenceInvalidJSONDropped 验证 P1-8：非法 evidence_json
// 被置空丢弃，同批其余信号照常入库（流不断）。
func TestPerceptionEvidenceInvalidJSONDropped(t *testing.T) {
	store := newTestStore(t, 300)
	rows := []*PerceptionSignalRow{
		{AgentID: "agent-1", SignalID: "s1", Kind: "change", Family: "change", Fingerprint: "f1",
			Subject: "sub1", EvidenceJSON: `{"diff":`, ObservedAt: time.Now().UTC()},
		{AgentID: "agent-1", SignalID: "s2", Kind: "change", Family: "change", Fingerprint: "f2",
			Subject: "sub2", EvidenceJSON: `{"ok":true}`, ObservedAt: time.Now().UTC()},
	}
	if err := store.SavePerceptionSignals(context.Background(), rows); err != nil {
		t.Fatalf("invalid evidence must not fail the batch: %v", err)
	}
	var saved []PerceptionSignalRow
	if err := store.db.Where("agent_id = ?", "agent-1").Order("signal_id").Find(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 {
		t.Fatalf("saved %d signals, want 2", len(saved))
	}
	if saved[0].EvidenceJSON != "" {
		t.Fatalf("invalid evidence = %q, want dropped (empty)", saved[0].EvidenceJSON)
	}
	if saved[1].EvidenceJSON != `{"ok":true}` {
		t.Fatalf("valid evidence = %q, want kept", saved[1].EvidenceJSON)
	}
}

// TestBuildDSNEscapesPassword 验证 P1-7：DSN 用 url.URL 构造，
// 密码含特殊字符（@ : / 空格 引号）时被正确转义，不再破坏解析。
func TestBuildDSNEscapesPassword(t *testing.T) {
	dsn := buildDSN(config.PostgresConfig{
		Host: "db.example", Port: 5433, User: "svc", Password: `p@ss'wo:rd/ x`,
		Database: "monitor", SSLMode: "require",
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("dsn = %q, want a parseable URL: %v", dsn, err)
	}
	if parsed.User == nil || parsed.User.Username() != "svc" {
		t.Fatalf("dsn = %q, want user svc", dsn)
	}
	if password, ok := parsed.User.Password(); !ok || password != `p@ss'wo:rd/ x` {
		t.Fatalf("dsn = %q, want password round-tripped, got %q (ok=%v)", dsn, password, ok)
	}
	if parsed.Host != "db.example:5433" || parsed.Path != "/monitor" {
		t.Fatalf("dsn = %q, want host db.example:5433 and path /monitor", dsn)
	}
	if !strings.Contains(dsn, "sslmode=require") {
		t.Fatalf("dsn = %q, want sslmode query param", dsn)
	}
}
