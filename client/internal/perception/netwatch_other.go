//go:build !linux && !windows

// 非 Linux/Windows 平台的外联检测占位（darwin 等暂未实现）。
// Windows 已接入 gopsutil 连接表（见 netwatch_windows.go）。
package perception

import "context"

// startNetWatch 平台入口（no-op）。
func startNetWatch(_ context.Context, _ Options, _ func([]Signal)) {}
