package eventcenter

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Bus de-duplicates, persists and fans out signals.
//
// Every source publishes here; consumers (the incident aggregator, ingest
// callers) subscribe. De-duplication happens on DedupKey so a chatty source
// produces one signal per window instead of thousands.
type Bus struct {
	db      *gorm.DB
	in      chan Signal
	window  time.Duration
	mu      sync.Mutex
	seen    map[string]time.Time
	subs    []func(Signal)
	dropped int
}

// NewBus creates a bus with the given de-duplication window.
func NewBus(db *gorm.DB, window time.Duration) *Bus {
	if window <= 0 {
		window = 30 * time.Minute
	}
	return &Bus{
		db:     db,
		in:     make(chan Signal, busBuffer),
		window: window,
		seen:   make(map[string]time.Time),
	}
}

// Subscribe registers a synchronous handler (called from the bus goroutine, so
// keep it fast).
func (b *Bus) Subscribe(fn func(Signal)) {
	b.mu.Lock()
	b.subs = append(b.subs, fn)
	b.mu.Unlock()
}

// busBuffer 是总线入队缓冲的容量。
//
// 对齐 OpsMini（256）并放大到 1024：突发场景（Agent 首次上线全量 WebShell 扫描、
// 批量补传）会在极短时间内产生数百条信号，单消费者落库（每条一次同步 DB 写）
// 的速度跟不上入队速度，256 很容易打满。
const busBuffer = 1024

// publishRetry 是缓冲打满时的重试参数：总线消费速度短暂落后时先等一等，
// 而不是立刻丢弃（丢弃 = 该信号从事件中心彻底消失）。
const (
	publishRetryAttempts = 8
	publishRetryInterval = 250 * time.Millisecond
)

// Publish enqueues a signal.
//
// 缓冲打满时先短暂阻塞重试（总预算 2 秒），给消费者追平的机会；仍失败才
// 丢弃并计数。轻微延迟换来的是「突发不丢信号」——对安全事件这是值得的：
// 信号本身即事实，丢了就永远无法在事件中心追溯。
func (b *Bus) Publish(s Signal) {
	for i := 0; i < publishRetryAttempts; i++ {
		select {
		case b.in <- s:
			return
		default:
		}
		time.Sleep(publishRetryInterval)
	}
	select {
	case b.in <- s:
	default:
		b.mu.Lock()
		b.dropped++
		b.mu.Unlock()
	}
}

// Dropped reports how many signals were dropped due to back-pressure.
func (b *Bus) Dropped() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dropped
}

// Run consumes the queue until ctx is cancelled.
func (b *Bus) Run(ctx context.Context) {
	sweep := time.NewTicker(10 * time.Minute)
	defer sweep.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sweep.C:
			b.sweep()
		case s := <-b.in:
			b.handle(s)
		}
	}
}

func (b *Bus) handle(s Signal) {
	now := time.Now()
	// 兜底规整：即使调用方绕过 Service.Publish 直接投递，也不会因超长字段
	// 触发 varchar 溢出（SQLSTATE 22001）。
	s = normalizeSignal(s, now)
	key := s.DedupKey
	if key == "" {
		key = strings.Join([]string{s.AgentID, s.Fingerprint, s.Subject}, "|")
	}

	// 变更类信号跳过去重：每一次文件/服务/账号变更都是必须落库的事实，
	// 折叠由聚合器按组键计数（×N 徽章）。总线去重会把同小时内的重复
	// 编辑整批吞掉（2026-12-14 用户连续编辑 /etc/hosts.allow 全部丢失的根因）。
	isChange := s.Family == FamilyChange

	b.mu.Lock()
	for k, t := range b.seen {
		if now.Sub(t) > b.window {
			delete(b.seen, k)
		}
	}
	if !isChange {
		if last, ok := b.seen[key]; ok && now.Sub(last) < b.window {
			b.mu.Unlock()
			return
		}
		b.seen[key] = now
	}
	subs := append([]func(Signal){}, b.subs...)
	b.mu.Unlock()

	if b.db != nil {
		// 幂等落库：Agent 重试 / 队列重放可能把同一条信号（同一 ID）再次送进管线。
		// 主键冲突说明这条事实已经落过库，静默跳过且不再向下游扇出——否则聚合器
		// 会把同一条信号重复计数（事件 count 虚高），日志也会刷出唯一约束错误。
		res := b.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&s)
		if res.Error != nil {
			slog.Warn("eventcenter: persist signal failed", "error", res.Error)
		} else if res.RowsAffected == 0 {
			return
		}
	}
	for _, fn := range subs {
		fn(s)
	}
}

// sweep drops de-duplication entries and signals older than the hard ceiling
// (independent of the configurable retention: the bus table must not grow
// unbounded even when retention is set to "keep forever").
func (b *Bus) sweep() {
	b.mu.Lock()
	now := time.Now()
	for k, t := range b.seen {
		if now.Sub(t) > b.window {
			delete(b.seen, k)
		}
	}
	b.mu.Unlock()
	if b.db != nil {
		cut := now.Add(-7 * 24 * time.Hour)
		b.db.Where("observed_at < ?", cut).Delete(&Signal{})
	}
}
