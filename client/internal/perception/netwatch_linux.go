//go:build linux

// netwatch 异常外联检测，对标 OpsMini sentinel/netwatch：
//
//   - 每 20s 解析 /proc/net/tcp{,6} 的 ESTABLISHED 套接字，回查属主进程
//     （fd 表 → inode → pid → uid/comm/cmdline）；
//   - 外联到已知攻击端口（4444/1337/31337…）→ high（mitre:T1571）；
//   - Web 服务用户（www-data/nginx/apache…）发起非常规端口外联 → medium
//     ——Web 用户本来只需要访问数据库和 HTTP 上游，其余外联通常意味着
//     已被攻破（reverse shell / 数据外带）。
//
// 同一目标 30 分钟内只报一次（内存去重；中心侧还有信号级 DedupKey 兜底）。
package perception

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// benignRemotePorts 是 Web worker 正常会访问的远端端口。
var benignRemotePorts = map[int]bool{
	80: true, 443: true, 8080: true, 8443: true,
	3306: true, 5432: true, 6379: true, 27017: true,
	9200: true, 11211: true, 25: true, 587: true,
}

// suspiciousPorts 几乎只出现在手工入侵里。
var suspiciousPorts = map[int]bool{
	4444: true, 1337: true, 31337: true, 6667: true, 5555: true, 9999: true, 12345: true,
}

// webUserNames 是常见的 Web 服务运行账号。
var webUserNames = []string{"www-data", "nginx", "apache", "httpd", "lighttpd", "tomcat"}

// netWatcher 是外联检测器。
type netWatcher struct {
	opts     Options
	webUIDs  map[int]bool
	mu       sync.Mutex
	reported map[string]time.Time
}

func newNetWatcher(opts Options) *netWatcher {
	uids := map[int]bool{}
	for _, name := range webUserNames {
		if uid := userUID(name); uid > 0 {
			uids[uid] = true
		}
	}
	return &netWatcher{opts: opts, webUIDs: uids, reported: map[string]time.Time{}}
}

// startNetWatch 平台入口（worker 调用）：启动外联检测协程。
func startNetWatch(ctx context.Context, opts Options, out func([]Signal)) {
	w := newNetWatcher(opts)
	logf("netwatch started (web_uids=%d)", len(w.webUIDs))
	w.Run(ctx, out)
}

// Run 每 20s 扫描一轮（对标 OpsMini 的节奏；快照类源是分钟级，外联要秒级）。
func (w *netWatcher) Run(ctx context.Context, out func([]Signal)) {
	if out == nil {
		return
	}
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if signals := w.scan(); len(signals) > 0 {
				out(signals)
			}
		}
	}
}

// remoteEP 是一个 ESTABLISHED 套接字的远端地址。
type remoteEP struct {
	ip   string
	port int
}

