//go:build !linux

// 非 Linux 平台的日志增长检测占位：Windows 的日志在事件日志（.evtx）里，
// 文本 tail 实现不适用（见 capabilities.go 的原因声明）。
package perception

import "context"

// startLogWatch 平台入口（no-op）。
func startLogWatch(_ context.Context, _ Options, _ func([]Signal)) {}
