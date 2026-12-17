package captcha

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// redisCaptchaTimeout 是单次 Redis 验证码操作的超时。
const redisCaptchaTimeout = 3 * time.Second

// redisScanLimit 是快照扫描的最大键数（缓存管理页防大库拖垮）。
const redisScanLimit = 1000

// getDelScript 是 GETDEL 的等价原子脚本（GET + 命中即 DEL）。
//
// 为什么需要兜底：GETDEL 是 Redis 6.2 才引入的命令，存量部署（如 Windows 版
// Redis 5.0.14）会报 unknown command。Lua 在 Redis 中原子执行，语义与 GETDEL
// 完全一致（验证码取出即焚、并发重复提交只有一方拿到值），
// 先试原生 GETDEL、不支持再走脚本。
const getDelScript = `local v = redis.call('GET', KEYS[1])
if v then
	redis.call('DEL', KEYS[1])
end
return v`

// RedisStore 是基于 Redis 的验证码仓储（多实例部署用，评审 P1-9）。
//
// 与 MemoryStore 语义对齐：
//   - Generate：SETEX（文本 + TTL），TTL 到期 Redis 自动清理，无需巡检协程；
//   - Verify：GETDEL —— 原子地「取出即焚」，无论比对成败该验证码都只能用一次，
//     并发重复提交只有一方能拿到值，杜绝同一个验证码被反复尝试；
//   - 键名沿用业务缓存前缀（cfg.Cache.Prefix）：monitor:captcha:<captchaId>。
//
// 与进程内实现的差异：maxItems 上限不生效——容量治理交给 Redis 的
// maxmemory 淘汰策略；后端异常时 Verify 返回 ErrUnavailable（fail closed，
// 登录暂时不可用，绝不放行）。
type RedisStore struct {
	client *redis.Client
	prefix string
	length int
	ttl    time.Duration
}

// NewRedisStore 创建基于 Redis 的验证码仓储。
//
// 参数 Parameters:
//   - client (*redis.Client): Redis 客户端（非 nil，由装配层保证可用）。
//   - prefix (string): 键前缀，沿用业务缓存前缀（如 monitor:）；缺尾冒号时自动补齐。
//   - length (int): 验证码字符数，<= 0 时按默认值 4 处理。
//   - ttl (time.Duration): 单条验证码有效期，<= 0 时按默认值 3 分钟处理。
//
// 返回 Returns:
//   - store (*RedisStore): 验证码仓储。
func NewRedisStore(client *redis.Client, prefix string, length int, ttl time.Duration) *RedisStore {
	if length <= 0 {
		length = 4
	}
	if ttl <= 0 {
		ttl = 3 * time.Minute
	}
	return &RedisStore{client: client, prefix: normalizePrefix(prefix), length: length, ttl: ttl}
}

// captchaKey 拼接验证码的完整键名。
func (s *RedisStore) captchaKey(id string) string {
	return s.prefix + "captcha:" + id
}

// Generate 生成一条新验证码并写入 Redis。
//
// 返回 Returns:
//   - id (string): 验证码 ID，登录时需随表单回传。
//   - text (string): 大写验证码文本，调用方需据此渲染图片。
//   - err (error): 随机源异常或 Redis 写入失败时返回非 nil。
func (s *RedisStore) Generate() (id, text string, err error) {
	generated, err := randomText(s.length)
	if err != nil {
		return "", "", err
	}
	id = uuid.NewString()
	ctx, cancel := context.WithTimeout(context.Background(), redisCaptchaTimeout)
	defer cancel()
	if err := s.client.Set(ctx, s.captchaKey(id), generated, s.ttl).Err(); err != nil {
		return "", "", err
	}
	return id, generated, nil
}

// Verify 校验用户填写的验证码（GETDEL 一次性消费）。
//
// 参数 Parameters:
//   - id (string): 获取验证码时返回的 ID；空串返回 ErrRequired。
//   - code (string): 用户填写的验证码，大小写不敏感。
//
// 返回 Returns:
//   - err (error): 校验通过返回 nil；否则返回 ErrRequired / ErrInvalid /
//     ErrExpired（键已过期不会读到，通常表现为 ErrInvalid）/ ErrUnavailable。
func (s *RedisStore) Verify(id, code string) error {
	if id == "" || code == "" {
		return ErrRequired
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisCaptchaTimeout)
	defer cancel()
	raw, err := s.client.GetDel(ctx, s.captchaKey(id)).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		// 旧版 Redis（<6.2）没有 GETDEL 命令：用等价原子 Lua 脚本兜底。
		// 脚本对「键不存在」同样返回 redis.Nil，需原样传递给下方统一判定。
		if value, evalErr := s.client.Eval(ctx, getDelScript, []string{s.captchaKey(id)}).Result(); evalErr == nil || errors.Is(evalErr, redis.Nil) {
			text, _ := value.(string)
			raw, err = text, evalErr
		}
	}
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return ErrInvalid
		}
		// Redis 异常：fail closed，宁可让用户重试也不放行。
		return ErrUnavailable
	}
	if !strings.EqualFold(raw, strings.TrimSpace(code)) {
		return ErrInvalid
	}
	return nil
}

// Snapshot 扫描 Redis 返回当前验证码快照（缓存管理页展示用，最多 redisScanLimit 条）。
//
// 返回 Returns:
//   - entries ([]Entry): 验证码摘要；Redis 异常时返回 nil（页面不展示该来源）。
func (s *RedisStore) Snapshot() []Entry {
	ctx, cancel := context.WithTimeout(context.Background(), redisCaptchaTimeout)
	defer cancel()
	pattern := s.prefix + "captcha:*"
	keys, _, err := s.client.Scan(ctx, 0, pattern, redisScanLimit).Result()
	if err != nil {
		return nil
	}
	now := time.Now()
	entries := make([]Entry, 0, len(keys))
	for _, key := range keys {
		value, err := s.client.Get(ctx, key).Result()
		if err != nil {
			continue
		}
		remaining, err := s.client.TTL(ctx, key).Result()
		if err != nil || remaining <= 0 {
			remaining = 0
		}
		entries = append(entries, Entry{ID: strings.TrimPrefix(key, s.prefix+"captcha:"), Text: value,
			ExpiresAt: now.Add(remaining)})
	}
	return entries
}

// Delete 按 ID 删除验证码（缓存管理清理用），返回实际删除条数。
//
// 参数 Parameters:
//   - ids ([]string): 验证码 ID 列表。
//
// 返回 Returns:
//   - deleted (int): 实际删除条数；Redis 异常时返回 0。
func (s *RedisStore) Delete(ids []string) int {
	if len(ids) == 0 {
		return 0
	}
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, s.captchaKey(id))
	}
	ctx, cancel := context.WithTimeout(context.Background(), redisCaptchaTimeout)
	defer cancel()
	deleted, err := s.client.Del(ctx, keys...).Result()
	if err != nil {
		return 0
	}
	return int(deleted)
}

// Close 关闭 Redis 连接。
func (s *RedisStore) Close() {
	if s.client != nil {
		_ = s.client.Close()
	}
}

// normalizePrefix 归一化键前缀：去空白、确保以「:」结尾（与 cachestore 一致）。
func normalizePrefix(prefix string) string {
	normalized := strings.TrimSpace(prefix)
	if normalized == "" {
		normalized = "monitor:"
	}
	if !strings.HasSuffix(normalized, ":") {
		normalized += ":"
	}
	return normalized
}
