//go:build linux

// 文件源的内容级 diff 采集路径（/etc 递归为 Linux 形态；Windows 走 stub）。
package perception

import (
	"fmt"
	"strings"
	"time"
)

// 本文件是文件源的专用采集路径：内容级 diff。
//
// 通用哈希对比（aggregate.go 的 diff）只能说「变了」，说不出改了哪几行。
// 文件变更恰恰是最需要看到具体行的场景，所以 files 源单独走这里：
// 维护一份持久化的「上一轮脱敏正文」，每轮产出 unified diff。
// 结构对标 OpsMini fileSource.handle()。

// collectFiles 执行一轮文件源采集：扫描 → 与上一轮对比 → 内容级 diff 信号。
//
// 首轮（无快照）只建基线不产信号——没见过的文件不是「变更」，是「起点」。
func (w *Worker) collectFiles() []Signal {
	w.fileMu.Lock()
	defer w.fileMu.Unlock()

	cur, contents := scanFiles(w.Options())
	if cur == nil {
		return nil
	}
	prev := loadSnapshot(w.Options().StateDir, "files")
	prevContents := w.contents.load()

	if len(prev) == 0 {
		// 基线轮：记录快照与正文，什么都不说。
		saveSnapshot(w.Options().StateDir, "files", cur)
		w.contents.save(contents, nil)
		logf("source files baseline recorded (%d items)", len(cur))
		return nil
	}

	now := time.Now()
	actor := inferActor()
	var signals []Signal
	for path, hash := range cur {
		old, existed := prev[path]
		if existed && old == hash {
			continue // touched 但内容没变（chmod / 备份还原都归这里）
		}
		newClean := contents[path]
		oldClean := prevContents[path]
		_ = now

		labels := labelsForFile(path, newClean)
		if strings.Contains(newClean, "<filtered>") {
			labels = append(labels, "filtered_text")
		}
		if !existed {
			if _, ok := contents[path]; !ok || IsBinaryText(newClean) {
				sig := newSignal("change", FamilyChange, "files.added:"+path, path, SeverityInfo,
					baseName(path)+"（新增文件，二进制或无可展示正文）").
					withEvidence(map[string]any{
						"source": "files", "changeKind": ChangeKindConfig, "action": "added",
						"objectKey": path, "objectType": "file", "objectLabel": baseName(path),
						"path": path, "hash_to": hash, "actor": actor,
					}).withTags("source:files")
				signals = append(signals, sig)
				continue
			}
			// 新出现的文件：正文最有价值的地方——webshell 落进配置目录、
			// 冒出来的 sudoers 条目，都要让人直接读到内容。
			body, added, removed, _ := MakeDiff("", newClean)
			if strings.Contains(newClean, "<filtered>") {
				body += "\n(已过滤可疑提示文本)\n"
			}
			sig := newSignal("change", FamilyChange, "files.added:"+path, path, SeverityInfo,
				baseName(path)+"（新增文件）").
				withEvidence(map[string]any{
					"source": "files", "changeKind": ChangeKindConfig, "action": "added",
					"objectKey": path, "objectType": "file", "objectLabel": baseName(path),
					"path": path, "fields": configFields(newClean), "labels": labels,
					"hash_to": hash, "added": added, "removed": removed,
					"body":  truncStr(body, diffBodyCap),
					"actor": actor,
				}).withTags(tagWithLabels("source:files", labels))
			signals = append(signals, sig)
			continue
		}
		if oldClean == "" || IsBinaryText(oldClean) || IsBinaryText(newClean) {
			// 上一轮没有正文（刚升级/超大文件/不可读/二进制）：退化为哈希对比，
			// 如实说明，而不是假装知道改了什么。
			sig := newSignal("change", FamilyChange, "files.changed:"+path, path, SeverityInfo,
				baseName(path)+" 被修改（无历史正文，仅哈希对比）").
				withEvidence(map[string]any{
					"source": "files", "changeKind": ChangeKindConfig, "action": "changed",
					"objectKey": path, "objectType": "file", "objectLabel": baseName(path),
					"path": path, "fields": configFields(newClean), "labels": labels,
					"hash_from": old, "hash_to": hash,
					"note": "previous content unavailable", "actor": actor,
				}).withTags(tagWithLabels("source:files", labels))
			signals = append(signals, sig)
			continue
		}
		body, added, removed, truncated := MakeDiff(oldClean, newClean)
		message := fmt.Sprintf("%s 被修改（+%d −%d）", baseName(path), added, removed)
		if added == 0 && removed == 0 {
			// 只有脱敏掉的部分变了（比如有人轮换了数据库密码）——
			// 「有人动过密码」正是事后最需要知道的实事，照样记录。
			message = fmt.Sprintf("%s 被修改（内容变化已脱敏，无可展示的文本差异）", baseName(path))
		}
		// 变更前快照（仅未发生脱敏的文件）：回滚时由 Agent 按 snapshotId 写回。
		snapshotID := ""
		if oldClean != "" && !strings.Contains(oldClean, "<redacted") && !strings.Contains(oldClean, "<filtered>") {
			if id, saveErr := w.snapshots.Save(path, []byte(oldClean)); saveErr == nil {
				snapshotID = id
			}
		}
		if strings.Contains(newClean, "<filtered>") {
			body += "\n(已过滤可疑提示文本)\n"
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
		sig := newSignal("change", FamilyChange, "files.changed:"+path, path, SeverityInfo, message).
			withEvidence(evidence).withTags(tagWithLabels("source:files", labels))
		signals = append(signals, sig)
	}
	for path := range prev {
		if _, ok := cur[path]; !ok {
			sig := newSignal("change", FamilyChange, "files.removed:"+path, path, SeverityInfo,
				baseName(path)+"（文件已删除）").
				withEvidence(map[string]any{
					"source": "files", "changeKind": ChangeKindConfig, "action": "removed",
					"objectKey": path, "objectType": "file", "objectLabel": baseName(path),
					"path": path, "hash_from": prev[path], "actor": actor,
				}).withTags("source:files")
			signals = append(signals, sig)
		}
	}

	saveSnapshot(w.Options().StateDir, "files", cur)
	w.contents.save(contents, nil)
	if len(signals) > 0 {
		logf("source files produced %d signals", len(signals))
	}
	return signals
}
