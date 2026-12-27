package k8s

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/company/monitor-webserver/internal/apperr"
	"github.com/company/monitor-webserver/internal/monitor"
)

// fakeReader 记录时序查询并按主机返回预设数据点，不连接 InfluxDB。
type fakeReader struct {
	mu      sync.Mutex
	queries []monitor.MetricQuery
	fail    map[string]error
	points  map[string][]monitor.MetricPoint
}

// Metrics 返回预设点或预设错误，并记录查询参数。
func (f *fakeReader) Metrics(query monitor.MetricQuery) ([]monitor.MetricPoint, error) {
	f.mu.Lock()
	f.queries = append(f.queries, query)
	f.mu.Unlock()
	if err := f.fail[query.AgentID]; err != nil {
		return nil, err
	}
	return f.points[query.AgentID], nil
}

// expectNodes 安排一次节点读取：集群查询、接入机身份校验、节点清单与主机关联。
func expectNodes(mock sqlmock.Sqlmock, agents ...[]string) {
	mock.ExpectQuery(`SELECT \* FROM "k8s_clusters"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id", "identity_uid"}).AddRow(1, "access", "cluster-uid"))
	rows := sqlmock.NewRows([]string{"id", "hostname", "current_ip", "os"})
	for _, agent := range agents {
		rows.AddRow(agent[0], agent[1], agent[2], "linux")
	}
	mock.ExpectQuery(`SELECT id, hostname, current_ip, os FROM "agents"`).WillReturnRows(rows)
}

// nodeReader 构造返回两个节点的执行器，供节点与监控主机按 InternalIP 关联。
func nodeReader() *fakeExecutor {
	return &fakeExecutor{run: func(_, _, cmd string) (string, int, error) {
		if strings.Contains(cmd, "'kube-system'") {
			return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
		}
		return `{"kind":"NodeList","items":[{"kind":"Node","metadata":{"name":"worker-a","uid":"n1"},"status":{"addresses":[{"type":"InternalIP","address":"10.0.0.2"}]}},{"kind":"Node","metadata":{"name":"worker-b","uid":"n2"},"status":{"addresses":[{"type":"InternalIP","address":"10.0.0.3"}]}}]}`, 0, nil
	}}
}

// podPoint 构造一条容器级数据点。
func podPoint(at time.Time, namespace, pod, container, field string, value float64) monitor.MetricPoint {
	return monitor.MetricPoint{Time: at, Field: field, Value: value, Tags: map[string]any{
		"namespace": namespace, "pod_name": pod, "container_name": container, "node_name": "worker-a",
	}}
}

// samplePoints 返回 node-a 上的容器级数据点：同一序列有新旧两点，另含缺标签与非资源字段。
func samplePoints(older time.Time) map[string][]monitor.MetricPoint {
	newer := older.Add(10 * time.Second)
	return map[string][]monitor.MetricPoint{"node-a": {
		podPoint(older, "web", "api", "app", "cpu_usage_nanocores", 100e6),
		podPoint(newer, "web", "api", "app", "cpu_usage_nanocores", 200e6),
		podPoint(newer, "web", "api", "sidecar", "cpu_usage_nanocores", 50e6),
		podPoint(newer, "web", "api", "app", "memory_working_set_bytes", 120<<20),
		podPoint(newer, "web", "api", "sidecar", "memory_working_set_bytes", 30<<20),
		podPoint(newer, "kube-system", "coredns", "coredns", "cpu_usage_nanocores", 10e6),
		podPoint(newer, "", "orphan", "app", "cpu_usage_nanocores", 999e6),
		podPoint(newer, "web", "api", "app", "memory_page_faults", 5),
	}}
}

// TestPodMetrics 检查按 Pod 累加、只取最新点与 namespace 过滤，且只查询已匹配监控主机的节点。
func TestPodMetrics(t *testing.T) {
	older := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		namespace string
		want      []string
	}{
		{"", []string{"kube-system/coredns", "web/api"}},
		{"web", []string{"web/api"}},
	} {
		t.Run("namespace="+tc.namespace, func(t *testing.T) {
			db, mock := mockDB(t)
			expectNodes(mock, []string{"node-a", "host-a", "10.0.0.2"}, []string{"other", "host-x", "10.0.0.9"})
			reader := &fakeReader{points: samplePoints(older)}
			s := New(db, nodeReader())
			defer s.cancel()
			s.SetMetricsReader(reader)
			snapshot, err := s.PodMetrics(context.Background(), 1, tc.namespace)
			if err != nil || !snapshot.Available || snapshot.Nodes != 1 || !snapshot.CollectedAt.Equal(older.Add(10*time.Second)) {
				t.Fatalf("snapshot=%+v err=%v", snapshot, err)
			}
			if len(reader.queries) != 1 || reader.queries[0].Measurement != podMetricsMeasurement ||
				reader.queries[0].AgentID != "node-a" || reader.queries[0].Start != podMetricsLookback {
				t.Fatalf("unexpected queries: %+v", reader.queries)
			}
			names := []string{}
			var api PodMetrics
			for _, item := range snapshot.List {
				names = append(names, item.Namespace+"/"+item.Name)
				if item.Name == "api" {
					api = item
				}
			}
			if strings.Join(names, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("pods=%v want=%v", names, tc.want)
			}
			if api.CPUMillicores != 250 || api.MemoryBytes != 150<<20 || api.Containers != 2 || api.NodeName != "worker-a" {
				t.Fatalf("pod usage not summed from latest points: %+v", api)
			}
		})
	}
}

// TestPodMetricsUnavailable 确认没有采集点或未注入查询能力时返回不可用的空快照；节点部分失败只告警，全部失败才返回错误。
func TestPodMetricsUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reader  MetricsReader
		wantErr bool
	}{
		{"no points", &fakeReader{}, false},
		{"nil reader", nil, false},
		{"all nodes failed", &fakeReader{fail: map[string]error{"node-a": errors.New("influx down")}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := mockDB(t)
			expectNodes(mock, []string{"node-a", "host-a", "10.0.0.2"})
			s := New(db, nodeReader())
			defer s.cancel()
			s.SetMetricsReader(tc.reader)
			snapshot, err := s.PodMetrics(context.Background(), 1, "")
			if tc.wantErr {
				if err == nil {
					t.Fatal("all node queries failed without an error")
				}
				return
			}
			if err != nil || snapshot.Available || snapshot.Nodes != 1 || len(snapshot.List) != 0 {
				t.Fatalf("snapshot=%+v err=%v", snapshot, err)
			}
		})
	}
	db, mock := mockDB(t)
	expectNodes(mock, []string{"node-a", "host-a", "10.0.0.2"}, []string{"node-b", "host-b", "10.0.0.3"})
	s := New(db, nodeReader())
	defer s.cancel()
	s.SetMetricsReader(&fakeReader{
		fail:   map[string]error{"node-b": errors.New("influx down")},
		points: map[string][]monitor.MetricPoint{"node-a": {podPoint(time.Now().UTC(), "web", "api", "app", "cpu_usage_nanocores", 20e6)}},
	})
	snapshot, err := s.PodMetrics(context.Background(), 1, "")
	if err != nil || !snapshot.Available || snapshot.Nodes != 2 || len(snapshot.Warnings) != 1 || len(snapshot.List) != 1 {
		t.Fatalf("partial failure not reported: %+v err=%v", snapshot, err)
	}
}

// TestPodMetricHistory 确认曲线按时刻把同一 Pod 的容器加总，并丢掉其他 Pod。
func TestPodMetricHistory(t *testing.T) {
	older := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	db, mock := mockDB(t)
	expectNodes(mock, []string{"node-a", "host-a", "10.0.0.2"})
	reader := &fakeReader{points: samplePoints(older)}
	s := New(db, nodeReader())
	defer s.cancel()
	s.SetMetricsReader(reader)
	history, err := s.PodMetricHistory(context.Background(), 1, "web", "api")
	if err != nil || !history.Available || len(history.List) != 2 {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	if history.List[0].CPUMillicores != 100 || history.List[1].CPUMillicores != 250 || history.List[1].MemoryBytes != 150<<20 {
		t.Fatalf("history points not summed: %+v", history.List)
	}
	if len(reader.queries) != 1 || reader.queries[0].Start != podMetricsHistory {
		t.Fatalf("unexpected queries: %+v", reader.queries)
	}
}

// TestPodMetricsRejectsBadNamespace 确认非法 namespace 在访问数据库或时序库之前被拒绝。
func TestPodMetricsRejectsBadNamespace(t *testing.T) {
	s := New(nil, nil)
	defer s.cancel()
	if _, err := s.PodMetrics(context.Background(), 1, "ns;id"); apperr.KindOf(err) != apperr.KindInvalid {
		t.Fatalf("invalid namespace accepted: %v", err)
	}
}

// TestNumeric 覆盖 InfluxDB 数值类型归一；字符串不是数值。
func TestNumeric(t *testing.T) {
	for value, want := range map[any]bool{float64(1.5): true, float32(1.5): true, int64(2): true, uint64(3): true, "4": false} {
		if _, ok := numeric(value); ok != want {
			t.Errorf("numeric(%T) ok=%v", value, ok)
		}
	}
	if got := tagText(monitor.MetricPoint{Tags: map[string]any{"k": 1}}, "k"); got != "" {
		t.Fatalf("non-string tag returned %q", got)
	}
}
