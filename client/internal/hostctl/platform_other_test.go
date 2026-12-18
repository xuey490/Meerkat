//go:build !linux

package hostctl

// isLinux 在非 Linux 平台恒为 false（供测试跳过平台相关分支）。
func isLinux() bool { return false }
