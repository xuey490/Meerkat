// Package eventcount 采集「事件型指标」——把「窗口内发生了几次」降维成单个数字。
//
// 为什么需要单独一个包、且不写进时序库：
//
//	这类信号（OOM、硬件错误、只读重挂载、文件系统错误）没有连续曲线。
//	采样成 Gauge 只会得到一串 0 和偶发的 1，阈值引擎无法表达「1 小时内 OOM 3 次」，
//	更无法区分「一次持续 40 分钟的故障」和「40 分钟里抖了 30 次」。
//	按计数窗口降维成单个数字后，直接复用既有的阈值引擎（含持续时长、窗口占比、
//	恢复判定），恢复也免费：窗口滑过、计数回落 0，指标自然恢复。
//
// 与 Telegraf 的边界（AGENT.md R11）：这里采的是**运维事实**，不是指标曲线，
// 因此走 Agent 心跳上报到 PostgreSQL，不写 InfluxDB measurement。
//
// 采不到就**不报**：任何一项采集失败都不出现在结果里（而不是补 0）。
// 补 0 会让「采不到」伪装成「一切正常」，这是监控里最危险的一类假阴性。
package eventcount

import (
	"context"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 指标标识：与 webserver 侧 resourcealert 的 MetricXxx 常量严格一致。
const (
	// MetricOOMCount OOM 事件数。
	MetricOOMCount = "oom_count"
	// MetricFSErrorCount 文件系统错误数。
	MetricFSErrorCount = "fs_error_count"
	// MetricHWErrorCount 硬件错误数。
	MetricHWErrorCount = "hw_error_count"
	// MetricReadonlyFS 只读文件系统数。
	MetricReadonlyFS = "readonly_fs"
	// MetricDockerDown Docker 服务不可用（1 表示不可用）。
	MetricDockerDown = "docker_down"
	// MetricContainerCrash 容器异常退出数。
	MetricContainerCrash = "container_crash"
	// MetricNTPOffset NTP 时间偏移（秒，取绝对值）。
	MetricNTPOffset = "ntp_offset"
)

// 采集间隔：内核日志与容器状态的变化粒度是「分钟」级，30 秒足够，
// 与 systeminfo 的刷新节奏一致（两者共用同一心跳周期）。
const refreshInterval = 30 * time.Second

// eventSpec 描述一类从内核日志里统计的事件。
type eventSpec struct {
	// key 指标标识。
	key string
	// window 统计窗口（滚动）。
	window time.Duration
	// patterns 命中任一关键字即计一次（全部小写匹配）。
	patterns []string
	// excludes 命中任一关键字则不计（用于压掉误报）。
	excludes []string
}

// eventSpecs 是内核日志类事件的统计口径。
//
// 窗口长度按「误报代价」而非「发现速度」确定：
//   - OOM 与文件系统错误是硬故障，1 小时窗口既能避免抖动又不会漏；
//   - 硬件错误（MCE/EDAC/PCIe）往往是间歇性的，窗口拉到 24 小时，
//     否则一天里零星几条会被滚动窗口切掉，永远凑不满阈值。
var eventSpecs = []eventSpec{
	{
		key:      MetricOOMCount,
		window:   time.Hour,
		patterns: []string{"out of memory", "oom-kill", "killed process"},
		excludes: []string{"oom_score_adj"},
	},
	{
		key:    MetricFSErrorCount,
		window: time.Hour,
		patterns: []string{
			"ext4-fs error", "ext4-fs (", "xfs (", "xfs filesystem",
			"remounting filesystem read-only", "i/o error", "buffer i/o error",
			"journal has aborted", "metadata_csum", "unexpected inconsistency",
		},
		excludes: []string{"recovering journal", "clean, "},
	},
	{
		key:    MetricHWErrorCount,
		window: 24 * time.Hour,
		// 只匹配「真的报错了」的特征串，不用 edac / mce: 这类**驱动名**做关键字。
		//
		// 踩过的坑（本机实测）：patterns 里写 "edac" 会命中内核启动时的
		// `EDAC MC: Ver: 3.0.0`（EDAC 驱动加载的版本声明行），于是每台装了 EDAC 的
		// 机器一上线就带一条「硬件错误 1 次」，永久挂着一个查不出原因的告警。
		// 同类误命中还有 `mce: CPU supports 0 MCE banks`、`AER: enabled with IRQ`、
		// `mce: CPU0: Thermal monitoring enabled` —— 全是初始化日志。
		patterns: []string{
			"[hardware error]",                    // MCE 标准前缀：mce: [Hardware Error]: ...
			"machine check events logged",         // MCE 事件落盘
			"machine check exception",             // MCE 异常
			"aer: corrected error",                // PCIe 可纠正错误
			"aer: uncorrected",                    // PCIe 不可纠正错误
			"pcie bus error: severity=",           // 带严重级别的真实总线错误
			"corrected error received",            // AER 收到可纠正错误
			"uncorrected error received",          // AER 收到不可纠正错误
			"thermal event",                       // 过热事件
			"cpu clock throttled",                 // 真实的降频节流
			"package temperature above threshold", // 封装温度越限
		},
		excludes: []string{
			"edac mc: ver",               // EDAC 驱动版本声明
			"giving out device",          // EDAC 注册 MC 控制器
			"aer: enabled",               // AER 启用（含 "AER: PCIe Bus Error reporting enabled"）
			"thermal monitoring enabled", // MCE 热监控启用
			"mce: cpu supports",          // MCE bank 能力探测
		},
	},
}

// Collector 是事件型指标的采集器。
//
// 内部维护一个「事件时间点」的滚动队列（按开机后的单调秒数记录），
// 每次心跳读取时按窗口统计条数。用单调时间而非墙钟时间，
// 是为了让 NTP 校时（可能一次跳几秒到几分钟）不会把窗口算错。
type Collector struct {
	mu sync.RWMutex
	// events 每类事件在窗口内的时间点（开机后秒数，单调递增）。
	events map[string][]float64
	// lastBootSec 上次采集时的开机秒数，用于判断是否发生过重启。
	lastBootSec float64
	// lastSeenStamp 已消费过的最大日志时间戳（开机秒数）。
	//
	// dmesg 每次返回整个环形缓冲区，不设水位线会把同一条 OOM 每 30 秒重复计一次，
	// 1 小时窗口能虚报出上百次。水位线跨指标共享，一条日志只被消费一次。
	lastSeenStamp float64
	// state 最近一次采集结果（心跳读取）。
	state map[string]float64
	// lastError 最近一次采集失败原因（仅用于日志与排查，不上报）。
	lastError string
}

// New 创建事件型指标采集器。
//
// 返回 Returns:
//   - collector (*Collector): 采集器。
func New() *Collector {
	return &Collector{
		events: make(map[string][]float64, len(eventSpecs)+4),
		state:  make(map[string]float64, len(eventSpecs)+4),
	}
}

// Run 常驻采集，直到 ctx 取消。
//
// 参数 Parameters:
//   - ctx (context.Context): 生命周期上下文。
func (c *Collector) Run(ctx context.Context) {
	c.Refresh(ctx)
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.Refresh(ctx)
		}
	}
}

