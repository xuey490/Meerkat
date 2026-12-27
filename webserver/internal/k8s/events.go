package k8s

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/eventcenter"
)

// maxPodEvents 是单次返回给页面的关联事件上限，按最近发生排序后截断。
const maxPodEvents = 100

// eventBackoffBase / eventBackoffMax 控制不可读集群的事件重试节奏：
// 连续失败按指数退避（2m→4m→8m→15m 封顶），避免每分钟对宕机集群空跑 kubectl。
const (
	eventBackoffBase = 2 * time.Minute
	eventBackoffMax  = 15 * time.Minute
)

// eventReadState 记录一个集群事件读取的连续失败次数与下次重试时间；成功后整条删除。
type eventReadState struct {
	failures   int
	retryAfter time.Time
}

// readFailureSummary 把集群读取失败的原始错误压缩成单行、有界的可行动原因。
// kubectl 的连接错误里带有 ?timeout=20s 参数，连接级失败必须先于超时判断。
// 周期轮询用它记日志，不把多行原始输出（可能长达 16KiB）每轮刷进日志。
func readFailureSummary(err error) string {
	text := strings.ToLower(err.Error())
	switch {
	case strings.Contains(text, "forbidden"), strings.Contains(text, "unauthorized"), strings.Contains(text, "permission"):
		return "RBAC 权限不足或登录凭据失效"
	case strings.Contains(text, "certificate"), strings.Contains(text, "x509"), strings.Contains(text, "tls"):
		return "证书验证失败"
	case strings.Contains(text, "kubectl") && (strings.Contains(text, "not found") || strings.Contains(text, "cannot find")),
		strings.Contains(text, "找不到"), strings.Contains(text, "exit 127"):
		return "接入机缺少 kubectl 或 PATH 不正确"
	case strings.Contains(text, "connection refused"), strings.Contains(text, "actively refused"),
		strings.Contains(text, "unable to connect"), strings.Contains(text, "no route to host"),
		strings.Contains(text, "no such host"), strings.Contains(text, "connection reset"):
		return "无法连接 API Server（集群未运行或地址已变化）"
	case strings.Contains(text, "deadline"), strings.Contains(text, "timeout"), strings.Contains(text, "超时"):
		return "接入请求超时"
	case strings.Contains(text, "kubeconfig"), strings.Contains(text, "config file"), strings.Contains(text, "context"):
		return "kubeconfig/context 不可用"
	case strings.Contains(text, "json"):
		return "kubectl 返回的数据不完整"
	default:
		return "接入通道失败"
	}
}

// k8sRetryDue 判断该集群当前是否应重试事件读取；连续失败的集群按退避跳过。
func (s *Service) k8sRetryDue(id uint, now time.Time) bool {
	s.k8sEventsMu.Lock()
	defer s.k8sEventsMu.Unlock()
	state := s.k8sReadStates[id]
	return state == nil || !now.Before(state.retryAfter)
}

// k8sMarkResult 记录一次集群事件读取结果：失败按指数退避推迟下次重试，成功清零并删除记录。
func (s *Service) k8sMarkResult(id uint, failed bool, now time.Time) {
	s.k8sEventsMu.Lock()
	defer s.k8sEventsMu.Unlock()
	if !failed {
		delete(s.k8sReadStates, id)
		return
	}
	state := s.k8sReadStates[id]
	if state == nil {
		state = &eventReadState{}
		s.k8sReadStates[id] = state
	}
	state.failures++
	delay := eventBackoffBase
	for i := 1; i < state.failures && delay < eventBackoffMax; i++ {
		delay *= 2
	}
	if delay > eventBackoffMax {
		delay = eventBackoffMax
	}
	state.retryAfter = now.Add(delay)
}

// eventJSON 是 kubectl events 列表里单条事件的受控字段。
type eventJSON struct {
	Kind               string                                 `json:"kind"`
	Metadata           struct{ UID string }                   `json:"metadata"`
	InvolvedObject     struct{ Kind, Name, Namespace string } `json:"involvedObject"`
	Reason             string                                 `json:"reason"`
	Message            string                                 `json:"message"`
	Type               string                                 `json:"type"`
	Source             struct{ Component, Host string }       `json:"source"`
	ReportingComponent string                                 `json:"reportingComponent"`
	Count              int32                                  `json:"count"`
	FirstTimestamp     string                                 `json:"firstTimestamp"`
	LastTimestamp      string                                 `json:"lastTimestamp"`
	EventTime          string                                 `json:"eventTime"`
}

