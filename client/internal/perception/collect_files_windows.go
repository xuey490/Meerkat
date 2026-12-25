//go:build windows

// Windows 的文件源：按采集设置里的监视目录/排除模式/单文件上限做内容级 diff。
//
// 早期版本把监视目录硬编码在 windowsWatchDirs() 里且忽略中心下发的
// WatchDirs/ExcludeGlobs，导致面板里的规则对 Windows 主机不生效。
// 现在与 Linux 版同构：优先使用 opts.WatchDirs（为空回退平台默认
// defaultWatchDirs()），排除模式用 opts.ExcludeGlobs，单文件上限用
// opts.MaxFileBytes；支持目录递归与单个文件路径。
package perception

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// winEnvPercent 匹配 %SystemRoot% 形式的 Windows 环境变量。
var winEnvPercent = regexp.MustCompile(`%([^%]+)%`)

// expandWatchPath 展开监视路径里的环境变量（%VAR% 与 $VAR / ${VAR}）。
//
// 中心下发的 Windows 默认路径是 C:/Windows/... 这类字面量；本机配置或平台
// 默认规则可能写成 %SystemRoot%\System32\drivers\etc，展开后才能定位真实目录。
func expandWatchPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	p = winEnvPercent.ReplaceAllStringFunc(p, func(match string) string {
		name := match[1 : len(match)-1]
		if value, ok := os.LookupEnv(name); ok {
			return value
		}
		return match
	})
	return os.ExpandEnv(p)
}

// watchPathsWindows 返回 Windows 生效的监视路径清单（已展开、去重）。
//
// 顺序：中心下发的 WatchDirs（为空则平台默认）+ 本地配置的 ExtraFiles。
func watchPathsWindows(opts Options) []string {
	base := opts.WatchDirs
	if len(base) == 0 {
		base = defaultWatchDirs()
	}
	seen := make(map[string]struct{}, len(base)+len(opts.ExtraFiles))
	paths := make([]string, 0, len(base)+len(opts.ExtraFiles))
	for _, raw := range append(append([]string{}, base...), opts.ExtraFiles...) {
		p := expandWatchPath(raw)
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		key := strings.ToLower(p)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		paths = append(paths, p)
	}
	return paths
}

// scanWindowsFiles 扫描监视路径，返回「路径 → 哈希」快照与「路径 → 脱敏正文」。
func scanWindowsFiles(opts Options) (Snapshot, map[string]string) {
	snap := Snapshot{}
	contents := make(map[string]string, 16)
	maxBytes := opts.MaxFileBytes
	if maxBytes <= 0 {
		maxBytes = maxHashFileBytes
	}
	for _, path := range watchPathsWindows(opts) {
		if IsBlocked(path) || isExcluded(path, opts.ExcludeGlobs) ||
			isIgnored(path, opts.IgnorePatterns) || isNoiseFile(path) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			continue // 不存在 ≠ 信号：清单是超集，个别机器没有对应组件很正常
		}
		if info.IsDir() {
			walkWindowsSnapshot(snap, contents, path, 0, opts, maxBytes)
			continue
		}
		hashWindowsFile(snap, contents, path, opts)
	}
	if len(snap) == 0 {
		return nil, nil
	}
	return snap, contents
}

// walkWindowsSnapshot 递归快照一个目录树。
//
// 危险路径（IsBlocked）与排除规则（默认噪音 + opts.ExcludeGlobs）整棵跳过。
func walkWindowsSnapshot(snap Snapshot, contents map[string]string, dir string, depth int, opts Options, maxBytes int64) {
	if depth > maxWalkDepth {
		return
	}
	if IsBlocked(dir) || isExcluded(dir, opts.ExcludeGlobs) || isIgnored(dir, opts.IgnorePatterns) {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if IsBlocked(path) || isExcluded(path, opts.ExcludeGlobs) ||
			isIgnored(path, opts.IgnorePatterns) || isNoiseFile(path) {
			continue
		}
		if entry.IsDir() {
			walkWindowsSnapshot(snap, contents, path, depth+1, opts, maxBytes)
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			// 不跟随符号链接，避免把监视范围扩大到链接指向的系统目录。
			continue
		}
		hashWindowsFile(snap, contents, path, opts)
	}
}

