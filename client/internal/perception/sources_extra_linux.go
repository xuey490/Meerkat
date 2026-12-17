//go:build linux

// 变更采集的两个精细化源：定时任务（cron）与包管理日志（pkglog）。
//
// 为什么这两个要单独成源，而不是并进 accounts / packages：
//
//   - 定时任务是**最典型的持久化机制**之一，它需要自己的标签
//     （suspicious_command：命令行里出现 curl/wget//dev/tcp/ 这类外联特征）；
//     混进账号源会让「改了 crontab」和「加了个用户」共用同一套复核权重。
//   - 包清单对比只能说「openssh-server 的版本变了」，说不出「什么时候、装了还是卸了」。
//     包管理日志能给出动作与时间，代价是需要维护读取游标（offset + inode）。
package perception

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// pkgLogCandidates 是包管理日志的候选路径（dpkg 与 rpm 系）。
//
// 顺序即优先级：同一台机器通常只有一种包管理器，多试几个不影响正确性。
var pkgLogCandidates = []string{
	"/var/log/dpkg.log",
	"/var/log/apt/history.log",
	"/var/log/dnf.log",
	"/var/log/yum.log",
}

// runCronSource 快照系统级定时任务。
//
// 覆盖 /etc/crontab、/etc/cron.d/*、/var/spool/cron*（含各用户 crontab）
// 与 systemd timer。每个条目的值里带 suspicious_command 标签（命中特征时），
// 中心侧据此在复核时加权。
//
// 参数 Parameters:
//   - opts (Options): 采集配置。
//
// 返回 Returns:
//   - snap (Snapshot): 快照。
//   - err (error): 采集失败时返回非 nil。
func runCronSource(opts Options) (Snapshot, error) {
	snap := Snapshot{}
	for _, path := range []string{"/etc/crontab"} {
		addCronFile(snap, path)
	}
	// /etc/cron.d 与 /var/spool/cron 下的每个文件都是一个独立任务源。
	for _, dir := range []string{"/etc/cron.d", "/var/spool/cron", "/var/spool/cron/crontabs"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			addCronFile(snap, filepath.Join(dir, entry.Name()))
		}
	}
	// 周期目录只看目录级「是否有文件」，内容由各文件自身的变更覆盖。
	for _, dir := range []string{"/etc/cron.hourly", "/etc/cron.daily", "/etc/cron.weekly", "/etc/cron.monthly"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if !entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
		if len(names) > 0 {
			snap["dir:"+dir] = strings.Join(names, ",")
		}
	}
	// systemd timers：与 OpsMini 一致，归入 cron 源（kind=cron），
	// 对象 key 固定为 "systemd-timers"，值是 timerIdentity 压缩后的身份列表。
	//
	// 为什么不只记存在性：只记 "timer:<unit>=present" 的话，timer 执行后
	// 快照永远不变，变更列表恒为 0 条 —— 用户会以为定时任务采集没工作。
	// 为什么不用原始输出：NEXT/LEFT 每秒在变，直接比会每分钟报假变更。
	if out, err := runCommand("systemctl", []string{
		"list-timers", "--all", "--no-pager", "--no-legend"}); err == nil {
		if identity := timerIdentity(out); identity != "" {
			snap["systemd-timers"] = identity
		}
	}
	if len(snap) == 0 {
		return nil, nil
	}
	return snap, nil
}

// timerIdentity 把 `systemctl list-timers` 输出压缩成「定时器身份列表」。
//
// 表格里的 NEXT / LEFT / LAST / PASSED 每次调用都在变（"1h 20min left" →
// "1h 19min left"），直接比会每分钟报一次假变更。只保留从 .timer 开始的字段
// （timer 单元 + 它激活的 service）。顺序变化本身也是信号（timer 执行后
// 按 NEXT 重新排序），与 OpsMini 的 timerIdentity 行为一致。
//
// 参数 Parameters:
//   - out (string): systemctl list-timers 的原始输出。
//
// 返回 Returns:
//   - identity (string): 每行一个 "xxx.timer xxx.service"。
func timerIdentity(out string) string {
	var builder strings.Builder
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		for i, token := range fields {
			if strings.HasSuffix(token, ".timer") {
				builder.WriteString(strings.Join(fields[i:], " "))
				builder.WriteString("\n")
				break
			}
		}
	}
	return builder.String()
}

