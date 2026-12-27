package k8s

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/company/monitor-webserver/internal/apperr"
)

// decodeWindowsCommand 只解码待测脚本，不执行 kubectl 或访问真实集群。
func decodeWindowsCommand(t *testing.T, cmd string) string {
	t.Helper()
	const prefix = "powershell.exe -NoLogo -NoProfile -NonInteractive -EncodedCommand "
	if !strings.HasPrefix(cmd, prefix) {
		t.Fatalf("not an encoded PowerShell command: %s", cmd)
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(cmd, prefix))
	if err != nil || len(data)%2 != 0 {
		t.Fatalf("invalid UTF-16LE payload: %v", err)
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[i*2:])
	}
	return string(utf16.Decode(units))
}

// TestWindowsArguments 检查 Windows 原生 argv 转义及跨平台绝对路径识别。
func TestWindowsArguments(t *testing.T) {
	for _, tt := range []struct{ value, want string }{
		{"", `""`}, {"a b", `"a b"`}, {`a"b`, `"a\"b"`},
		{`C:\test\`, `"C:\test\\"`}, {`a\"b`, `"a\\\"b"`},
		{`%PATH% & '中文'`, `"%PATH% & '中文'"`},
	} {
		if got := windowsArgument(tt.value); got != tt.want {
			t.Fatalf("argument %q: got %q want %q", tt.value, got, tt.want)
		}
	}
	for _, path := range []string{`C:\Users\开发\.kube\config`, "D:/dir/config", `\\host\share\config`} {
		if !windowsAbsolutePath(path) || validateAccessPath(path, "windows") != nil {
			t.Fatalf("Windows absolute path rejected: %q", path)
		}
	}
	for _, path := range []string{`C:relative`, `\rooted`, "/home/user/.kube/config", `%USERPROFILE%\.kube\config`} {
		if validateAccessPath(path, "windows") == nil {
			t.Fatalf("non-absolute Windows path accepted: %q", path)
		}
	}
	if validateAccessPath(`C:\Users\me\.kube\config`, "linux") == nil ||
		validateAccessPath("/etc/kubernetes/config", "linux") != nil {
		t.Fatal("Linux path behavior changed")
	}
}

// TestWindowsExecRouting 检查 Windows 命令通过既有 Agent 通道，动态值不暴露给 cmd 展开。
func TestWindowsExecRouting(t *testing.T) {
	c := &Cluster{KubeconfigPath: `C:\Users\开发 100%\O'Brien\.kube\config`, ContextName: `docker-desktop & $() "test"`}
	f := &fakeExecutor{os: "windows", ssh: true, run: func(source, agent, cmd string) (string, int, error) {
		if source != "agent" || agent != "desktop" || strings.Contains(cmd, c.KubeconfigPath) {
			t.Fatalf("wrong route or raw Windows command arguments: %s", cmd)
		}
		script := decodeWindowsCommand(t, cmd)
		for _, required := range []string{"UseShellExecute=$false", "ReadToEndAsync", "UTF8Encoding", "exit $code",
			powershellLiteral(strings.Join([]string{windowsArgument("--request-timeout=20s"),
				windowsArgument("--kubeconfig=" + c.KubeconfigPath), windowsArgument("--context=" + c.ContextName),
				windowsArgument("get"), windowsArgument("nodes"), windowsArgument("-o"), windowsArgument("json")}, " "))} {
			if !strings.Contains(script, required) {
				t.Fatalf("missing encoded script fragment: %s", required)
			}
		}
		return `{"kind":"NodeList","items":[]}`, 0, nil
	}}
	s := New(nil, f)
	defer s.cancel()
	if _, source, err := s.exec(context.Background(), "desktop", kubectl(c, "get", "nodes", "-o", "json"), true, readTimeout); err != nil || source != "agent" {
		t.Fatalf("Windows read: source=%s err=%v", source, err)
	}
	f.run = func(_, _, cmd string) (string, int, error) {
		if !strings.Contains(decodeWindowsCommand(t, cmd), `"cordon" "worker"`) {
			t.Fatal("Windows kubectl mutation was not encoded")
		}
		return "", 0, nil
	}
	if _, _, err := s.exec(context.Background(), "desktop", kubectl(c, "cordon", "worker"), false, readTimeout); err != nil {
		t.Fatal(err)
	}
}

// TestWindowsExecFailures 不把 Windows 命令错误改走 Linux SSH，也不允许 Linux 节点剧本。
func TestWindowsExecFailures(t *testing.T) {
	f := &fakeExecutor{os: "windows", ssh: true, run: func(_, _, _ string) (string, int, error) { return "", -1, io.EOF }}
	s := New(nil, f)
	defer s.cancel()
	for _, read := range []bool{true, false} {
		f.calls = nil
		_, _, err := s.exec(context.Background(), "desktop", []string{"kubectl", "version", "-o", "json"}, read, readTimeout)
		if err == nil || len(f.calls) != 1 || errors.Is(err, ErrUncertain) == read {
			t.Fatalf("read=%v calls=%v err=%v", read, f.calls, err)
		}
	}
	f.calls = nil
	if _, _, err := s.exec(context.Background(), "desktop", []string{"kubeadm", "reset", "-f"}, false, readTimeout); apperr.KindOf(err) != apperr.KindInvalid || len(f.calls) != 0 {
		t.Fatalf("Linux command dispatched to Windows: %v", err)
	}
	if _, _, err := s.exec(context.Background(), "desktop", []string{"kubectl", strings.Repeat("x", 4000)}, true, readTimeout); apperr.KindOf(err) != apperr.KindInvalid || len(f.calls) != 0 {
		t.Fatalf("oversized Windows command dispatched: %v", err)
	}
}

// TestSaveWindowsAccess 验证 Windows 登记可以持久化且没有增加操作系统数据库字段。
func TestSaveWindowsAccess(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "os"}).AddRow("desktop", "Windows"))
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "k8s_clusters"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(3))
	mock.ExpectCommit()
	s := New(db, nil)
	defer s.cancel()
	c, err := s.Save(context.Background(), 0, ClusterForm{Name: "Docker Desktop", AccessAgentID: "desktop",
		KubeconfigPath: `C:\Users\开发\.kube\config`, ContextName: "docker-desktop"})
	if err != nil || c.AccessOS != "windows" || c.ID != 3 {
		t.Fatalf("Windows registration: cluster=%+v err=%v", c, err)
	}
}

