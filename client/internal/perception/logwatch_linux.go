//go:build linux

// 日志异常增长检测（对标 OpsMini sentinel/logwatch）：
// 周期采样 /var/log 下日志文件的大小增量，换算成 bytes/min 与「按小时桶的
// EWMA 基线」比较；连续 2 次超 σ（或一次硬阈值突破）产出 log_growth 信号。
// 信号附带尾部 8KB 的模板归一化分析（错误关键字、单一模板占比）与持有进程。
//
// 与 OpsMini 的差异：基线状态持久化在 state/perception/logwatch.json（OpsMini
// 存 CollectorBaseline 表）——Agent 重启不重学，重启后最初几分钟是最容易
// 误报的窗口。基线带 7 天 TTL：描述「另一辈子主机」的旧基线会产出自信的胡话。

package perception

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// logWatchInterval 是采样间隔（对齐 OpsMini 10s）。
const logWatchInterval = 10 * time.Second

// logBaselineTTL 是持久化基线的有效期。
const logBaselineTTL = 7 * 24 * time.Hour

// logBaselineSaveInterval 是基线回写的最小间隔（采样 10s 一次，落盘最多 1min 一次）。
const logBaselineSaveInterval = time.Minute

// logScanFileCap 是单轮扫描的日志文件数上限（对齐 OpsMini 200）。
const logScanFileCap = 200

// logTailBytes / logTailLines 是尾部模板分析的取样窗口。
const (
	logTailBytes = 8 << 10
	logTailLines = 40
)

// logMinSize 只看 ≥4KB 的文件（更小的还谈不上「增长」）。
const logMinSize = 4096

// skipLogs 是伪文件（稀疏或二进制记账文件），绝不能当作增长中的应用日志。
var skipLogs = map[string]bool{
	"lastlog": true, "wtmp": true, "btmp": true, "utmp": true, "faillog": true,
}

// ewma 是带方差估计的指数加权移动平均（对标 OpsMini helpers.go 的 ewma）。
type ewma struct {
	Mean    float64 `json:"mean"`
	Var     float64 `json:"var"`
	Samples int     `json:"samples"`
}

const ewmaAlpha = 0.3

func (e *ewma) update(v float64) {
	if e.Samples == 0 {
		e.Mean = v
		e.Samples = 1
		return
	}
	diff := v - e.Mean
	e.Mean += ewmaAlpha * diff
	e.Var = (1 - ewmaAlpha) * (e.Var + ewmaAlpha*diff*diff)
	e.Samples++
}

func (e *ewma) sigma() float64 {
	if e.Var <= 0 {
		return 0
	}
	// 牛顿法开方，10 轮足够。
	x := e.Var
	for i := 0; i < 20; i++ {
		x = 0.5 * (x + e.Var/x)
	}
	return x
}

// logFileState 是单个日志文件的观测状态。
type logFileState struct {
	Size    int64              `json:"size"`
	Inode   uint64             `json:"inode"`
	Base    map[int]*ewma      `json:"base"` // 小时桶 → 增长速率基线（bytes/min）
	Strikes int                `json:"-"`
	SeenAt  time.Time          `json:"seenAt"`
}

// logWatchPersisted 是落盘的状态文件结构。
type logWatchPersisted struct {
	// SavedAt 用于 TTL 判断：过期基线整体作废。
	SavedAt time.Time                `json:"savedAt"`
	Files   map[string]*logFileState `json:"files"`
}

// logWatcher 检测日志异常增长。
type logWatcher struct {
	opts    Options
	mu      sync.Mutex
	states  map[string]*logFileState
	lastRun time.Time
}

// startLogWatch 是平台入口（worker 调用）。
func startLogWatch(ctx context.Context, opts Options, out func([]Signal)) {
	if out == nil {
		return
	}
	w := &logWatcher{opts: opts, states: map[string]*logFileState{}}
	w.loadState()
	w.Run(ctx, out)
}

func (w *logWatcher) statePath() string {
	return filepath.Join(w.opts.StateDir, "logwatch.json")
}

// loadState 恢复持久化基线（过期整体作废）。
func (w *logWatcher) loadState() {
	b, err := os.ReadFile(w.statePath())
	if err != nil {
		return
	}
	var st logWatchPersisted
	if err := json.Unmarshal(b, &st); err != nil {
		return
	}
	if time.Since(st.SavedAt) > logBaselineTTL {
		return
	}
	if st.Files != nil {
		w.states = st.Files
	}
}

