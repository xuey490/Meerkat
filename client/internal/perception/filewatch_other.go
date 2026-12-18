//go:build !linux && !windows

// 非 Linux/Windows 平台的文件安全检测占位（darwin 等暂未实现）。
package perception

import "context"

// startFileWatchScan 平台入口（no-op）。
func startFileWatchScan(_ context.Context, _ Options, _ func([]Signal)) {}
