package perception

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// maxHashFileBytes 单文件内容对比上限（对标 OpsMini maxTrackedFileSize = 2MB）。
//
// 放在公共文件而不是 sources_linux.go：Windows 构建也要引用这个默认值。
const maxHashFileBytes = 2 << 20

// defaultLogGrowthBytesPerMin 是日志增长的硬阈值（20MB/min，对齐 OpsMini）。
const defaultLogGrowthBytesPerMin = 20 << 20

// Options 控制感知采集层。
type Options struct {
	// Enabled 总开关（config: perception.enabled）。
	Enabled bool
	// Interval 配置文件周期扫描间隔（config: perception.interval，默认 5m）。
	Interval time.Duration
	// StateDir 快照与队列目录（<state>/perception）。
	StateDir string
	// ExtraFiles 额外监视的文件（config: perception.extra_files）。
	ExtraFiles []string
	// AuthFailBurst 登录失败爆发阈值（同源 IP 窗口内次数）。
	AuthFailBurst int

	// WatchDirs 监视目录清单（中心下发；空则使用当前平台内置默认清单）。
	WatchDirs []string
	// Realtime 是否启用文件实时通道（fsnotify）。关闭后只按 Interval 周期扫描。
	Realtime bool
	// ExcludeGlobs 额外排除模式（追加到默认排除表，永不覆盖硬黑名单）。
	ExcludeGlobs []string
	// MaxFileBytes 单文件内容对比上限（字节；超过只记存在性）。默认 2MB。
	MaxFileBytes int64

	// Sources 六源独立开关：key 为 config / package / service / account /
	// firewall / cron；另加安全信号源 proc / log / file（事件中心对齐 OpsMini
	// 的六类信号）。缺省（或键不存在）视为启用。
	Sources map[string]bool

	// LogPaths 日志增长检测的扫描根目录（仅 Linux；空则用平台默认）。
	LogPaths []string
	// WebRoots WebShell 检测的文档根目录（仅 Linux；空则用平台默认）。
	WebRoots []string
	// LogGrowthBytesPerMin 日志增长硬阈值（bytes/min，超过直接产信号）。
	LogGrowthBytesPerMin int64
	// LogGrowthSigma 软阈值（EWMA 偏差 σ 倍数，连续 2 次超阈值产信号）。
	LogGrowthSigma float64

	// ServiceInterval 服务轮询间隔（默认 60s）。
	ServiceInterval time.Duration
	// AccountInterval 账号快照间隔（默认 30s）。
	AccountInterval time.Duration
	// CronInterval 定时任务快照间隔（默认 60s）。
	CronInterval time.Duration
	// FirewallInterval 防火墙快照间隔（默认 1m）。
	FirewallInterval time.Duration
	// PackageInterval 软件包清单快照间隔（默认 5m）。
	PackageInterval time.Duration
	// PkgLogInterval 包管理日志 tail 间隔（默认 30s）。
	PkgLogInterval time.Duration

	// IgnorePatterns 用户忽略规则（glob，支持 **；只作用于文件源，只能追加排除）。
	IgnorePatterns []string
}

// DefaultOptions 返回缺省配置。
func DefaultOptions(stateDirectory string) Options {
	return Options{
		Enabled:          true,
		Interval:         5 * time.Minute,
		StateDir:         filepath.Join(stateDirectory, "perception"),
		AuthFailBurst:    20,
		Realtime:         true,
		ExcludeGlobs:     defaultExcludeGlobs(),
		MaxFileBytes:     maxHashFileBytes,
		Sources:          defaultSources(),
		ServiceInterval:  60 * time.Second,
		AccountInterval:  30 * time.Second,
		CronInterval:     60 * time.Second,
		FirewallInterval: 1 * time.Minute,
		PackageInterval:  30 * time.Minute,
		PkgLogInterval:   30 * time.Second,
	}
}

