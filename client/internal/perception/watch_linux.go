//go:build linux

// 文件源的实时通道（fsnotify）。
//
// 为什么必须有：只靠 5 分钟周期扫描，运维在 22:26 改了 /etc/hosts，
// 最快也要到 22:31 才出现在变更列表里 —— 用户当场刷新看不到，就会认为
// 「没捕捉到」。OpsMini 的 Realtime 通道（200ms 防抖）正是为解决这个问题。
//
// 实时通道只负责「尽快触发一轮文件 diff」，不做任何解析：
// 真正的对比逻辑仍在 collectFiles 里，两条路径共用同一份快照与队列，
// 避免「实时通道自己算一遍、周期扫描再算一遍」出现两套口径。
package perception

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"
)

// fileWatchDebounce 是实时通道的防抖窗口。
//
// 编辑器保存一个文件常触发多次事件（写临时文件 + rename + chmod），
// 200ms 能把它们合并成一轮扫描；再短会让一次保存触发多轮全量 diff。
const fileWatchDebounce = 200 * time.Millisecond

// watchRoots 返回需要实时监听的目录（监视清单里的目录项）。
//
// 参数 Parameters:
//   - opts (Options): 采集配置。
//
// 返回 Returns:
//   - roots ([]string): 目录列表（已去重）。
func watchRoots(opts Options) []string {
	seen := make(map[string]struct{}, 8)
	roots := make([]string, 0, 8)
	base := opts.WatchDirs
	if len(base) == 0 {
		base = defaultWatchDirs()
	}
	for _, path := range append(append([]string{}, base...), opts.ExtraFiles...) {
		path = filepath.Clean(path)
		if path == "" || path == "." {
			continue
		}
		// 只监听目录：单文件监听在文件被替换（rename）后会失效，
		// 监听它所在的目录更稳（新文件创建事件同样会触发）。
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			path = filepath.Dir(path)
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		roots = append(roots, path)
	}
	return roots
}

// startFileWatch 启动 fsnotify 实时监听，阻塞直到 ctx 取消。
//
// 参数 Parameters:
//   - ctx (context.Context): 生命周期上下文。
func (w *Worker) startFileWatch(ctx context.Context) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		logf("filewatch: init failed: %v", err)
		return
	}
	defer watcher.Close()

	watched := make(map[string]struct{}, 64)
	// 监听上限对齐 OpsMini：只监听目录、深度 ≤4、总数 ≤300，避免 /etc 树
	// 过大时耗尽 inotify watch 配额（max_user_watches 默认 8192）。
	const (
		maxWatchDepth = 4
		maxWatchedDir = 300
	)
	var addTree func(dir string, depth int)
	addTree = func(dir string, depth int) {
		if depth > maxWatchDepth || len(watched) >= maxWatchedDir {
			return
		}
		dir = filepath.Clean(dir)
		if IsBlocked(dir) || isExcluded(dir, w.Options().ExcludeGlobs) || isIgnored(dir, w.Options().IgnorePatterns) {
			return
		}
		if _, ok := watched[dir]; ok {
			return
		}
		if err := watcher.Add(dir); err != nil {
			return
		}
		watched[dir] = struct{}{}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.IsDir() {
				addTree(filepath.Join(dir, entry.Name()), depth+1)
			}
		}
	}
	for _, root := range watchRoots(w.Options()) {
		addTree(root, 0)
	}
	if len(watched) == 0 {
		logf("filewatch: no watchable directories")
		return
	}
	logf("filewatch started (%d dirs, debounce=%s)", len(watched), fileWatchDebounce)

	// 防抖定时器：收到事件就重置，静默 200ms 后才真正触发扫描。
	var timer *time.Timer
	var timerC <-chan time.Time
	arm := func() {
		if timer == nil {
			timer = time.NewTimer(fileWatchDebounce)
			timerC = timer.C
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(fileWatchDebounce)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if IsBlocked(event.Name) || isExcluded(event.Name, w.Options().ExcludeGlobs) ||
				isIgnored(event.Name, w.Options().IgnorePatterns) || isNoiseFile(event.Name) {
				continue
			}
			// 实时开关可在中心下发设置后被关掉：此时忽略事件，只靠周期扫描。
			if !w.Options().Realtime {
				continue
			}
			// 新建目录要补监听：否则 /etc 下新建子目录后，里面再发生的变更收不到。
			if event.Op&fsnotify.Create != 0 {
				if info, statErr := os.Stat(event.Name); statErr == nil && info.IsDir() {
					addTree(event.Name, 1)
				}
			}
			arm()
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			logf("filewatch error: %v", err)
		case <-timerC:
			w.triggerFileScan()
		}
	}
}
