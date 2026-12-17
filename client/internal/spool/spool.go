package spool

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	// PriorityNormal 历史积压（旧数据）：排在实时批次之后补传。
	PriorityNormal = 0
	// PriorityLive 新采集的实时批次：优先于积压补传，保证中心看板/详情页实时数据不被
	// 几个小时前的积压压在队列后面（补传速率远高于采集速率，不会饿死积压）。
	PriorityLive = 5
	// PriorityAlert 告警类批次：最高优先级。
	PriorityAlert = 10
)

type Batch struct {
	ID            int64
	BatchID       string
	AgentID       string
	BootID        string
	Sequence      uint64
	CreatedAt     time.Time
	NextAttemptAt time.Time
	Attempts      uint
	Priority      int
	Payload       []byte
}

type QueueStats struct {
	Bytes      int64
	Dropped    uint64
	Capacity   int64
	Usage      float64
	AlertLevel string
}

type Store struct {
	db       *sql.DB
	maxBytes int64
	maxAge   time.Duration
	agentID  string
	bootID   string
	// mu 串行化所有改变队列表字节总量的写路径（Enqueue / Ack / EnforceLimits）。
	//
	// 两个理由：
	//  1. 内存计数 bytes 的正确性依赖互斥：Enqueue 来自 receiver 的并发 HTTP
	//     请求，EnforceLimits 还被 main.go 的维护协程每分钟独立调用，若无锁，
	//     「读出待删行 → 删除 → 扣减计数」与并发插入交错会让计数漂移；
	//  2. 防止两个 EnforceLimits 并发选中同一批 victim 行（都读到相同 id，
	//     各自 DELETE 后重复扣减）。
	// 锁内只做短查询，Telegraf 的本地回环写入不会被长时间阻塞。
	mu sync.Mutex
	// bytes 是队列 payload 字节总量的内存计数（open 时 SUM 一次作基准，
	// 之后随每次插入/删除增量维护）。只作为 EnforceLimits 的达标判断，
	// 对外报表（StatsDetailed）仍以真实 SQL SUM 为准。
	bytes int64
}

func Open(stateDir string, maxBytes int64) (*Store, error) {
	return OpenWithIdentity(stateDir, maxBytes, "", newID())
}

