package k8s

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/company/monitor-webserver/internal/apperr"
	"github.com/company/monitor-webserver/internal/remote"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

var _ Executor = (*remote.Service)(nil)
var _ contextExecutor = (*remote.Service)(nil)

// fakeExecutor 仅记录调用，不启动服务、网络连接或真实 kubectl。
type fakeExecutor struct {
	calls []string
	ssh   bool
	os    string
	run   func(source, agent, cmd string) (string, int, error)
}

// AgentOSContext 默认模拟已有 Linux 用例；Windows 用例显式指定目标系统。
func (f *fakeExecutor) AgentOSContext(context.Context, string) (string, error) {
	if f.os != "" {
		return f.os, nil
	}
	return "linux", nil
}

// AgentExec 记录优先 Agent 执行。
func (f *fakeExecutor) AgentExec(agent, cmd string, _ time.Duration) (string, int, error) {
	f.calls = append(f.calls, "agent:"+agent+":"+cmd)
	return f.run("agent", agent, cmd)
}

// HasEnabledSSHEndpoint 返回测试指定开关。
func (f *fakeExecutor) HasEnabledSSHEndpoint(string) bool { return f.ssh }

// RunCommandWithExit 记录 SSH 回退执行。
func (f *fakeExecutor) RunCommandWithExit(agent, cmd string, _ time.Duration) (string, int, error) {
	f.calls = append(f.calls, "ssh:"+agent+":"+cmd)
	return f.run("ssh", agent, cmd)
}

// mockDB 构建无网络的 PostgreSQL SQL mock；测试结束检查全部预期。
func mockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw, PreferSimpleProtocol: true}), &gorm.Config{
		DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mock.ExpectClose()
		if err := raw.Close(); err != nil {
			t.Error(err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
	})
	return db, mock
}

// TestQuoteAndValidation 检查所有参数逐项 POSIX 引用以及边界输入验证。
func TestQuoteAndValidation(t *testing.T) {
	if got := command("kubectl", "--kubeconfig=/a'b", "$(touch /tmp/x)", ""); got != `'kubectl' '--kubeconfig=/a'"'"'b' '$(touch /tmp/x)' ''` {
		t.Fatalf("unexpected quoting: %s", got)
	}
	for _, invalid := range []string{"", "-x", "a;id", "a$(id)", "a\nb", "a..b", "A", "a.-b", strings.Repeat("a", 64)} {
		if err := names(invalid); err == nil {
			t.Errorf("accepted name %q", invalid)
		}
	}
	for _, valid := range []string{"a", "worker-01", "worker.example.com"} {
		if err := names(valid); err != nil {
			t.Errorf("rejected %q: %v", valid, err)
		}
	}
	form := ClusterForm{Name: "集群", AccessAgentID: "agent-a", KubeconfigPath: "/etc/k8s/config's", ContextName: "ctx $(not-executed)"}
	if err := validateForm(form); err != nil {
		t.Fatal(err)
	}
	form.BackupAccessAgentID, form.KubeconfigPath = "agent-b", ""
	if err := validateForm(form); err == nil {
		t.Fatal("backup accepted implicit default kubeconfig")
	}
	form.KubeconfigPath = "/etc/kube\nconfig"
	if err := validateForm(form); err == nil {
		t.Fatal("accepted newline in kubeconfig")
	}
}