// Refresh 执行一轮采集。
//
// 参数 Parameters:
//   - ctx (context.Context): 采集上下文（命令类采集会带超时）。
func (c *Collector) Refresh(ctx context.Context) {
	result := make(map[string]float64, len(eventSpecs)+4)
	failures := make([]string, 0, 4)

	bootSec, bootOK := uptimeSeconds()
	if runtime.GOOS == "linux" {
		if bootOK {
			if counts, err := c.collectKernelEvents(ctx, bootSec); err != nil {
				failures = append(failures, "内核日志: "+err.Error())
			} else {
				for key, value := range counts {
					result[key] = value
				}
			}
		} else {
			failures = append(failures, "内核日志: 无法读取开机时长")
		}
		if value, ok := readonlyFilesystems(); ok {
			result[MetricReadonlyFS] = value
		} else {
			failures = append(failures, "只读文件系统: /proc/self/mounts 不可读")
		}
		if down, crash, ok := dockerState(ctx); ok {
			result[MetricDockerDown] = down
			result[MetricContainerCrash] = crash
		}
	}
	if offset, ok := ntpOffset(ctx); ok {
		result[MetricNTPOffset] = math.Abs(offset)
	} else {
		failures = append(failures, "NTP: 未找到可用的时间同步查询工具")
	}

	c.mu.Lock()
	c.state = result
	if len(failures) > 0 {
		c.lastError = strings.Join(failures, "; ")
	} else {
		c.lastError = ""
	}
	c.mu.Unlock()
}