// saveState 原子写回基线（临时文件 + rename）。
func (w *logWatcher) saveState() {
	if err := os.MkdirAll(w.opts.StateDir, 0o700); err != nil {
		return
	}
	// 样本数 <3 的基线是噪声，落盘只会让下一次启动「看起来更有据」。
	files := make(map[string]*logFileState, len(w.states))
	for path, st := range w.states {
		kept := make(map[int]*ewma, len(st.Base))
		for bucket, e := range st.Base {
			if e.Samples >= 3 {
				kept[bucket] = e
			}
		}
		clone := *st
		clone.Base = kept
		files[path] = &clone
	}
	b, err := json.Marshal(&logWatchPersisted{SavedAt: time.Now(), Files: files})
	if err != nil {
		return
	}
	tmp := w.statePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, w.statePath())
}

// Run 周期采样直到 ctx 取消。
func (w *logWatcher) Run(ctx context.Context, out func([]Signal)) {
	t := time.NewTicker(logWatchInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			w.mu.Lock()
			w.saveState()
			w.mu.Unlock()
			return
		case <-t.C:
			w.scan(logWatchInterval, out)
			if time.Since(w.lastRun) >= logBaselineSaveInterval {
				w.lastRun = time.Now()
				w.mu.Lock()
				w.saveState()
				w.mu.Unlock()
			}
		}
	}
}

// candidates 列出配置根目录下的候选日志文件（有界）。
func (w *logWatcher) candidates() []string {
	roots := w.opts.LogPaths
	if len(roots) == 0 {
		roots = defaultLogPaths()
	}
	var out []string
	for _, root := range roots {
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil {
				return nil
			}
			if info.IsDir() {
				// 不进入 journal 二进制存储与归档目录。
				switch filepath.Base(path) {
				case "journal", "private", "old":
					return filepath.SkipDir
				}
				return nil
			}
			if !info.Mode().IsRegular() || info.Size() < logMinSize {
				return nil
			}
			name := filepath.Base(path)
			if skipLogs[name] || strings.HasSuffix(name, ".gz") || strings.HasSuffix(name, ".xz") ||
				strings.HasSuffix(name, ".1") || strings.HasSuffix(name, ".2") {
				return nil
			}
			if !strings.Contains(strings.ToLower(name), "log") {
				return nil
			}
			if len(out) >= logScanFileCap {
				return filepath.SkipAll
			}
			out = append(out, path)
			return nil
		})
	}
	return out
}

