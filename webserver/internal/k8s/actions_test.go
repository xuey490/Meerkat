package k8s

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/company/monitor-webserver/internal/apperr"
)

// TestMutationCommands 检查运维动作的固定命令、显式零副本和未知结果不跨通道重放。
func TestMutationCommands(t *testing.T) {
	tests := []struct {
		name string
		run  func(*Service) error
		args []string
	}{
		{"cordon", func(s *Service) error { return s.NodeAction(context.Background(), 1, "worker", "cordon", false) }, []string{"cordon", "worker"}},
		{"uncordon", func(s *Service) error { return s.NodeAction(context.Background(), 1, "worker", "uncordon", false) }, []string{"uncordon", "worker"}},
		{"drain", func(s *Service) error { return s.NodeAction(context.Background(), 1, "worker", "drain", false) }, drainArgs("worker", false)},
		{"drain-emptydir", func(s *Service) error { return s.NodeAction(context.Background(), 1, "worker", "drain", true) }, drainArgs("worker", true)},
		{"restart", func(s *Service) error {
			return s.WorkloadAction(context.Background(), 1, "Deployment", "ns", "app", "restart", 0)
		}, []string{"rollout", "restart", "deployment", "app", "--namespace", "ns"}},
		{"scale-zero", func(s *Service) error {
			return s.WorkloadAction(context.Background(), 1, "StatefulSet", "ns", "app", "scale", 0)
		}, []string{"scale", "statefulset", "app", "--namespace", "ns", "--replicas=0"}},
		{"daemonset-restart", func(s *Service) error {
			return s.WorkloadAction(context.Background(), 1, "DaemonSet", "ns", "app", "restart", 0)
		}, []string{"rollout", "restart", "daemonset", "app", "--namespace", "ns"}},
		{"delete-pod", func(s *Service) error { return s.DeletePod(context.Background(), 1, "ns", "pod") },
			[]string{"delete", "pod", "--namespace", "ns", "pod", "--wait=false"}},
	}
	for _, tt := range tests {
		for _, uncertain := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/unknown=%t", tt.name, uncertain), func(t *testing.T) {
				db, mock := mockDB(t)
				mock.ExpectBegin()
				mock.ExpectQuery(`SELECT \* FROM "k8s_clusters".*FOR UPDATE`).
					WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id", "identity_uid"}).AddRow(1, "access", "cluster-uid"))
				mock.ExpectQuery(`SELECT count\(\*\) FROM "k8s_ops"`).
					WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
				mock.ExpectQuery(`INSERT INTO "k8s_ops"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
				mock.ExpectCommit()
				if uncertain {
					mock.ExpectExec(`UPDATE "k8s_ops" SET "error"`).WillReturnResult(sqlmock.NewResult(0, 1))
				} else {
					mock.ExpectExec(`UPDATE "k8s_ops" SET "active_cluster"`).WillReturnResult(sqlmock.NewResult(0, 1))
				}
				writes := 0
				f := &fakeExecutor{ssh: true, run: func(source, agent, cmd string) (string, int, error) {
					if source != "agent" || agent != "access" {
						t.Fatalf("unexpected mutation route: %s %s", source, agent)
					}
					if strings.Contains(cmd, "'kube-system'") {
						return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
					}
					writes++
					if want := command(kubectl(&Cluster{}, tt.args...)...); cmd != want {
						t.Fatalf("command=%s want=%s", cmd, want)
					}
					if uncertain {
						return "", -1, io.EOF
					}
					return "ok", 0, nil
				}}
				s := New(db, f)
				defer s.cancel()
				err := tt.run(s)
				if writes != 1 || (err == nil) == uncertain || (uncertain && !errors.Is(err, ErrUncertain)) {
					t.Fatalf("writes=%d uncertain=%v err=%v", writes, uncertain, err)
				}
			})
		}
	}
}

// TestMutationValidation 在数据库或执行器访问前拒绝非白名单动作和参数。
func TestMutationValidation(t *testing.T) {
	s := New(nil, nil)
	defer s.cancel()
	for _, err := range []error{
		s.NodeAction(context.Background(), 1, "worker", "delete", false),
		s.NodeAction(context.Background(), 1, "worker", "cordon", true),
		s.WorkloadAction(context.Background(), 1, "daemonset", "ns", "app", "scale", 1),
		s.WorkloadAction(context.Background(), 1, "deployment", "ns", "app", "scale", -1),
		s.WorkloadAction(context.Background(), 1, "secret", "ns", "app", "restart", 1),
		s.DeletePod(context.Background(), 1, "ns;id", "pod"),
	} {
		if apperr.KindOf(err) != apperr.KindInvalid {
			t.Fatalf("invalid mutation accepted: %v", err)
		}
	}
}