// TestListAccessPlatforms 为旧 Linux 登记和新 Windows 登记返回仅展示的系统信息。
func TestListAccessPlatforms(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectQuery(`SELECT \* FROM "k8s_clusters"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id"}).AddRow(1, "linux").AddRow(2, "desktop"))
	mock.ExpectQuery(`SELECT id, os FROM "agents"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "os"}).AddRow("linux", "linux").AddRow("desktop", "windows"))
	s := New(db, nil)
	defer s.cancel()
	clusters, err := s.List(context.Background())
	if err != nil || len(clusters) != 2 || clusters[0].AccessOS != "linux" || clusters[1].AccessOS != "windows" {
		t.Fatalf("cluster platforms=%+v err=%v", clusters, err)
	}
}

// TestWindowsAccessRejectsKubeadmTasks 在任何目标变更或任务入库前拒绝不支持的跨平台剧本。
func TestWindowsAccessRejectsKubeadmTasks(t *testing.T) {
	for _, kind := range []string{"join", "remove"} {
		t.Run(kind, func(t *testing.T) {
			db, mock := mockDB(t)
			mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "os"}).AddRow("worker", "linux"))
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT \* FROM "k8s_clusters".*FOR UPDATE`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id"}).AddRow(1, "desktop"))
			mock.ExpectQuery(`SELECT \* FROM "k8s_ops"`).
				WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectRollback()
			f := &fakeExecutor{os: "windows"}
			s := New(db, f)
			defer s.cancel()
			_, err := s.start(context.Background(), 1, taskInput{kind: kind, nodeName: "worker", targetAgentID: "worker", actor: Actor{ID: 1}})
			if apperr.KindOf(err) != apperr.KindInvalid || len(f.calls) != 0 {
				t.Fatalf("unsupported kubeadm task started: %v", err)
			}
		})
	}
}

// TestNodeMatchRespectsOperatingSystem 防止 Docker Desktop 的 Linux VM 被 IP/名称误配成 Windows 物理机。
func TestNodeMatchRespectsOperatingSystem(t *testing.T) {
	for _, osType := range []string{"windows", "linux"} {
		t.Run(osType, func(t *testing.T) {
			db, mock := mockDB(t)
			mock.ExpectQuery(`SELECT \* FROM "k8s_clusters"`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id", "identity_uid"}).AddRow(1, "desktop", "uid"))
			mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "hostname", "current_ip", "os"}).
					AddRow("physical", "docker-desktop", "10.0.0.2", osType))
			f := &fakeExecutor{run: func(_, _, cmd string) (string, int, error) {
				if strings.Contains(cmd, "'kube-system'") {
					return `{"metadata":{"uid":"uid"}}`, 0, nil
				}
				return `{"kind":"NodeList","items":[{"kind":"Node","metadata":{"name":"docker-desktop","uid":"node"},"status":{"nodeInfo":{"operatingSystem":"linux"},"addresses":[{"type":"InternalIP","address":"10.0.0.2"}]}}]}`, 0, nil
			}}
			s := New(db, f)
			defer s.cancel()
			nodes, err := s.Nodes(context.Background(), 1)
			if err != nil || len(nodes) != 1 {
				t.Fatalf("nodes=%+v err=%v", nodes, err)
			}
			if (nodes[0].AgentID != "") != (osType == "linux") {
				t.Fatalf("cross-OS node association: %+v", nodes[0])
			}
		})
	}
}

// TestWindowsWorkerStillRejected Windows 接入放开后，不能将 Windows 主机交给 Linux reset 剧本。
func TestWindowsWorkerStillRejected(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "os"}).AddRow("desktop", "windows"))
	s := New(db, nil)
	defer s.cancel()
	if _, err := s.StartJoin(context.Background(), 1, "desktop", Actor{ID: 1}); apperr.KindOf(err) != apperr.KindInvalid {
		t.Fatalf("Windows worker accepted for kubeadm: %v", err)
	}
}

// TestAccessPathMatchesPlatform 确认 Windows 路径不会误用于 Linux，反之亦然。
func TestAccessPathMatchesPlatform(t *testing.T) {
	for _, tt := range []struct{ os, path string }{
		{"linux", `C:\Users\me\.kube\config`}, {"windows", "/etc/kubernetes/config"},
	} {
		t.Run(tt.os, func(t *testing.T) {
			db, mock := mockDB(t)
			mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "os"}).AddRow("access", tt.os))
			s := New(db, nil)
			defer s.cancel()
			if _, err := s.Save(context.Background(), 0, ClusterForm{Name: "test", AccessAgentID: "access", KubeconfigPath: tt.path}); apperr.KindOf(err) != apperr.KindInvalid {
				t.Fatalf("mismatched platform path accepted: %v", err)
			}
		})
	}
}

// TestMixedAccessPlatformsRejected 单个共用 kubeconfig 路径不能静默用于 Windows/Linux 混合主备。
func TestMixedAccessPlatformsRejected(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "os"}).AddRow("desktop", "windows"))
	mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "os"}).AddRow("backup", "linux"))
	s := New(db, nil)
	defer s.cancel()
	_, err := s.Save(context.Background(), 0, ClusterForm{Name: "test", AccessAgentID: "desktop",
		BackupAccessAgentID: "backup", KubeconfigPath: `C:\Users\me\.kube\config`})
	if apperr.KindOf(err) != apperr.KindInvalid || !strings.Contains(err.Error(), "同一操作系统") {
		t.Fatalf("mixed-platform backup silently accepted: %v", err)
	}
}
