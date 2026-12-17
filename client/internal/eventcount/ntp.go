package eventcount

import (
	"context"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// chronyPattern 匹配 `chronyc tracking` 的系统时间偏差行。
//
// 输出形如：
//
//	System time     :    0.000012345 seconds slow of NTP time
//	System time     :    1.234567891 seconds fast of NTP time
var chronyPattern = regexp.MustCompile(`System time\s*:\s*([0-9.]+)\s*seconds\s*(slow|fast)`)

// w32timePattern 匹配 `w32tm /query /status` 的相位偏差行，形如 "Phase Offset: 0.0001234s"。
var w32timePattern = regexp.MustCompile(`Phase Offset:\s*(-?[0-9.]+)s`)

// ntpOffset 查询本机时钟相对 NTP 的偏移（秒，带符号）。
//
// 依次尝试三个来源，任一成功即返回：
//   - chronyc tracking（chrony，现代发行版默认）；
//   - ntpq -p（ntpd，取带 `*` 标记的当前同步源 offset 列，单位毫秒）；
//   - w32tm /query /status（Windows 时间服务）。
//
// 全部失败时返回 ok=false：**不上报 0**。未启用时间同步的机器上，
// 0 会被解读为「时间完全准确」，而事实是「根本不知道准不准」。
//
// 参数 Parameters:
//   - ctx (context.Context): 采集上下文。
//
// 返回 Returns:
//   - offset (float64): 偏移秒数（可能为负）。
//   - ok (bool): 是否取到有效值。
func ntpOffset(ctx context.Context) (float64, bool) {
	if runtime.GOOS == "windows" {
		return windowsNTPOffset(ctx)
	}
	if output, err := runCommand(ctx, "chronyc", "tracking"); err == nil {
		if match := chronyPattern.FindStringSubmatch(output); len(match) == 3 {
			if value, err := strconv.ParseFloat(match[1], 64); err == nil {
				if match[2] == "slow" {
					// slow 表示本机落后于 NTP，即偏移为负。
					return -value, true
				}
				return value, true
			}
		}
	}
	if output, err := runCommand(ctx, "ntpq", "-p"); err == nil {
		for _, line := range strings.Split(output, "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "*") {
				continue
			}
			// 去掉 `*` 标记后按空白切分：remote refid st t when poll reach delay offset jitter
			fields := strings.Fields(strings.TrimPrefix(trimmed, "*"))
			if len(fields) < 9 {
				continue
			}
			// offset 单位为毫秒。
			if value, err := strconv.ParseFloat(fields[8], 64); err == nil {
				return value / 1000, true
			}
		}
	}
	return 0, false
}

// windowsNTPOffset 通过 Windows 时间服务查询相位偏差。
//
// 参数 Parameters:
//   - ctx (context.Context): 采集上下文。
//
// 返回 Returns:
//   - offset (float64): 偏移秒数。
//   - ok (bool): 是否取到有效值。
func windowsNTPOffset(ctx context.Context) (float64, bool) {
	output, err := runCommand(ctx, "w32tm", "/query", "/status")
	if err != nil {
		return 0, false
	}
	match := w32timePattern.FindStringSubmatch(output)
	if len(match) < 2 {
		return 0, false
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, false
	}
	return value, true
}
