package k8s

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/apperr"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 任务的审批相关状态；pending/running 等其余状态沿用既有字面值。
const (
	// statusAwaitingApproval 表示任务已受理但须管理员批准后才入队，不占用集群锁。
	statusAwaitingApproval = "pending_approval"
	// statusRejected 表示待审批任务被拒绝，终态，不执行。
	statusRejected = "rejected"
)

// requiresApproval 判断操作在开启审批的集群上是否必须先经管理员批准：
// 这些动作会驱逐工作负载、改变副本数或删除 Pod，可能直接影响业务可用性。
func requiresApproval(kind string) bool {
	switch kind {
	case "drain", "scale", "delete-pod", "deploy":
		return true
	}
	return false
}

// ApproveOperation 批准一条待审批任务：在集群行锁下抢占集群锁并入队，由本实例 worker 执行一次。
// 任务已不是待审批，或集群存在活动/结果未知任务时返回冲突，不执行任何远端命令。
// actor 记录为批准人；批准人不必须不同于发起人，两者都留痕在任务上。
func (s *Service) ApproveOperation(ctx context.Context, clusterID, operationID uint, actor Actor) (*Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, apperr.Unavailable("Kubernetes 服务已关闭", nil)
	}
	if s.executor == nil {
		return nil, apperr.Unavailable("远程执行器未配置", nil)
	}
	var op Operation
	var c Cluster
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&c, "id = ?", clusterID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.NotFound("集群不存在")
			}
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("cluster_id = ? AND id = ?", clusterID, operationID).Take(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.NotFound("集群任务不存在")
			}
			return err
		}
		if op.Status != statusAwaitingApproval {
			return apperr.Conflict("只有待审批的任务可以批准")
		}
		var active int64
		if err := tx.Model(&Operation{}).Where("active_cluster = ?", clusterID).Count(&active).Error; err != nil {
			return err
		}
		if active != 0 {
			return apperr.Conflict("集群存在活动或结果未知的任务，请先核对再批准")
		}
		op.Output = redact(op.Output + fmt.Sprintf("approved: actor=%d 批准执行，任务入队\n", actor.ID))
		result := tx.Model(&Operation{}).Where("id = ? AND status = ?", operationID, statusAwaitingApproval).
			Updates(map[string]any{"status": "pending", "step": "queued", "error": "", "approver_id": actor.ID,
				"owner": s.owner, "active_cluster": clusterID, "lease_until": time.Now().UTC().Add(12 * time.Minute),
				"output": op.Output})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return apperr.Conflict("任务状态已变化，未批准")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	op.Status, op.Step, op.Owner, op.ApproverID = "pending", "queued", s.owner, actor.ID
	op.ActiveCluster = &clusterID
	result := op // 返回值不与 worker 共享可变内存。
	s.wg.Add(1)
	go s.worker(c, op)
	return &result, nil
}

// RejectOperation 拒绝一条待审批任务并记录说明；只写数据库，不执行任何远端命令。
// note 必须是有界的非空文本；任务不是待审批时返回冲突且保持原状。
func (s *Service) RejectOperation(ctx context.Context, clusterID, operationID uint, actor Actor, note string) (*Operation, error) {
	note = strings.TrimSpace(note)
	if actor.ID == 0 || note == "" || !validText(note, 2048) {
		return nil, apperr.Invalid("必须提供操作者及有界、非空的拒绝说明")
	}
	op, err := s.Operation(ctx, clusterID, operationID)
	if err != nil {
		return nil, err
	}
	if op.Status != statusAwaitingApproval {
		return op, apperr.Conflict("只有待审批的任务可以拒绝")
	}
	message := redact(fmt.Sprintf("rejected: actor=%d: %s", actor.ID, note))
	result := s.db.WithContext(ctx).Model(&Operation{}).
		Where("id = ? AND cluster_id = ? AND status = ?", operationID, clusterID, statusAwaitingApproval).
		Updates(map[string]any{"status": statusRejected, "error": message, "output": redact(op.Output + message + "\n")})
	if result.Error != nil {
		return op, result.Error
	}
	if result.RowsAffected != 1 {
		return op, apperr.Conflict("任务状态已被其它操作改变")
	}
	return s.Operation(ctx, clusterID, operationID)
}