// defaultSources 返回默认开关表：六源 + 安全信号源全开。
func defaultSources() map[string]bool {
	return map[string]bool{
		ChangeKindConfig:   true,
		ChangeKindPackage:  true,
		ChangeKindService:  true,
		ChangeKindAccount:  true,
		ChangeKindFirewall: true,
		ChangeKindCron:     true,
		SignalKindProc:     true,
		SignalKindLog:      true,
		SignalKindFile:     true,
		SignalKindNet:      true,
		SignalKindAuth:     true,
	}
}

// normalizeOptions 补齐零值并收敛越界项。
//
// 参数 Parameters:
//   - opts (*Options): 待规整的配置。
func normalizeOptions(opts *Options) {
	if opts.Interval <= 0 {
		opts.Interval = 5 * time.Minute
	}
	if opts.AuthFailBurst <= 0 {
		opts.AuthFailBurst = 20
	}
	if opts.ServiceInterval <= 0 {
		opts.ServiceInterval = 60 * time.Second
	}
	if opts.AccountInterval <= 0 {
		opts.AccountInterval = 30 * time.Second
	}
	if opts.CronInterval <= 0 {
		opts.CronInterval = 60 * time.Second
	}
	if opts.FirewallInterval <= 0 {
		opts.FirewallInterval = 1 * time.Minute
	}
	if opts.PackageInterval <= 0 {
		opts.PackageInterval = 30 * time.Minute
	}
	if opts.PkgLogInterval <= 0 {
		opts.PkgLogInterval = 30 * time.Second
	}
	if len(opts.Sources) == 0 {
		opts.Sources = defaultSources()
	}
	if opts.MaxFileBytes <= 0 {
		opts.MaxFileBytes = maxHashFileBytes
	}
	if opts.LogGrowthBytesPerMin <= 0 {
		opts.LogGrowthBytesPerMin = defaultLogGrowthBytesPerMin
	}
	if opts.LogGrowthSigma <= 0 {
		opts.LogGrowthSigma = 3
	}
}

// sourceEnabled 判断某类变更源是否启用（缺省启用）。
//
// 参数 Parameters:
//   - opts (Options): 配置。
//   - kind (string): 变更类型。
//
// 返回 Returns:
//   - enabled (bool): 是否启用。
func sourceEnabled(opts Options, kind string) bool {
	if len(opts.Sources) == 0 {
		return true
	}
	enabled, ok := opts.Sources[kind]
	if !ok {
		return true
	}
	return enabled
}

// namedSource 是一个采集源：名字用于快照文件与日志，kind 是变更类型。
//
// kind 显式声明而不是从 name 推导：新增采集源时忘记映射会静默落进 config 类，
// 复核权重与前端分组都会错，而这种错在测试里看不出来。
type namedSource struct {
	name string
	kind string
	// silent 只更新基线快照、不产出变更信号。
	//
	// 用于软件包清单快照：OpsMini 的 snapshotPackages 只刷新基线，真正的包变更
	// 由 pkglog（30s tail）事件式产出；清单对比只在日志缺失/轮转时兜底，
	// 不应该每 5 分钟把整份包列表的差异刷成变更。
	silent bool
	run    func(opts Options) (Snapshot, error)
}

// Worker 周期执行采集源，把 diff 出的信号写入本地队列。
// 传输层（transport）负责取队列上报、成功后提交。
type Worker struct {
	// opt 当前配置（原子指针）：中心下发 ChangeSettings 时可热更新，
	// 各源调度循环每轮读取最新值，不必重建 goroutine。
	opt      atomic.Pointer[Options]
	queue    *Queue
	contents *contentStore // 上轮脱敏正文（文件源内容级 diff 用）
	// fileMu 串行化文件源扫描：实时通道与周期扫描都会调 collectFiles，
	// 两者并发会同时读写同一份快照，导致其中一轮的变更被覆盖丢失。
	fileMu sync.Mutex
	// snapshots 本机变更前快照存储（回滚用）。
	snapshots *snapshotStore
}

// NewWorker 构建感知 Worker（不启动协程）。
func NewWorker(opts Options) *Worker {
	normalizeOptions(&opts)
	worker := &Worker{
		queue:     NewQueue(opts.StateDir),
		contents:  newContentStore(opts.StateDir),
		snapshots: newSnapshotStore(opts.StateDir),
	}
	worker.opt.Store(&opts)
	return worker
}

