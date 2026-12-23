// token 配额：自主处置运行的用量记账与每日上限。
//
// 对齐 OpsMini 的 token budget（GET/PUT /sentinel/token-budget、单事件默认
// 200000）：用量按 ec_runs.tokens 聚合（Runner 返回后由引擎写库），日配额
// 在运行前检查，超限的运行直接跳过（skipped），不烧穿预算。
package eventcenter

import (
	"fmt"
	"time"
)

// settingTokenDailyLimit 是每日 token 配额的设置键（0 = 不限）。
const settingTokenDailyLimit = "ec_token_daily_limit"

// TokenDailyLimit 读取每日 token 配额（0 = 不限）。
func (s *Service) TokenDailyLimit() int {
	return atoiSafe(readSetting(s.db, settingTokenDailyLimit))
}

// SetTokenDailyLimit 保存每日 token 配额（0 = 不限）。
//
// 参数 Parameters:
//   - n (int): 每日配额（token 数）。
//
// 返回 Returns:
//   - err (error): n 为负数时返回非 nil。
func (s *Service) SetTokenDailyLimit(n int) error {
	if n < 0 {
		return fmt.Errorf("每日 token 配额不能为负数")
	}
	return writeSetting(s.db, settingTokenDailyLimit, fmt.Sprintf("%d", n))
}

// TokenUsageToday 汇总今日（本地时区自然日）自主处置运行的 token 消耗。
func (s *Service) TokenUsageToday() int64 {
	start := time.Now().Truncate(24 * time.Hour)
	var total int64
	if err := s.db.Model(&Run{}).Where("started_at >= ?", start).
		Select("COALESCE(SUM(tokens),0)").Scan(&total).Error; err != nil {
		return 0
	}
	return total
}
