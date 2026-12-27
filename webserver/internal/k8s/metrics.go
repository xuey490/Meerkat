package k8s

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/company/monitor-webserver/internal/monitor"
)

// PodMetricsMeasurement 是 Telegraf 官方 inputs.kubernetes 产出的容器级资源使用 measurement。
const podMetricsMeasurement = "kubernetes_pod_container"

// podMetricsLookback / podMetricsLimit 限定快照只取近 3 分钟内的点，足以覆盖 10s 采集间隔的抖动。
const (
	podMetricsLookback = "-3m"
	podMetricsHistory  = "-1h"
	podMetricsLimit    = 20000
)

// MetricsReader 是 monitor.Service 已实现的时序查询契约；未注入时 Pod 资源视图不可用。
type MetricsReader interface {
	Metrics(query monitor.MetricQuery) ([]monitor.MetricPoint, error)
}

// PodMetrics 是单个 Pod 的最新资源使用，按 namespace/名称关联实时 Pod 列表。
type PodMetrics struct {
	Namespace     string  `json:"namespace"`
	Name          string  `json:"name"`
	NodeName      string  `json:"nodeName"`
	CPUMillicores float64 `json:"cpuMillicores"`
	MemoryBytes   float64 `json:"memoryBytes"`
	Containers    int     `json:"containers"`
}

// PodMetricsSnapshot 是一次 Pod 资源使用汇总；Available 为 false 表示近 3 分钟没有采集点。
// Nodes 是参与查询的节点数（仅统计已匹配监控主机的节点），Warnings 记录个别节点查询失败。
type PodMetricsSnapshot struct {
	Available   bool         `json:"available"`
	CollectedAt time.Time    `json:"collectedAt"`
	Nodes       int          `json:"nodes"`
	List        []PodMetrics `json:"list"`
	Warnings    []string     `json:"warnings,omitempty"`
}

// PodMetricPoint 是单个 Pod 在某一采集时刻的资源合计。
type PodMetricPoint struct {
	Time          time.Time `json:"time"`
	CPUMillicores float64   `json:"cpuMillicores"`
	MemoryBytes   float64   `json:"memoryBytes"`
}

// PodMetricHistory 是单个 Pod 近 1 小时的资源曲线；Available 为 false 表示没有采集点。
type PodMetricHistory struct {
	Available bool             `json:"available"`
	Namespace string           `json:"namespace"`
	Name      string           `json:"name"`
	List      []PodMetricPoint `json:"list"`
	Warnings  []string         `json:"warnings,omitempty"`
}

// SetMetricsReader 注入时序查询能力；传 nil 关闭 Pod 资源视图。只在装配阶段调用，不在服务运行中并发修改。
func (s *Service) SetMetricsReader(reader MetricsReader) { s.metrics = reader }

// PodMetrics 汇总集群内已匹配监控主机的节点的 Pod 资源使用；数据来自各节点 Telegraf 的
// 官方 kubernetes 插件，不经 kubectl。namespace 空串表示全部。
// 近 3 分钟没有任何采集点时 Available=false 而不是报错；节点读取失败或全部节点查询失败返回错误，
// 个别节点查询失败记入 Warnings。
func (s *Service) PodMetrics(ctx context.Context, id uint, namespace string) (*PodMetricsSnapshot, error) {
	if _, err := namespaceArgs(namespace); err != nil {
		return nil, err
	}
	nodes, err := s.Nodes(ctx, id)
	if err != nil {
		return nil, err
	}
	agents := map[string]bool{}
	for _, node := range nodes {
		if node.AgentID != "" {
			agents[node.AgentID] = true
		}
	}
	snapshot := &PodMetricsSnapshot{List: []PodMetrics{}, Nodes: len(agents)}
	if s.metrics == nil || len(agents) == 0 {
		return snapshot, nil
	}
	var (
		mutex    sync.Mutex
		wait     sync.WaitGroup
		failures int
		lastErr  error
		latest   = map[string]PodMetrics{}
	)
	for agentID := range agents {
		wait.Add(1)
		go func(agentID string) {
			defer wait.Done()
			points, err := s.metrics.Metrics(monitor.MetricQuery{
				Measurement: podMetricsMeasurement, AgentID: agentID, Start: podMetricsLookback, Limit: podMetricsLimit,
				Fields: []string{"cpu_usage_nanocores", "memory_working_set_bytes"},
			})
			mutex.Lock()
			defer mutex.Unlock()
			if err != nil {
				failures++
				lastErr = err
				snapshot.Warnings = append(snapshot.Warnings, "节点主机 "+agentID+" 的 Pod 指标查询失败")
				return
			}
			if collected := accumulatePodPoints(points, latest); collected.After(snapshot.CollectedAt) {
				snapshot.CollectedAt = collected
			}
		}(agentID)
	}
	wait.Wait()
	if failures == len(agents) && lastErr != nil {
		return nil, lastErr
	}
	for _, item := range latest {
		if namespace == "" || item.Namespace == namespace {
			snapshot.List = append(snapshot.List, item)
		}
	}
	sort.Slice(snapshot.List, func(i, j int) bool {
		if snapshot.List[i].Namespace != snapshot.List[j].Namespace {
			return snapshot.List[i].Namespace < snapshot.List[j].Namespace
		}
		return snapshot.List[i].Name < snapshot.List[j].Name
	})
	snapshot.Available = len(latest) > 0
	return snapshot, nil
}

