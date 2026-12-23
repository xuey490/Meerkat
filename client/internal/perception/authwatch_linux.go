//go:build linux

// 登录日志解析（对标 OpsMini sentinel/authwatch）：
// tail /var/log/auth.log（或 /var/log/secure），识别
//   - 同源 IP 登录失败爆发（auth.failed_burst）
//   - 首次出现的来源 IP 成功登录（auth.accepted）
//   - 非工作时段（0–6 点）成功登录（auth.accepted）
//
// 常规成功登录不产信号（量太大且无分析价值），这是与 OpsMini 的一个有意差异。
// 状态（读偏移、已见 IP、失败窗口）持久化在 state/perception/authwatch.json，
// 重启不重放历史、不误报"首次 IP"。
package perception

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	reFailed = regexp.MustCompile(`Failed password for (?:invalid user )?(\S+) from (\S+) port`)
	reAccept = regexp.MustCompile(`Accepted (?:password|publickey|keyboard-interactive[/\w]*) for (\S+) from (\S+) port`)
)

// authState 是登录解析的持久化状态。
type authState struct {
	// Path 当前跟踪的日志文件（轮转后切换文件并归零偏移）。
	Path string `json:"path"`
	// Offset 已读字节偏移。
	Offset int64 `json:"offset"`
	// SeenIP 出现过的成功登录来源 IP（key=IP, value=首次时间 RFC3339）。
	SeenIP map[string]string `json:"seenIp"`
	// Fails 每来源 IP 的近期失败时间戳（秒级，滑动 1 小时窗口）。
	Fails map[string][]int64 `json:"fails"`
}

// authWatcher 跟踪登录日志并产出信号。
type authWatcher struct {
	opts     Options
	state    authState
	lastRead time.Time
}

func newAuthWatcher(opts Options) *authWatcher {
	w := &authWatcher{opts: opts, lastRead: time.Now()}
	w.loadState()
	return w
}

func (w *authWatcher) statePath() string {
	return filepath.Join(w.opts.StateDir, "authwatch.json")
}

func (w *authWatcher) loadState() {
	b, err := os.ReadFile(w.statePath())
	if err != nil {
		w.state = authState{SeenIP: map[string]string{}, Fails: map[string][]int64{}}
		return
	}
	if err := json.Unmarshal(b, &w.state); err != nil {
		w.state = authState{SeenIP: map[string]string{}, Fails: map[string][]int64{}}
	}
	if w.state.SeenIP == nil {
		w.state.SeenIP = map[string]string{}
	}
	if w.state.Fails == nil {
		w.state.Fails = map[string][]int64{}
	}
}

func (w *authWatcher) saveState() {
	if err := os.MkdirAll(w.opts.StateDir, 0o700); err != nil {
		return
	}
	b, err := json.Marshal(&w.state)
	if err != nil {
		return
	}
	tmp := w.statePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, w.statePath())
}

// findLogPath 返回当前可读的登录日志文件（轮转后旧路径消失会自动切换）。
func (w *authWatcher) findLogPath() string {
	for _, path := range []string{"/var/log/auth.log", "/var/log/secure"} {
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path
		}
	}
	return ""
}

// startAuthWatch 是平台入口（worker 调用）：启动登录日志跟踪协程。
func startAuthWatch(ctx context.Context, opts Options, out func([]Signal)) {
	w := newAuthWatcher(opts)
	w.Run(ctx, out)
}

// Run 周期性增量读取登录日志并产出信号（10s 心跳）。
func (w *authWatcher) Run(ctx context.Context, out func([]Signal)) {
	if out == nil {
		return
	}
	// rsyslog/journald 转发的文本日志可能需要 syslog 组权限；agent 以 root 运行时无碍。
	if !w.canRead() {
		logf("authwatch: 登录日志不可读（需 root 或 adm/syslog 组），登录异常检测停用")
		return
	}
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			w.saveState()
			return
		case <-t.C:
			if signals := w.poll(); len(signals) > 0 {
				out(signals)
			}
		}
	}
}

