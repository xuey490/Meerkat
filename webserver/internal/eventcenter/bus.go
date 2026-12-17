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
		in:     make(chan Signal, 256),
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

// Publish enqueues a signal. It never blocks: when the buffer is full the signal
// is dropped and counted, which is preferable to stalling a source.
func (b *Bus) Publish(s Signal) {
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
