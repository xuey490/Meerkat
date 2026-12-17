package captcha

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// 编译期接口一致性检查：两个实现都必须满足 Store。
var (
	_ Store = (*MemoryStore)(nil)
	_ Store = (*RedisStore)(nil)
)

// TestMemoryStoreGenerateAndVerify 覆盖进程内实现的生成与一次性校验。
func TestMemoryStoreGenerateAndVerify(t *testing.T) {
	store := NewMemoryStore(4, time.Minute, 100)
	defer store.Close()

	id, text, err := store.Generate()
	if err != nil {
		t.Fatalf("生成验证码失败: %v", err)
	}
	if id == "" || len(text) != 4 {
		t.Fatalf("生成的验证码异常: id=%q text=%q", id, text)
	}
	// 大小写不敏感 + 去空白。
	if err := store.Verify(id, "  "+strings.ToLower(text)+" "); err != nil {
		t.Fatalf("正确验证码应通过: %v", err)
	}
	// 一次性：同一个 ID 第二次校验必然失败。
	if err := store.Verify(id, text); !errors.Is(err, ErrInvalid) {
		t.Fatalf("验证码应取用即焚，第二次校验却得到: %v", err)
	}
}

// TestMemoryStoreVerifyFailures 覆盖空参、错误验证码与过期分支。
func TestMemoryStoreVerifyFailures(t *testing.T) {
	store := NewMemoryStore(4, time.Minute, 100)

	if err := store.Verify("", "AB2D"); !errors.Is(err, ErrRequired) {
		t.Fatalf("空 ID 应返回 ErrRequired，却得到: %v", err)
	}
	if err := store.Verify("not-exist", "AB2D"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("不存在的 ID 应返回 ErrInvalid，却得到: %v", err)
	}

	id, text, err := store.Generate()
	if err != nil {
		t.Fatalf("生成验证码失败: %v", err)
	}
	if err := store.Verify(id, "ZZZZ"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("错误验证码应返回 ErrInvalid，却得到: %v", err)
	}
	// 错误尝试同样消费掉验证码（一次性语义）。
	if err := store.Verify(id, text); !errors.Is(err, ErrInvalid) {
		t.Fatalf("校验失败后验证码应被销毁，却得到: %v", err)
	}

	// 过期分支：TTL 1ms，等它过去后再校验。
	expired := NewMemoryStore(4, time.Millisecond, 100)
	defer expired.Close()
	id2, text2, err := expired.Generate()
	if err != nil {
		t.Fatalf("生成验证码失败: %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := expired.Verify(id2, text2); !errors.Is(err, ErrExpired) {
		t.Fatalf("过期验证码应返回 ErrExpired，却得到: %v", err)
	}
}

// TestMemoryStoreSnapshotAndDelete 覆盖缓存管理页用到的快照与清理。
func TestMemoryStoreSnapshotAndDelete(t *testing.T) {
	store := NewMemoryStore(4, time.Minute, 100)
	defer store.Close()

	id, _, err := store.Generate()
	if err != nil {
		t.Fatalf("生成验证码失败: %v", err)
	}
	snap := store.Snapshot()
	found := false
	for _, entry := range snap {
		if entry.ID == id {
			found = true
		}
	}
	if !found {
		t.Fatalf("快照应包含刚生成的验证码: %v", snap)
	}
	if deleted := store.Delete([]string{id, "missing"}); deleted != 1 {
		t.Fatalf("应删除 1 条，实际 %d", deleted)
	}
	if entries := store.Snapshot(); len(entries) != 0 {
		t.Fatalf("删除后快照应为空: %v", entries)
	}
}

// TestRandomTextFailsWithoutRandomness 验证随机源故障时文本生成直接报错（评审 P1-7）。
func TestRandomTextFailsWithoutRandomness(t *testing.T) {
	restore := failRandInt(t)
	defer restore()
	if _, err := randomText(4); err == nil {
		t.Fatal("随机源故障时 randomText 必须返回错误，不允许静默降级为固定文本")
	}
}

// failRandInt 临时把 randInt 替换为必然失败的实现，返回恢复函数。
func failRandInt(t *testing.T) func() {
	t.Helper()
	original := randInt
	randInt = func(int) (int, error) { return 0, errors.New("injected rand failure") }
	return func() { randInt = original }
}
