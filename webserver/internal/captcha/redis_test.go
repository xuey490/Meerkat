package captcha

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// TestRedisStoreIntegration 是 Redis 验证码仓储的集成测试。
//
// 本仓库没有内嵌 Redis（miniredis）依赖，为不引入新依赖且不影响 CI，
// 仅在显式提供 TEST_REDIS_ADDR（如 127.0.0.1:6379）时运行；未设置时跳过。
// 覆盖点：SETEX 生成 → GETDEL 一次性校验 → 二次校验失败 → 快照与清理。
//
// 也可以用 redis-cli 手工核对键形：
//
//	SET monitor:captcha:<id> "AB2D" EX 180
//	GETDEL monitor:captcha:<id>   # 取用即焚
func TestRedisStoreIntegration(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("未设置 TEST_REDIS_ADDR，跳过 Redis 验证码仓储集成测试（内存实现已由单元测试覆盖；集成验证方法见本函数注释）")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := client.Ping(pingCtx).Err(); err != nil {
		pingCancel()
		t.Fatalf("连接测试 Redis 失败（TEST_REDIS_ADDR=%s）: %v", addr, err)
	}
	pingCancel()
	defer func() { _ = client.Close() }()

	store := NewRedisStore(client, "monitor:", 4, time.Minute)
	id, text, err := store.Generate()
	if err != nil {
		t.Fatalf("生成验证码失败: %v", err)
	}
	// TTL 已设置。
	ttl, err := client.TTL(context.Background(), "monitor:captcha:"+id).Result()
	if err != nil || ttl <= 0 || ttl > time.Minute+time.Second {
		t.Fatalf("验证码 TTL 异常: ttl=%v err=%v", ttl, err)
	}
	// 大小写不敏感 + 一次性。
	if err := store.Verify(id, " "+lower(text)+" "); err != nil {
		t.Fatalf("正确验证码应通过: %v", err)
	}
	if err := store.Verify(id, text); !errors.Is(err, ErrInvalid) {
		t.Fatalf("GETDEL 语义下二次校验应返回 ErrInvalid，却得到: %v", err)
	}
	// 快照与清理。
	if deleted := store.Delete([]string{id}); deleted != 0 {
		t.Fatalf("已消费的验证码不应再可删除，实际删除 %d", deleted)
	}
	id2, text2, err := store.Generate()
	if err != nil {
		t.Fatalf("生成验证码失败: %v", err)
	}
	if entries := store.Snapshot(); len(entries) == 0 {
		t.Fatal("快照不应为空")
	}
	if deleted := store.Delete([]string{id2}); deleted != 1 {
		t.Fatalf("应删除 1 条，实际 %d", deleted)
	}
	if err := store.Verify(id2, text2); !errors.Is(err, ErrInvalid) {
		t.Fatalf("删除后校验应返回 ErrInvalid，却得到: %v", err)
	}
}

// lower 把 ASCII 大写转小写（测试辅助）。
func lower(s string) string {
	b := []byte(s)
	for i := range b {
		if 'A' <= b[i] && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}
