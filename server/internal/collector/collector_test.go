package collector

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	collectorv1 "monitor-server/api/proto/collector/v1"
	"monitor-server/internal/config"
	"monitor-server/internal/state"
	"monitor-server/internal/testutil/pgtest"

	"google.golang.org/grpc"
)

// fakeConnectStream 是 grpc.BidiStreamingServer 的桩：按序回放消息并记录所有下行。
type fakeConnectStream struct {
	grpc.ServerStream
	messages []*collectorv1.AgentMessage
	sent     []*collectorv1.ServerMessage
	index    int
}

func (f *fakeConnectStream) Recv() (*collectorv1.AgentMessage, error) {
	if f.index >= len(f.messages) {
		return nil, io.EOF
	}
	message := f.messages[f.index]
	f.index++
	return message, nil
}

func (f *fakeConnectStream) Send(message *collectorv1.ServerMessage) error {
	f.sent = append(f.sent, message)
	return nil
}

func (f *fakeConnectStream) Context() context.Context { return context.Background() }

func newConnectTestService(t *testing.T) *Service {
	t.Helper()
	db := pgtest.Open(t)
	if err := db.AutoMigrate(&state.Agent{}, &state.OutboxEvent{}); err != nil {
		t.Fatalf("migrate test schema: %v", err)
	}
	store := state.NewStore(db, config.OutboxConfig{})
	return New(store, slog.Default())
}

func registerMessage(agentID string) *collectorv1.AgentMessage {
	return &collectorv1.AgentMessage{Payload: &collectorv1.AgentMessage_Register{
		Register: &collectorv1.Register{
			AgentId: agentID, Hostname: "host-1", BootId: "boot-1",
			AgentVersion: "dev", ConfigVersion: "local-1",
		},
	}}
}

func heartbeatMessage(agentID string) *collectorv1.AgentMessage {
	return &collectorv1.AgentMessage{Payload: &collectorv1.AgentMessage_Heartbeat{
		Heartbeat: &collectorv1.Heartbeat{
			AgentId: agentID, BootId: "boot-1", Sequence: 1,
			SystemTimeUnixNano: time.Now().UnixNano(),
			TelegrafState:      "running", TelegrafVersion: "1.0",
			TelegrafLastMetricUnixNano: time.Now().UnixNano(),
		},
	}}
}

// TestConnectAcksEveryMessage 验证锁步协议应答（P1-12 修正）：Agent 每发送一条
// 上行消息都会阻塞等待一帧下行应答，因此服务端必须对每条消息恰好回一帧配置帧。
// 曾错误优化为"每流一次"，导致 Agent 发出注册后的第一批消息即死等在 Recv 上、
// 心跳/指标全部停摆（2026-12-17 生产回归）。
func TestConnectAcksEveryMessage(t *testing.T) {
	service := newConnectTestService(t)
	stream := &fakeConnectStream{messages: []*collectorv1.AgentMessage{
		registerMessage("agent-1"),
		heartbeatMessage("agent-1"),
		heartbeatMessage("agent-1"),
	}}
	_ = service.Connect(stream)

	if len(stream.sent) != 3 {
		t.Fatalf("downstream frames = %d, want 3（每条上行消息恰好一帧应答；少一帧 Agent 即死锁）", len(stream.sent))
	}
	for i, message := range stream.sent {
		if message.GetConfigVersion() != localConfigVersion {
			t.Fatalf("frame[%d] config version = %q, want %q", i, message.GetConfigVersion(), localConfigVersion)
		}
	}
}

// TestConnectAcksUnregisteredHeartbeat 验证应答无条件跟随上行消息：
// 即使消息未注册（如身份校验前的乱序帧），也应答一帧，保持协议简单不变式。
func TestConnectAcksUnregisteredHeartbeat(t *testing.T) {
	service := newConnectTestService(t)
	stream := &fakeConnectStream{messages: []*collectorv1.AgentMessage{
		heartbeatMessage("agent-1"),
	}}
	_ = service.Connect(stream)

	if len(stream.sent) != 1 {
		t.Fatalf("unregistered heartbeat got %d downstream messages, want 1（应答与注册解耦）", len(stream.sent))
	}
}
