package change

import (
	"fmt"
	"time"
)

// 变更前后窗口对比：把「这次改动到底有没有搞坏东西」从感觉变成数字。
//
// 与 OpsMini 的关键差异：OpsMini 读本地 metric_points 表，我方读 Influx
// （Telegraf 落库）。因此这里只做**纯函数**部分（给定数据点算结论），
// 取数由 MetricSource 接口注入，避免 change 包依赖 monitor 包的具体实现。

// WindowStat 是一个窗口的统计摘要。
type WindowStat struct {
	// N 样本点数。
	N int `json:"n"`
	// Avg 均值。
	Avg float64 `json:"avg"`
	// Max 最大值。
	Max float64 `json:"max"`
	// Min 最小值。
	Min float64 `json:"min"`
}

// WindowMetric 是一个指标的前后对比。
type WindowMetric struct {
	// Key 指标标识。
	Key string `json:"key"`
	// Label 中文名。
	Label string `json:"label"`
	// Unit 单位。
	Unit string `json:"unit"`
	// Before 变更前窗口统计。
	Before WindowStat `json:"before"`
	// After 变更后窗口统计。
	After WindowStat `json:"after"`
	// DeltaPct 变化百分比。
	DeltaPct float64 `json:"deltaPct"`
	// Worsened 是否朝坏的方向变化。
	Worsened bool `json:"worsened"`
	// Note 数字本身看不出来的判断说明。
	Note string `json:"note,omitempty"`
}

// SignalDelta 统计变更前后窗口内的感知信号数量与变更后的代表信号（对标 OpsMini）。
type SignalDelta struct {
	// Before 变更前窗口内信号数。
	Before int `json:"before"`
	// After 变更后窗口内信号数。
	After int `json:"after"`
	// Items 变更后前 5 条信号摘要（severity · message）。
	Items []string `json:"items,omitempty"`
}

// WindowResult 是完整的前后对比。
//
// Verdict 刻意做得粗：面板把它当徽标显示、Agent 提示词直接引用它，
// 所以 degraded 必须意味着「数字朝坏的方向动了」，而不是「发生过事情」。
type WindowResult struct {
	// ChangeID 事件标识。
	ChangeID string `json:"changeId"`
	// ObjectKey 对象标识。
	ObjectKey string `json:"objectKey"`
	// T0 变更时间戳（秒）。
	T0 int64 `json:"t0"`
	// BeforeSec 前窗口长度（秒）。
	BeforeSec int `json:"beforeSec"`
	// AfterSec 后窗口长度（秒）。
	AfterSec int `json:"afterSec"`
	// Partial 后窗口仍在填充。
	Partial bool `json:"partial"`
	// Metrics 各指标对比。
	Metrics []WindowMetric `json:"metrics"`
	// Signals 同期信号（前后窗口计数 + 变更后代表信号）。
	Signals SignalDelta `json:"signals"`
	// Verdict 结论：degraded / stable / insufficient。
	Verdict string `json:"verdict"`
	// Reasons 结论理由。
	Reasons []string `json:"reasons"`
}

// MinWindowSamples 是一个窗口能参与比较所需的最少点数。
//
// 采样约每 10 秒一个点，3 个点约半分钟；低于这个数，一个孤立的尖峰就能决定结论。
const MinWindowSamples = 3

// WindowPoint 是一个时间序列点（与 monitor.MetricPoint 解耦的轻量形态）。
type WindowPoint struct {
	// Time 时间戳（秒）。
	Time int64
	// Value 值。
	Value float64
}

// MetricSource 提供窗口对比所需的时间序列。
//
// 定义成接口而不是直接调 monitor：change 包只关心「给我一段 CPU 序列」，
// 具体是 Influx 还是别的存储，不该穿透到这里。
type MetricSource interface {
	// Series 返回某指标在 [from, to] 内的序列（按时间升序）。
	Series(agentID, metricKey string, from, to time.Time) ([]WindowPoint, error)
}

// windowSpec 描述一个参与对比的指标。
type windowSpec struct {
	// key 指标标识。
	key string
	// label 中文名。
	label string
	// unit 单位。
	unit string
	// absTolerance 值得报告的最小绝对变化。
	absTolerance float64
	// relTolerance 算作劣化的相对变化。
	relTolerance float64
}

// windowSpecs 是对比清单。
//
// 只比这五个：它们是「改配置后立刻能看出影响」的指标，且 Telegraf 一直在采。
// 把 23 个指标全比一遍会让结论淹没在噪声里。
var windowSpecs = []windowSpec{
	{key: "cpu_usage", label: "CPU 使用率", unit: "%", absTolerance: 5, relTolerance: 0.20},
	{key: "mem_usage", label: "内存使用率", unit: "%", absTolerance: 3, relTolerance: 0.15},
	{key: "load1", label: "系统负载(1m)", unit: "", absTolerance: 0.5, relTolerance: 0.50},
	{key: "net_recv", label: "网络接收", unit: "B/s", absTolerance: 0, relTolerance: 1.00},
	{key: "net_sent", label: "网络发送", unit: "B/s", absTolerance: 0, relTolerance: 1.00},
}