// Queue 暴露本地信号队列给传输层（Peek/Commit）。
func (w *Worker) Queue() *Queue { return w.queue }

// Options 返回当前生效的配置副本。
//
// 返回 Returns:
//   - opts (Options): 配置副本。
func (w *Worker) Options() Options {
	if current := w.opt.Load(); current != nil {
		return *current
	}
	return Options{}
}

// UpdateOptions 热更新配置（中心下发 ChangeSettings 时调用）。
//
// 只影响后续调度：各源循环每轮重新读配置，所以开关/周期在下一轮生效；
// 实时通道在下一个事件到来时判断 Realtime 开关。不重建 goroutine，
// 避免重建期间漏采。
//
// 参数 Parameters:
//   - next (Options): 新配置。
func (w *Worker) UpdateOptions(next Options) {
	current := w.Options()
	// StateDir 等本地路径以进程启动时的值为准，不接受中心下发覆盖。
	next.StateDir = current.StateDir
	next.ExtraFiles = current.ExtraFiles
	next.AuthFailBurst = current.AuthFailBurst
	next.Enabled = current.Enabled
	// LogPaths / WebRoots / 增长阈值来自 agent.yaml（本地运维面），中心
	// 采集设置不管这些。
	next.LogPaths = current.LogPaths
	next.WebRoots = current.WebRoots
	next.LogGrowthBytesPerMin = current.LogGrowthBytesPerMin
	next.LogGrowthSigma = current.LogGrowthSigma
	if len(next.WatchDirs) == 0 {
		next.WatchDirs = current.WatchDirs
	}
	if next.IgnorePatterns == nil {
		next.IgnorePatterns = current.IgnorePatterns
	}
	normalizeOptions(&next)
	w.opt.Store(&next)
	logf("perception options updated (realtime=%v sources=%v exclude=%d)", next.Realtime, next.Sources, len(next.ExcludeGlobs))
}

// SourceStatus 返回六源是否启用（运行中）的映射，用于心跳上报给中心采集状态卡。
func (w *Worker) SourceStatus() map[string]bool {
	opts := w.Options()
	status := make(map[string]bool, len(sourceOrder))
	for _, kind := range sourceOrder {
		status[kind] = sourceEnabled(opts, kind)
	}
	return status
}

// SourceStatusJSON 返回六源状态的 JSON 串（写入心跳 change_sources_json）。
func (w *Worker) SourceStatusJSON() string {
	encoded, err := json.Marshal(w.SourceStatus())
	if err != nil {
		return ""
	}
	return string(encoded)
}

// Capabilities 返回感知信号能力表（平台支持 × 管理员开关 × 运行时可用性），
// 供心跳上报与本地诊断。
func (w *Worker) Capabilities() []Capability {
	if w == nil {
		return capabilitiesOf(DefaultOptions(""))
	}
	return capabilitiesOf(w.Options())
}

