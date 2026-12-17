package remote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// redisTicketTimeout 是单次 Redis 票据操作的超时。
const redisTicketTimeout = 3 * time.Second

// getDelScript 是 GETDEL 的等价原子脚本（GET + 命中即 DEL）。
//
// 为什么需要兜底：GETDEL 是 Redis 6.2 才引入的命令，存量部署（如 Windows 版
// Redis 5.0.14）会报 unknown command。Lua 在 Redis 中原子执行，语义与 GETDEL
// 完全一致（并发重复消费只有一方拿到值），先试原生 GETDEL、不支持再走脚本。
const getDelScript = `local v = redis.call('GET', KEYS[1])
if v then
	redis.call('DEL', KEYS[1])
end
return v`

// RedisTicketStore 是基于 Redis 的一次性票据仓库（多实例部署用，评审 P1-9）。
//
// 与 MemoryTicketStore 语义一致：
//   - 签发：SETEX（JSON 序列化的 Ticket + 30s TTL）；
//   - 取用：GETDEL —— 原子地「取出即焚」，并发重复消费只有一方成功，
//     保持「一次性」语义；TTL 到期 Redis 自动清理，无需巡检。
//
// 键名沿用业务缓存前缀（cfg.Cache.Prefix，如 monitor:）：monitor:ticket:<token>。
type RedisTicketStore struct {
	client *redis.Client
	prefix string
}

// NewRedisTicketStore 创建基于 Redis 的票据仓库。
//
// 参数 Parameters:
//   - client (*redis.Client): Redis 客户端（非 nil）。
//   - prefix (string): 键前缀，沿用业务缓存前缀（如 monitor:）；缺尾冒号时自动补齐。
//
// 返回 Returns:
//   - store (*RedisTicketStore): 票据仓库。
func NewRedisTicketStore(client *redis.Client, prefix string) *RedisTicketStore {
	return &RedisTicketStore{client: client, prefix: normalizeRedisPrefix(prefix)}
}

// ticketKey 拼接票据的完整键名。
func (s *RedisTicketStore) ticketKey(token string) string {
	return s.prefix + "ticket:" + token
}

// Issue 签发一张票据并写入 Redis（SETEX + 30s TTL）。
//
// 返回 Returns:
//   - token (string): 一次性票据。
//   - err (error): 随机源异常或 Redis 写入失败时返回非 nil
//     （调用方应让票据签发整体失败，HTTP 500，绝不降级）。
func (s *RedisTicketStore) Issue(agentID, operator, protocol string) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(Ticket{AgentID: agentID, Operator: operator, Protocol: protocol})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisTicketTimeout)
	defer cancel()
	if err := s.client.Set(ctx, s.ticketKey(token), raw, ticketTTL).Err(); err != nil {
		return "", err
	}
	return token, nil
}

// Consume 用 GETDEL 取用并销毁票据（一次性）。
//
// 返回 Returns:
//   - ticket (Ticket): 票据信息。
//   - ok (bool): 票据存在且可解析时返回 true（键不存在、过期或 Redis 异常均按无效处理，
//     WebSocket 握手层统一拒绝）。
func (s *RedisTicketStore) Consume(token string) (Ticket, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), redisTicketTimeout)
	defer cancel()
	raw, err := s.client.GetDel(ctx, s.ticketKey(token)).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		// 旧版 Redis（<6.2）没有 GETDEL 命令：用等价原子 Lua 脚本兜底。
		// 脚本对「键不存在」同样返回 redis.Nil，需原样传递给下方统一判定。
		if value, evalErr := s.client.Eval(ctx, getDelScript, []string{s.ticketKey(token)}).Result(); evalErr == nil || errors.Is(evalErr, redis.Nil) {
			text, _ := value.(string)
			raw, err = text, evalErr
		}
	}
	if err != nil {
		// redis.Nil = 票据不存在/已过期；其余为 Redis 异常。统一按无效处理（fail closed）。
		return Ticket{}, false
	}
	var ticket Ticket
	if err := json.Unmarshal([]byte(raw), &ticket); err != nil {
		return Ticket{}, false
	}
	return ticket, true
}

// normalizeRedisPrefix 归一化键前缀：去空白、确保以「:」结尾（与 cachestore 一致）。
func normalizeRedisPrefix(prefix string) string {
	normalized := strings.TrimSpace(prefix)
	if normalized == "" {
		normalized = "monitor:"
	}
	if !strings.HasSuffix(normalized, ":") {
		normalized += ":"
	}
	return normalized
}
