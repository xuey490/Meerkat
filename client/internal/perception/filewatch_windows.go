//go:build windows

// Windows 关键文件 FIM（对标 OpsMini service/fim_paths_windows.go 的选点思路）：
// 没有 /etc 树，盯的是「篡改后真正要紧」的持久化位置——
//   - 名字解析与遗留 INI：hosts、networks、win.ini；
//   - PowerShell profile（经典持久化落点，枚举全部用户目录）；
//   - 计划任务目录的 XML（每个任务一个文件，持久化最常用落点之一）；
//   - 启动目录（所有用户 + 当前用户）。
//
// 变更 → kind=file, family=file.integrity（事件中心标题「关键文件变更」）。
// 启动项与计划任务是持久化位置，直接 high；其余 medium。
// 首轮扫描只建基线。配置变更类文件（drivers\etc 下的 ssh/hosts 等）已由
// change 源的 WatchDirs 覆盖（kind=change），这里不重复报。

package perception

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// fileWatchIntervalWindows 是 FIM 扫描间隔。
const fileWatchIntervalWindows = 60 * time.Second

// fimTaskCap 是计划任务 XML 的扫描上限（对齐 OpsMini 80）。
const fimTaskCap = 80

// fimStartupCap 是单个启动目录展开的文件数上限。
const fimStartupCap = 40

// fileWatcherWindows 扫描 Windows 关键文件。
type fileWatcherWindows struct {
	opts    Options
	mu      sync.Mutex
	states  map[string]fileStateRecord
}

// startFileWatchScan 是平台入口（worker 调用）：Windows 上执行关键文件 FIM。
func startFileWatchScan(ctx context.Context, opts Options, out func([]Signal)) {
	if out == nil {
		return
	}
	w := &fileWatcherWindows{opts: opts, states: map[string]fileStateRecord{}}
	w.loadState()
	w.Run(ctx, out)
}

func (w *fileWatcherWindows) statePath() string {
	return filepath.Join(w.opts.StateDir, "filewatch.json")
}

func (w *fileWatcherWindows) loadState() {
	b, err := os.ReadFile(w.statePath())
	if err != nil {
		return
	}
	var st fileWatchPersisted
	if err := json.Unmarshal(b, &st); err != nil {
		return
	}
	if st.Files != nil {
		w.states = st.Files
	}
}

func (w *fileWatcherWindows) saveState() {
	if err := os.MkdirAll(w.opts.StateDir, 0o700); err != nil {
		return
	}
	b, err := json.Marshal(&fileWatchPersisted{SavedAt: time.Now(), Files: w.states})
	if err != nil {
		return
	}
	tmp := w.statePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, w.statePath())
}

// Run 周期扫描直到 ctx 取消（首轮立即执行以建立基线）。
func (w *fileWatcherWindows) Run(ctx context.Context, out func([]Signal)) {
	w.scan(out, true)
	t := time.NewTicker(fileWatchIntervalWindows)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			w.mu.Lock()
			w.saveState()
			w.mu.Unlock()
			return
		case <-t.C:
			w.scan(out, false)
		}
	}
}

// fimPaths 返回要监控的关键文件清单（按严重级别分组：持久化位置 high）。
func (w *fileWatcherWindows) fimPaths() (normal []string, critical []string) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	normal = append(normal,
		filepath.Join(sysRoot, `System32\drivers\etc\hosts`),
		filepath.Join(sysRoot, `System32\drivers\etc\networks`),
		filepath.Join(sysRoot, "win.ini"),
	)

	// PowerShell profile：agent 可能以 SYSTEM 运行（USERPROFILE 指向
	// systemprofile），所以枚举 C:\Users\* 全部用户目录。
	usersDir := filepath.Join(filepath.VolumeName(sysRoot)+`\`, "Users")
	if entries, err := os.ReadDir(usersDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			home := filepath.Join(usersDir, e.Name())
			for _, profile := range []string{
				filepath.Join(home, `Documents\WindowsPowerShell\Microsoft.PowerShell_profile.ps1`),
				filepath.Join(home, `Documents\PowerShell\Microsoft.PowerShell_profile.ps1`),
				filepath.Join(home, `Documents\WindowsPowerShell\profile.ps1`),
				filepath.Join(home, `Documents\PowerShell\profile.ps1`),
			} {
				if _, err := os.Stat(profile); err == nil {
					normal = append(normal, profile)
				}
			}
		}
	}

	// 计划任务 XML：数量可能上百，只取前 80 个，避免首轮哈希拖慢启动。
	tasksDir := filepath.Join(sysRoot, `System32\Tasks`)
	critical = append(critical, listFilesFlat(tasksDir, fimTaskCap)...)

	// 启动目录：快捷方式与脚本的实际存放位置（所有用户 + 当前用户）。
	startups := []string{
		filepath.Join(os.Getenv("ProgramData"), `Microsoft\Windows\Start Menu\Programs\StartUp`),
		filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Startup`),
	}
	for _, dir := range startups {
		if dir == "" {
			continue
		}
		if files := listFilesFlat(dir, fimStartupCap); len(files) > 0 {
			critical = append(critical, files...)
		}
	}
	return normal, critical
}

// listFilesFlat 展开目录下（不递归）最多 max 个普通文件；目录不存在或无权限
// 返回空，调用方照常继续。
func listFilesFlat(dir string, max int) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		files = append(files, filepath.Join(dir, e.Name()))
		if len(files) >= max {
			break
		}
	}
	return files
}

func (w *fileWatcherWindows) scan(out func([]Signal), initial bool) {
	normal, critical := w.fimPaths()

	w.mu.Lock()
	defer w.mu.Unlock()

	var signals []Signal
	check := func(paths []string, sev string, kind string) {
		for _, path := range paths {
			st, err := os.Stat(path)
			if err != nil || st.IsDir() {
				continue
			}
			prev, ok := w.states[path]
			w.states[path] = fileStateRecord{MTime: st.ModTime().Unix(), Size: st.Size()}
			if initial || (ok && st.ModTime().Unix() == prev.MTime && st.Size() == prev.Size) {
				continue
			}
			signals = append(signals,
				newSignal(SignalKindFile, FamilyFileIntegrity, "file.key_changed:"+path, path, sev,
					"关键文件变更："+path).
					withEvidence(map[string]any{
						"path": path, "size": st.Size(),
						"mtime": st.ModTime().Format(time.RFC3339),
						"kind":  kind,
					}).
					withTags("scenario:file_integrity", kind))
		}
	}
	check(normal, SeverityMedium, "key_file")
	check(critical, SeverityHigh, "persistence")

	if !initial && len(signals) > 0 {
		out(signals)
	}
	w.saveState()
}