func OpenWithIdentity(stateDir string, maxBytes int64, agentID, bootID string) (*Store, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("create state directory: %w", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(stateDir, "spool.db"))
	if err != nil {
		return nil, fmt.Errorf("open sqlite spool: %w", err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;
CREATE TABLE IF NOT EXISTS batches (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 batch_id TEXT NOT NULL UNIQUE,
 agent_id TEXT NOT NULL DEFAULT '',
 boot_id TEXT NOT NULL DEFAULT '',
 sequence INTEGER NOT NULL,
 created_at INTEGER NOT NULL,
 next_attempt_at INTEGER NOT NULL,
 attempts INTEGER NOT NULL DEFAULT 0,
 priority INTEGER NOT NULL DEFAULT 0,
 payload BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS metadata (key TEXT PRIMARY KEY, value INTEGER NOT NULL);
INSERT OR IGNORE INTO metadata(key, value) VALUES ('last_sequence', 0);
INSERT OR IGNORE INTO metadata(key, value) VALUES ('dropped_batches', 0);`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize spool: %w", err)
	}
	// Existing local installations used the smaller schema. Add fields in place.
	if err := migrateColumns(db); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS batches_due ON batches(priority DESC, next_attempt_at, id)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("create spool index: %w", err)
	}
	// 取批次用的索引：按优先级 + 主键有序，选下一条到期批次时无需临时排序。
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS batches_pick ON batches(priority DESC, id)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("create spool pick index: %w", err)
	}
	// 过期清理用的索引：EnforceLimits 按 created_at 范围找过期行，无索引时
	// 每次清理都要全表扫描。
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS batches_created ON batches(created_at)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("create spool created index: %w", err)
	}
	// 内存字节计数基准：只在 open 时 SUM 一次，之后增量维护（见 Store.bytes）。
	var bytes int64
	if err := db.QueryRow(`SELECT COALESCE(SUM(length(payload)), 0) FROM batches`).Scan(&bytes); err != nil {
		db.Close()
		return nil, fmt.Errorf("count spool bytes: %w", err)
	}
	return &Store{db: db, maxBytes: maxBytes, maxAge: 24 * time.Hour, agentID: agentID, bootID: bootID, bytes: bytes}, nil
}

func migrateColumns(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(batches)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &pk); err != nil {
			return err
		}
		columns[name] = true
	}
	add := []string{
		`ALTER TABLE batches ADD COLUMN batch_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE batches ADD COLUMN agent_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE batches ADD COLUMN boot_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE batches ADD COLUMN next_attempt_at INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE batches ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE batches ADD COLUMN priority INTEGER NOT NULL DEFAULT 0`,
	}
	names := []string{"batch_id", "agent_id", "boot_id", "next_attempt_at", "attempts", "priority"}
	for i, statement := range add {
		if !columns[names[i]] {
			if _, err := db.Exec(statement); err != nil {
				return fmt.Errorf("migrate spool column %s: %w", names[i], err)
			}
		}
	}
	_, _ = db.Exec(`UPDATE batches SET batch_id = 'legacy-' || id WHERE batch_id = ''`)
	_, _ = db.Exec(`UPDATE batches SET next_attempt_at = created_at WHERE next_attempt_at = 0`)
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) SetMaxAge(maxAge time.Duration) {
	if maxAge > 0 {
		s.maxAge = maxAge
	}
}

func (s *Store) Enqueue(sequence uint64, payload []byte) error {
	return s.EnqueueWithPriority(sequence, payload, PriorityNormal)
}

func (s *Store) EnqueueWithPriority(sequence uint64, payload []byte, priority int) error {
	if int64(len(payload)) > s.maxBytes {
		return fmt.Errorf("batch exceeds spool capacity")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if _, err := s.db.Exec(`INSERT INTO batches
		(batch_id, agent_id, boot_id, sequence, created_at, next_attempt_at, priority, payload)
		VALUES(?,?,?,?,?,?,?,?)`, newID(), s.agentID, s.bootID, sequence, now.UnixNano(), now.UnixNano(), priority, payload); err != nil {
		return fmt.Errorf("enqueue batch: %w", err)
	}
	s.bytes += int64(len(payload))
	_, _ = s.db.Exec(`UPDATE metadata SET value = MAX(value, ?) WHERE key = 'last_sequence'`, sequence)
	return s.enforceLimitsLocked(now)
}

// EnforceLimits 清理过期批次并裁剪队列到容量上限。
//
// P1-11：旧实现每删一批就 StatsDetailed() 做一次全表 SUM（1GB 队列循环裁剪
// ≈ 5 万次全表扫描，O(n²)）。现在改为：
//   - open 时 SUM 一次作基准（Store.bytes），之后对每次插入/删除增量扣减，
//     达标判断不再查库；
//   - 裁剪按批（128 条）执行：victim 行的 id 与字节数由一次索引查询取回，
//     再按主键一条 DELETE 删掉，删多少扣多少。
func (s *Store) EnforceLimits(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enforceLimitsLocked(now)
}

// enforceLimitsLocked 是 EnforceLimits 的无锁实现，调用方必须持有 s.mu
// （锁不可重入，这里绝不能再调用 EnqueueWithPriority / Ack / EnforceLimits）。
func (s *Store) enforceLimitsLocked(now time.Time) error {
	// 1) 到期清理（maxAge）：先取过期行的字节总量再整体删除，精确扣减计数。
	// created_at 有索引，范围扫描只触碰过期行。
	cutoff := now.Add(-s.maxAge).UnixNano()
	var expiredBytes int64
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(length(payload)), 0) FROM batches
		WHERE created_at < ? AND priority < ?`, cutoff, PriorityAlert).Scan(&expiredBytes); err != nil {
		return err
	}
	if expiredBytes > 0 {
		if _, err := s.db.Exec(`DELETE FROM batches WHERE created_at < ? AND priority < ?`, cutoff, PriorityAlert); err != nil {
			return err
		}
		s.bytes -= expiredBytes
	}
	// 2) 容量裁剪：victim 顺序与旧实现完全一致
	// （ORDER BY CASE WHEN priority >= PriorityAlert THEN 1 ELSE 0 END, id：
	// 非告警最旧优先，只剩告警批时最旧告警批兜底）。区别在于一次最多读
	// 128 个候选行的 id 与 payload 长度（length() 只读记录头，不搬运 BLOB），
	// 累计到刚好覆盖超额（overflow）就停 —— 删除量与旧版「一行一行删、
	// 删到不再超额」逐行等价，但每批只需一次索引查询 + 一条按主键的 DELETE，
	// 不再有每删一行就全表 SUM 的 O(n²)。
	const victimChunk = 128
	for s.bytes > s.maxBytes {
		overflow := s.bytes - s.maxBytes
		rows, err := s.db.Query(`SELECT id, length(payload) FROM batches
			ORDER BY CASE WHEN priority >= ? THEN 1 ELSE 0 END, id LIMIT ?`, PriorityAlert, victimChunk)
		if err != nil {
			return err
		}
		ids := make([]any, 0, victimChunk)
		var victimBytes int64
		for rows.Next() {
			var id int64
			var payloadLen int64
			if err := rows.Scan(&id, &payloadLen); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
			victimBytes += payloadLen
			if victimBytes >= overflow {
				break // 够扣了：多余候选行留给下一轮
			}
		}
		// 提前 break 时剩余行未读完：直接 Close 丢弃即可，不依赖 rows.Err。
		_ = rows.Close()
		if len(ids) == 0 {
			// 队列已空仍超限：计数与实际出现偏差（理论上 Enqueue/Ack/删除
			// 都精确记账，不会发生），以真实 SUM 校准一次，避免死循环。
			return s.reconcileBytesLocked()
		}
		placeholders := strings.Repeat("?,", len(ids))
		placeholders = placeholders[:len(placeholders)-1] // "?,?,..." 去尾逗号
		if _, err := s.db.Exec(`DELETE FROM batches WHERE id IN (`+placeholders+`)`,
			ids...); err != nil {
			return err
		}
		s.bytes -= victimBytes
		_, _ = s.db.Exec(`UPDATE metadata SET value = value + ? WHERE key = 'dropped_batches'`, len(ids))
	}
	return nil
}

// reconcileBytesLocked 用一次真实 SUM 校准内存计数（仅兜底路径调用）。
func (s *Store) reconcileBytesLocked() error {
	var actual int64
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(length(payload)), 0) FROM batches`).Scan(&actual); err != nil {
		return err
	}
	s.bytes = actual
	return nil
}

func (s *Store) Stats() (bytes int64, dropped uint64, err error) {
	stats, err := s.StatsDetailed()
	return stats.Bytes, stats.Dropped, err
}

func (s *Store) StatsDetailed() (QueueStats, error) {
	var stats QueueStats
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(length(payload)), 0) FROM batches`).Scan(&stats.Bytes); err != nil {
		return stats, err
	}
	if err := s.db.QueryRow(`SELECT value FROM metadata WHERE key = 'dropped_batches'`).Scan(&stats.Dropped); err != nil {
		return stats, err
	}
	stats.Capacity = s.maxBytes
	if s.maxBytes > 0 {
		stats.Usage = float64(stats.Bytes) / float64(s.maxBytes) * 100
	}
	switch {
	case stats.Usage >= 90:
		stats.AlertLevel = "critical"
	case stats.Usage >= 70:
		stats.AlertLevel = "warning"
	default:
		stats.AlertLevel = "normal"
	}
	return stats, nil
}