func (w *logWatcher) scan(interval time.Duration, out func([]Signal)) {
	files := w.candidates()
	now := time.Now()
	hour := now.Hour()
	hardBytes := w.opts.LogGrowthBytesPerMin
	if hardBytes <= 0 {
		hardBytes = 20 << 20
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	var signals []Signal
	for _, path := range files {
		st, err := os.Stat(path)
		if err != nil || st.IsDir() {
			continue
		}
		inode := logInodeOf(st)
		prev := w.states[path]
		if prev == nil || prev.Inode != inode || st.Size() < prev.Size {
			// 首次观测或轮转：从当前大小重新起算，但保留已学到的基线——
			// 基线属于「这个文件的角色」（nginx 日志轮转后还是 nginx 日志），
			// 不属于 inode。
			base := map[int]*ewma{}
			if prev != nil && prev.Base != nil {
				base = prev.Base
			}
			w.states[path] = &logFileState{Size: st.Size(), Inode: inode, Base: base, SeenAt: now}
			continue
		}
		delta := st.Size() - prev.Size
		prev.Size = st.Size()
		prev.SeenAt = now
		if delta <= 0 {
			prev.Strikes = 0
			continue
		}

		perMin := float64(delta) * float64(time.Minute) / float64(interval)
		b := prev.Base[hour]
		if b == nil {
			b = &ewma{}
			prev.Base[hour] = b
		}
		var deviation float64
		if b.Samples >= 5 {
			sigma := b.sigma()
			if sigma < 4096 {
				sigma = 4096
			}
			deviation = (perMin - b.Mean) / sigma
		}
		// 硬阈值突破在全新文件上也是紧急事件：不藏在学习期后面。
		// 其余情况等基线成型（≥20 样本）再判断。
		hard := int64(perMin) >= hardBytes
		if b.Samples < 20 && !hard {
			b.update(perMin)
			prev.Strikes = 0
			continue
		}
		soft := b.Samples >= 20 && deviation >= w.opts.LogGrowthSigma
		if hard || soft {
			prev.Strikes++
		} else {
			prev.Strikes = 0
		}
		if prev.Strikes < 2 && !hard {
			b.update(perMin)
			continue
		}

		sev := SeverityMedium
		if hard || deviation >= 6 {
			sev = SeverityHigh
		}
		lines := tailLines(path, logTailBytes, logTailLines)
		top, share, distinct := topTemplates(lines)
		if hasErrorKeyword(lines) && sev == SeverityMedium {
			sev = SeverityHigh
		}
		if share > 0.8 && len(lines) >= 10 {
			// 尾部一个模板独大是「循环打印」的特征。
			sev = SeverityHigh
		}
		pid, cmd := holderProcess(path)

		sig := newSignal(SignalKindLog, FamilyLogGrowth, "log_growth:"+path, path, sev,
			"日志增长异常："+path+" 当前约 "+humanBytes(int64(perMin))+"/min").
			withEvidence(map[string]any{
				"path":             path,
				"bytes_per_min":    int64(perMin),
				"baseline_per_min": int64(b.Mean),
				"deviation":        deviation,
				"holder_pid":       pid,
				"holder_cmd":       cmd,
				"template_top":     top,
				"template_share":   share,
				"template_count":   distinct,
				"tail":             lines,
			}).
			withTags("scenario:log_growth")
		signals = append(signals, sig)
		prev.Strikes = 0
		b.update(perMin)
	}
	if len(signals) > 0 {
		out(signals)
	}
}

// logInodeOf 返回稳定的文件标识（用于识别轮转）。
func logInodeOf(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ino
	}
	return 0
}

// tailLines 读取文件末尾 maxBytes 字节内的最后 maxLines 行。
func tailLines(path string, maxBytes int64, maxLines int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	start := st.Size() - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil
	}
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines
}

// logTemplateRegexp 的替换表见 normTemplate：数字/UUID/IP/十六进制归一，
// 让重复消息折叠成一个模板（"job 42 failed after 3s" → "job N failed after Ns"）。
func normTemplate(line string) string {
	s := line
	s = reUUID.ReplaceAllString(s, "<uuid>")
	s = reIP.ReplaceAllString(s, "<ip>")
	s = reHex.ReplaceAllString(s, "<hex>")
	s = reDigits.ReplaceAllString(s, "N")
	s = reSpaces.ReplaceAllString(s, " ")
	return truncStr(strings.TrimSpace(s), 160)
}

// topTemplates 返回出现最多的模板与占比、模板总数。
func topTemplates(lines []string) (string, float64, int) {
	if len(lines) == 0 {
		return "", 0, 0
	}
	counts := map[string]int{}
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		counts[normTemplate(ln)]++
	}
	if len(counts) == 0 {
		return "", 0, 0
	}
	best, bestN := "", 0
	total := 0
	for t, n := range counts {
		total += n
		if n > bestN {
			best, bestN = t, n
		}
	}
	return best, float64(bestN) / float64(total), len(counts)
}

// errKeywords 是值得看的错误关键字（对齐 OpsMini）。
var errKeywords = []string{"error", "fatal", "panic", "exception", "no space", "denied", "refused", "timeout"}

func hasErrorKeyword(lines []string) bool {
	for _, ln := range lines {
		l := strings.ToLower(ln)
		for _, k := range errKeywords {
			if strings.Contains(l, k) {
				return true
			}
		}
	}
	return false
}

// holderProcess 查找当前持有该文件打开句柄的进程——这决定日志文件能不能碰。
// 依赖 /proc/<pid>/fd 读链接，Linux 专属实现。
func holderProcess(path string) (int, string) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		fdDir := filepath.Join("/proc", e.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err == nil && target == path {
				b, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
				return pid, strings.ReplaceAll(string(b), "\x00", " ")
			}
		}
	}
	return 0, ""
}

// humanBytes 把字节数格式化成人类可读形式（对齐 OpsMini）。
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return itoa64(n) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	units := []string{"KB", "MB", "GB", "TB"}
	return itoa64(n/div) + " " + units[exp]
}
