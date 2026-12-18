//go:build windows

// Windows 登录审计（对标 OpsMini 的 authwatch 语义，数据源换成安全事件日志）：
//   - 4625 失败登录 → 同源 IP 滑动 1h 窗口计数，达 AuthFailBurst → auth.failed_burst；
//   - 4624 成功登录 → 只统计「人真的登进来了」的类型（对齐中心
//     security/login_windows.go 的 isHumanLogon：2 交互 / 3 网络 / 8 明文 /
//     10 远程 / 11 缓存；4 批处理、5 服务、7 解锁是机器行为，全算会让成功
//     登录数虚高一个量级），按四特征分级（爆破后成功 / 非工作时段+新 IP /
//     新 IP / 非工作时段），常规登录只记 IP 集合不产信号——与 Linux 版一致。
//
// 读取走 wevtutil（系统自带，无外部依赖；agent 以 SYSTEM/管理员运行时
// Security 日志可读）。水位是「事件时间 + 最后处理的 EventRecordID」：
// 时间过滤决定查询范围，RecordID 挡住重叠区间里的重复处理。
//
// 机器账号（账户名以 $ 结尾）与没有来源 IP 的本机登录不参与统计。

package perception

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// authWatchIntervalWindows 是事件日志轮询间隔（对齐 Linux 版 10s）。
const authWatchIntervalWindows = 10 * time.Second

// authQueryTimeout 是单次 wevtutil 查询的超时。
const authQueryTimeout = 30 * time.Second

// authQueryCap 是单轮最多处理的事件数：安全日志被服务账号刷屏时，把一轮
// 处理量封顶，水位停在最后一条事件时间上，下一轮接着消化。
const authQueryCap = 1000

// authStateWindows 是登录解析的持久化状态。
type authStateWindows struct {
	// Watermark 上次查询的事件时间下界（RFC3339）。
	Watermark string `json:"watermark"`
	// LastRecordID 已处理的最大事件记录号（挡住时间重叠区间的重复处理）。
	LastRecordID uint64 `json:"lastRecordId"`
	// SeenIP 出现过的成功登录来源 IP（key=IP, value=首次时间 RFC3339）。
	SeenIP map[string]string `json:"seenIp"`
	// Fails 每来源 IP 的近期失败时间戳（秒级，滑动 1h 窗口）。
	Fails map[string][]int64 `json:"fails"`
	// SavedAt 状态落盘时间。
	SavedAt time.Time `json:"savedAt"`
}

// wevtEvent 是 wevtutil XML 输出里的一条事件（只取需要的字段）。
type wevtEvent struct {
	System struct {
		EventID      uint32 `xml:"EventID"`
		EventRecordID uint64 `xml:"EventRecordID"`
		TimeCreated  struct {
			SystemTime string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
	} `xml:"System"`
	EventData struct {
		Data []wevtData `xml:"Data"`
	} `xml:"EventData"`
}

type wevtData struct {
	Name  string `xml:"Name,attr"`
	Value string `xml:",chardata"`
}

// authWatcherWindows 跟踪安全事件日志并产出登录信号。
type authWatcherWindows struct {
	opts  Options
	mu    sync.Mutex
	state authStateWindows
}

// startAuthWatch 是平台入口（worker 调用）。
func startAuthWatch(ctx context.Context, opts Options, out func([]Signal)) {
	if out == nil {
		return
	}
	w := &authWatcherWindows{opts: opts}
	w.state = authStateWindows{SeenIP: map[string]string{}, Fails: map[string][]int64{}}
	w.loadState()
	w.Run(ctx, out)
}

func (w *authWatcherWindows) statePath() string {
	return filepath.Join(w.opts.StateDir, "authwatch-windows.json")
}

func (w *authWatcherWindows) loadState() {
	b, err := os.ReadFile(w.statePath())
	if err != nil {
		return
	}
	var st authStateWindows
	if err := json.Unmarshal(b, &st); err != nil {
		return
	}
	if st.SeenIP == nil {
		st.SeenIP = map[string]string{}
	}
	if st.Fails == nil {
		st.Fails = map[string][]int64{}
	}
	w.state = st
}

func (w *authWatcherWindows) saveState() {
	if err := os.MkdirAll(w.opts.StateDir, 0o700); err != nil {
		return
	}
	w.state.SavedAt = time.Now()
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

// Run 周期轮询直到 ctx 取消。
func (w *authWatcherWindows) Run(ctx context.Context, out func([]Signal)) {
	t := time.NewTicker(authWatchIntervalWindows)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			w.mu.Lock()
			w.saveState()
			w.mu.Unlock()
			return
		case <-t.C:
			w.poll(ctx, out)
		}
	}
}