func (w *netWatcher) scan() []Signal {
	endpoints := map[string]remoteEP{} // socket inode -> remote endpoint
	collectEstablished("/proc/net/tcp", endpoints)
	collectEstablished("/proc/net/tcp6", endpoints)
	if len(endpoints) == 0 {
		return nil
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	for k, t := range w.reported {
		if now.Sub(t) > 30*time.Minute {
			delete(w.reported, k)
		}
	}

	owners := socketOwners()
	scanLogged := false
	var signals []Signal
	for inode, ep := range endpoints {
		pid, ok := owners[inode]
		if !ok {
			continue
		}
		if !scanLogged {
			scanLogged = true
			logf("netwatch: %d established sockets tracked", len(endpoints))
		}
		uid := procUID(pid)
		comm := procComm(pid)

		if suspiciousPorts[ep.port] {
			key := "net.suspicious_port:" + ep.ip + ":" + strconv.Itoa(ep.port)
			if _, seen := w.reported[key]; seen {
				continue
			}
			w.reported[key] = now
			signals = append(signals, newSignal("net", "net.anomaly", "net.suspicious_port",
				ep.ip+":"+strconv.Itoa(ep.port), SeverityHigh,
				"外联到可疑端口 "+ep.ip+":"+strconv.Itoa(ep.port)+"（"+comm+"）").
				withTags("mitre:T1571", "scenario:egress").
				withEvidence(map[string]any{"remote": ep.ip, "port": ep.port,
					"pid": pid, "comm": comm, "cmdline": truncStr(procCmdline(pid), 300)}))
			continue
		}

		if w.webUIDs[uid] && !benignRemotePorts[ep.port] {
			key := "net.web_user_outbound:" + ep.ip + ":" + strconv.Itoa(ep.port)
			if _, seen := w.reported[key]; seen {
				continue
			}
			w.reported[key] = now
			signals = append(signals, newSignal("net", "net.anomaly", "net.web_user_outbound",
				ep.ip+":"+strconv.Itoa(ep.port), SeverityMedium,
				"Web 用户发起非常规外联 "+ep.ip+":"+strconv.Itoa(ep.port)+"（"+comm+"）").
				withTags("scenario:egress").
				withEvidence(map[string]any{"remote": ep.ip, "port": ep.port,
					"pid": pid, "comm": comm, "uid": uid}))
		}
	}
	return signals
}

// collectEstablished 解析 /proc/net/tcp*，只保留 ESTABLISHED 套接字。
func collectEstablished(path string, out map[string]remoteEP) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for i, ln := range strings.Split(string(b), "\n") {
		if i == 0 || strings.TrimSpace(ln) == "" {
			continue
		}
		f := strings.Fields(ln)
		if len(f) < 10 {
			continue
		}
		if f[3] != "01" { // 01 = TCP_ESTABLISHED
			continue
		}
		ip, port, ok := parseHexAddr(f[2])
		if !ok {
			continue
		}
		out[f[9]] = remoteEP{ip: ip, port: port}
	}
}

// parseHexAddr 解码 "0100007F:1F90" 形式的小端地址。
func parseHexAddr(s string) (string, int, bool) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return "", 0, false
	}
	port64, err := strconv.ParseInt(parts[1], 16, 32)
	if err != nil {
		return "", 0, false
	}
	raw, err := hex.DecodeString(parts[0])
	if err != nil || len(raw) < 4 {
		return "", 0, false
	}
	// IPv4 在 /proc/net/tcp 里是小端 uint32。
	ip := strconv.Itoa(int(raw[3])) + "." + strconv.Itoa(int(raw[2])) + "." +
		strconv.Itoa(int(raw[1])) + "." + strconv.Itoa(int(raw[0]))
	if len(raw) == 16 {
		if isV4Mapped(raw) {
			ip = strconv.Itoa(int(raw[12])) + "." + strconv.Itoa(int(raw[13])) + "." +
				strconv.Itoa(int(raw[14])) + "." + strconv.Itoa(int(raw[15]))
		} else {
			ip = "[" + hex.EncodeToString(raw) + "]"
		}
	}
	return ip, int(port64), true
}

func isV4Mapped(raw []byte) bool {
	for i := 0; i < 10; i++ {
		if raw[i] != 0 {
			return false
		}
	}
	return raw[10] == 0xff && raw[11] == 0xff
}

// socketOwners 扫描 fd 表建立 socket inode → pid 映射（有总量上限）。
func socketOwners() map[string]int {
	out := map[string]int{}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return out
	}
	scanned := 0
	for _, e := range entries {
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
			scanned++
			if scanned > 20000 {
				return out
			}
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil || !strings.HasPrefix(target, "socket:[") {
				continue
			}
			inode := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
			out[inode] = pid
		}
	}
	return out
}

// procCmdline 返回 pid 的命令行（空格分隔）。
func procCmdline(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
}

// procComm 返回 pid 的短进程名。
func procComm(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// procUID 返回 pid 的真实 uid。
func procUID(pid int) int {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return -1
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(ln, "Uid:") {
			f := strings.Fields(ln)
			if len(f) >= 2 {
				n, _ := strconv.Atoi(f[1])
				return n
			}
		}
	}
	return -1
}

// userUID 按 /etc/passwd 把用户名解析成 uid。
func userUID(name string) int {
	b, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return -1
	}
	for _, ln := range strings.Split(string(b), "\n") {
		f := strings.Split(ln, ":")
		if len(f) >= 3 && f[0] == name {
			n, _ := strconv.Atoi(f[2])
			return n
		}
	}
	return -1
}