func (s *Store) Next() (*Batch, error) {
	return s.NextDue(time.Now().UTC())
}

func (s *Store) NextDue(now time.Time) (*Batch, error) {
	return s.nextDue(now, 0)
}

func (s *Store) NextDueAfter(now time.Time, afterID int64) (*Batch, error) {
	return s.nextDue(now, afterID)
}

// nextDue 选出下一条到期批次。
//
// 分两步查：先只取主键（小字段），再按主键取这一行的 payload。不能把 payload BLOB
// 放进 ORDER BY 的同一条语句——SQLite 会把所有候选行的 20KB 级 payload 都搬进临时
// B 树排序，积压几千批时单次查询要 300~800ms，补传速度被压到 2 批/秒，中心离线
// 几小时后要几十分钟才能追平。
func (s *Store) nextDue(now time.Time, afterID int64) (*Batch, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM batches WHERE next_attempt_at <= ? AND id > ?
		ORDER BY priority DESC, id LIMIT 1`, now.UnixNano(), afterID).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("pick batch: %w", err)
	}
	row := s.db.QueryRow(`SELECT id, batch_id, agent_id, boot_id, sequence, created_at,
		next_attempt_at, attempts, priority, payload FROM batches WHERE id = ?`, id)
	var b Batch
	var created, next int64
	if err := row.Scan(&b.ID, &b.BatchID, &b.AgentID, &b.BootID, &b.Sequence, &created, &next,
		&b.Attempts, &b.Priority, &b.Payload); err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("read batch: %w", err)
	}
	b.CreatedAt = time.Unix(0, created).UTC()
	b.NextAttemptAt = time.Unix(0, next).UTC()
	return &b, nil
}

// Ack 删除已成功上报的批次，并把它的 payload 字节数从内存计数中扣掉
// （EnforceLimits 的达标判断依赖计数精确，所有删除路径都必须记账）。
func (s *Store) Ack(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var payloadLen int64
	err := s.db.QueryRow(`SELECT length(payload) FROM batches WHERE id = ?`, id).Scan(&payloadLen)
	if err == sql.ErrNoRows {
		// 行已不存在（幂等）：与旧实现的「DELETE 0 行不报错」一致。
		return nil
	} else if err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM batches WHERE id = ?`, id); err != nil {
		return err
	}
	s.bytes -= payloadLen
	return nil
}