// poll 查询新增登录事件并产出信号。
//
// 首轮（无水位）只建立基线：历史登录不是我们的业务，否则装完 Agent 当天
// 就会拿全部历史登录刷一遍「首次出现的来源地址」。
func (w *authWatcherWindows) poll(ctx context.Context, out func([]Signal)) {
	events, err := w.queryEvents(ctx)
	if err != nil {
		// 读不到（权限不足 / 日志被清）就本轮跳过；每次都记日志会刷屏，
		// 只在连续失败时才有意义，这里交给事件中心的能力声明兜底。
		return
	}
	if len(events) == 0 {
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	first := w.state.LastRecordID == 0 && w.state.Watermark == ""
	var signals []Signal
	var maxRecord uint64
	var maxTime time.Time

	for i := range events {
		ev := &events[i]
		recordID := ev.System.EventRecordID
		if recordID <= w.state.LastRecordID {
			continue
		}
		if recordID > maxRecord {
			maxRecord = recordID
		}
		if at, err := time.Parse(time.RFC3339Nano, ev.System.TimeCreated.SystemTime); err == nil {
			if at.After(maxTime) {
				maxTime = at
			}
		}
		if first {
			// 首轮只推进水位，不产信号。
			continue
		}
		if sig := w.handleEvent(ev, recordID); sig != nil {
			signals = append(signals, *sig)
		}
	}

	if maxRecord > 0 {
		w.state.LastRecordID = maxRecord
		if !maxTime.IsZero() {
			w.state.Watermark = maxTime.UTC().Format(time.RFC3339Nano)
		}
	}
	if len(signals) > 0 {
		out(signals)
	}
	w.saveState()
}

// queryEvents 调 wevtutil 拉取水位之后的 4624/4625 事件。
//
// 时间过滤用 Event Log 的 XPath 子集（TimeCreated[@SystemTime >= '...']），
// /rd:false 让结果按时间正序返回，处理顺序与发生顺序一致。
func (w *authWatcherWindows) queryEvents(ctx context.Context) ([]wevtEvent, error) {
	watermark := w.state.Watermark
	if watermark == "" {
		// 首轮：只看最近 5 分钟，建立基线的同时把「刚装完就有登录」这种
		// 恰好发生在安装窗口内的事件也不放过。
		watermark = time.Now().Add(-5 * time.Minute).UTC().Format(time.RFC3339Nano)
	}
	query := "*[System[(EventID=4624 or EventID=4625) and TimeCreated[@SystemTime >= '" + watermark + "']]]"

	runCtx, cancel := context.WithTimeout(ctx, authQueryTimeout)
	defer cancel()
	out, err := exec.CommandContext(runCtx, "wevtutil", "qe", "Security",
		"/q:"+query, "/f:XML", "/c:"+itoa64(authQueryCap), "/rd:false").Output()
	if err != nil {
		return nil, err
	}
	return parseWevtXML(out)
}

// parseWevtXML 解析 wevtutil 的 XML 流（多个 <Event> 根元素，无包裹节点，
// 用流式 Decoder 逐条读）。
func parseWevtXML(raw []byte) ([]wevtEvent, error) {
	// wevtutil 输出可能带 UTF-16 BOM：XML 声明交给 Decoder 处理，
	// 这里只剥 BOM。
	trimmed := strings.TrimPrefix(string(raw), "\ufeff")
	dec := xml.NewDecoder(strings.NewReader(trimmed))
	var events []wevtEvent
	for {
		var ev wevtEvent
		if err := dec.Decode(&ev); err != nil {
			// io.EOF（正常结束）或单条损坏：已解析的部分照常返回。
			break
		}
		if ev.System.EventID == 4624 || ev.System.EventID == 4625 {
			events = append(events, ev)
		}
	}
	return events, nil
}

// handleEvent 处理一条登录事件，返回应产出的信号（可为 nil）。
func (w *authWatcherWindows) handleEvent(ev *wevtEvent, recordID uint64) *Signal {
	fields := map[string]string{}
	for _, d := range ev.EventData.Data {
		if d.Name != "" {
			fields[d.Name] = d.Value
		}
	}
	user := fields["TargetUserName"]
	ip := fields["IpAddress"]
	if user == "" || strings.HasSuffix(user, "$") {
		// 机器账号（COMPUTER$）是域行为的正常噪音。
		return nil
	}
	if ip == "" || ip == "-" || ip == "::1" || ip == "127.0.0.1" {
		// 本机登录没有来源地址可审计。
		return nil
	}

	now := time.Now()
	if ev.System.EventID == 4625 {
		w.recordFail(ip, now)
		count := len(w.state.Fails[ip])
		if count >= w.opts.AuthFailBurst {
			w.state.Fails[ip] = nil
			sig := newSignal(SignalKindAuth, FamilyAuth, FingerprintBurst, ip, SeverityMedium,
				"登录失败激增：来自 "+ip+" 的失败已达 "+itoa64(int64(count))+" 次（账户 "+user+"）").
				withEvidence(map[string]any{
					"ip": ip, "user": user, "fail_count": count, "window": "1h",
					"event_id": 4625, "record_id": recordID,
				}).
				withTags("mitre:T1110", "scenario:windows_bruteforce")
			return &sig
		}
		return nil
	}

	// 4624 成功登录：只看人类登录类型（对齐中心 isHumanLogon）。
	logonType := atoiSafeW(fields["LogonType"])
	if !isHumanLogonType(logonType) {
		return nil
	}

	offHours := now.Hour() < 6
	recentFails := len(w.state.Fails[ip])
	_, seen := w.state.SeenIP[ip]

	var severity, reason string
	switch {
	case seen && recentFails >= 5:
		severity, reason = SeverityHigh, "爆破后成功登录"
	case !seen && offHours:
		severity, reason = SeverityHigh, "非工作时段 + 首次出现的来源地址"
	case !seen:
		severity, reason = SeverityMedium, "首次出现的来源地址"
	case offHours:
		severity, reason = SeverityMedium, "非工作时段登录"
	default:
		// 常规登录：只记 IP 集合，不产信号（与 Linux 版一致的取舍）。
		w.state.SeenIP[ip] = now.Format(time.RFC3339)
		return nil
	}
	sig := newSignal(SignalKindAuth, FamilyAuth, FingerprintLogin, ip, severity,
		"Windows 登录："+user+" 来自 "+ip+"（"+reason+"）").
		withEvidence(map[string]any{
			"user": user, "ip": ip, "new_ip": !seen, "off_hours": offHours,
			"recent_failures": recentFails, "logon_type": logonType,
			"event_id": 4624, "record_id": recordID,
		}).
		withTags("mitre:T1078", "scenario:windows_login")
	if !seen {
		w.state.SeenIP[ip] = now.Format(time.RFC3339)
	}
	return &sig
}

// recordFail 记录一次失败并裁剪滑动窗口。
func (w *authWatcherWindows) recordFail(ip string, now time.Time) {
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

// isHumanLogonType 判断 4624 登录类型是否代表「有人真的登录了」。
// 与中心 security/login_windows.go 同一口径：2 交互、3 网络、8 明文网络、
// 10 远程交互、11 缓存交互；4 批处理、5 服务、7 解锁是机器行为。
func isHumanLogonType(t int) bool {
	switch t {
	case 0, 2, 3, 8, 10, 11:
		return true
	default:
		return false
	}
}

// atoiSafeW 解析整数字段（失败返回 0，由 isHumanLogonType 归为机器行为）。
func atoiSafeW(s string) int {
	n := 0
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}
