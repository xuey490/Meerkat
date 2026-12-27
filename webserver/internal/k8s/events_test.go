package k8s

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// eventList 生成 kubectl events 列表响应。
func eventList(items ...string) string {
	return `{"kind":"EventList","items":[` + strings.Join(items, ",") + `]}`
}

// TestPodEvents 检查按 involvedObject 过滤、最近发生在前、消息清理，以及固定的 field-selector 参数。
func TestPodEvents(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectQuery(`SELECT \* FROM "k8s_clusters"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id", "identity_uid"}).AddRow(1, "access", "cluster-uid"))
	f := &fakeExecutor{run: func(_, _, cmd string) (string, int, error) {
		if strings.Contains(cmd, "'kube-system'") {
			return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
		}
		if !strings.Contains(cmd, "'get' 'events' '--namespace' 'web' '--field-selector' 'involvedObject.name=api,involvedObject.kind=Pod' '-o' 'json'") {
			t.Errorf("unexpected events command: %s", cmd)
			return "", -1, nil
		}
		return eventList(
			`{"kind":"Event","metadata":{"uid":"e2"},"involvedObject":{"kind":"Pod","name":"api","namespace":"web"},"reason":"Scheduled","message":"assigned","type":"Normal","source":{"component":"default-scheduler"},"count":1,"lastTimestamp":"2026-12-26T10:01:00Z"}`,
			`{"kind":"Event","metadata":{"uid":"e1"},"involvedObject":{"kind":"Pod","name":"api","namespace":"web"},"reason":"BackOff","message":"Back-off restarting failed container\n","type":"Warning","source":{"component":"kubelet"},"count":42,"firstTimestamp":"2026-12-26T10:00:00Z","lastTimestamp":"2026-12-26T10:05:00Z"}`,
			`{"kind":"Event","metadata":{"uid":"e3"},"involvedObject":{"kind":"Pod","name":"other","namespace":"web"},"reason":"X","message":"skipped","type":"Warning","count":1}`,
		), 0, nil
	}}
	s := New(db, f)
	defer s.cancel()
	events, err := s.PodEvents(context.Background(), 1, "web", "api")
	if err != nil || len(events) != 2 || events[0].Reason != "BackOff" || events[1].Reason != "Scheduled" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	if events[0].Count != 42 || events[0].Source != "kubelet" || events[0].LastAt != "2026-12-26T10:05:00Z" ||
		strings.ContainsAny(events[0].Message, "\n") || events[1].FirstAt != "" {
		t.Fatalf("event view fields wrong: %+v", events)
	}
}

// TestWarningEvents 确认只收集 Warning 且带 UID 的事件，单个集群不可读不影响其余集群但会汇总报错。
// 失败信息必须是单行、可行动的原因，不携带 kubectl 的多行原始输出。
func TestWarningEvents(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectQuery(`SELECT \* FROM "k8s_clusters"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "access_agent_id", "identity_uid"}).
			AddRow(1, "prod", "access-a", "uid-a").AddRow(2, "二", "access-b", "uid-b"))
	mock.ExpectQuery(`SELECT id, os FROM "agents"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "os"}).AddRow("access-a", "linux").AddRow("access-b", "linux"))
	f := &fakeExecutor{run: func(_, agent, cmd string) (string, int, error) {
		switch {
		case agent == "access-b":
			return `Error from server (Forbidden): namespaces is forbidden`, 1, nil
		case strings.Contains(cmd, "'kube-system'"):
			return `{"metadata":{"uid":"uid-a"}}`, 0, nil
		case strings.Contains(cmd, "'get' 'events' '--all-namespaces' '--field-selector' 'type=Warning' '-o' 'json'"):
			return eventList(
				`{"kind":"Event","metadata":{"uid":"w1"},"involvedObject":{"kind":"Pod","name":"api","namespace":"web"},"reason":"OOMKilling","message":"Memory cgroup out of memory","type":"Warning","source":{"component":"kubelet"},"count":1,"lastTimestamp":"2026-12-26T10:05:00Z"}`,
				`{"kind":"Event","metadata":{"uid":"n1"},"involvedObject":{"kind":"Pod","name":"api","namespace":"web"},"reason":"Scheduled","type":"Normal"}`,
				`{"kind":"Event","metadata":{},"involvedObject":{"kind":"Pod","name":"api","namespace":"web"},"reason":"BackOff","type":"Warning"}`,
			), 0, nil
		}
		t.Errorf("unexpected command: %s", cmd)
		return "", -1, nil
	}}
	s := New(db, f)
	defer s.cancel()
	events, err := s.WarningEvents(context.Background())
	if err == nil || !strings.Contains(err.Error(), "集群 二") ||
		strings.ContainsAny(err.Error(), "\n") || !strings.Contains(err.Error(), "RBAC") {
		t.Fatalf("failure not summarized to a single actionable line: %v", err)
	}
	if len(events) != 1 || events[0].ClusterID != 1 || events[0].ClusterName != "prod" || events[0].AccessAgentID != "access-a" ||
		events[0].UID != "w1" || events[0].Reason != "OOMKilling" || events[0].Kind != "Pod" ||
		events[0].LastAt != time.Date(2026, 12, 26, 10, 5, 0, 0, time.UTC) {
		t.Fatalf("warning events=%+v", events)
	}
}

// TestReadFailureSummary 检查单行归纳及连接失败优先于 timeout 的顺序（kubectl 错误自带 ?timeout=20s）。
func TestReadFailureSummary(t *testing.T) {
	refused := `couldn't get current server API group list: Get "https://127.0.0.1:51437/api?timeout=20s": dial tcp 127.0.0.1:51437: connectex: No connection could be made because the target machine actively refused it.
Unable to connect to the server`
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errors.New(refused), "无法连接 API Server"},
		{context.DeadlineExceeded, "接入请求超时"},
		{errors.New("Error from server (Forbidden): pods is forbidden"), "RBAC"},
		{errors.New("exec: \"kubectl\": executable file not found"), "缺少 kubectl"},
		{errors.New("panic: runtime error"), "接入通道失败"},
	} {
		if got := readFailureSummary(tc.err); !strings.Contains(got, tc.want) || strings.ContainsAny(got, "\n") {
			t.Errorf("summary(%v)=%q want %q", tc.err, got, tc.want)
		}
	}
}

// TestEventBackoff 检查不可读集群的指数退避：2m→4m→封顶 15m，成功后立即恢复。
func TestEventBackoff(t *testing.T) {
	s := New(nil, nil)
	defer s.cancel()
	now := time.Now()
	if !s.k8sRetryDue(1, now) {
		t.Fatal("fresh cluster must be retried immediately")
	}
	want := []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute}
	for i, delay := range want {
		s.k8sMarkResult(1, true, now)
		if s.k8sRetryDue(1, now) {
			t.Fatalf("round %d: failing cluster retried before backoff", i+1)
		}
		state := s.k8sReadStates[1]
		if !state.retryAfter.Equal(now.Add(delay)) {
			t.Fatalf("round %d: retryAfter=%v want +%v", i+1, state.retryAfter.Sub(now), delay)
		}
		if !s.k8sRetryDue(1, now.Add(delay)) {
			t.Fatalf("round %d: cluster not retried after %v", i+1, delay)
		}
	}
	s.k8sMarkResult(1, false, now)
	if len(s.k8sReadStates) != 0 || !s.k8sRetryDue(1, now) {
		t.Fatal("success must clear backoff immediately")
	}
}

// TestPodViewConditions 检查 Pod 条件被保留，并在容器状态给不出原因时解释 Pending 的原因。
func TestPodViewConditions(t *testing.T) {
	var raw objectJSON
	if err := decodeJSON(`{"kind":"Pod","metadata":{"name":"pending","namespace":"web","uid":"p"},"spec":{"nodeName":"","containers":[{"name":"app"}]},"status":{"phase":"Pending","conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable","message":"0/3 nodes available"},{"type":"Initialized","status":"False","reason":""}]}}`, &raw); err != nil {
		t.Fatal(err)
	}
	pod := podView(raw)
	if len(pod.Conditions) != 2 || pod.Reason != "Unschedulable" {
		t.Fatalf("conditions=%+v reason=%q", pod.Conditions, pod.Reason)
	}
	if err := decodeJSON(`{"kind":"Pod","metadata":{"name":"crash","namespace":"web","uid":"p"},"spec":{"containers":[{"name":"app"}]},"status":{"phase":"Running","conditions":[{"type":"ContainersReady","status":"False","reason":""},{"type":"PodScheduled","status":"False","reason":"Unschedulable"}],"containerStatuses":[{"name":"app","state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}}`, &raw); err != nil {
		t.Fatal(err)
	}
	if pod = podView(raw); pod.Reason != "CrashLoopBackOff" || len(pod.Conditions) != 2 {
		t.Fatalf("container reason must win: %+v", pod)
	}
}
