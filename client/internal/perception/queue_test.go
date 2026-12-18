package perception

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestQueueConcurrentAppendCommit 是 P1-1 的回归测试：多个采集源 goroutine
// 并发 Append、提交循环交替 Commit（内部整文件重写 + rename），全程断言
//   - 队列文件始终是合法 JSONL（不存在 bufio 缓冲跨界的交错损坏行）；
//   - 信号不丢不重（最终提交条数 == 追加条数）。
//
// 必须在 go test -race 下通过。
func TestQueueConcurrentAppendCommit(t *testing.T) {
	q := NewQueue(t.TempDir())
	const (
		producers   = 8
		perProducer = 200
		total       = producers * perProducer
	)
	// 证据凑到 ~200 字节，让单条 JSONL 行跨越 bufio 默认 4KB 缓冲边界，
	// 最大化暴露无锁时交错写损坏的概率。
	evidence := strings.Repeat("x", 200)

	produced := sync.WaitGroup{}
	produced.Add(producers)
	for p := 0; p < producers; p++ {
		p := p
		go func() {
			defer produced.Done()
			batch := make([]Signal, 0, 16)
			for s := 0; s < perProducer; s++ {
				sig := newSignal("change", FamilyChange, "queue.test", "key", SeverityInfo, "concurrent queue test")
				sig.ID = string(rune('a'+p)) + "-" + itoa(s)
				sig.Evidence = evidence
				batch = append(batch, sig)
				if len(batch) == 16 {
					if err := q.Append(batch); err != nil {
						t.Errorf("append: %v", err)
						return
					}
					batch = batch[:0]
				}
			}
			if len(batch) > 0 {
				if err := q.Append(batch); err != nil {
					t.Errorf("append: %v", err)
				}
			}
		}()
	}

	// 校验协程：持同一把锁读取原始文件，断言任意时刻磁盘上的每一行都是
	// 完整合法的 JSON（无锁实现下并发 Append 交错 + Commit rename 会产生
	// 断行/丢行，这里直接抓现行）。
	stopValidate := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopValidate:
				return
			default:
			}
			q.mu.Lock()
			b, err := os.ReadFile(q.path)
			q.mu.Unlock()
			if err == nil {
				for _, line := range strings.Split(string(b), "\n") {
					line = strings.TrimSpace(line)
					if line == "" {
						continue
					}
					var raw map[string]any
					if err := json.Unmarshal([]byte(line), &raw); err != nil {
						t.Errorf("corrupted JSONL line: %v (%.80s)", err, line)
						return
					}
					if _, ok := raw["id"]; !ok {
						t.Errorf("JSONL line without id: %.80s", line)
						return
					}
				}
			}
			time.Sleep(time.Millisecond)
		}
	}()

	// 提交循环：Peek 一批 → 记账 → Commit（模拟 transport 主循环上报成功后提交）。
	producedDone := make(chan struct{})
	go func() {
		produced.Wait()
		close(producedDone)
	}()
	drained := make(map[string]bool, total)
	drainedMu := sync.Mutex{}
	commitOnce := func() bool {
		signals, err := q.Peek(50)
		if err != nil {
			t.Errorf("peek: %v", err)
			return true
		}
		if len(signals) == 0 {
			return false
		}
		drainedMu.Lock()
		for i := range signals {
			id := signals[i].ID
			if drained[id] {
				t.Errorf("signal delivered twice: %s", id)
			}
			drained[id] = true
		}
		drainedMu.Unlock()
		if err := q.Commit(len(signals)); err != nil {
			t.Errorf("commit: %v", err)
			return false
		}
		return true // 提交成功：排空循环继续
	}
	for {
		select {
		case <-producedDone:
			// 生产者全部结束：排空队列直到空为止。
			for commitOnce() {
			}
			stopValidate <- struct{}{}
			if len(drained) != total {
				t.Fatalf("drained %d signals, want %d", len(drained), total)
			}
			if rest, err := q.Peek(10); err != nil || len(rest) != 0 {
				t.Fatalf("queue not empty after full drain: %d signals, err = %v", len(rest), err)
			}
			return
		default:
			commitOnce()
		}
	}
}

// TestQueueSequentialCommit 保证加锁后单协程语义不变：追加 → 提交头部 → 余量正确。
func TestQueueSequentialCommit(t *testing.T) {
	q := NewQueue(t.TempDir())
	signals := make([]Signal, 0, 5)
	for i := 0; i < 5; i++ {
		sig := newSignal("change", FamilyChange, "queue.seq", "key", SeverityInfo, "seq")
		sig.ID = itoa(i)
		signals = append(signals, sig)
	}
	if err := q.Append(signals); err != nil {
		t.Fatal(err)
	}
	head, err := q.Peek(2)
	if err != nil || len(head) != 2 {
		t.Fatalf("peek = %d signals, err = %v", len(head), err)
	}
	if err := q.Commit(2); err != nil {
		t.Fatal(err)
	}
	rest, err := q.Peek(10)
	if err != nil || len(rest) != 3 {
		t.Fatalf("after commit peek = %d signals, err = %v", len(rest), err)
	}
	if rest[0].ID != itoa(2) {
		t.Fatalf("commit removed wrong head: first remaining id = %s", rest[0].ID)
	}
	if err := q.Commit(3); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(q.path); !os.IsNotExist(err) {
		t.Fatalf("queue file should be removed after full commit, stat err = %v", err)
	}
}

// itoa 是测试里的小整数转字符串（避免为断言引入 strconv 命名冲突）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
