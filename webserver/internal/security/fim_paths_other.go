//go:build !windows

package security

// defaultFimPaths 是 Linux/macOS 上默认监控的关键文件。
var defaultFimPaths = []string{
	"/etc/passwd", "/etc/shadow", "/etc/group", "/etc/ssh/sshd_config",
	"/etc/crontab", "/etc/sudoers", "/etc/hosts", "/etc/resolv.conf",
}

// criticalFimPaths 是变更级别划为 critical 的路径模式集合：
// 这三个文件被改写通常意味着账户或提权面被动了手脚。
var criticalFimPaths = map[string]bool{
	"/etc/passwd": true, "/etc/shadow": true, "/etc/sudoers": true,
}
