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

// TestConnectSendsConfigFrameOnce 验证 P1-6：配置帧每条流只在注册成功后发送
// 一次；后续心跳/指标消息不再重复投递（旧实现每条消息 spam 一次）。
func TestConnectSendsConfigFrameOnce(t *testing.T) {
	service := newConnectTestService(t)
	stream := &fakeConnectStream{messages: []*collectorv1.AgentMessage{
		registerMessage("agent-1"),
		heartbeatMessage("agent-1"),
		heartbeatMessage("agent-1"),
	}}
	_ = service.Connect(stream)

	var configFrames []*collectorv1.ServerMessage
	for _, message := range stream.sent {
		if message.GetConfigVersion() != "" {
			configFrames = append(configFrames, message)
		}
	}
	if len(configFrames) != 1 {
		t.Fatalf("config frames sent = %d, want 1 (收到 %d 条下行)", len(configFrames), len(stream.sent))
	}
	if configFrames[0].GetConfigVersion() != localConfigVersion {
		t.Fatalf("config version = %q, want %q", configFrames[0].GetConfigVersion(), localConfigVersion)
	}
}

// TestConnectNoConfigFrameWithoutRegister 验证未注册的流不投递配置帧
// （配置帧跟随注册成功事件，而不是无条件下发）。
func TestConnectNoConfigFrameWithoutRegister(t *testing.T) {
	service := newConnectTestService(t)
	stream := &fakeConnectStream{messages: []*collectorv1.AgentMessage{
		heartbeatMessage("agent-1"),
	}}
	_ = service.Connect(stream)

	if len(stream.sent) != 0 {
		t.Fatalf("unregistered stream got %d downstream messages, want 0", len(stream.sent))
	}
}
