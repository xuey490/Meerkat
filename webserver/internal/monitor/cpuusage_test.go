package monitor

import (
	"testing"
	"time"
)

// Telegraf 的 cpu 测量没有 usage_active 字段，整机使用率要从 cpu-total 序列的
// usage_idle 换算；按 usage_active 查会让每台在线主机的 CPU 都是「暂无数据」。
func TestCPUUsagePointsKeepsOnlyTotalSeries(t *testing.T) {
	at := time.Date(2026, 12, 20, 6, 10, 0, 0, time.UTC)
	point := func(field, cpu string, value any) MetricPoint {
		return MetricPoint{Time: at, Field: field, Value: value, Tags: map[string]any{"cpu": cpu}}
	}
	got := CPUUsagePoints([]MetricPoint{
		point("usage_idle", "cpu-total", 53.456),
		point("usage_idle", "cpu0", 10.0),
		point("usage_idle", "cpu1", 90.0),
		point("usage_user", "cpu-total", 20.0),
		point("usage_idle", "cpu-total", 101.0),
		point("usage_idle", "cpu-total", "not-a-number"),
	})
	if len(got) != 2 {
		t.Fatalf("应只保留 cpu-total 的 usage_idle 点, got %d: %+v", len(got), got)
	}
	// 100 - 53.456 = 46.544 → 保留一位小数。
	if got[0].Field != "usage" || got[0].Value != 46.5 {
		t.Fatalf("换算结果 = %+v, want usage=46.5", got[0])
	}
	// 空闲率超过 100 时钳到 0，不出现负使用率。
	if got[1].Value != 0.0 {
		t.Fatalf("应钳制到 0~100, got %v", got[1].Value)
	}
	if !got[0].Time.Equal(at) {
		t.Fatalf("应保留原时间戳: %v", got[0].Time)
	}
}
