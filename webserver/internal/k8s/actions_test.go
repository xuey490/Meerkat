package k8s

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/company/monitor-webserver/internal/apperr"
	"gorm.io/gorm"
)

var testActor = Actor{ID: 9, ClientIP: "10.0.0.9"}

// expectStart 安排一次任务创建事务：锁定集群、没有活动任务、插入任务 #7。
func expectStart(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "k8s_clusters".*FOR UPDATE`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id", "identity_uid"}).AddRow(1, "access", "cluster-uid"))
	mock.ExpectQuery(`SELECT \* FROM "k8s_ops"`).WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectQuery(`INSERT INTO "k8s_ops"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	mock.ExpectCommit()
}

// expectStateWrite 安排一次操作前/后状态快照写入。
func expectStateWrite(mock sqlmock.Sqlmock, before, after string) {
	mock.ExpectExec(`UPDATE "k8s_ops" SET "after"`).
		WithArgs(after, before, sqlmock.AnyArg(), uint(7), "owner", "pending", "running").
		WillReturnResult(sqlmock.NewResult(0, 1))
}

// expectFinish 安排任务终态写入；unknown 保留锁，其余状态释放集群与目标锁。
func expectFinish(mock sqlmock.Sqlmock, status string) {
	if status == "unknown" {
		mock.ExpectExec(`UPDATE "k8s_ops" SET "error"`).
			WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), status, sqlmock.AnyArg(), uint(7), "owner", "pending", "running").
			WillReturnResult(sqlmock.NewResult(0, 1))
		return
	}
	mock.ExpectExec(`UPDATE "k8s_ops" SET "active_cluster"`).
		WithArgs(nil, nil, sqlmock.AnyArg(), sqlmock.AnyArg(), status, sqlmock.AnyArg(), uint(7), "owner", "pending", "running").
		WillReturnResult(sqlmock.NewResult(0, 1))
}