func (w *authWatcher) canRead() bool {
	path := w.findLogPath()
	if path == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// poll 增量读取新日志行，返回产出的信号。
func (w *authWatcher) poll() []Signal {
	path := w.findLogPath()
	if path == "" {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	// 文件切换（轮转/换路径）：从头建立基线——新文件的历史不是我们的业务。
	if w.state.Path != path || st.Size() < w.state.Offset {
		w.state.Path = path
		w.state.Offset = st.Size()
		w.saveState()
		return nil
	}
	if st.Size() == w.state.Offset {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if _, err := f.Seek(w.state.Offset, 0); err != nil {
		return nil
	}
	var signals []Signal
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := reFailed.FindStringSubmatch(line); m != nil {
			ip := m[2]
			w.recordFail(ip)
			if burst := w.burstSignal(ip, line); burst != nil {
				signals = append(signals, *burst)
			}
			continue
		}
		if m := reAccept.FindStringSubmatch(line); m != nil {
			user, ip := m[1], m[2]
			if sig := w.acceptSignal(user, ip, line); sig != nil {
				signals = append(signals, *sig)
			}
		}
	}
	w.state.Offset = st.Size()
	w.saveState()
	return signals
}

// recordFail 记录一次失败并裁剪滑动窗口。
func (w *authWatcher) recordFail(ip string) {
	now := time.Now()
	list := append(w.state.Fails[ip], now.Unix())
	cut := now.Add(-time.Hour).Unix()
	keep := list[:0]
	for _, ts := range list {
		if ts >= cut {
			keep = append(keep, ts)
		}
	}
	w.state.Fails[ip] = keep
}

func (w *authWatcher) clearFails(ip string) {
	delete(w.state.Fails, ip)
}

// burstSignal 失败次数达到阈值时产出一条爆发信号，并清零窗口（下一轮重新计数）。
func (w *authWatcher) burstSignal(ip, line string) *Signal {
	count := len(w.state.Fails[ip])
	if count < w.opts.AuthFailBurst {
		return nil
	}
	sig := newSignal("auth", FamilyAuth, FingerprintBurst, ip, SeverityMedium,
		fmt.Sprintf("登录失败激增：来自 %s 的失败已达 %d 次", ip, count)).
		withEvidence(map[string]any{
			"ip": ip, "fail_count": count, "window": "1h", "last_line": truncate(line, 300),
		}).withTags("mitre:T1110", "scenario:ssh_bruteforce")
	w.state.Fails[ip] = nil
	return &sig
}

// acceptSignal 成功登录：对齐 OpsMini 的分级口径。
//
// 爆破后成功与「authorized_keys 刚被修改随后登录」判 critical（前者是入侵
// 信号，后者是典型后门落地）；非工作时段+新 IP high；新 IP / 非工作时段 medium；
// 常规登录记 info（仍然进事件中心留痕，但不会唤醒处置策略）。
func (w *authWatcher) acceptSignal(user, ip, line string) *Signal {
	now := time.Now()
	offHours := now.Hour() < 6
	recentFails := len(w.state.Fails[ip])
	_, seen := w.state.SeenIP[ip]
	keyChanged := authorizedKeysChanged(30 * time.Minute)

	severity := SeverityInfo
	reason := "常规登录"
	switch {
	case recentFails >= 5:
		severity, reason = SeverityCritical, "爆破后成功登录"
	case keyChanged:
		severity, reason = SeverityCritical, "authorized_keys 刚被修改随后登录"
	case !seen && offHours:
		severity, reason = SeverityHigh, "非工作时段 + 首次出现的来源地址"
	case !seen:
		severity, reason = SeverityMedium, "首次出现的来源地址"
	case offHours:
		severity, reason = SeverityMedium, "非工作时段登录"
	}
	sig := newSignal("auth", FamilyAuth, FingerprintLogin, ip, severity,
		fmt.Sprintf("SSH 登录：%s 来自 %s（%s）", user, ip, reason)).
		withEvidence(map[string]any{
			"user": user, "ip": ip, "new_ip": !seen, "off_hours": offHours,
			"recent_failures": recentFails, "authorized_keys_changed": keyChanged,
			"reason": reason, "line": truncate(line, 300),
		}).withTags("mitre:T1078", "scenario:ssh_login")
	if !seen {
		w.state.SeenIP[ip] = now.Format(time.RFC3339)
	}
	return &sig
}

// authorizedKeysChanged 判断最近 window 内是否有 authorized_keys 被修改。
// 只看 mtime 元数据，不读取文件内容（凭据目录永不读正文）。
func authorizedKeysChanged(window time.Duration) bool {
	cut := time.Now().Add(-window)
	check := func(path string) bool {
		st, err := os.Stat(path)
		return err == nil && st.ModTime().After(cut)
	}
	if check("/root/.ssh/authorized_keys") {
		return true
	}
	entries, err := os.ReadDir("/home")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if check(filepath.Join("/home", entry.Name(), ".ssh", "authorized_keys")) {
			return true
		}
	}
	return false
}
