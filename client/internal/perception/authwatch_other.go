//go:build !linux && !windows

// 非 Linux/Windows 平台的登录解析占位（darwin 等暂未实现）。
// Windows 已接入安全事件日志（见 authwatch_windows.go）。
package perception

import "context"

// startAuthWatch 平台入口（no-op）。
func startAuthWatch(_ context.Context, _ Options, _ func([]Signal)) {}