// CapabilitiesJSON 返回能力表 JSON（写入心跳 perception_capabilities_json）。
// 空 worker（感知未启用）返回空串，中心据此回退到按平台推断。
func (w *Worker) CapabilitiesJSON() string {
	if w == nil {
		return ""
	}
	caps := w.Capabilities()
	encoded, err := json.Marshal(caps)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// RestoreChange 执行中心下发的回滚请求（本机按快照写回）。
func (w *Worker) RestoreChange(objectKey, snapshotID, confirm string) (string, error) {
	if w == nil || w.snapshots == nil {
		return "", fmt.Errorf("快照存储未就绪")
	}
	return w.snapshots.Restore(objectKey, snapshotID, confirm)
}

// Run 阻塞运行：先立即做一轮全源采集（首轮建基线），随后各源按自己的周期独立调度。
func (w *Worker) Run(ctx context.Context) {
	opts := w.Options()
	if !opts.Enabled {
		return
	}
	w.snapshots.Prune(snapshotRetentionDays)
	logf("worker started (file=%s service=%s account=%s firewall=%s pkg=%s pkglog=%s state=%s)",
		opts.Interval, opts.ServiceInterval, opts.AccountInterval, opts.FirewallInterval,
		opts.PackageInterval, opts.PkgLogInterval, opts.StateDir)
	// 首轮全源基线：必须在启动各源循环之前完成，否则每个源的首轮都会把
	// 「首次观测」当成变更上报（各源自己 saveSnapshot 时 first=true 会跳过，但
	// 并发下两个 goroutine 同时读同一个空快照会重复建基线）。
	w.collectOnce()
	// 注意必须 go：Linux 上 authwatch 是阻塞的 10s ticker 循环，
	// 同步调用会卡死后续的周期采集 ticker（2026-12-14 在 .18 上踩过的坑）。
	if sourceEnabled(opts, SignalKindAuth) {
		go startAuthWatch(ctx, opts, func(signals []Signal) {
			if err := w.queue.Append(signals); err != nil {
				logf("append auth signals: %v", err)
			}
		})
	}
	// 异常外联检测：20s 一轮的秒级源，同样必须 go。
	if sourceEnabled(opts, SignalKindNet) {
		go startNetWatch(ctx, opts, func(signals []Signal) {
			if err := w.queue.Append(signals); err != nil {
				logf("append net signals: %v", err)
			}
		})
	}
	// 进程异常检测（跨平台 gopsutil）：2s 一轮。
	if sourceEnabled(opts, SignalKindProc) {
		go startProcWatch(ctx, opts, func(signals []Signal) {
			if err := w.queue.Append(signals); err != nil {
				logf("append proc signals: %v", err)
			}
		})
	}
	// 日志增长检测（仅 Linux；其它平台 no-op，能力声明会如实说明）。
	if sourceEnabled(opts, SignalKindLog) {
		go startLogWatch(ctx, opts, func(signals []Signal) {
			if err := w.queue.Append(signals); err != nil {
				logf("append log signals: %v", err)
			}
		})
	}
	// 文件安全检测（Linux：WebShell + authorized_keys；Windows：关键文件 FIM）。
	if sourceEnabled(opts, SignalKindFile) {
		go startFileWatchScan(ctx, opts, func(signals []Signal) {
			if err := w.queue.Append(signals); err != nil {
				logf("append file signals: %v", err)
			}
		})
	}
	// 文件源实时通道（fsnotify，200ms 防抖）：只靠 5 分钟周期扫描的话，
	// 运维改完 /etc/hosts 当场刷新看不到变更，会认为采集没工作。
	go w.startFileWatch(ctx)
	// 文件源周期兜底扫描（实时通道漏事件时的安全网）。
	go w.runFileLoop(ctx)
	// 其余采集源：各自独立的调度循环（对齐 OpsMini 的 per-source ticker）。
	for _, src := range builtinSources(opts) {
		src := src
		go w.runSnapshotLoop(ctx, src)
	}
	<-ctx.Done()
}

// runFileLoop 按配置的周期扫描文件源（实时通道之外的兜底）。
//
// 参数 Parameters:
//   - ctx (context.Context): 生命周期上下文。
func (w *Worker) runFileLoop(ctx context.Context) {
	for {
		opts := w.Options()
		timer := time.NewTimer(opts.Interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			if !sourceEnabled(w.Options(), ChangeKindConfig) {
				continue
			}
			signals := w.collectFiles()
			if len(signals) > 0 {
				if err := w.queue.Append(signals); err != nil {
					logf("append file signals: %v", err)
				}
			}
		}
	}
}

// runSnapshotLoop 驱动单个快照源的独立调度循环。
//
// 参数 Parameters:
//   - ctx (context.Context): 生命周期上下文。
//   - src (namedSource): 采集源。
func (w *Worker) runSnapshotLoop(ctx context.Context, src namedSource) {
	for {
		opts := w.Options()
		timer := time.NewTimer(intervalFor(src.name, opts))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			current := w.Options()
			if !sourceEnabled(current, src.kind) {
				continue
			}
			if src.name == "pkglog" {
				w.collectPkgLog(current)
				continue
			}
			w.collectSnapshot(src, current)
		}
	}
}

