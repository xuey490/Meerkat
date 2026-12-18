package remote

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// ticketTTL 是一次性连接票据的有效期。
const ticketTTL = 30 * time.Second

// Ticket 是 WebSocket 握手使用的一次性授权票据所携带的信息。
type Ticket struct {
	// AgentID 目标资产主键。
	AgentID string
	// Operator 操作人账号。
	Operator string
	// Protocol 协议（ssh / rdp）。
	Protocol string
}

// ticketEntry 是进程内票据的一条记录。
type ticketEntry struct {
	ticket    Ticket
	expiresAt time.Time
}

// TicketStore 是一次性连接票据仓库的抽象。
//
// 为什么需要它：浏览器发起 WebSocket 握手时无法自定义 Authorization 头，
// 所以先通过受鉴权的 REST 接口换取一次性票据，再用 `?ticket=` 参数建立 WS；
// 票据取用即焚，且 30 秒过期，避免裸 URL 被长期复用。
//
// 有两个实现（评审 P1-9）：MemoryTicketStore（单进程）与 RedisTicketStore
// （多实例部署共享，SETEX + GETDEL 保持「一次性」语义），装配时按 Redis
// 可用性二选一，接口不变。
type TicketStore interface {
	// Issue 签发一张票据。随机源异常时返回错误（绝不生成可预测票据，评审 P1-7）。
	Issue(agentID, operator, protocol string) (string, error)
	// Consume 取用并销毁一张票据（一次性）。
	Consume(token string) (Ticket, bool)
}

// MemoryTicketStore 是进程内的票据仓库（单实例部署的默认实现）。
type MemoryTicketStore struct {
	mu      sync.Mutex
	entries map[string]ticketEntry
}

// NewMemoryTicketStore 创建进程内票据仓库。
func NewMemoryTicketStore() *MemoryTicketStore {
	return &MemoryTicketStore{entries: make(map[string]ticketEntry)}
}

// Issue 签发一张票据。
//
// 参数 Parameters:
//   - agentID (string): 目标资产主键。
//   - operator (string): 操作人账号。
//   - protocol (string): 协议。
//
// 返回 Returns:
//   - token (string): 一次性票据（64 位 hex）。
//   - err (error): crypto/rand 失败时返回非 nil——票据是鉴权凭证，宁可签发失败
//     （HTTP 500）也绝不降级为时间戳等可预测值（评审 P1-7）。
func (s *MemoryTicketStore) Issue(agentID, operator, protocol string) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked()
	s.entries[token] = ticketEntry{
		ticket:    Ticket{AgentID: agentID, Operator: operator, Protocol: protocol},
		expiresAt: time.Now().Add(ticketTTL),
	}
	return token, nil
}

// Consume 取用并销毁一张票据（一次性）。
//
// 参数 Parameters:
//   - token (string): 票据。
//
// 返回 Returns:
//   - ticket (Ticket): 票据信息。
//   - ok (bool): 有效返回 true。
func (s *MemoryTicketStore) Consume(token string) (Ticket, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked()
	entry, ok := s.entries[token]
	if !ok {
		return Ticket{}, false
	}
	delete(s.entries, token)
	return entry.ticket, true
}

func (s *MemoryTicketStore) purgeLocked() {
	now := time.Now()
	for token, entry := range s.entries {
		if entry.expiresAt.Before(now) {
			delete(s.entries, token)
		}
	}
}

// cryptoRead 是随机源注入点（包级变量，便于单测注入「随机源故障」）。
var cryptoRead = rand.Read

// randomToken 生成 32 字节 crypto/rand 随机票据的 hex 表示。
//
// 随机源失败直接报错，不做任何时间戳兜底：票据等价于一次性凭证，
// 可预测的票据等于未鉴权的 WebSocket 入口（评审 P1-7）。
//
// 返回 Returns:
//   - token (string): 64 字符 hex。
//   - err (error): crypto/rand 读取失败时返回非 nil。
func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := cryptoRead(buf); err != nil {
		return "", fmt.Errorf("生成安全随机票据失败: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