// TestJSONParsing 检查 stderr 警告、截断、错误对象及 Pod/Node 字段解析。
func TestJSONParsing(t *testing.T) {
	var raw objectJSON
	nodeJSON := `{"kind":"Node","metadata":{"name":"worker-1","uid":"n1","labels":{"node-role.kubernetes.io/worker":""}},"spec":{"unschedulable":true},"status":{"conditions":[{"type":"Ready","status":"True"}],"addresses":[{"type":"InternalIP","address":"10.0.0.2"}],"nodeInfo":{"kubeletVersion":"v1.32.1","operatingSystem":"linux","architecture":"amd64","systemUUID":"uuid"}}}`
	if err := decodeJSON("Warning: version skew\n"+nodeJSON, &raw); err != nil {
		t.Fatal(err)
	}
	n := nodeView(raw)
	if n.Name != "worker-1" || n.UID != "n1" || n.Ready != "True" || !n.Unschedulable || n.SystemUUID != "uuid" ||
		len(n.InternalIPs) != 1 || len(n.Roles) != 1 || n.Version != "v1.32.1" {
		t.Fatalf("bad node: %+v", n)
	}
	for _, invalid := range []string{"", `error: forbidden {"items":[]}`, nodeJSON + "\nstderr", `{"items":[`, "Warning: no JSON"} {
		if err := decodeJSON(invalid, &raw); err == nil {
			t.Errorf("accepted invalid CombinedOutput %q", invalid)
		}
	}
	podJSON := `{"kind":"Pod","metadata":{"name":"p","namespace":"ns","uid":"p1","creationTimestamp":"2026-01-01T00:00:00Z"},"spec":{"nodeName":"worker-1","containers":[{"name":"app"}],"initContainers":[{"name":"init"}],"ephemeralContainers":[{"name":"debug"}]},"status":{"phase":"Running","containerStatuses":[{"name":"app","ready":false,"restartCount":3,"state":{"waiting":{"reason":"CrashLoopBackOff"}}}],"initContainerStatuses":[{"name":"init","restartCount":2}],"ephemeralContainerStatuses":[{"name":"debug","restartCount":1}]}}`
	if err := decodeJSON(podJSON, &raw); err != nil {
		t.Fatal(err)
	}
	p := podView(raw)
	if p.Restarts != 6 || p.ReadyContainers != 0 || p.TotalContainers != 1 || len(p.Containers) != 3 || p.Reason != "CrashLoopBackOff" {
		t.Fatalf("bad pod: %+v", p)
	}
	f := &fakeExecutor{run: func(_, _, _ string) (string, int, error) { return `{"kind":"Status","status":"Failure"}`, 0, nil }}
	s := New(nil, f)
	if _, err := s.listObjects(context.Background(), &Cluster{IdentityUID: "uid"}, "a", "get", "pods"); err == nil {
		t.Fatal("Status response interpreted as healthy empty list")
	}
}

// TestFallbackDistinctions 只允许只读传输错误 SSH 回退，拒绝认证失败及一切变更重试。
func TestFallbackDistinctions(t *testing.T) {
	for _, tc := range []struct {
		name string
		read bool
		err  error
		code int
		ssh  bool
	}{
		{"offline read", true, io.EOF, -1, true},
		{"timeout read", true, context.DeadlineExceeded, -1, true},
		{"401", true, errors.New("HTTP 401 unauthorized"), -1, false},
		{"403 offline", true, errors.New("HTTP 403 control channel unavailable"), -1, false},
		{"TLS", true, errors.New("x509 certificate error"), -1, false},
		{"command forbidden", true, nil, 1, false},
		{"unknown transport", true, errors.New("unexpected bridge error"), -1, false},
		{"mutation timeout", false, context.DeadlineExceeded, -1, false},
		{"mutation offline", false, io.EOF, -1, false},
		{"mutation nonzero", false, nil, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeExecutor{ssh: true}
			f.run = func(source, _, _ string) (string, int, error) {
				if source == "ssh" {
					return "ok", 0, nil
				}
				return "forbidden", tc.code, tc.err
			}
			s := New(nil, f)
			_, source, err := s.exec(context.Background(), "a", []string{"kubectl", "get", "nodes"}, tc.read, readTimeout)
			if (source == "ssh") != tc.ssh || len(f.calls) != 1+boolInt(tc.ssh) || !strings.HasPrefix(f.calls[0], "agent:") {
				t.Fatalf("wrong routing: %s %v", source, f.calls)
			}
			if !tc.read && !errors.Is(err, ErrUncertain) {
				t.Fatalf("mutation ambiguity lost: %v", err)
			}
		})
	}
}