// Snapshot 返回最近一次采集结果（副本）。
//
// 返回 Returns:
//   - metrics (map[string]float64): 指标值；采集失败的项不会出现。
func (c *Collector) Snapshot() map[string]float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	metrics := make(map[string]float64, len(c.state))
	for key, value := range c.state {
		metrics[key] = value
	}
	return metrics
}

// LastError 返回最近一次采集的失败原因（为空表示全部成功）。
//
// 返回 Returns:
//   - message (string): 失败原因。
func (c *Collector) LastError() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastError
}

// collectKernelEvents 从内核日志统计窗口内的事件次数。
//
// 参数 Parameters:
//   - ctx (context.Context): 采集上下文。
//   - bootSec (float64): 当前开机秒数。
//
// 返回 Returns:
//   - counts (map[string]float64): 各指标在窗口内的次数。
//   - err (error): 内核日志不可读时返回非 nil。
func (c *Collector) collectKernelEvents(ctx context.Context, bootSec float64) (map[string]float64, error) {
	lines, err := kernelLog(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// 重启检测：开机秒数变小说明中间重启过，旧事件的开机秒数没有可比性。
	if bootSec < c.lastBootSec {
		c.events = make(map[string][]float64, len(eventSpecs)+4)
	}
	c.lastBootSec = bootSec

	for _, line := range lines {
		// 只处理「上次采集之后」的新行：dmesg 每次返回整个缓冲区，
		// 不按时间切分会把同一条 OOM 每 30 秒重复计一次。
		stamp, ok := lineStamp(line)
		if !ok || stamp <= c.lastSeenStamp {
			continue
		}
		lower := strings.ToLower(line)
		for _, spec := range eventSpecs {
			if !matches(lower, spec.patterns, spec.excludes) {
				continue
			}
			c.events[spec.key] = append(c.events[spec.key], stamp)
		}
	}
	// lastSeenStamp 单独记录：它必须跨指标共享，否则一条行会被多个指标重复消费。
	if maxStamp, ok := maxLineStamp(lines); ok && maxStamp > c.lastSeenStamp {
		c.lastSeenStamp = maxStamp
	}

	counts := make(map[string]float64, len(eventSpecs))
	for _, spec := range eventSpecs {
		c.events[spec.key] = prune(c.events[spec.key], bootSec-float64(spec.window/time.Second))
		counts[spec.key] = float64(len(c.events[spec.key]))
	}
	return counts, nil
}

// matches 判断一行日志是否命中口径。
//
// 参数 Parameters:
//   - line (string): 已转小写的日志行。
//   - patterns ([]string): 命中关键字。
//   - excludes ([]string): 排除关键字。
//
// 返回 Returns:
//   - hit (bool): 是否计一次。
func matches(line string, patterns, excludes []string) bool {
	for _, exclude := range excludes {
		if strings.Contains(line, exclude) {
			return false
		}
	}
	for _, pattern := range patterns {
		if strings.Contains(line, pattern) {
			return true
		}
	}
	return false
}

// prune 丢弃窗口外的时间点，保持队列有界。
//
// 参数 Parameters:
//   - stamps ([]float64): 开机秒数列表（升序）。
//   - floor (float64): 窗口下界。
//
// 返回 Returns:
//   - kept ([]float64): 窗口内的时间点。
func prune(stamps []float64, floor float64) []float64 {
	index := 0
	for index < len(stamps) && stamps[index] < floor {
		index++
	}
	if index == 0 {
		return stamps
	}
	return append(stamps[:0], stamps[index:]...)
}

// uptimeSeconds 读取开机时长（秒）。
//
// 返回 Returns:
//   - seconds (float64): 开机秒数。
//   - ok (bool): 读取成功。
func uptimeSeconds() (float64, bool) {
	data, err := readFile("/proc/uptime")
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, false
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, false
	}
	return seconds, true
}