// hashWindowsFile 把一个普通文件纳入快照：脱敏后内容哈希进快照、脱敏正文进正文表。
func hashWindowsFile(snap Snapshot, contents map[string]string, path string, opts Options) {
	maxBytes := opts.MaxFileBytes
	if IsBlocked(path) || isExcluded(path, opts.ExcludeGlobs) ||
		isIgnored(path, opts.IgnorePatterns) || isNoiseFile(path) {
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || (maxBytes > 0 && info.Size() > maxBytes) {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if IsBinaryBytes(raw) {
		snap[path] = hashBytes(raw) // ponytail: 二进制只记哈希，不生成文本 diff
		return
	}
	clean, _, _ := SanitizeTextFiltered(string(raw))
	snap[path] = hashBytes([]byte(clean))
	contents[path] = clean
}

// collectFiles 执行一轮 Windows 文件源采集：扫描 → 与上一轮对比 → 内容级 diff。
//
// 参数 Parameters: 无。
//
// 返回 Returns:
//   - signals ([]Signal): 变更信号。
func (w *Worker) collectFiles() []Signal {
	w.fileMu.Lock()
	defer w.fileMu.Unlock()

	opts := w.Options()
	cur, contents := scanWindowsFiles(opts)
	if cur == nil {
		return nil
	}
	prev := loadSnapshot(opts.StateDir, "files")
	prevContents := w.contents.load()
	if len(prev) == 0 {
		saveSnapshot(opts.StateDir, "files", cur)
		w.contents.save(contents, nil)
		logf("source files baseline recorded (%d items)", len(cur))
		return nil
	}

	now := time.Now()
	actor := Actor{Kind: "unknown", Confidence: "unknown"}
	var signals []Signal
	for path, hash := range cur {
		old, existed := prev[path]
		if existed && old == hash {
			continue
		}
		newClean := contents[path]
		oldClean := prevContents[path]
		labels := labelsForFile(path, newClean)
		if strings.Contains(newClean, "<filtered>") {
			labels = append(labels, "filtered_text")
		}
		if !existed {
			if _, ok := contents[path]; !ok || IsBinaryText(newClean) {
				signals = append(signals, newSignal("change", FamilyChange, "files.added:"+path, path, SeverityInfo,
					baseName(path)+"（新增文件，二进制或无可展示正文）").withEvidence(map[string]any{
					"source": "files", "changeKind": ChangeKindConfig, "action": "added",
					"objectKey": path, "objectType": "file", "objectLabel": baseName(path),
					"path": path, "hash_to": hash, "actor": actor,
				}).withTags("source:files"))
				continue
			}
			body, added, removed, _ := MakeDiff("", newClean)
			signals = append(signals, newSignal("change", FamilyChange, "files.added:"+path, path, SeverityInfo,
				baseName(path)+"（新增文件）").withEvidence(map[string]any{
				"source": "files", "changeKind": ChangeKindConfig, "action": "added",
				"objectKey": path, "objectType": "file", "objectLabel": baseName(path),
				"path": path, "fields": configFields(newClean), "labels": labels,
				"hash_to": hash, "added": added, "removed": removed,
				"body": truncStr(body, diffBodyCap), "actor": actor,
			}).withTags(tagWithLabels("source:files", labels)))
			continue
		}
		if oldClean == "" || IsBinaryText(oldClean) || IsBinaryText(newClean) {
			signals = append(signals, newSignal("change", FamilyChange, "files.changed:"+path, path, SeverityInfo,
				baseName(path)+" 被修改（无历史正文，仅哈希对比）").withEvidence(map[string]any{
				"source": "files", "changeKind": ChangeKindConfig, "action": "changed",
				"objectKey": path, "objectType": "file", "objectLabel": baseName(path),
				"path": path, "fields": configFields(newClean), "labels": labels,
				"hash_from": old, "hash_to": hash,
				"note": "previous content unavailable", "actor": actor,
			}).withTags(tagWithLabels("source:files", labels)))
			continue
		}
		body, added, removed, truncated := MakeDiff(oldClean, newClean)
		message := fmt.Sprintf("%s 被修改（+%d −%d）", baseName(path), added, removed)
		if added == 0 && removed == 0 {
			message = fmt.Sprintf("%s 被修改（内容变化已脱敏，无可展示的文本差异）", baseName(path))
		}
		snapshotID := ""
		if oldClean != "" && !strings.Contains(oldClean, "<redacted") && !strings.Contains(oldClean, "<filtered>") {
			if id, saveErr := w.snapshots.Save(path, []byte(oldClean)); saveErr == nil {
				snapshotID = id
			}
		}
		evidence := map[string]any{
			"source": "files", "changeKind": ChangeKindConfig, "action": "changed",
			"objectKey": path, "objectType": "file", "objectLabel": baseName(path),
			"path": path, "fields": changedConfigFields(oldClean, newClean), "labels": labels,
			"hash_from": old, "hash_to": hash,
			"added": added, "removed": removed, "truncated": truncated,
			"body": truncStr(body, diffBodyCap), "actor": actor,
		}
		if snapshotID != "" {
			evidence["snapshotId"] = snapshotID
			evidence["snapshotSize"] = len(oldClean)
		}
		signals = append(signals, newSignal("change", FamilyChange, "files.changed:"+path, path, SeverityInfo, message).
			withEvidence(evidence).withTags(tagWithLabels("source:files", labels)))
	}
	for path := range prev {
		if _, ok := cur[path]; !ok {
			signals = append(signals, newSignal("change", FamilyChange, "files.removed:"+path, path, SeverityInfo,
				baseName(path)+"（文件已删除）").withEvidence(map[string]any{
				"source": "files", "changeKind": ChangeKindConfig, "action": "removed",
				"objectKey": path, "objectType": "file", "objectLabel": baseName(path),
				"path": path, "hash_from": prev[path], "actor": actor,
			}).withTags("source:files"))
		}
	}
	saveSnapshot(opts.StateDir, "files", cur)
	w.contents.save(contents, nil)
	_ = now
	if len(signals) > 0 {
		logf("source files produced %d signals", len(signals))
	}
	return signals
}