// boolInt 将布尔值转为测试期望调用数。
func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// TestSSHIdentityPin 确认错误 SSH 集群在执行实际读取之前被拒绝。
func TestSSHIdentityPin(t *testing.T) {
	f := &fakeExecutor{ssh: true, run: func(source, _, cmd string) (string, int, error) {
		if source == "agent" {
			return "", -1, io.EOF
		}
		if !strings.Contains(cmd, "'kube-system'") {
			t.Fatal("payload reached wrong SSH cluster")
		}
		return `{"metadata":{"uid":"wrong-cluster"}}`, 0, nil
	}}
	s := New(nil, f)
	c := &Cluster{IdentityUID: "expected", KubeconfigPath: "/etc/config", ContextName: "prod"}
	if _, _, err := s.clusterExec(context.Background(), c, "a", kubectl(c, "get", "pods"), true, readTimeout); err == nil {
		t.Fatal("wrong cluster not rejected")
	}
	if len(f.calls) != 2 {
		t.Fatalf("unexpected executions: %v", f.calls)
	}
}

// TestMixedSnapshotSource 检查快照中途降级后不会仍显示仅 Agent 来源。
func TestMixedSnapshotSource(t *testing.T) {
	f := &fakeExecutor{ssh: true, run: func(source, _, cmd string) (string, int, error) {
		if source == "agent" {
			return "", -1, io.EOF
		}
		if strings.Contains(cmd, "'kube-system'") {
			return `{"metadata":{"uid":"expected"}}`, 0, nil
		}
		return `{"kind":"NodeList","items":[]}`, 0, nil
	}}
	s := New(nil, f)
	c := &Cluster{IdentityUID: "expected", source: "agent"}
	if _, _, err := s.clusterExec(context.Background(), c, "a", kubectl(c, "get", "nodes"), true, readTimeout); err != nil {
		t.Fatal(err)
	}
	if c.source != "mixed" {
		t.Fatalf("mixed transport reported as %q", c.source)
	}
}

// TestBackupIdentity 确认主备 UID 必须相同，认证失败不触发备机，变更不使用备机。
func TestBackupIdentity(t *testing.T) {
	for _, tc := range []struct {
		name     string
		primary  error
		backupID string
		read     bool
		wantErr  bool
		calls    int
	}{
		{"matching backup", io.EOF, "expected", true, false, 2},
		{"wrong backup", io.EOF, "wrong", true, true, 2},
		{"auth failure", errors.New("HTTP 403 forbidden"), "expected", true, true, 1},
		{"no mutation fallback", io.EOF, "expected", false, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeExecutor{run: func(_, agent, _ string) (string, int, error) {
				if agent == "primary" {
					return "", -1, tc.primary
				}
				return fmt.Sprintf(`{"metadata":{"uid":%q}}`, tc.backupID), 0, nil
			}}
			s := New(nil, f)
			c := &Cluster{AccessAgentID: "primary", BackupAccessAgentID: "backup", IdentityUID: "expected"}
			_, _, err := s.access(context.Background(), c, tc.read)
			if (err != nil) != tc.wantErr || len(f.calls) != tc.calls {
				t.Fatalf("err=%v calls=%v", err, f.calls)
			}
		})
	}
}

// TestJoinParsingAndRedaction 检查受控 join 参数构造和错误/输出脱敏。
func TestJoinParsingAndRedaction(t *testing.T) {
	token := "abcdef.0123456789abcdef"
	base := "kubeadm join api.example.com:6443 --token " + token + " --discovery-token-ca-cert-hash sha256:" + strings.Repeat("a", 64)
	args, err := parseJoin(base)
	if err != nil || len(args) != 7 {
		t.Fatalf("valid join rejected: %v %v", args, err)
	}
	for _, invalid := range []string{base + " --control-plane", base + "; id", strings.Replace(base, "api.example.com", "$(id)", 1),
		strings.Replace(base, ":6443", ":0", 1), strings.Replace(base, token, "bad", 1), strings.Replace(base, "sha256:", "sha1:", 1)} {
		if _, err := parseJoin(invalid); err == nil {
			t.Errorf("accepted unsafe join: %q", invalid)
		}
	}
	out := redact(base + " --certificate-key secret-value --token=alternate-secret")
	if strings.Contains(out, token) || strings.Contains(out, "secret-value") || strings.Contains(out, "alternate-secret") {
		t.Fatalf("secret leak: %s", out)
	}
	if len(redact(strings.Repeat("x", 100000))) > 17000 {
		t.Fatal("task output not bounded")
	}
}

