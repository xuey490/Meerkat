//go:build linux

// Linux 文件安全检测（对标 OpsMini sentinel/filewatch.go）：
//   - WebRoots 新脚本扫描：文档根目录出现新的 .php/.jsp/... 文件时读头部做
//     webshell 特征评分；强特征 1 个或总命中 ≥2 → webshell.file（high），
//     仅弱特征 → file.new_script（medium）。
//   - authorized_keys 监控：只 stat mtime，不读内容——/root/.ssh/ 属代码级
//     硬黑名单（凭据目录永不读取），mtime 元数据不泄露内容，这也是 OpsMini
//     的做法（它同样只看 ModTime）。mtime 变化 → auth.key_changed（high）。
//
// 首轮扫描只建基线不产信号，避免升级/首装刷屏。

package perception

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// fileWatchInterval 是扫描间隔。对齐 OpsMini 的 20s：WebShell 检测是安全信号，
// 晚 1 分钟发现意味着攻击者多 1 分钟的活动窗口；扫描本身有 fileScanCap 上限
// 与增量状态缓存，20s 一轮在大文档根下的成本可控。
const fileWatchInterval = 20 * time.Second

// fileScanCap 是单轮扫描的文件数上限（对齐 OpsMini 20000）。
const fileScanCap = 20000

// fileWatcher 扫描 WebRoots 与 authorized_keys。
type fileWatcher struct {
	opts    Options
	mu      sync.Mutex
	states  map[string]fileStateRecord
	keyMod  time.Time
	started bool
}

// startFileWatchScan 是平台入口（worker 调用）。
func startFileWatchScan(ctx context.Context, opts Options, out func([]Signal)) {
	if out == nil {
		return
	}
	w := &fileWatcher{opts: opts, states: map[string]fileStateRecord{}}
	w.loadState()
	w.Run(ctx, out)
}

func (w *fileWatcher) statePath() string {
	return filepath.Join(w.opts.StateDir, "filewatch.json")
}

func (w *fileWatcher) loadState() {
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
	if st.KeyMod > 0 {
		w.keyMod = time.Unix(st.KeyMod, 0)
	}
}

func (w *fileWatcher) saveState() {
	if err := os.MkdirAll(w.opts.StateDir, 0o700); err != nil {
		return
	}
	var keyMod int64
	if !w.keyMod.IsZero() {
		keyMod = w.keyMod.Unix()
	}
	b, err := json.Marshal(&fileWatchPersisted{SavedAt: time.Now(), Files: w.states, KeyMod: keyMod})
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
func (w *fileWatcher) Run(ctx context.Context, out func([]Signal)) {
	w.scan(out, true)
	t := time.NewTicker(fileWatchInterval)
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

// webRoots 返回生效的扫描根目录。
func (w *fileWatcher) webRoots() []string {
	if len(w.opts.WebRoots) > 0 {
		return w.opts.WebRoots
	}
	return defaultWebRoots()
}

func (w *fileWatcher) scan(out func([]Signal), initial bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	var signals []Signal

	// authorized_keys mtime 监控（stat 不读内容，不触碰凭据正文）。
	keyPath := "/root/.ssh/authorized_keys"
	if st, err := os.Stat(keyPath); err == nil {
		if !w.keyMod.IsZero() && st.ModTime().After(w.keyMod) && !initial {
			signals = append(signals,
				newSignal(SignalKindFile, FamilyAuth, "auth.key_changed", keyPath, SeverityHigh,
					"authorized_keys 被修改："+keyPath).
					withEvidence(map[string]any{
						"path": keyPath, "mtime": st.ModTime().Format(time.RFC3339),
					}).
					withTags("mitre:T1098.004", "scenario:ssh_backdoor"))
		}
		w.keyMod = st.ModTime()
	}

	count := 0
	for _, root := range w.webRoots() {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			count++
			if count > fileScanCap {
				return filepath.SkipAll
			}
			if !scriptExt[strings.ToLower(filepath.Ext(path))] {
				return nil
			}
			prev, ok := w.states[path]
			w.states[path] = fileStateRecord{MTime: info.ModTime().Unix(), Size: info.Size()}
			// 首轮建基线；mtime 没变的旧文件跳过。这里刻意不区分「新增」与
			// 「修改」：OpsMini 的语义是"文档根里不该出现的脚本都值得看"。
			if initial || (ok && !info.ModTime().After(time.Unix(prev.MTime, 0))) {
				return nil
			}
			strong, hits := scoreScript(path)
			if hits == 0 {
				return nil
			}
			sev := SeverityMedium
			fp := "file.new_script"
			if strong || hits >= 2 {
				sev = SeverityHigh
				fp = "webshell.file"
			}
			signals = append(signals,
				newSignal(SignalKindFile, FamilyWebshell, fp, path, sev,
					"Web 目录出现可疑脚本："+path+"（命中 "+itoa64(int64(hits))+" 个特征）").
					withEvidence(map[string]any{
						"path": path, "size": info.Size(),
						"mtime": info.ModTime().Format(time.RFC3339),
						"strong": strong, "hits": hits,
					}).
					withTags("mitre:T1505.003", "scenario:webshell"))
			return nil
		})
	}
	if !initial && len(signals) > 0 {
		out(signals)
	}
	w.saveState()
}
