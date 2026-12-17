//go:build windows

// Windows 的文件实时通道（fsnotify 在 Windows 上走 ReadDirectoryChangesW）。
//
// 与 Linux 版同构：监听生效的监视路径（opts.WatchDirs，空则平台默认），
// 200ms 防抖后触发一轮 collectFiles；只负责「尽快触发」，解析仍在 collectFiles。
package perception

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

// fileWatchDebounceWindows 是 Windows 实时通道的防抖窗口。
const fileWatchDebounceWindows = 200 * time.Millisecond

// startFileWatch 启动 Windows 文件实时监听，阻塞直到 ctx 取消。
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

	watched := 0
	for _, dir := range watchRootsWindows(w.Options()) {
		if addErr := watcher.Add(dir); addErr == nil {
			watched++
		}
	}
	if watched == 0 {
		logf("filewatch: no watchable directories")
		return
	}
	logf("filewatch started (%d dirs, debounce=%s)", watched, fileWatchDebounceWindows)

	var timer *time.Timer
	var timerC <-chan time.Time
	arm := func() {
		if timer == nil {
			timer = time.NewTimer(fileWatchDebounceWindows)
			timerC = timer.C
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(fileWatchDebounceWindows)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if IsBlocked(event.Name) || isExcluded(event.Name, w.Options().ExcludeGlobs) {
				continue
			}
			if !w.Options().Realtime {
				continue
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

// watchRootsWindows 返回 Windows 下需要监听的目录（已去重）。
//
// 监视项是单个文件时监听其所在目录（文件被原子替换后仍能收到新文件事件）；
// 不存在或不可访问的路径直接跳过。
//
// 参数 Parameters:
//   - opts (Options): 采集配置。
//
// 返回 Returns:
//   - roots ([]string): 目录列表。
func watchRootsWindows(opts Options) []string {
	seen := make(map[string]struct{}, 4)
	roots := make([]string, 0, 4)
	for _, p := range watchPathsWindows(opts) {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			p = filepath.Dir(p)
		}
		p = filepath.Clean(p)
		key := strings.ToLower(p)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		roots = append(roots, p)
	}
	return roots
}