// TestStrongWorkerMatch 检查重名/重复 UUID/控制面/Node UID 变化不授权 reset。
func TestStrongWorkerMatch(t *testing.T) {
	node := Node{Name: "worker", UID: "node-uid", SystemUUID: "aabb", Roles: []string{"worker"}}
	if _, err := matchWorker([]Node{node}, "worker", "AABB", "node-uid"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		nodes []Node
		name  string
		uid   string
	}{
		{nil, "worker", ""},
		{[]Node{node, node}, "worker", ""},
		{[]Node{node}, "other", ""},
		{[]Node{node}, "worker", "recreated"},
		{[]Node{{Name: "worker", UID: "node-uid", SystemUUID: "aabb", Roles: []string{"control-plane"}}}, "worker", ""},
	} {
		if _, err := matchWorker(tc.nodes, tc.name, "aabb", tc.uid); err == nil {
			t.Errorf("unsafe match accepted: %+v", tc)
		}
	}
	if strings.Contains(command(drainArgs("worker", false)...), "delete-emptydir-data") ||
		!strings.Contains(command(drainArgs("worker", true)...), "'--delete-emptydir-data'") {
		t.Fatal("drain emptyDir opt-in broken")
	}
}

// TestLogsBounded 检查日志 namespace/container/previous/tail/limit-bytes 参数。
func TestLogsBounded(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectQuery(`SELECT \* FROM "k8s_clusters"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id", "identity_uid", "kubeconfig_path", "context_name"}).
			AddRow(1, "access", "cluster-uid", "/etc/config's", "production"))
	f := &fakeExecutor{run: func(_, _, cmd string) (string, int, error) {
		if strings.Contains(cmd, "'kube-system'") {
			return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
		}
		for _, required := range []string{"'--tail=2000'", "'--limit-bytes=", "'--previous=true'", "'--container' 'sidecar'", "'--namespace' 'ns'", "'--kubeconfig=/etc/config'\"'\"'s'"} {
			if !strings.Contains(cmd, required) {
				t.Errorf("missing %s in %s", required, cmd)
			}
		}
		return strings.Repeat("x", maxLogBytes+10), 0, nil
	}}
	s := New(db, f)
	out, err := s.Logs(context.Background(), 1, "ns", "pod", "sidecar", 3000, true)
	if err != nil || len(out) != maxLogBytes {
		t.Fatalf("logs len=%d err=%v", len(out), err)
	}
}

// TestOperationUniqueLocks 检查数据库层集群/目标唯一约束，不依赖进程内互斥。
func TestOperationUniqueLocks(t *testing.T) {
	parsed, err := schema.Parse(&Operation{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, index := range parsed.ParseIndexes() {
		if index.Class == "UNIQUE" && len(index.Fields) == 1 {
			found[index.Fields[0].DBName] = true
		}
	}
	if !found["active_cluster"] || !found["active_target"] {
		t.Fatalf("DB uniqueness missing: %v", found)
	}
}

// TestUnknownKeepsLocks 检查未知终态保留锁，明确成功才清理 active 字段。
func TestUnknownKeepsLocks(t *testing.T) {
	for _, status := range []string{"unknown", "succeeded", "failed"} {
		t.Run(status, func(t *testing.T) {
			db, mock := mockDB(t)
			s := New(db, nil)
			s.owner = "owner"
			op := Operation{ID: 7, Output: "join: [REDACTED]\n"}
			args := []driver.Value{}
			sql := `UPDATE "k8s_ops" SET "error"=\$1,"output"=\$2,"status"=\$3,"updated_at"=\$4 WHERE`
			if status != "unknown" {
				sql = `UPDATE "k8s_ops" SET "active_cluster"=\$1,"active_target"=\$2,"error"=\$3,"output"=\$4,"status"=\$5,"updated_at"=\$6 WHERE`
				args = append(args, nil, nil)
			}
			args = append(args, "", op.Output, status, sqlmock.AnyArg(), uint(7), "owner", "pending", "running")
			mock.ExpectExec(sql).WithArgs(args...).WillReturnResult(sqlmock.NewResult(0, 1))
			if err := s.finish(&op, status, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestRestartExpiration 保留原步骤和唯一锁，只把过期活动任务转换为 unknown。
func TestRestartExpiration(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectExec(`UPDATE "k8s_ops" SET "error"=\$1,"status"=\$2,"updated_at"=\$3 WHERE`).
		WithArgs("执行被中断或结果未知；请显式核对，不可自动重试", "unknown", sqlmock.AnyArg(), "pending", "running", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := New(db, nil).expire(db); err != nil {
		t.Fatal(err)
	}
}

// TestStartIdempotent 活动相同任务返回原任务，冲突请求拒绝且不启动 worker。
func TestStartIdempotent(t *testing.T) {
	for _, same := range []bool{true, false} {
		t.Run(fmt.Sprint(same), func(t *testing.T) {
			db, mock := mockDB(t)
			mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "hostname", "os"}).AddRow("target", "worker", "linux"))
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT \* FROM "k8s_clusters".*FOR UPDATE`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id"}).AddRow(1, "access"))
			target := "target"
			if !same {
				target = "other"
			}
			mock.ExpectQuery(`SELECT \* FROM "k8s_ops"`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "kind", "target_agent_id", "status", "step"}).
					AddRow(9, 1, "join", target, "unknown", "join"))
			if same {
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			s := New(db, nil)
			op, err := s.StartJoin(context.Background(), 1, "target", Actor{ID: 10})
			if same && (err != nil || op.ID != 9 || op.Status != "unknown") {
				t.Fatalf("not idempotent: %+v %v", op, err)
			}
			if !same && apperr.KindOf(err) != apperr.KindConflict {
				t.Fatalf("conflict not rejected: %v", err)
			}
		})
	}
}

