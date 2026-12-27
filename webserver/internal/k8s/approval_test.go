package k8s

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/company/monitor-webserver/internal/apperr"
	"gorm.io/gorm"
)

// expectAwaitingStart 安排一次进入待审批的任务创建：锁定已开启审批的集群、无活动任务、插入或复用同请求。
func expectAwaitingStart(mock sqlmock.Sqlmock, existing bool) {
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "k8s_clusters".*FOR UPDATE`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id", "identity_uid", "approval_required"}).
			AddRow(1, "access", "cluster-uid", true))
	mock.ExpectQuery(`SELECT \* FROM "k8s_ops"`).WillReturnError(gorm.ErrRecordNotFound)
	rows := sqlmock.NewRows([]string{"id", "cluster_id", "kind", "target_agent_id", "node_name", "params_json", "delete_empty_dir_data", "status", "actor_id"})
	if existing {
		rows.AddRow(9, 1, "delete-pod", "", "", `{"namespace":"ns","name":"pod"}`, false, statusAwaitingApproval, 9)
	}
	mock.ExpectQuery(`SELECT \* FROM "k8s_ops" WHERE cluster_id`).WillReturnRows(rows)
	if !existing {
		mock.ExpectQuery(`INSERT INTO "k8s_ops"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	}
	mock.ExpectCommit()
}

// TestApprovalRequiredQueue 检查开启审批的集群上，高风险操作只进入待审批且不执行任何远端命令，相同请求复用。
func TestApprovalRequiredQueue(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing bool
		wantID   uint
	}{{"new", false, 7}, {"reuse", true, 9}} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := mockDB(t)
			expectAwaitingStart(mock, tc.existing)
			f := &fakeExecutor{run: func(string, string, string) (string, int, error) {
				t.Error("no remote command may run before approval")
				return "", -1, nil
			}}
			s := New(db, f)
			defer s.cancel()
			op, err := s.DeletePod(context.Background(), 1, "ns", "pod", testActor)
			if err != nil || op == nil || op.ID != tc.wantID || op.Status != statusAwaitingApproval || op.ActiveCluster != nil ||
				op.ActorID != testActor.ID || op.Params == nil || op.Params.Name != "pod" || len(f.calls) != 0 {
				t.Fatalf("task not parked for approval: %+v err=%v calls=%v", op, err, f.calls)
			}
		})
	}
}

// TestRequiresApproval 确认只有会直接影响业务可用性的操作需要审批。
func TestRequiresApproval(t *testing.T) {
	for kind, want := range map[string]bool{"cordon": false, "uncordon": false, "restart": false, "join": false, "remove": false,
		"drain": true, "scale": true, "delete-pod": true, "deploy": true} {
		if requiresApproval(kind) != want {
			t.Errorf("requiresApproval(%q)=%v", kind, !want)
		}
	}
}

