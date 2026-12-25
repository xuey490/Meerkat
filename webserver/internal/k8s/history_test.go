package k8s

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/company/monitor-webserver/internal/apperr"
)

// redactedHistoryNote 检查人工核对备注不会把 bootstrap token 落入任务输出。
type redactedHistoryNote struct{}

// Match 匹配脱敏说明及操作者，拒绝原始 token。
func (redactedHistoryNote) Match(value driver.Value) bool {
	text, ok := value.(string)
	return ok && strings.Contains(text, "actor=9") && strings.Contains(text, "[REDACTED]") &&
		!strings.Contains(text, "abcdef.0123456789abcdef")
}

// TestAcknowledgeRequiresActorAndNote 验证缺少明确操作者或说明时不触碰数据库。
func TestAcknowledgeRequiresActorAndNote(t *testing.T) {
	s := New(nil, nil)
	defer s.cancel()
	for _, tt := range []struct {
		actor uint
		note  string
	}{{0, "checked"}, {9, ""}, {9, " \t "}, {9, strings.Repeat("x", 2049)}, {9, "bad\nnote"}} {
		if _, err := s.AcknowledgeOperation(context.Background(), 1, 2, tt.actor, tt.note); apperr.KindOf(err) != apperr.KindInvalid {
			t.Fatalf("invalid acknowledgement accepted: actor=%d err=%v", tt.actor, err)
		}
	}
}

// TestAcknowledgeUnknownTask 验证 CAS 结束 unknown 后保留说明且不重试任何远端命令。
func TestAcknowledgeUnknownTask(t *testing.T) {
	db, mock := mockDB(t)
	s := New(db, nil)
	defer s.cancel()
	mock.ExpectExec(`UPDATE "k8s_ops" SET`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT .* FROM "k8s_ops" WHERE cluster_id`).
		WithArgs(1, 2, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "status", "lease_until"}).
			AddRow(2, 1, "unknown", time.Now().UTC().Add(-time.Minute)))
	mock.ExpectExec(`UPDATE "k8s_ops" SET .*lease_until <=`).
		WithArgs(nil, nil, redactedHistoryNote{}, redactedHistoryNote{},
			"failed", sqlmock.AnyArg(), 2, 1, "unknown", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "k8s_ops" SET`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT .* FROM "k8s_ops" WHERE cluster_id`).
		WithArgs(1, 2, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "status", "output"}).
			AddRow(2, 1, "failed", "人工核对结束"))
	op, err := s.AcknowledgeOperation(context.Background(), 1, 2, 9, "checked token abcdef.0123456789abcdef")
	if err != nil || op == nil || op.Status != "failed" {
		t.Fatalf("acknowledge: op=%+v err=%v", op, err)
	}
}

// TestAcknowledgeRejectsNonUnknown 确认不能解除仍在执行或已经结束的任务锁。
func TestAcknowledgeRejectsNonUnknown(t *testing.T) {
	db, mock := mockDB(t)
	s := New(db, nil)
	defer s.cancel()
	mock.ExpectExec(`UPDATE "k8s_ops" SET`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT .* FROM "k8s_ops" WHERE cluster_id`).
		WithArgs(1, 2, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "status", "lease_until"}).
			AddRow(2, 1, "running", time.Now().UTC().Add(-time.Minute)))
	if _, err := s.AcknowledgeOperation(context.Background(), 1, 2, 9, "checked"); apperr.KindOf(err) != apperr.KindConflict {
		t.Fatalf("expected CAS conflict, got %v", err)
	}
}

// TestReconcileWaitsForRemoteLease 防止节点先 Ready、旧 join 命令仍运行时提前释放目标锁。
func TestReconcileWaitsForRemoteLease(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectExec(`UPDATE "k8s_ops" SET`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT .* FROM "k8s_ops" WHERE cluster_id`).
		WithArgs(1, 2, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "status", "lease_until"}).
			AddRow(2, 1, "unknown", time.Now().UTC().Add(time.Minute)))
	s := New(db, nil)
	defer s.cancel()
	if _, err := s.ReconcileOperation(context.Background(), 1, 2); apperr.KindOf(err) != apperr.KindConflict {
		t.Fatalf("active remote lease reconciled: %v", err)
	}
}