// CompareWindows 构造 t0 前后的对比。
//
// 保持纯函数：指标历史是唯一输入，因此判断可以在没有数据库、没有假时钟的情况下测试。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - event (ChangeEvent): 变更事件。
//   - before (time.Duration): 前窗口长度。
//   - after (time.Duration): 后窗口长度。
//   - source (MetricSource): 指标来源（为 nil 时返回 insufficient）。
//   - now (time.Time): 当前时间。
//
// 返回 Returns:
//   - result (WindowResult): 对比结果。
func CompareWindows(agentID string, event ChangeEvent, before, after time.Duration, source MetricSource, now time.Time) WindowResult {
	if before <= 0 {
		before = 10 * time.Minute
	}
	if after <= 0 {
		after = 10 * time.Minute
	}
	t0 := event.ObservedAt.Unix()
	result := WindowResult{
		ChangeID:  event.ID,
		ObjectKey: event.ObjectKey,
		T0:        t0,
		BeforeSec: int(before / time.Second),
		AfterSec:  int(after / time.Second),
	}
	// 变更刚刚发生：观测窗口还在填充。拿一个半满的窗口去比会低估影响，
	// 所以要如实说出来，而不是假装数字已经是最终值。
	afterEnd := t0 + int64(after/time.Second)
	if now.Unix() < afterEnd {
		result.Partial = true
		afterEnd = now.Unix()
	}
	if afterEnd <= t0 {
		afterEnd = t0 + 1
	}
	beforeStart := t0 - int64(before/time.Second)

	if source == nil {
		result.Verdict = "insufficient"
		result.Reasons = append(result.Reasons, "指标源不可用，无法做前后对比")
		return result
	}

	sufficient := true
	for _, spec := range windowSpecs {
		from := time.Unix(beforeStart, 0)
		to := time.Unix(afterEnd, 0)
		points, err := source.Series(agentID, spec.key, from, to)
		if err != nil {
			sufficient = false
			result.Metrics = append(result.Metrics, WindowMetric{
				Key: spec.key, Label: spec.label, Unit: spec.unit,
				Note: "取数失败：" + err.Error(),
			})
			continue
		}
		var beforePoints, afterPoints []WindowPoint
		for _, point := range points {
			switch {
			case point.Time >= beforeStart && point.Time < t0:
				beforePoints = append(beforePoints, point)
			case point.Time >= t0 && point.Time <= afterEnd:
				afterPoints = append(afterPoints, point)
			}
		}
		b := summarizePoints(beforePoints)
		a := summarizePoints(afterPoints)
		metric := WindowMetric{Key: spec.key, Label: spec.label, Unit: spec.unit, Before: b, After: a}
		if b.N < MinWindowSamples || a.N < MinWindowSamples {
			sufficient = false
			metric.Note = fmt.Sprintf("样本不足（前 %d 点 / 后 %d 点，至少需要 %d 点）", b.N, a.N, MinWindowSamples)
			result.Metrics = append(result.Metrics, metric)
			continue
		}
		if b.Avg > 0 {
			metric.DeltaPct = (a.Avg - b.Avg) / b.Avg * 100
		}
		rise := a.Avg - b.Avg
		metric.Worsened = rise > spec.absTolerance && (b.Avg == 0 || rise/b.Avg > spec.relTolerance)
		if metric.Worsened {
			result.Reasons = append(result.Reasons,
				fmt.Sprintf("%s 从 %.1f%s 升到 %.1f%s（+%.0f%%）", spec.label, b.Avg, spec.unit, a.Avg, spec.unit, metric.DeltaPct))
		}
		result.Metrics = append(result.Metrics, metric)
	}

	switch {
	case !sufficient:
		result.Verdict = "insufficient"
	case len(result.Reasons) > 0:
		result.Verdict = "degraded"
	default:
		result.Verdict = "stable"
	}
	if result.Partial {
		result.Reasons = append(result.Reasons,
			fmt.Sprintf("变更刚发生，观测窗口只积累了 %d 秒（目标 %d 秒），结论仍可能变化", afterEnd-t0, int(after/time.Second)))
	}
	return result
}

// summarizePoints 把一个窗口压成 avg/max/min。
//
// 参数 Parameters:
//   - points ([]WindowPoint): 数据点。
//
// 返回 Returns:
//   - stat (WindowStat): 统计摘要。
func summarizePoints(points []WindowPoint) WindowStat {
	stat := WindowStat{N: len(points)}
	if len(points) == 0 {
		return stat
	}
	sum := 0.0
	first := true
	for _, point := range points {
		sum += point.Value
		if first {
			stat.Max, stat.Min = point.Value, point.Value
			first = false
			continue
		}
		if point.Value > stat.Max {
			stat.Max = point.Value
		}
		if point.Value < stat.Min {
			stat.Min = point.Value
		}
	}
	stat.Avg = sum / float64(len(points))
	return stat
}