// TestApproveOperation 检查批准时抢占集群锁、记录批准人，并由 worker 执行一次。
func TestApproveOperation(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "k8s_clusters".*FOR UPDATE`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id", "identity_uid"}).AddRow(1, "access", "cluster-uid"))
	mock.ExpectQuery(`SELECT \* FROM "k8s_ops"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "kind", "status", "params_json", "output"}).
			AddRow(7, 1, "delete-pod", statusAwaitingApproval, `{"namespace":"ns","name":"pod"}`, "awaiting_approval\n"))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "k8s_ops"`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	// 批准写入：抢占集群锁、记录批准人、入队并续租。
	mock.ExpectExec(`UPDATE "k8s_ops" SET`).
		WithArgs(uint(1), uint(5), "", sqlmock.AnyArg(), sqlmock.AnyArg(), "owner", "pending", "queued",
			sqlmock.AnyArg(), uint(7), statusAwaitingApproval).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	last := ""
	expectStep(mock, "preflight", &last)
	expectStateWrite(mock, "phase=Running", "")
	expectStep(mock, "delete-pod", &last)
	expectStep(mock, "done", &last)
	expectStateWrite(mock, "phase=Running", "terminating")
	expectFinish(mock, "succeeded")
	mutated := false
	f := &fakeExecutor{run: func(_, _, cmd string) (string, int, error) {
		switch {
		case strings.Contains(cmd, "'kube-system'"):
			return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
		case strings.Contains(cmd, "'get' 'pod'"):
			if mutated {
				return `{"kind":"Pod","metadata":{"name":"pod","namespace":"ns","deletionTimestamp":"2026-12-26T00:00:00Z"}}`, 0, nil
			}
			return `{"kind":"Pod","metadata":{"name":"pod","namespace":"ns"},"status":{"phase":"Running"}}`, 0, nil
		}
		if last != "delete-pod" || !strings.Contains(cmd, "'delete' 'pod'") {
			t.Errorf("mutation before approval checkpoint: step=%s cmd=%s", last, cmd)
			return "", -1, nil
		}
		mutated = true
		return "deleted", 0, nil
	}}
	s := New(db, f)
	s.owner = "owner"
	defer s.cancel()
	op, err := s.ApproveOperation(context.Background(), 1, 7, Actor{ID: 5})
	if err != nil || op == nil || op.Status != "pending" || op.ApproverID != 5 || op.ActiveCluster == nil {
		t.Fatalf("approve: op=%+v err=%v", op, err)
	}
	s.wg.Wait()
	if !mutated {
		t.Fatal("approved task did not run")
	}
}

// TestApproveOperationConflicts 确认非待审批任务或集群有活动任务时拒绝批准，且不启动 worker。
func TestApproveOperationConflicts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		active bool
	}{
		{"already queued", "pending", false},
		{"cluster busy", statusAwaitingApproval, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := mockDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT \* FROM "k8s_clusters".*FOR UPDATE`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id"}).AddRow(1, "access"))
			mock.ExpectQuery(`SELECT \* FROM "k8s_ops"`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "kind", "status"}).AddRow(7, 1, "drain", tc.status))
			if tc.active {
				mock.ExpectQuery(`SELECT count\(\*\) FROM "k8s_ops"`).
					WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			}
			mock.ExpectRollback()
			f := &fakeExecutor{run: func(string, string, string) (string, int, error) {
				t.Error("conflicting approval must not run anything")
				return "", -1, nil
			}}
			s := New(db, f)
			defer s.cancel()
			if _, err := s.ApproveOperation(context.Background(), 1, 7, Actor{ID: 5}); apperr.KindOf(err) != apperr.KindConflict || len(f.calls) != 0 {
				t.Fatalf("conflict not enforced: %v", err)
			}
		})
	}
}

// rejectNote 检查拒绝说明留有批准人之外的拒绝人并已脱敏。
type rejectNote struct{}

// Match 拒绝包含原始 token 或缺少拒绝人的输出。
func (rejectNote) Match(value driver.Value) bool {
	text, ok := value.(string)
	return ok && strings.Contains(text, "actor=5") && strings.Contains(text, "[REDACTED]") &&
		!strings.Contains(text, "abcdef.0123456789abcdef")
}

// TestRejectOperation 检查拒绝只改状态并留痕，非待审批任务与空说明被拒绝。
func TestRejectOperation(t *testing.T) {
	db, mock := mockDB(t)
	s := New(db, nil)
	defer s.cancel()
	if _, err := s.RejectOperation(context.Background(), 1, 7, Actor{}, "note"); apperr.KindOf(err) != apperr.KindInvalid {
		t.Fatalf("missing actor accepted: %v", err)
	}
	if _, err := s.RejectOperation(context.Background(), 1, 7, Actor{ID: 5}, " "); apperr.KindOf(err) != apperr.KindInvalid {
		t.Fatalf("empty note accepted: %v", err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	expectOperationRead(mock, "drain", "worker", "", statusAwaitingApproval, "", "", past)
	mock.ExpectExec(`UPDATE "k8s_ops" SET "error"`).
		WithArgs(rejectNote{}, rejectNote{}, statusRejected, sqlmock.AnyArg(), uint(7), uint(1), statusAwaitingApproval).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectOperationRead(mock, "drain", "worker", "", statusRejected, "", "", past)
	op, err := s.RejectOperation(context.Background(), 1, 7, Actor{ID: 5}, "checked token abcdef.0123456789abcdef")
	if err != nil || op.Status != statusRejected {
		t.Fatalf("reject: op=%+v err=%v", op, err)
	}
	// 已拒绝的任务不能再次拒绝。
	expectOperationRead(mock, "drain", "worker", "", statusRejected, "", "", past)
	if _, err := s.RejectOperation(context.Background(), 1, 7, Actor{ID: 5}, "again"); apperr.KindOf(err) != apperr.KindConflict {
		t.Fatalf("non-waiting task rejected again: %v", err)
	}
}
