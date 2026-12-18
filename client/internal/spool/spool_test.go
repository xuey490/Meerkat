package spool

import (
	"testing"
	"time"
)

func TestQueueTracksIdentityAndRetry(t *testing.T) {
	store, err := OpenWithIdentity(t.TempDir(), 1024, "agent-1", "boot-1")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := store.EnqueueWithPriority(1, []byte("cpu value=1i"), PriorityNormal); err != nil {
		t.Fatal(err)
	}
	batch, err := store.Next()
	if err != nil || batch == nil {
		t.Fatalf("batch = %#v, err = %v", batch, err)
	}
	if batch.AgentID != "agent-1" || batch.BootID != "boot-1" || batch.BatchID == "" {
		t.Fatalf("identity = %#v", batch)
	}
	if err := store.Retry(batch.ID, 10*time.Millisecond, time.Second); err != nil {
		t.Fatal(err)
	}
	retried, err := store.NextDue(time.Now().Add(20 * time.Millisecond))
	if err != nil || retried == nil || retried.Attempts != 1 {
		t.Fatalf("retried = %#v, err = %v", retried, err)
	}
}

func TestQueueDropsNormalBeforeAlert(t *testing.T) {
	store, err := OpenWithIdentity(t.TempDir(), 20, "agent-1", "boot-1")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := store.EnqueueWithPriority(1, []byte("1234567890"), PriorityNormal); err != nil {
		t.Fatal(err)
	}
	if err := store.EnqueueWithPriority(2, []byte("abcdefghij"), PriorityAlert); err != nil {
		t.Fatal(err)
	}
	if err := store.EnqueueWithPriority(3, []byte("normal-more"), PriorityNormal); err != nil {
		t.Fatal(err)
	}
	batch, err := store.Next()
	if err != nil || batch == nil || batch.Priority != PriorityAlert {
		t.Fatalf("batch = %#v, err = %v", batch, err)
	}
}

func TestEnforceLimitsEvictsOldestFirstAndTracksBytes(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenWithIdentity(dir, 30, "agent-1", "boot-1")
	if err != nil {
		t.Fatal(err)
	}
	// 10 字节 x 3：容量 30 刚好放下；再插 10 字节必须挤掉最旧的非告警批。
	for i, payload := range []string{"aaaaaaaaaa", "bbbbbbbbbb", "cccccccccc"} {
		if err := store.EnqueueWithPriority(uint64(i+1), []byte(payload), PriorityNormal); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.EnqueueWithPriority(4, []byte("alert-data"), PriorityAlert); err != nil {
		t.Fatal(err)
	}
	// 插入即触发 EnforceLimits：40 > 30，最旧的非告警批（aaaaaaaaaa）被裁掉，
	// 计数精确回到 30（多删少删都不对）。
	if store.bytes != 30 {
		t.Fatalf("in-memory bytes = %d, want 30", store.bytes)
	}
	// 超限：alert-data 插入后总量 40 > 30，最旧的非告警批（aaaaaaaaaa）被裁掉。
	stats, err := store.StatsDetailed()
	if err != nil {
		t.Fatal(err)
	}
	if stats.Bytes != 30 || stats.Dropped != 1 {
		t.Fatalf("stats = %+v, want bytes 30 dropped 1", stats)
	}
	if store.bytes != stats.Bytes {
		t.Fatalf("in-memory bytes %d != SQL bytes %d", store.bytes, stats.Bytes)
	}
	batch, err := store.Next()
	if err != nil || batch == nil {
		t.Fatalf("next = %#v, err = %v", batch, err)
	}
	// 最旧的普通批已删，剩下的普通批按 id 序是 bbbbbbbbbb；alert 批优先级最高先出。
	if batch.Priority != PriorityAlert || string(batch.Payload) != "alert-data" {
		t.Fatalf("batch = %#v", batch)
	}

	// Ack 记账：确认 alert 批后内存计数应减 10。
	if err := store.Ack(batch.ID); err != nil {
		t.Fatal(err)
	}
	if store.bytes != 20 {
		t.Fatalf("after ack in-memory bytes = %d, want 20", store.bytes)
	}

	// 重开存储：内存计数必须从磁盘 SUM 重新加载（P1-11 的基准路径），
	// 再次超限时仍能正确裁剪而不是误判。先关掉旧句柄（Windows 上 WAL
	// 文件被占用时无法在同目录重开）。
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenWithIdentity(dir, 10, "agent-1", "boot-1")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.bytes != 20 {
		t.Fatalf("reopened baseline bytes = %d, want 20", reopened.bytes)
	}
	if err := reopened.EnforceLimits(time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	stats2, err := reopened.StatsDetailed()
	if err != nil {
		t.Fatal(err)
	}
	if stats2.Bytes != 10 || reopened.bytes != 10 {
		t.Fatalf("after enforce: stats = %+v, in-memory = %d, want 10/10", stats2, reopened.bytes)
	}
}

// TestEnforceLimitsBulkEviction 压一次大批量裁剪路径：一次插入远超容量的
// 数据，验证分块删除、计数精确一致（P1-11 回归）。
func TestEnforceLimitsBulkEviction(t *testing.T) {
	store, err := OpenWithIdentity(t.TempDir(), 1000, "agent-1", "boot-1")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	payload := make([]byte, 100)
	for i := 0; i < 50; i++ {
		if err := store.EnqueueWithPriority(uint64(i+1), payload, PriorityNormal); err != nil {
			t.Fatal(err)
		}
	}
	stats, err := store.StatsDetailed()
	if err != nil {
		t.Fatal(err)
	}
	if stats.Bytes > 1000 {
		t.Fatalf("bytes = %d exceeds capacity 1000", stats.Bytes)
	}
	if stats.Dropped == 0 || stats.Dropped != uint64(50-stats.Bytes/100) {
		t.Fatalf("dropped = %d, bytes = %d: unexpected eviction accounting", stats.Dropped, stats.Bytes)
	}
	if store.bytes != stats.Bytes {
		t.Fatalf("in-memory bytes %d != SQL bytes %d", store.bytes, stats.Bytes)
	}
}