// expectOperationRead 安排一次任务读取（读取前先执行过期扫描）。
func expectOperationRead(mock sqlmock.Sqlmock, kind, node, params, status, before, after string, lease time.Time) {
	mock.ExpectExec(`UPDATE "k8s_ops" SET`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT .* FROM "k8s_ops" WHERE cluster_id`).
		WithArgs(1, 7, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "kind", "node_name", "params_json", "status", "lease_until", "before", "after"}).
			AddRow(7, 1, kind, node, params, status, lease, before, after))
}

// TestKubectlTaskCommands 检查固定命令、审计字段与前后状态，以及丢失响应后保留 unknown 锁且不跨通道重放。
func TestKubectlTaskCommands(t *testing.T) {
	tests := []struct {
		name           string
		run            func(*Service) (*Operation, error)
		kind           string
		args           []string
		node           string
		workload       string
		deleteData     bool
		cordonedBefore bool
		cordonedAfter  bool
		before         string
		after          string
	}{
		{"cordon", func(s *Service) (*Operation, error) {
			return s.NodeAction(context.Background(), 1, "worker", "cordon", testActor, false)
		}, "cordon", []string{"cordon", "worker"}, "worker", "", false, false, true, "unschedulable=false", "unschedulable=true"},
		{"uncordon", func(s *Service) (*Operation, error) {
			return s.NodeAction(context.Background(), 1, "worker", "uncordon", testActor, false)
		}, "uncordon", []string{"uncordon", "worker"}, "worker", "", false, true, false, "unschedulable=true", "unschedulable=false"},
		{"drain", func(s *Service) (*Operation, error) {
			return s.NodeAction(context.Background(), 1, "worker", "drain", testActor, false)
		}, "drain", drainArgs("worker", false), "worker", "", false, false, true, "unschedulable=false, 待驱逐 Pod=1", "unschedulable=true, 待驱逐 Pod=0"},
		{"drain-emptydir", func(s *Service) (*Operation, error) {
			return s.NodeAction(context.Background(), 1, "worker", "drain", testActor, true)
		}, "drain", drainArgs("worker", true), "worker", "", true, false, true, "unschedulable=false, 待驱逐 Pod=1", "unschedulable=true, 待驱逐 Pod=0"},
		{"restart", func(s *Service) (*Operation, error) {
			return s.WorkloadAction(context.Background(), 1, "Deployment", "ns", "app", "restart", 0, testActor)
		}, "restart", []string{"rollout", "restart", "deployment", "app", "--namespace", "ns"}, "", "app", false, false, false,
			"restartedAt=", "restartedAt=2026-12-26T00:00:00Z"},
		{"scale-zero", func(s *Service) (*Operation, error) {
			return s.WorkloadAction(context.Background(), 1, "StatefulSet", "ns", "app", "scale", 0, testActor)
		}, "scale", []string{"scale", "statefulset", "app", "--namespace", "ns", "--replicas=0"}, "", "app", false, false, false, "replicas=3", "replicas=0"},
		{"daemonset-restart", func(s *Service) (*Operation, error) {
			return s.WorkloadAction(context.Background(), 1, "DaemonSet", "ns", "app", "restart", 0, testActor)
		}, "restart", []string{"rollout", "restart", "daemonset", "app", "--namespace", "ns"}, "", "app", false, false, false,
			"restartedAt=", "restartedAt=2026-12-26T00:00:00Z"},
		{"delete-pod", func(s *Service) (*Operation, error) {
			return s.DeletePod(context.Background(), 1, "ns", "pod", testActor)
		}, "delete-pod", []string{"delete", "pod", "--namespace", "ns", "pod", "--wait=false"}, "", "pod", false, false, false, "phase=Running", "terminating"},
	}
	for _, tt := range tests {
		for _, uncertain := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/unknown=%t", tt.name, uncertain), func(t *testing.T) {
				db, mock := mockDB(t)
				expectStart(mock)
				last := ""
				expectStep(mock, "preflight", &last)
				expectStateWrite(mock, tt.before, "")
				expectStep(mock, tt.kind, &last)
				if uncertain {
					expectFinish(mock, "unknown")
				} else {
					expectStep(mock, "done", &last)
					expectStateWrite(mock, tt.before, tt.after)
					expectFinish(mock, "succeeded")
				}
				writes := 0
				mutated := false
				f := &fakeExecutor{ssh: true}
				f.run = func(source, agent, cmd string) (string, int, error) {
					if source != "agent" || agent != "access" {
						t.Errorf("unexpected mutation route: %s %s", source, agent)
						return "", -1, errors.New("unexpected route")
					}
					switch {
					case strings.Contains(cmd, "'kube-system'"):
						return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
					case strings.Contains(cmd, "'get' 'node' 'worker'"):
						cordoned := tt.cordonedBefore
						if mutated {
							cordoned = tt.cordonedAfter
						}
						return fmt.Sprintf(`{"kind":"Node","metadata":{"name":"worker","uid":"node-uid"},"spec":{"unschedulable":%t}}`, cordoned), 0, nil
					case strings.Contains(cmd, "'get' 'pods'"):
						if !strings.Contains(cmd, "'--field-selector' 'spec.nodeName=worker'") {
							t.Errorf("drain check not scoped to node: %s", cmd)
							return "", -1, errors.New("unscoped pods read")
						}
						if mutated {
							return `{"kind":"PodList","items":[{"kind":"Pod","metadata":{"name":"fluent","namespace":"kube-system","ownerReferences":[{"kind":"DaemonSet"}]}}]}`, 0, nil
						}
						return `{"kind":"PodList","items":[{"kind":"Pod","metadata":{"name":"web","namespace":"web","ownerReferences":[{"kind":"ReplicaSet"}]},"status":{"phase":"Running"}},{"kind":"Pod","metadata":{"name":"static","namespace":"kube-system","annotations":{"kubernetes.io/config.mirror":"manifest"}}},{"kind":"Pod","metadata":{"name":"job","namespace":"kube-system"},"status":{"phase":"Succeeded"}}]}`, 0, nil
					case strings.Contains(cmd, "'get' 'deployment'"), strings.Contains(cmd, "'get' 'statefulset'"), strings.Contains(cmd, "'get' 'daemonset'"):
						kind, at, replicas := "Deployment", "", 3
						if strings.Contains(cmd, "'statefulset'") {
							kind = "StatefulSet"
						}
						if strings.Contains(cmd, "'daemonset'") {
							kind = "DaemonSet"
						}
						if mutated {
							at, replicas = "2026-12-26T00:00:00Z", 0
						}
						return fmt.Sprintf(`{"kind":%q,"metadata":{"name":"app","namespace":"ns"},"spec":{"replicas":%d,"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":%q}}}}}`, kind, replicas, at), 0, nil
					case strings.Contains(cmd, "'get' 'pod'"):
						if mutated {
							return `{"kind":"Pod","metadata":{"name":"pod","namespace":"ns","deletionTimestamp":"2026-12-26T00:00:00Z"}}`, 0, nil
						}
						return `{"kind":"Pod","metadata":{"name":"pod","namespace":"ns"},"status":{"phase":"Running"}}`, 0, nil
					}
					if last != tt.kind {
						t.Errorf("mutation before its checkpoint: step=%s", last)
						return "", -1, errors.New("mutation before checkpoint")
					}
					writes++
					if want := command(kubectl(&Cluster{}, tt.args...)...); cmd != want {
						t.Errorf("command=%s want=%s", cmd, want)
						return "", -1, errors.New("unexpected command")
					}
					mutated = true
					if uncertain {
						return "", -1, io.EOF
					}
					return "ok", 0, nil
				}
				s := New(db, f)
				s.owner = "owner"
				defer s.cancel()
				op, err := tt.run(s)
				if err != nil || op == nil || op.ID != 7 || op.Status != "pending" || op.ActorID != testActor.ID ||
					op.ClientIP != testActor.ClientIP || op.NodeName != tt.node || op.DeleteEmptyDirData != tt.deleteData ||
					(op.Params == nil) != (tt.workload == "") || (op.Params != nil && (op.Params.Name != tt.workload || op.Params.Namespace != "ns")) {
					t.Fatalf("task not accepted with audit fields: %+v %v", op, err)
				}
				s.wg.Wait()
				if writes != 1 {
					t.Fatalf("mutation repeated or skipped: %d", writes)
				}
			})
		}
	}
}

// TestKubectlTaskFailsBeforeMutation 确认操作前状态读取失败时任务直接失败并释放锁，不执行任何变更。
func TestKubectlTaskFailsBeforeMutation(t *testing.T) {
	db, mock := mockDB(t)
	expectStart(mock)
	last := ""
	expectStep(mock, "preflight", &last)
	expectFinish(mock, "failed")
	f := &fakeExecutor{run: func(source, _, cmd string) (string, int, error) {
		if strings.Contains(cmd, "'kube-system'") {
			return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
		}
		return "Error from server (Forbidden): nodes is forbidden", 1, nil
	}}
	s := New(db, f)
	s.owner = "owner"
	defer s.cancel()
	if _, err := s.NodeAction(context.Background(), 1, "worker", "cordon", testActor, false); err != nil {
		t.Fatal(err)
	}
	s.wg.Wait()
	for _, call := range f.calls {
		if strings.Contains(call, "'cordon'") {
			t.Fatalf("mutation executed despite failed pre-read: %s", call)
		}
	}
}

// TestReconcileKubectlTask 检查 unknown 短任务只在后置条件可证明时转成功，否则保留未知且不写入。
func TestReconcileKubectlTask(t *testing.T) {
	past := time.Now().UTC().Add(-time.Minute)
	for _, tc := range []struct {
		name       string
		kind       string
		node       string
		params     string
		before     string
		nodeReply  string
		podsReply  string
		otherReply string
		want       string
		after      string
	}{
		{"cordon applied", "cordon", "worker", "", "", `{"kind":"Node","metadata":{"name":"worker"},"spec":{"unschedulable":true}}`, "", "", "succeeded", "unschedulable=true"},
		{"cordon not applied", "cordon", "worker", "", "", `{"kind":"Node","metadata":{"name":"worker"},"spec":{"unschedulable":false}}`, "", "", "", ""},
		{"drain complete", "drain", "worker", "", "", `{"kind":"Node","metadata":{"name":"worker"},"spec":{"unschedulable":true}}`,
			`{"kind":"PodList","items":[{"kind":"Pod","metadata":{"name":"fluent","ownerReferences":[{"kind":"DaemonSet"}]}}]}`, "", "succeeded", "unschedulable=true, 待驱逐 Pod=0"},
		{"drain still evicting", "drain", "worker", "", "", `{"kind":"Node","metadata":{"name":"worker"},"spec":{"unschedulable":true}}`,
			`{"kind":"PodList","items":[{"kind":"Pod","metadata":{"name":"web","ownerReferences":[{"kind":"ReplicaSet"}]}}]}`, "", "", ""},
		{"pod deleted", "delete-pod", "", `{"namespace":"ns","name":"pod"}`, "", "", "", "not-found", "succeeded", "not found"},
		{"pod still running", "delete-pod", "", `{"namespace":"ns","name":"pod"}`, "", "", "",
			`{"kind":"Pod","metadata":{"name":"pod","namespace":"ns"},"status":{"phase":"Running"}}`, "", ""},
		{"restart applied", "restart", "", `{"kind":"deployment","namespace":"ns","name":"app"}`, "restartedAt=old", "", "",
			`{"kind":"Deployment","metadata":{"name":"app","namespace":"ns"},"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":"new"}}}}}`, "succeeded", "restartedAt=new"},
		{"legacy row without target", "delete-pod", "", "", "", "", "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := mockDB(t)
			expectOperationRead(mock, tc.kind, tc.node, tc.params, "unknown", tc.before, "", past)
			s := New(db, nil)
			defer s.cancel()
			if tc.node == "" && tc.params == "" {
				if _, err := s.ReconcileOperation(context.Background(), 1, 7); apperr.KindOf(err) != apperr.KindConflict {
					t.Fatalf("task without target reconciled: %v", err)
				}
				return
			}
			mock.ExpectQuery(`SELECT \* FROM "k8s_clusters"`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id", "identity_uid"}).AddRow(1, "access", "cluster-uid"))
			if tc.want != "" {
				mock.ExpectExec(`UPDATE "k8s_ops" SET "active_cluster"`).
					WithArgs(nil, nil, tc.after, "", sqlmock.AnyArg(), "succeeded", "reconciled", sqlmock.AnyArg(), uint(7), uint(1), "unknown", sqlmock.AnyArg()).
					WillReturnResult(sqlmock.NewResult(0, 1))
				expectOperationRead(mock, tc.kind, tc.node, tc.params, "succeeded", tc.before, tc.after, past)
			}
			f := &fakeExecutor{run: func(_, _, cmd string) (string, int, error) {
				switch {
				case strings.Contains(cmd, "'kube-system'"):
					return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
				case strings.Contains(cmd, "'get' 'node'"):
					return tc.nodeReply, 0, nil
				case strings.Contains(cmd, "'get' 'pods'"):
					return tc.podsReply, 0, nil
				case tc.otherReply == "not-found":
					return `Error from server (NotFound): pods "pod" not found`, 1, nil
				default:
					return tc.otherReply, 0, nil
				}
			}}
			s.executor = f
			op, err := s.ReconcileOperation(context.Background(), 1, 7)
			if tc.want == "" {
				if apperr.KindOf(err) != apperr.KindConflict || op == nil || op.Status != "unknown" {
					t.Fatalf("unproven task changed: %+v %v", op, err)
				}
				return
			}
			if err != nil || op.Status != tc.want || op.After != tc.after {
				t.Fatalf("reconcile: op=%+v err=%v", op, err)
			}
		})
	}
}

// TestTaskArgsDefensive 确认持久化参数损坏时不会拼出可执行命令。
func TestTaskArgsDefensive(t *testing.T) {
	zero := 0
	for _, op := range []Operation{
		{Kind: "cordon"},
		{Kind: "scale"},
		{Kind: "scale", Params: &TaskParams{Kind: "deployment", Namespace: "ns", Name: "a"}},
		{Kind: "scale", Params: &TaskParams{Kind: "secret", Namespace: "ns", Name: "a", Replicas: &zero}},
		{Kind: "restart", Params: &TaskParams{Kind: "deployment", Namespace: "ns", Name: "a;id"}},
		{Kind: "shell", Params: &TaskParams{Namespace: "ns", Name: "a"}},
		{Kind: "deploy", Params: &TaskParams{Kind: "deployment", Namespace: "ns", Name: "a", Replicas: &zero}},
		{Kind: "deploy", Params: &TaskParams{Kind: "deployment", Namespace: "ns", Name: "a", Image: "nginx;id", Replicas: &zero}},
	} {
		if _, _, err := taskArgs(&op); apperr.KindOf(err) != apperr.KindInvalid {
			t.Errorf("unsafe task accepted: %+v err=%v", op, err)
		}
	}
	limit := 100000
	args, timeout, err := taskArgs(&Operation{Kind: "scale", Params: &TaskParams{Kind: "sts", Namespace: "ns", Name: "a", Replicas: &limit}})
	if err != nil || timeout != shortTimeout || strings.Join(args, " ") != "scale statefulset a --namespace ns --replicas=100000" {
		t.Fatalf("scale args: %v %s %v", args, timeout, err)
	}
	if args, timeout, err = taskArgs(&Operation{Kind: "drain", NodeName: "worker", DeleteEmptyDirData: true}); err != nil ||
		timeout != longTimeout || !strings.Contains(command(args...), "'--delete-emptydir-data'") {
		t.Fatalf("drain args: %v %s %v", args, timeout, err)
	}
	replicas := 2
	if args, timeout, err = taskArgs(&Operation{Kind: "deploy", Params: &TaskParams{
		Kind: "deployment", Namespace: "ns", Name: "web", Image: "nginx:1.27", Replicas: &replicas,
	}}); err != nil || timeout != shortTimeout ||
		strings.Join(args, " ") != "create deployment web --namespace ns --image=nginx:1.27 --replicas=2" {
		t.Fatalf("deploy args: %v %s %v", args, timeout, err)
	}
}

// TestDrainBlocks 检查 DaemonSet、镜像与已结束 Pod 不阻塞 drain，其余 Pod 计为待驱逐。
func TestDrainBlocks(t *testing.T) {
	for _, tc := range []struct {
		pod  string
		want bool
	}{
		{`{"kind":"Pod","metadata":{"name":"web","ownerReferences":[{"kind":"ReplicaSet"}]}}`, true},
		{`{"kind":"Pod","metadata":{"name":"fluent","ownerReferences":[{"kind":"DaemonSet","controller":true}]}}`, false},
		{`{"kind":"Pod","metadata":{"name":"static","annotations":{"kubernetes.io/config.mirror":"manifest"}}}`, false},
		{`{"kind":"Pod","metadata":{"name":"job"},"status":{"phase":"Succeeded"}}`, false},
	} {
		var raw objectJSON
		if err := decodeJSON(tc.pod, &raw); err != nil {
			t.Fatal(err)
		}
		if drainBlocks(raw) != tc.want {
			t.Errorf("drainBlocks(%s)=%v", tc.pod, !tc.want)
		}
	}
}

// TestStateTextLimits 确认外部注解中的控制字符被清除，超长状态摘要被截断到列宽。
func TestStateTextLimits(t *testing.T) {
	if got := stateText("restartedAt=a\x00b\n" + strings.Repeat("x", 600)); len([]rune(got)) != 512 || strings.ContainsAny(got, "\x00\n") {
		t.Fatalf("state not sanitized: %q", got)
	}
	if clip("10.0.0.9", 64) != "10.0.0.9" || len([]rune(clip(strings.Repeat("长", 70), 64))) != 64 {
		t.Fatal("clip boundary broken")
	}
}

// TestParamsRoundTrip 检查任务参数 JSON 与 AfterFind 视图互逆，损坏内容按缺失处理。
func TestParamsRoundTrip(t *testing.T) {
	raw, err := marshalParams(TaskParams{Kind: "deployment", Namespace: "ns", Name: "app"})
	if err != nil {
		t.Fatal(err)
	}
	op := Operation{ParamsJSON: raw}
	if err := op.AfterFind(nil); err != nil || op.Params == nil || op.Params.Name != "app" {
		t.Fatalf("params not restored: %+v %v", op.Params, err)
	}
	op = Operation{ParamsJSON: "{"}
	if err := op.AfterFind(nil); err != nil || op.Params != nil {
		t.Fatalf("broken params not treated as missing: %+v %v", op.Params, err)
	}
}

// TestMutationValidation 在数据库或执行器访问前拒绝非白名单动作和参数。
func TestMutationValidation(t *testing.T) {
	s := New(nil, nil)
	defer s.cancel()
	for _, call := range []func() error{
		func() error {
			_, err := s.NodeAction(context.Background(), 1, "worker", "delete", testActor, false)
			return err
		},
		func() error {
			_, err := s.NodeAction(context.Background(), 1, "worker", "cordon", testActor, true)
			return err
		},
		func() error {
			_, err := s.WorkloadAction(context.Background(), 1, "daemonset", "ns", "app", "scale", 1, testActor)
			return err
		},
		func() error {
			_, err := s.WorkloadAction(context.Background(), 1, "deployment", "ns", "app", "scale", -1, testActor)
			return err
		},
		func() error {
			_, err := s.WorkloadAction(context.Background(), 1, "secret", "ns", "app", "restart", 1, testActor)
			return err
		},
		func() error { _, err := s.DeletePod(context.Background(), 1, "ns;id", "pod", testActor); return err },
	} {
		if apperr.KindOf(call()) != apperr.KindInvalid {
			t.Fatalf("invalid mutation accepted")
		}
	}
}
