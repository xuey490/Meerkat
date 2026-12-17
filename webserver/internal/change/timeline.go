package change

import (
	"sort"
	"time"
)

// TimelineSample 是时间桶里的一个代表事件。
type TimelineSample struct {
	// ID 事件标识。
	ID string `json:"id"`
	// Kind 变更类型。
	Kind string `json:"kind"`
	// ObjectKey 对象标识。
	ObjectKey string `json:"objectKey"`
	// ActorUser 操作者。
	ActorUser string `json:"actorUser"`
	// At 发生时间。
	At string `json:"at"`
}

// TimelineBucket 是时间轴的一个时间片。
type TimelineBucket struct {
	// Start 时间片起点。
	Start string `json:"start"`
	// Count 时间片内总数。
	Count int `json:"count"`
	// ByKind 按类型拆分。
	//
	// 拆分才让尖峰可诊断：一小时内 200 条事件，是 200 次配置写入
	// 还是 200 次软件包安装，含义完全不同。
	ByKind map[string]int `json:"byKind"`
	// Suspicious 时间片内被判可疑的条数。
	Suspicious int `json:"suspicious"`
	// Samples 代表事件，让柱子可点击而不必二次查询。
	Samples []TimelineSample `json:"samples"`
}

// Timeline 是某段时间的变更聚合结果。
type Timeline struct {
	// From 起点。
	From string `json:"from"`
	// To 终点。
	To string `json:"to"`
	// Bucket 时间片长度。
	Bucket string `json:"bucket"`
	// Total 总条数。
	Total int `json:"total"`
	// Truncated 是否因超限被截断。
	Truncated bool `json:"truncated"`
	// Buckets 时间片列表（按起点升序）。
	Buckets []TimelineBucket `json:"buckets"`
}

// samplesPerBucket 是每个时间片返回的代表事件数上限。
//
// 三个足够看出「这里发生的是哪类事」，又不会把响应变成一个列表。
const samplesPerBucket = 3

// Timeline 把变更聚合成固定时间片。
//
// 聚合在内存里做而不是在 SQL 里：窗口是有界的（maxEvents），工作集很小；
// 而这个上界正是防止某个跑飞的日志解析 bug 把图表请求变成全表扫描的关键。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全部）。
//   - from (time.Time): 起点。
//   - to (time.Time): 终点。
//   - bucket (time.Duration): 时间片长度（默认 1 小时）。
//   - maxEvents (int): 参与聚合的事件上限（默认 5000）。
//
// 返回 Returns:
//   - timeline (Timeline): 聚合结果。
func (s *Store) Timeline(agentID string, from, to time.Time, bucket time.Duration, maxEvents int) Timeline {
	if bucket <= 0 {
		bucket = time.Hour
	}
	if maxEvents <= 0 {
		maxEvents = 5000
	}
	if !to.After(from) {
		to = time.Now()
	}
	// 多取一行用来判断是否截断，省掉一次 count 查询。
	events := s.ListBetween(agentID, from, to, maxEvents+1)
	truncated := false
	if len(events) > maxEvents {
		events = events[:maxEvents]
		truncated = true
	}

	reviews := s.ReviewsFor(agentID, changeIDsOf(events))

	// 时间片起点对齐到桶边界，保证两个重叠窗口的请求产生相同的边界。
	start := from.Truncate(bucket)
	index := make(map[int64]*TimelineBucket, 32)
	for _, event := range events {
		slot := event.ObservedAt.Truncate(bucket)
		if slot.Before(start) {
			slot = start
		}
		key := slot.Unix()
		bucketEntry, ok := index[key]
		if !ok {
			bucketEntry = &TimelineBucket{Start: slot.Format(time.RFC3339), ByKind: map[string]int{}}
			index[key] = bucketEntry
		}
		bucketEntry.Count++
		bucketEntry.ByKind[event.Kind]++
		if review, ok := reviews[event.ID]; ok && review.Verdict == VerdictSuspicious {
			bucketEntry.Suspicious++
		}
		if len(bucketEntry.Samples) < samplesPerBucket {
			bucketEntry.Samples = append(bucketEntry.Samples, TimelineSample{
				ID: event.ID, Kind: event.Kind, ObjectKey: event.ObjectKey,
				ActorUser: event.ActorUser, At: event.ObservedAt.Format(time.RFC3339),
			})
		}
	}

	out := make([]TimelineBucket, 0, len(index))
	for _, bucketEntry := range index {
		out = append(out, *bucketEntry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })

	return Timeline{
		From:      from.Format(time.RFC3339),
		To:        to.Format(time.RFC3339),
		Bucket:    bucket.String(),
		Total:     len(events),
		Truncated: truncated,
		Buckets:   out,
	}
}