// intervalFor 返回某采集源的调度间隔。
//
// 参数 Parameters:
//   - name (string): 采集源名。
//   - opts (Options): 配置。
//
// 返回 Returns:
//   - interval (time.Duration): 间隔。
func intervalFor(name string, opts Options) time.Duration {
	switch name {
	case "firewall":
		return opts.FirewallInterval
	case "services":
		return opts.ServiceInterval
	case "packages":
		return opts.PackageInterval
	case "accounts":
		return opts.AccountInterval
	case "cron":
		return opts.CronInterval
	case "pkglog":
		return opts.PkgLogInterval
	}
	return opts.Interval
}

// collectSnapshot 执行单个快照源的一轮采集：运行 → 与上一轮 diff → 入队。
//
// 参数 Parameters:
//   - src (namedSource): 采集源。
//   - opts (Options): 当前配置。
//
// collectPkgLog 执行一轮包管理日志采集（每条日志一条变更信号）。
func (w *Worker) collectPkgLog(opts Options) {
	signals := collectPkgLogSignals(opts)
	if len(signals) == 0 {
		return
	}
	logf("source pkglog produced %d signals", len(signals))
	if err := w.queue.Append(signals); err != nil {
		logf("append pkglog signals: %v", err)
	}
}

func (w *Worker) collectSnapshot(src namedSource, opts Options) {
	cur, err := src.run(opts)
	if err != nil {
		logf("source %s: %v", src.name, err)
		return
	}
	if cur == nil {
		return
	}
	if src.silent {
		saveSnapshot(opts.StateDir, src.name, cur)
		return
	}
	prev := loadSnapshot(opts.StateDir, src.name)
	diffSignals, first := diff(src.name, src.kind, src.name, prev, cur)
	saveSnapshot(opts.StateDir, src.name, cur)
	if first {
		logf("source %s baseline recorded (%d items)", src.name, len(cur))
		return
	}
	if len(diffSignals) == 0 {
		return
	}
	logf("source %s produced %d signals", src.name, len(diffSignals))
	if err := w.queue.Append(diffSignals); err != nil {
		logf("append signals: %v", err)
	}
}

// collectOnce 执行一轮全部采集源（仅用于启动时的首轮基线）。
// files 源走内容级 diff 专用路径，其余源走通用哈希对比。
func (w *Worker) collectOnce() {
	opts := w.Options()
	var signals []Signal
	if sourceEnabled(opts, ChangeKindConfig) {
		signals = append(signals, w.collectFiles()...)
	}
	for _, src := range builtinSources(opts) {
		if !sourceEnabled(opts, src.kind) {
			continue
		}
		if src.name == "pkglog" {
			signals = append(signals, collectPkgLogSignals(opts)...)
			continue
		}
		cur, err := src.run(opts)
		if err != nil {
			logf("source %s: %v", src.name, err)
			continue
		}
		if cur == nil {
			continue
		}
		if src.silent {
			saveSnapshot(opts.StateDir, src.name, cur)
			continue
		}
		prev := loadSnapshot(opts.StateDir, src.name)
		diffSignals, first := diff(src.name, src.kind, src.name, prev, cur)
		saveSnapshot(opts.StateDir, src.name, cur)
		if first {
			logf("source %s baseline recorded (%d items)", src.name, len(cur))
			continue
		}
		if len(diffSignals) > 0 {
			logf("source %s produced %d signals", src.name, len(diffSignals))
		}
		signals = append(signals, diffSignals...)
	}
	if len(signals) == 0 {
		return
	}
	if err := w.queue.Append(signals); err != nil {
		logf("append signals: %v", err)
	}
}

// triggerFileScan 在实时事件后跑一轮文件 diff 并入队。
//
// 与周期扫描共用 collectFiles（同一把互斥锁串行），因此不会出现
// 「实时通道与周期扫描同时写快照导致丢事件」的竞态。
func (w *Worker) triggerFileScan() {
	signals := w.collectFiles()
	if len(signals) == 0 {
		return
	}
	if err := w.queue.Append(signals); err != nil {
		logf("append realtime signals: %v", err)
	}
}