// readEvents 在已固定身份的接入机读取事件列表；args 为固定的 kubectl 过滤参数。
// 响应不是完整列表时返回错误，不把截断当作没有事件。
func (s *Service) readEvents(ctx context.Context, c *Cluster, access string, args ...string) ([]eventJSON, error) {
	var list struct {
		Kind  string      `json:"kind"`
		Items []eventJSON `json:"items"`
	}
	if err := s.readJSON(ctx, c, access, &list, append([]string{"get", "events"}, args...)...); err != nil {
		return nil, err
	}
	if list.Items == nil || !strings.HasSuffix(list.Kind, "List") {
		return nil, errors.New("kubectl 响应不是完整事件列表")
	}
	return list.Items, nil
}

// eventTimes 返回事件的首末发生时间；对应字段为空或无法解析时返回零值。
func eventTimes(item eventJSON) (first, last time.Time) {
	first, _ = time.Parse(time.RFC3339, item.FirstTimestamp)
	last, _ = time.Parse(time.RFC3339, item.LastTimestamp)
	created, _ := time.Parse(time.RFC3339, item.EventTime)
	if first.IsZero() {
		first = created
	}
	if last.IsZero() {
		last = created
	}
	return first, last
}

// formatEventTime 以 RFC3339 输出 UTC 时间；零值返回空串。
func formatEventTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// PodEvents 读取与指定 Pod 相关的事件，按最近发生倒序最多 100 条。
// 参数、身份或通道错误向上传递；只读，可经备用接入机或 SSH 降级读取。
func (s *Service) PodEvents(ctx context.Context, id uint, namespace, name string) ([]PodEvent, error) {
	if err := names(namespace, name); err != nil {
		return nil, err
	}
	c, err := s.cluster(ctx, id)
	if err != nil {
		return nil, err
	}
	access, _, err := s.access(ctx, c, true)
	if err != nil {
		return nil, err
	}
	items, err := s.readEvents(ctx, c, access, "--namespace", namespace,
		"--field-selector", "involvedObject.name="+name+",involvedObject.kind=Pod")
	if err != nil {
		return nil, err
	}
	type timed struct {
		view PodEvent
		last time.Time
	}
	events := []timed{}
	for _, item := range items {
		if item.InvolvedObject.Kind != "Pod" || item.InvolvedObject.Name != name || item.InvolvedObject.Namespace != namespace {
			continue
		}
		first, last := eventTimes(item)
		source := item.Source.Component
		if source == "" {
			source = item.ReportingComponent
		}
		events = append(events, timed{PodEvent{Type: item.Type, Reason: item.Reason, Message: stateText(item.Message),
			Source: source, Count: item.Count, FirstAt: formatEventTime(first), LastAt: formatEventTime(last)}, last})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].last.After(events[j].last) })
	result := []PodEvent{}
	for _, event := range events {
		if len(result) == maxPodEvents {
			break
		}
		result = append(result, event.view)
	}
	return result, nil
}

// clusterWarningEvents 读取单个集群保留期内的全部 Warning 事件。
func (s *Service) clusterWarningEvents(ctx context.Context, c *Cluster) ([]eventJSON, error) {
	access, _, err := s.access(ctx, c, true)
	if err != nil {
		return nil, err
	}
	return s.readEvents(ctx, c, access, "--all-namespaces", "--field-selector", "type=Warning")
}

// WarningEvents 读取所有已登记集群当前保留期内的 Warning 事件，供事件中心作为只读信号来源。
// 逐个集群经接入机读取；单个集群失败不中断其余集群，失败以单行原因汇总进返回错误。
// 连续失败的集群按指数退避跳过（2 分钟起、15 分钟封顶），成功后立即恢复每轮读取。
func (s *Service) WarningEvents(ctx context.Context) ([]eventcenter.K8sEvent, error) {
	clusters, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	events := []eventcenter.K8sEvent{}
	var failures []error
	for i := range clusters {
		c := &clusters[i]
		if !s.k8sRetryDue(c.ID, now) {
			continue
		}
		items, err := s.clusterWarningEvents(ctx, c)
		if err != nil {
			s.k8sMarkResult(c.ID, true, now)
			failures = append(failures, fmt.Errorf("集群 %s（#%d）不可读: %s", c.Name, c.ID, readFailureSummary(err)))
			continue
		}
		s.k8sMarkResult(c.ID, false, now)
		for _, item := range items {
			if item.Type != "Warning" || item.Metadata.UID == "" {
				continue
			}
			first, last := eventTimes(item)
			source := item.Source.Component
			if source == "" {
				source = item.ReportingComponent
			}
			events = append(events, eventcenter.K8sEvent{ClusterID: c.ID, ClusterName: c.Name, AccessAgentID: c.AccessAgentID,
				UID: item.Metadata.UID, Namespace: item.InvolvedObject.Namespace, Kind: item.InvolvedObject.Kind,
				Name: item.InvolvedObject.Name, Reason: item.Reason, Message: stateText(item.Message), Source: source,
				Count: item.Count, FirstAt: first, LastAt: last})
		}
	}
	return events, errors.Join(failures...)
}