// addCronFile 把一个 crontab 文件纳入快照（内容哈希 + 可疑命令标签）。
//
// 参数 Parameters:
//   - snap (Snapshot): 目标快照。
//   - path (string): 文件路径。
func addCronFile(snap Snapshot, path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	// 与 OpsMini 一致：先脱敏再入库（crontab 里常有人直接写密码），存脱敏后的
	// 全文而不是哈希 —— 这样通用 diff 才能产出「新增了哪条任务」的正文。
	// suspicious_command / every_minute 标签由 diff() 的 derivedLabels 推断。
	clean, _ := SanitizeText(string(raw))
	snap[path] = clean
}

// pkgLogOffset 是包管理日志的读取游标（本地持久化）。
type pkgLogOffset struct {
	// Path 日志文件路径。
	Path string `json:"path"`
	// Inode 文件 inode（变化即视为轮转）。
	Inode uint64 `json:"inode"`
	// Offset 已读字节偏移。
	Offset int64 `json:"offset"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `json:"updatedAt"`
}

// pkgLogOffsetFile 返回游标文件路径。
//
// 参数 Parameters:
//   - stateDir (string): 状态目录。
//
// 返回 Returns:
//   - path (string): 游标文件路径。
func pkgLogOffsetFile(stateDir string) string {
	return filepath.Join(stateDir, "pkglog_offset.json")
}

// loadPkgLogOffset 读取游标（不存在时返回零值）。
//
// 参数 Parameters:
//   - stateDir (string): 状态目录。
//
// 返回 Returns:
//   - offset (pkgLogOffset): 游标。
func loadPkgLogOffset(stateDir string) pkgLogOffset {
	var offset pkgLogOffset
	raw, err := os.ReadFile(pkgLogOffsetFile(stateDir))
	if err != nil {
		return offset
	}
	_ = json.Unmarshal(raw, &offset)
	return offset
}

// savePkgLogOffset 原子写回游标。
//
// 参数 Parameters:
//   - stateDir (string): 状态目录。
//   - offset (pkgLogOffset): 游标。
func savePkgLogOffset(stateDir string, offset pkgLogOffset) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return
	}
	offset.UpdatedAt = time.Now()
	raw, err := json.Marshal(offset)
	if err != nil {
		return
	}
	target := pkgLogOffsetFile(stateDir)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, target)
}

// runPkgLogSource 增量读取包管理日志，产出「装了/卸了/升级了哪个包」的快照条目。
//
// 首次运行**从文件末尾开始**（只记录后续新增的行）：否则第一次采集会把
// 历史日志里的上千条安装记录一次性报成「变更」，直接把面板刷爆。
// 文件 inode 变化说明发生了轮转，此时从头读。
//
// 参数 Parameters:
//   - opts (Options): 采集配置。
//
// 返回 Returns:
//   - snap (Snapshot): 快照（键为 pkg:<包名>，值为版本+动作）。
//   - err (error): 采集失败时返回非 nil。
func runPkgLogSource(opts Options) (Snapshot, error) {
	path := firstExistingPath(pkgLogCandidates...)
	if path == "" {
		return nil, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil
	}
	inode := inodeOf(info)
	state := loadPkgLogOffset(opts.StateDir)

	var start int64
	if state.Path == path && state.Inode == inode {
		start = state.Offset
	} else if state.Path == "" {
		// 首次运行：跳到末尾，只跟踪新增。
		start = info.Size()
	}
	// 游标超出当前文件大小（日志被截断）→ 从头读，避免永远读不到新内容。
	if start > info.Size() {
		start = 0
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if _, err := file.Seek(start, 0); err != nil {
		return nil, err
	}

	// 单轮最多读 256KB：日志突然暴涨时不能把一轮采集拖成几十秒。
	const maxRead = 256 << 10
	buffer := make([]byte, maxRead)
	read, _ := file.Read(buffer)
	if read <= 0 {
		savePkgLogOffset(opts.StateDir, pkgLogOffset{Path: path, Inode: inode, Offset: start})
		return nil, nil
	}
	chunk := string(buffer[:read])
	// 只处理到最后一个换行：半个行留到下一轮，避免解析出错误的包名。
	if idx := strings.LastIndexByte(chunk, '\n'); idx >= 0 {
		chunk = chunk[:idx+1]
	} else {
		// 没有完整行：游标不前进，下一轮重试。
		savePkgLogOffset(opts.StateDir, pkgLogOffset{Path: path, Inode: inode, Offset: start})
		return nil, nil
	}

	snap := Snapshot{}
	for _, line := range strings.Split(chunk, "\n") {
		name, value := parsePkgLogLine(line)
		if name == "" {
			continue
		}
		// key 用纯包名（不带 pkg: 前缀），与 OpsMini 的 object_key 一致。
		snap[name] = value
	}
	savePkgLogOffset(opts.StateDir, pkgLogOffset{
		Path: path, Inode: inode, Offset: start + int64(len(chunk)),
	})
	if len(snap) == 0 {
		return nil, nil
	}
	return snap, nil
}

// collectPkgLogSignals 增量读取包管理日志，按行产出变更信号（对齐 OpsMini：每条日志一条事件）。
//
// 与旧实现（整批折叠进 Snapshot map 后走通用 diff）的区别：
//   - 同一批次内同一个包的多次动作不会被覆盖；
//   - 事件带动作标签 [pkg, action]、日志时间戳、包管理器 actor（dpkg/dnf）；
//   - 正文直接是「action pkg from → to」，不依赖快照对比。
func collectPkgLogSignals(opts Options) []Signal {
	path := firstExistingPath(pkgLogCandidates...)
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	inode := inodeOf(info)
	state := loadPkgLogOffset(opts.StateDir)

	var start int64
	if state.Path == path && state.Inode == inode {
		start = state.Offset
	} else if state.Path == "" {
		// 首次运行：跳到末尾，只跟踪新增（避免把历史安装记录刷成变更）。
		start = info.Size()
	}
	if start > info.Size() {
		start = 0
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	if _, err := file.Seek(start, 0); err != nil {
		return nil
	}
	const maxRead = 256 << 10
	buffer := make([]byte, maxRead)
	read, _ := file.Read(buffer)
	if read <= 0 {
		savePkgLogOffset(opts.StateDir, pkgLogOffset{Path: path, Inode: inode, Offset: start})
		return nil
	}
	chunk := string(buffer[:read])
	if idx := strings.LastIndexByte(chunk, '\n'); idx >= 0 {
		chunk = chunk[:idx+1]
	} else {
		savePkgLogOffset(opts.StateDir, pkgLogOffset{Path: path, Inode: inode, Offset: start})
		return nil
	}
	how := "dpkg"
	if strings.Contains(path, "dnf") || strings.Contains(path, "yum") {
		how = "dnf"
	}
	var signals []Signal
	for _, line := range strings.Split(chunk, "\n") {
		pkg, action, desc, at, ok := parsePkgLogEvent(line)
		if !ok {
			continue
		}
		labels := dedupeLabels([]string{pkg, action})
		sig := newSignal("change", FamilyChange, "change.package:"+pkg, pkg, SeverityInfo,
			fmt.Sprintf("软件包变更：%s（%s）", pkg, desc))
		if !at.IsZero() {
			sig.ObservedAt = at
		}
		signals = append(signals, sig.withEvidence(map[string]any{
			"source": "pkglog", "changeKind": ChangeKindPackage, "action": action,
			"objectKey": pkg, "objectType": "package", "objectLabel": pkg,
			"fields": []string{pkg}, "labels": labels,
			"body":  desc + "\n",
			"actor": Actor{Kind: "package_manager", How: how, Confidence: "high"},
		}).withTags(tagWithLabels("source:pkglog", labels)))
	}
	savePkgLogOffset(opts.StateDir, pkgLogOffset{
		Path: path, Inode: inode, Offset: start + int64(len(chunk)),
	})
	return signals
}

// parsePkgLogLine 解析一行包管理日志，返回包名与「动作 + 版本变化」描述。
//
// 对齐 OpsMini 的两种日志格式：
//
//	dpkg: 2026-12-14 22:00:00 upgrade openssl:amd64 3.0.11-1 3.0.13-1
//	dnf:  2026-12-14T22:00:00+0800 Upgraded openssl-3.0.11-1.el9.x86_64 ...
//
// 返回值里的描述会作为快照值参与 diff（"upgrade 3.0.11-1 → 3.0.13-1"），
// 比旧实现只记 "action:version" 更能说明发生了什么。
//
// 参数 Parameters:
//   - line (string): 日志行。
//
// 返回 Returns:
//   - name (string): 包名（去掉架构后缀）。
//   - value (string): 动作与版本变化描述。
func parsePkgLogLine(line string) (string, string) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 4 {
		return "", ""
	}
	// dpkg 格式：date time action pkg[:arch] from to
	if len(fields) >= 5 {
		action := fields[2]
		if action == "install" || action == "upgrade" || action == "remove" || action == "purge" {
			pkg := fields[3]
			if i := strings.Index(pkg, ":"); i > 0 {
				pkg = pkg[:i]
			}
			from, to := "", ""
			if len(fields) >= 6 {
				from, to = fields[4], fields[5]
			}
			desc := action
			if from != "" && to != "" && from != "<none>" && to != "<none>" {
				desc = action + " " + from + " → " + to
			} else if to != "" && to != "<none>" {
				desc = action + " " + to
			} else if from != "" && from != "<none>" {
				desc = action + " " + from
			}
			return pkg, desc
		}
	}
	// dnf / yum 格式：timestamp Action pkg-version.arch ...
	limit := len(fields)
	if limit > 4 {
		limit = 4
	}
	action := ""
	for _, word := range fields[:limit] {
		switch word {
		case "Upgrade", "Upgraded":
			action = "upgrade"
		case "Install", "Installed":
			action = "install"
		case "Erase", "Erased", "Removed":
			action = "remove"
		}
		if action != "" {
			break
		}
	}
	if action == "" {
		return "", ""
	}
	pkg := fields[2]
	// 去掉版本后缀（openssl-3.0.11-1.el9.x86_64 → openssl）。
	if i := strings.Index(pkg, "-"); i > 0 {
		pkg = pkg[:i]
	}
	return pkg, action + " " + pkg
}

// firstExistingPath 返回第一个存在的路径（空表示都不存在）。
//
// 参数 Parameters:
//   - paths (...string): 候选路径。
//
// 返回 Returns:
//   - path (string): 存在的路径。
func firstExistingPath(paths ...string) string {
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

// inodeOf 返回文件的 inode 号。
//
// 用 syscall.Stat_t 而不是 os.FileInfo 的通用字段：inode 是 Unix 概念，
// Go 的 FileInfo 不暴露它，只能从底层 Stat_t 取。纯标准库，无 CGO（R9 合规）。
//
// 参数 Parameters:
//   - info (os.FileInfo): 文件信息。
//
// 返回 Returns:
//   - inode (uint64): inode 号；取不到时返回 0。
func inodeOf(info os.FileInfo) uint64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return stat.Ino
	}
	return 0
}
