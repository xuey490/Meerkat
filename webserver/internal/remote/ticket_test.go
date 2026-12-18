package remote

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// 编译期接口一致性检查：两个票据仓库实现都必须满足 TicketStore。
var (
	_ TicketStore = (*MemoryTicketStore)(nil)
	_ TicketStore = (*RedisTicketStore)(nil)
)

// TestMemoryTicketStoreIssueConsume 覆盖进程内票据的签发与一次性消费。
func TestMemoryTicketStoreIssueConsume(t *testing.T) {
	store := NewMemoryTicketStore()

	token, err := store.Issue("agent-1", "admin", ProtocolSSH)
	if err != nil {
		t.Fatalf("签发票据失败: %v", err)
	}
	if len(token) != 64 {
		t.Fatalf("票据应为 32 字节 hex（64 字符），实际长度 %d", len(token))
	}
	ticket, ok := store.Consume(token)
	if !ok {
		t.Fatal("首次消费票据应成功")
	}
	if ticket.AgentID != "agent-1" || ticket.Operator != "admin" || ticket.Protocol != ProtocolSSH {
		t.Fatalf("票据内容不符: %+v", ticket)
	}
	// 一次性：第二次消费必须失败。
	if _, ok := store.Consume(token); ok {
		t.Fatal("票据应取用即焚，第二次消费却成功")
	}
	// 未知票据。
	if _, ok := store.Consume("missing"); ok {
		t.Fatal("未知票据不应消费成功")
	}
}

// TestMemoryTicketStoreIssueFailsWithoutRandomness 验证随机源故障时签发直接报错，
// 绝不降级为时间戳等可预测票据（评审 P1-7）。
func TestMemoryTicketStoreIssueFailsWithoutRandomness(t *testing.T) {
	original := cryptoRead
	cryptoRead = func([]byte) (int, error) { return 0, errors.New("injected rand failure") }
	defer func() { cryptoRead = original }()

	store := NewMemoryTicketStore()
	if _, err := store.Issue("agent-1", "admin", ProtocolSSH); err == nil {
		t.Fatal("随机源故障时 Issue 必须返回错误，不允许生成可预测票据")
	}
}

// TestRedisTicketStoreIntegration 是 Redis 实现的集成测试。
//
// 本仓库没有内嵌 Redis（miniredis）依赖，为不引入新依赖且不影响 CI，
// 仅在显式提供 TEST_REDIS_ADDR（如 127.0.0.1:6379）时运行；未设置时跳过。
// 覆盖点：SETEX 签发 → GETDEL 一次性消费 → 二次消费失败 → TTL 生效。
func TestRedisTicketStoreIntegration(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("未设置 TEST_REDIS_ADDR，跳过 Redis 票据仓库集成测试（内存实现已由单元测试覆盖；集成验证方法见本函数）")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := client.Ping(pingCtx).Err(); err != nil {
		pingCancel()
		t.Fatalf("连接测试 Redis 失败（TEST_REDIS_ADDR=%s）: %v", addr, err)
	}
	pingCancel()
	defer func() { _ = client.Close() }()

	store := NewRedisTicketStore(client, "monitor:")
	token, err := store.Issue("agent-9", "alice", "rdp")
	if err != nil {
		t.Fatalf("签发票据失败: %v", err)
	}
	// TTL 已设置（30s 内）。
	ttl, err := client.TTL(context.Background(), "monitor:ticket:"+token).Result()
	if err != nil || ttl <= 0 || ttl > ticketTTL+time.Second {
		t.Fatalf("票据 TTL 异常: ttl=%v err=%v", ttl, err)
	}
	ticket, ok := store.Consume(token)
	if !ok || ticket.AgentID != "agent-9" || ticket.Operator != "alice" || ticket.Protocol != "rdp" {
		t.Fatalf("首次消费结果异常: ok=%v ticket=%+v", ok, ticket)
	}
	if _, ok := store.Consume(token); ok {
		t.Fatal("GETDEL 语义下票据应取用即焚，第二次消费却成功")
	}
}