// TestKubectlTaskIdempotent 相同 drain 请求返回活动任务；不同选项或并发变更被拒绝且不启动 worker。
func TestKubectlTaskIdempotent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action string
		node   string
		empty  bool
		same   bool
	}{
		{"same drain", "drain", "worker", false, true},
		{"other emptyDir option", "drain", "worker", true, false},
		{"other node", "drain", "other", false, false},
		{"uncordon during drain", "uncordon", "worker", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := mockDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT \* FROM "k8s_clusters".*FOR UPDATE`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id"}).AddRow(1, "access"))
			mock.ExpectQuery(`SELECT \* FROM "k8s_ops"`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "kind", "target_agent_id", "node_name", "delete_empty_dir_data", "params_json", "status"}).
					AddRow(9, 1, "drain", "", "worker", false, "", "running"))
			if tc.same {
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			f := &fakeExecutor{run: func(string, string, string) (string, int, error) {
				t.Error("worker must not run for an existing task")
				return "", -1, nil
			}}
			s := New(db, f)
			defer s.cancel()
			op, err := s.NodeAction(context.Background(), 1, tc.node, tc.action, testActor, tc.empty)
			if tc.same && (err != nil || op.ID != 9 || op.Status != "running") {
				t.Fatalf("not idempotent: %+v %v", op, err)
			}
			if !tc.same && apperr.KindOf(err) != apperr.KindConflict {
				t.Fatalf("conflict not rejected: %v", err)
			}
			if len(f.calls) != 0 {
				t.Fatalf("remote command executed: %v", f.calls)
			}
		})
	}
}

// TestCheckpointFailureStopsWorker 保证无法持久化检查点时不执行任何远端命令。
func TestCheckpointFailureStopsWorker(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectExec(`UPDATE "k8s_ops"`).WillReturnError(errors.New("disk unavailable"))
	mock.ExpectExec(`UPDATE "k8s_ops" SET "active_cluster"`).WillReturnResult(sqlmock.NewResult(0, 1))
	f := &fakeExecutor{run: func(_, _, _ string) (string, int, error) {
		t.Fatal("remote command executed without durable checkpoint")
		return "", 0, nil
	}}
	s := New(db, f)
	s.wg.Add(1)
	s.worker(Cluster{ID: 1}, Operation{ID: 1, Kind: "join"})
	if len(f.calls) != 0 {
		t.Fatal("unexpected remote mutation")
	}
}

// stepValue 同时断言 SQL 中的步骤并记录远端变更之前的最后持久检查点。
type stepValue struct {
	want string
	last *string
}

// Match 匹配持久化步骤参数。
func (v stepValue) Match(value driver.Value) bool {
	if value != v.want {
		return false
	}
	*v.last = v.want
	return true
}

// noSecretValue 断言数据库错误和输出没有 token。
type noSecretValue struct{ secret string }

// Match 检查字符串已经脱敏。
func (v noSecretValue) Match(value driver.Value) bool {
	text, ok := value.(string)
	return ok && !strings.Contains(text, v.secret)
}

// expectStep 为 worker 检查点安排一次无网络 SQL 写入，并检查步骤先于远端变更。
func expectStep(mock sqlmock.Sqlmock, step string, last *string) {
	mock.ExpectExec(`UPDATE "k8s_ops" SET "lease_until"`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "running",
			stepValue{step, last}, sqlmock.AnyArg(), sqlmock.AnyArg(), uint(7), "owner", "pending", "running").
		WillReturnResult(sqlmock.NewResult(0, 1))
}

// expectTarget 为目标 Linux 资产预检安排只读查询。
func expectTarget(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "hostname", "os"}).AddRow("target", "worker", "linux"))
}

// TestJoinWorkerCheckpoints 使用纯 fake 执行完整 join 和丢失响应路径，不重放、不泄漏 token。
func TestJoinWorkerCheckpoints(t *testing.T) {
	const targetUUID = "123e4567-e89b-12d3-a456-426614174000"
	const token = "abcdef.0123456789abcdef"
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprint(timeout), func(t *testing.T) {
			db, mock := mockDB(t)
			last := ""
			expectStep(mock, "preflight", &last)
			expectTarget(mock)
			expectStep(mock, "preflight_done", &last)
			expectStep(mock, "token_create", &last)
			expectStep(mock, "token_create_done", &last)
			expectTarget(mock)
			expectStep(mock, "join", &last)
			if timeout {
				mock.ExpectExec(`UPDATE "k8s_ops" SET "error"`).
					WithArgs(noSecretValue{token}, noSecretValue{token}, "unknown", sqlmock.AnyArg(), uint(7), "owner", "pending", "running").
					WillReturnResult(sqlmock.NewResult(0, 1))
			} else {
				expectStep(mock, "join_done", &last)
				expectStep(mock, "wait_ready", &last)
				expectStep(mock, "ready", &last)
				mock.ExpectExec(`UPDATE "k8s_ops" SET "active_cluster"`).
					WithArgs(nil, nil, "", noSecretValue{token}, "succeeded", sqlmock.AnyArg(), uint(7), "owner", "pending", "running").
					WillReturnResult(sqlmock.NewResult(0, 1))
			}
			joined := false
			joinCalls := 0
			f := &fakeExecutor{ssh: true}
			f.run = func(source, agent, cmd string) (string, int, error) {
				if source != "agent" {
					t.Fatal("worker unexpectedly retried over SSH")
				}
				switch {
				case strings.Contains(cmd, "'kube-system'"):
					return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
				case strings.Contains(cmd, "'cat'"):
					return targetUUID, 0, nil
				case strings.Contains(cmd, "'hostname'"):
					return "worker\n", 0, nil
				case strings.Contains(cmd, "'nodes'"):
					if joined {
						return fmt.Sprintf(`{"kind":"NodeList","items":[{"kind":"Node","metadata":{"name":"worker","uid":"node-uid"},"status":{"nodeInfo":{"systemUUID":%q},"conditions":[{"type":"Ready","status":"True"}]}}]}`, targetUUID), 0, nil
					}
					return `{"kind":"NodeList","items":[]}`, 0, nil
				case strings.Contains(cmd, "'kubeadm' 'token'"):
					if last != "token_create" || agent != "access" {
						t.Fatalf("token before checkpoint or wrong host: %s %s", last, agent)
					}
					return "kubeadm join 10.0.0.1:6443 --token " + token + " --discovery-token-ca-cert-hash sha256:" + strings.Repeat("a", 64), 0, nil
				case strings.Contains(cmd, "'kubeadm' 'join'"):
					if last != "join" || agent != "target" {
						t.Fatalf("join before checkpoint or wrong host: %s %s", last, agent)
					}
					joinCalls++
					if timeout {
						return "", -1, fmt.Errorf("lost response containing %s", token)
					}
					joined = true
					return "joined", 0, nil
				case strings.Contains(cmd, "'sh' '-c'"):
					return "", 0, nil
				default:
					t.Fatalf("unexpected command: %s", cmd)
					return "", -1, nil
				}
			}
			s := New(db, f)
			s.owner = "owner"
			s.wg.Add(1)
			s.worker(Cluster{ID: 1, AccessAgentID: "access", IdentityUID: "cluster-uid", KubeconfigPath: "/etc/admin.conf"},
				Operation{ID: 7, ClusterID: 1, Kind: "join", TargetAgentID: "target"})
			if joinCalls != 1 {
				t.Fatalf("join repeated or skipped: %d", joinCalls)
			}
		})
	}
}

// TestRemoveWorkerCheckpoints 覆盖 drain/delete/reset 顺序、删除不确定时禁止 reset 和完整移除。
func TestRemoveWorkerCheckpoints(t *testing.T) {
	const targetUUID = "123e4567-e89b-12d3-a456-426614174000"
	const accessUUID = "123e4567-e89b-12d3-a456-426614174001"
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprint(timeout), func(t *testing.T) {
			db, mock := mockDB(t)
			last := ""
			expectStep(mock, "preflight", &last)
			expectTarget(mock)
			expectStep(mock, "preflight_done", &last)
			expectStep(mock, "drain", &last)
			expectStep(mock, "drain_done", &last)
			expectTarget(mock)
			expectStep(mock, "stop_kubelet", &last)
			expectStep(mock, "stop_kubelet_done", &last)
			expectStep(mock, "delete_node", &last)
			if timeout {
				mock.ExpectExec(`UPDATE "k8s_ops" SET "error"`).
					WillReturnResult(sqlmock.NewResult(0, 1))
			} else {
				expectStep(mock, "delete_node_done", &last)
				expectTarget(mock)
				expectStep(mock, "reset", &last)
				expectStep(mock, "reset_done", &last)
				mock.ExpectExec(`UPDATE "k8s_ops" SET "active_cluster"`).
					WillReturnResult(sqlmock.NewResult(0, 1))
			}
			stopped, deleted, reset := false, false, false
			f := &fakeExecutor{ssh: true}
			f.run = func(source, agent, cmd string) (string, int, error) {
				if source != "agent" {
					t.Fatal("remove unexpectedly retried over SSH")
				}
				switch {
				case strings.Contains(cmd, "'kube-system'"):
					return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
				case strings.Contains(cmd, "'cat'"):
					if agent == "access" {
						return accessUUID, 0, nil
					}
					return targetUUID, 0, nil
				case strings.Contains(cmd, "'get' 'nodes'"):
					if deleted {
						return `{"kind":"NodeList","items":[]}`, 0, nil
					}
					return fmt.Sprintf(`{"kind":"NodeList","items":[{"kind":"Node","metadata":{"name":"worker","uid":"node-uid"},"status":{"nodeInfo":{"systemUUID":%q}}}]}`, targetUUID), 0, nil
				case strings.Contains(cmd, "'drain'"):
					if agent != "access" || last != "drain" || strings.Contains(cmd, "delete-emptydir-data") || strings.Contains(cmd, "--force") {
						t.Fatalf("unsafe drain: %s, step %s", cmd, last)
					}
					return "drained", 0, nil
				case cmd == command("systemctl", "stop", "kubelet.service"):
					if agent != "target" || last != "stop_kubelet" {
						t.Fatalf("stop without target identity checkpoint: %s %s", agent, last)
					}
					stopped = true
					return "", 0, nil
				case strings.Contains(cmd, "'systemctl' 'show'"):
					if !stopped || agent != "target" {
						t.Fatal("kubelet status checked before stop")
					}
					return "inactive\n", 0, nil
				case strings.Contains(cmd, "'delete' 'node'"):
					if agent != "access" || last != "delete_node" || !stopped {
						t.Fatalf("delete without checkpoint: %s", last)
					}
					if timeout {
						return "", -1, io.EOF
					}
					deleted = true
					return "deleted", 0, nil
				case strings.Contains(cmd, "'kubeadm' 'reset' '-f'"):
					if agent != "target" || !deleted || last != "reset" || reset {
						t.Fatalf("unsafe reset: agent=%s deleted=%v last=%s", agent, deleted, last)
					}
					reset = true
					return "reset", 0, nil
				case strings.Contains(cmd, "'sh' '-c'"):
					return "", 0, nil
				default:
					t.Fatalf("unexpected command: %s", cmd)
					return "", -1, nil
				}
			}
			s := New(db, f)
			s.owner = "owner"
			s.wg.Add(1)
			s.worker(Cluster{ID: 1, AccessAgentID: "access", IdentityUID: "cluster-uid"},
				Operation{ID: 7, ClusterID: 1, Kind: "remove", NodeName: "worker", TargetAgentID: "target"})
			if reset == timeout {
				t.Fatalf("reset=%v after delete timeout=%v", reset, timeout)
			}
		})
	}
}

// cancelExecutor 验证生命周期取消确实传入新版远程执行契约。
type cancelExecutor struct {
	fakeExecutor
	started chan struct{}
}

// AgentExecContext 阻塞到服务取消，模拟正在执行但响应未知的变更。
func (f *cancelExecutor) AgentExecContext(ctx context.Context, _, _ string, _ time.Duration) (string, int, error) {
	close(f.started)
	<-ctx.Done()
	return "", -1, ctx.Err()
}

// RunCommandWithExitContext 禁止本测试变更路径进入 SSH。
func (f *cancelExecutor) RunCommandWithExitContext(context.Context, string, string, time.Duration) (string, int, error) {
	return "", -1, errors.New("mutation must never reach SSH")
}

// TestCloseCancelsExecution 检查 Close 取消正在执行的调用、等待退出并保留未知语义。
func TestCloseCancelsExecution(t *testing.T) {
	f := &cancelExecutor{started: make(chan struct{})}
	s := New(nil, f)
	t.Cleanup(s.cancel)
	result := make(chan error, 1)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		_, _, err := s.exec(s.ctx, "target", []string{"kubeadm", "reset", "-f"}, false, longTimeout)
		result <- err
	}()
	select {
	case <-f.started:
	case <-time.After(time.Second):
		t.Fatal("context executor not called")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrUncertain) {
		t.Fatalf("cancelled mutation did not remain uncertain: %v", err)
	}
}

// TestAcknowledgeRequiresExpiredLease 检查管理员核对不会解锁可能仍运行的变更。
func TestAcknowledgeRequiresExpiredLease(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectExec(`UPDATE "k8s_ops" SET "error"`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT \* FROM "k8s_ops"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "cluster_id", "status", "lease_until"}).
			AddRow(7, 1, "unknown", time.Now().UTC().Add(time.Minute)))
	s := New(db, nil)
	if _, err := s.AcknowledgeOperation(context.Background(), 1, 7, 10, "已核对"); apperr.KindOf(err) != apperr.KindConflict {
		t.Fatalf("active lease was unlocked: %v", err)
	}
}
