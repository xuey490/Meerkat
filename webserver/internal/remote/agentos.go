package remote

import (
	"context"
	"fmt"
	"strings"
)

// AgentOSContext 读取 Collector 登记的目标系统，用于选择目标 shell，而非中心服务器系统。
// ctx 限制只读查询；资产不存在或数据库失败时返回错误，绝不猜测为 Linux。
func (s *Service) AgentOSContext(ctx context.Context, agentID string) (string, error) {
	var row struct{ OS string }
	if err := s.db.WithContext(ctx).Table("agents").Select("os").Where("id = ?", agentID).Take(&row).Error; err != nil {
		return "", fmt.Errorf("查询接入主机操作系统失败: %w", err)
	}
	return strings.ToLower(strings.TrimSpace(row.OS)), nil
}
