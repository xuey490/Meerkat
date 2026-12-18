package eventcenter

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// maxBatchDelete 单次批量删除允许的最大条数（防止误传超大列表把库拖垮）。
const maxBatchDelete = 500

// clipIDs 清洗字符串主键列表：去空白、去重、截断到批量上限。
func clipIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= maxBatchDelete {
			break
		}
	}
	return out
}

// clipUintIDs 清洗整数主键列表：去 0、去重、截断到批量上限。
func clipUintIDs(ids []uint) []uint {
	out := make([]uint, 0, len(ids))
	seen := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= maxBatchDelete {
			break
		}
	}
	return out
}

// DeleteIncidents 批量删除事件（事件中心列表的多选删除）。
//
// 只删事件本身与它的运行记录；关联信号把 incident_id 置空后保留（信号是证据，
// 到保留期后由保留策略清理），动作审计、隔离项、封禁记录同样保留。
// 若事件属于某条攻击链，同步重算攻击链的事件数；攻击链下已无事件时一并删除。
//
// 参数 Parameters:
//   - ids ([]string): 事件主键列表。
//
// 返回 Returns:
//   - removed (int64): 实际删除的事件条数。
//   - err (error): 删除失败时返回非 nil。
func (s *Service) DeleteIncidents(ids []string) (int64, error) {
	ids = clipIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	var removed int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var campIDs []string
		tx.Model(&Incident{}).Where("id IN ? AND campaign_id <> ''", ids).Distinct().Pluck("campaign_id", &campIDs)

		if err := tx.Model(&Signal{}).Where("incident_id IN ?", ids).Update("incident_id", "").Error; err != nil {
			return err
		}
		if err := tx.Where("incident_id IN ?", ids).Delete(&Run{}).Error; err != nil {
			return err
		}
		res := tx.Where("id IN ?", ids).Delete(&Incident{})
		if res.Error != nil {
			return res.Error
		}
		removed = res.RowsAffected

		for _, cid := range campIDs {
			var left int64
			tx.Model(&Incident{}).Where("campaign_id = ?", cid).Count(&left)
			if left == 0 {
				tx.Where("id = ?", cid).Delete(&Campaign{})
				continue
			}
			tx.Model(&Campaign{}).Where("id = ?", cid).Update("incident_count", left)
		}
		return nil
	})
	return removed, err
}

// DeleteCampaigns 批量删除攻击链。
//
// 攻击链下的事件保留，只把它们的 campaign_id 置空（不再归属该攻击链）。
//
// 参数 Parameters:
//   - ids ([]string): 攻击链主键列表。
//
// 返回 Returns:
//   - removed (int64): 实际删除的攻击链条数。
//   - err (error): 删除失败时返回非 nil。
func (s *Service) DeleteCampaigns(ids []string) (int64, error) {
	ids = clipIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	var removed int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Incident{}).Where("campaign_id IN ?", ids).Update("campaign_id", "").Error; err != nil {
			return err
		}
		res := tx.Where("id IN ?", ids).Delete(&Campaign{})
		if res.Error != nil {
			return res.Error
		}
		removed = res.RowsAffected
		return nil
	})
	return removed, err
}

// DeleteSignals 批量删除信号流记录。
//
// 参数 Parameters:
//   - ids ([]string): 信号主键列表。
//
// 返回 Returns:
//   - removed (int64): 实际删除的条数。
//   - err (error): 删除失败时返回非 nil。
func (s *Service) DeleteSignals(ids []string) (int64, error) {
	ids = clipIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	res := s.db.Where("id IN ?", ids).Delete(&Signal{})
	return res.RowsAffected, res.Error
}

// DeleteActions 批量删除动作审计记录。
//
// 参数 Parameters:
//   - ids ([]uint): 动作审计主键列表。
//
// 返回 Returns:
//   - removed (int64): 实际删除的条数。
//   - err (error): 删除失败时返回非 nil。
func (s *Service) DeleteActions(ids []uint) (int64, error) {
	ids = clipUintIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	res := s.db.Where("id IN ?", ids).Delete(&ActionLog{})
	return res.RowsAffected, res.Error
}

// DeletePolicies 批量删除处置策略（已产生的事件记录保留）。
//
// 参数 Parameters:
//   - ids ([]uint): 策略主键列表。
//
// 返回 Returns:
//   - removed (int64): 实际删除的条数。
//   - err (error): 删除失败时返回非 nil。
func (s *Service) DeletePolicies(ids []uint) (int64, error) {
	ids = clipUintIDs(ids)
	var removed int64
	for _, id := range ids {
		err := s.Engine.Delete(id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// DeleteQuarantineBatch 批量删除隔离记录（withFile=true 时连仍在隔离中的远端副本一起删）。
//
// 参数 Parameters:
//   - ids ([]uint): 隔离记录主键列表。
//   - withFile (bool): 是否同时删除远端文件副本（不可逆）。
//   - operator (string): 操作人。
//
// 返回 Returns:
//   - removed (int64): 实际删除的条数。
//   - err (error): 删除失败时返回非 nil。
func (s *Service) DeleteQuarantineBatch(ids []uint, withFile bool, operator string) (int64, error) {
	ids = clipUintIDs(ids)
	var removed int64
	for _, id := range ids {
		err := s.DeleteQuarantine(id, withFile, operator)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// DeleteBlocks 批量删除封禁记录。
//
// 仍在生效中的封禁先经 SSH 在目标主机撤掉封禁规则并记一条动作审计，再删记录；
// 已解封 / 已过期的记录直接删除。某条解除失败时保留该记录并跳过，其余继续处理，
// 最后把第一个错误返回给调用方（此时 removed 仍为已成功删除的条数）。
//
// 参数 Parameters:
//   - ids ([]uint): 封禁记录主键列表。
//   - operator (string): 操作人。
//
// 返回 Returns:
//   - removed (int64): 实际删除的条数。
//   - err (error): 有记录解除或删除失败时返回非 nil。
func (s *Service) DeleteBlocks(ids []uint, operator string) (int64, error) {
	ids = clipUintIDs(ids)
	var removed int64
	var firstErr error
	now := time.Now()
	for _, id := range ids {
		var b BlockedIP
		if err := s.db.First(&b, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if b.ReleasedAt == nil && b.ExpiresAt.After(now) && s.Exec != nil {
			var inc Incident
			s.db.First(&inc, "id = ?", b.IncidentID)
			if err := s.Exec.UnblockIP(b.AgentID, b.IP); err != nil {
				s.recordAction(inc, "unblock_ip", b.IP, "low", ActionDeny, err.Error(), operator, false, 0)
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			s.recordAction(inc, "unblock_ip", b.IP, "low", ActionConfirm, "已解封并删除封禁记录", operator, false, 0)
		}
		if err := s.db.Delete(&BlockedIP{}, id).Error; err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		removed++
	}
	return removed, firstErr
}
