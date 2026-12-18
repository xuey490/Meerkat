//go:build linux

// Linux 平台默认采集规则：中心未下发或下发为空时使用，与 webserver 侧
// change.DefaultSettingsForPlatform(PlatformLinux) 保持一致。
package perception

// defaultWatchDirs 返回 Linux 缺省监视清单（对标 OpsMini change.DefaultConfig.WatchDirs）：
//   - /etc 与 /usr/local/etc 全目录递归——hostname、hosts.allow、ufw、ssh、
//     cron、systemd、cups、nginx 全部在内，系统配置变更必须可见；
//   - root 的 per-user crontab（在 /etc 之外，但仍属持久化位置）。
//
// 需要监视其它路径时用中心下发的 watchDirs 或 config: perception.extra_files 追加。
func defaultWatchDirs() []string {
	// 注意：/root/.ssh/ 属代码级硬黑名单（凭据目录永不读取），不再列入默认监视。
	return []string{
		"/etc",
		"/usr/local/etc",
		"/var/spool/cron/crontabs",
	}
}

// defaultExcludeGlobs 返回 Linux 默认排除的「高频噪音」文件（与 OpsMini 一致）。
//
// 这些文件本身就会频繁变化（/etc/mtab 每次挂载、ld.so.cache 每次装包、
// resolv.conf 被 DHCP 改写），不排除的话每轮扫描都会产生大量无意义变更，
// 把真正值得看的配置改动淹没。
func defaultExcludeGlobs() []string {
	return []string{
		"/etc/mtab",
		"/etc/ld.so.cache",
		"/etc/adjtime",
		"/etc/resolv.conf",
		"/etc/hosts.allow",
		"/etc/hosts.deny",
	}
}

// defaultLogPaths 返回日志增长检测的默认扫描根目录（对标 OpsMini）。
// 需要监视其它路径时用 config: perception.log_paths 追加。
func defaultLogPaths() []string {
	return []string{"/var/log"}
}

// defaultWebRoots 返回 WebShell 检测的默认文档根目录（对标 OpsMini）。
// 覆盖常见的一键部署/宝塔布局；其它路径用 config: perception.web_roots 追加。
func defaultWebRoots() []string {
	return []string{"/var/www", "/var/www/html", "/www/wwwroot", "/data/www"}
}