// PodMetricHistory 返回指定 Pod 近 1 小时的 CPU/内存曲线；数据口径与快照相同。
// 未匹配监控主机或近 1 小时没有采集点时 Available=false，不报错。
func (s *Service) PodMetricHistory(ctx context.Context, id uint, namespace, name string) (*PodMetricHistory, error) {
	if err := names(namespace, name); err != nil {
		return nil, err
	}
	nodes, err := s.Nodes(ctx, id)
	if err != nil {
		return nil, err
	}
	agents := map[string]bool{}
	for _, node := range nodes {
		if node.AgentID != "" {
			agents[node.AgentID] = true
		}
	}
	history := &PodMetricHistory{Namespace: namespace, Name: name, List: []PodMetricPoint{}}
	if s.metrics == nil || len(agents) == 0 {
		return history, nil
	}
	var (
		mutex    sync.Mutex
		wait     sync.WaitGroup
		failures int
		lastErr  error
		points   []monitor.MetricPoint
	)
	for agentID := range agents {
		wait.Add(1)
		go func(agentID string) {
			defer wait.Done()
			got, err := s.metrics.Metrics(monitor.MetricQuery{
				Measurement: podMetricsMeasurement, AgentID: agentID, Start: podMetricsHistory, Limit: podMetricsLimit,
				Fields: []string{"cpu_usage_nanocores", "memory_working_set_bytes"},
			})
			mutex.Lock()
			defer mutex.Unlock()
			if err != nil {
				failures++
				lastErr = err
				history.Warnings = append(history.Warnings, "节点主机 "+agentID+" 的 Pod 指标查询失败")
				return
			}
			points = append(points, got...)
		}(agentID)
	}
	wait.Wait()
	if failures == len(agents) && lastErr != nil {
		return nil, lastErr
	}
	history.List = podHistoryPoints(points, namespace, name)
	history.Available = len(history.List) > 0
	return history, nil
}

// podHistoryPoints 把目标 Pod 的容器级点按采集时刻累加，并按时间排序。
func podHistoryPoints(points []monitor.MetricPoint, namespace, name string) []PodMetricPoint {
	type bucket struct {
		cpu, mem float64
		seenCPU  map[string]bool
		seenMem  map[string]bool
	}
	byTime := map[int64]*bucket{}
	for _, point := range points {
		if tagText(point, "namespace") != namespace || tagText(point, "pod_name") != name {
			continue
		}
		container := tagText(point, "container_name")
		value, ok := numeric(point.Value)
		if container == "" || !ok {
			continue
		}
		key := point.Time.UTC().Unix()
		item := byTime[key]
		if item == nil {
			item = &bucket{seenCPU: map[string]bool{}, seenMem: map[string]bool{}}
			byTime[key] = item
		}
		switch point.Field {
		case "cpu_usage_nanocores":
			if !item.seenCPU[container] {
				item.seenCPU[container] = true
				item.cpu += value / 1e6
			}
		case "memory_working_set_bytes":
			if !item.seenMem[container] {
				item.seenMem[container] = true
				item.mem += value
			}
		}
	}
	out := make([]PodMetricPoint, 0, len(byTime))
	for unix, item := range byTime {
		out = append(out, PodMetricPoint{Time: time.Unix(unix, 0).UTC(), CPUMillicores: item.cpu, MemoryBytes: item.mem})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// containerValue 是某容器某字段在回溯窗口内的最新观测。
type containerValue struct {
	at    time.Time
	value float64
}

// podSeries 标识一条容器级序列：namespace、Pod、节点、容器与字段。
type podSeries struct {
	namespace, pod, node, container, field string
}

// accumulatePodPoints 把一台节点上的容器级数据点按 Pod 累加：每个容器的每个字段只取最新一点。
// 返回这批点中最新的采集时间；没有可用点时返回零值。
func accumulatePodPoints(points []monitor.MetricPoint, latest map[string]PodMetrics) time.Time {
	newest := map[podSeries]containerValue{}
	counted := map[string]bool{}
	var collected time.Time
	for _, point := range points {
		key := podSeries{tagText(point, "namespace"), tagText(point, "pod_name"), tagText(point, "node_name"),
			tagText(point, "container_name"), point.Field}
		value, ok := numeric(point.Value)
		if key.namespace == "" || key.pod == "" || key.container == "" || !ok {
			continue
		}
		if point.Time.After(collected) {
			collected = point.Time
		}
		if current, seen := newest[key]; !seen || point.Time.After(current.at) {
			newest[key] = containerValue{at: point.Time, value: value}
		}
	}
	for key, item := range newest {
		podKey := key.namespace + "/" + key.pod
		metric := latest[podKey]
		switch key.field {
		case "cpu_usage_nanocores":
			metric.CPUMillicores += item.value / 1e6
		case "memory_working_set_bytes":
			metric.MemoryBytes += item.value
		default:
			continue
		}
		if !counted[podKey+"|"+key.container] {
			counted[podKey+"|"+key.container] = true
			metric.Containers++
		}
		metric.Namespace, metric.Name, metric.NodeName = key.namespace, key.pod, key.node
		latest[podKey] = metric
	}
	return collected
}

// tagText 读取数据点上的字符串标签；缺失或非字符串时返回空串。
func tagText(point monitor.MetricPoint, key string) string {
	text, _ := point.Tags[key].(string)
	return text
}

// numeric 把 InfluxDB 返回的数值类型统一成 float64；非数值返回 false。
func numeric(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	}
	return 0, false
}