func (s *Store) Retry(id int64, base, max time.Duration) error {
	var attempts uint
	if err := s.db.QueryRow(`SELECT attempts FROM batches WHERE id = ?`, id).Scan(&attempts); err != nil {
		return err
	}
	attempts++
	delay := base
	for i := uint(1); i < attempts && delay < max; i++ {
		delay *= 2
	}
	if delay > max {
		delay = max
	}
	jitter := time.Duration(time.Now().UnixNano()%int64(delay/2+1)) - delay/4
	next := time.Now().UTC().Add(delay + jitter)
	_, err := s.db.Exec(`UPDATE batches SET attempts = ?, next_attempt_at = ? WHERE id = ?`,
		attempts, next.UnixNano(), id)
	return err
}

func (s *Store) Bytes() (int64, error) {
	var n int64
	err := s.db.QueryRow(`SELECT COALESCE(SUM(length(payload)), 0) FROM batches`).Scan(&n)
	return n, err
}

func (s *Store) LastSequence() (uint64, error) {
	var sequence uint64
	if err := s.db.QueryRow(`SELECT value FROM metadata WHERE key = 'last_sequence'`).Scan(&sequence); err != nil {
		return 0, err
	}
	if current := uint64(time.Now().UTC().UnixNano()); sequence < current {
		sequence = current
	}
	return sequence, nil
}

func newID() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)
}
