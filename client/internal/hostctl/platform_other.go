//go:build !linux

package hostctl

import "runtime"

// isWindows 返回当前是否为 Windows 平台。
func isWindows() bool {
	return runtime.GOOS == "windows"
}
