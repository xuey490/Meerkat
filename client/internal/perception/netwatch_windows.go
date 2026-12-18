//go:build windows

// Windows 异常外联检测（对标 OpsMini sentinel/netwatch.go 的 Windows 路线）：
// gopsutil 读 TCP 连接表（GetExtendedTcpTable），只看 ESTABLISHED；
//   - 远端端口在可疑端口表（4444/1337/31337…）→ net.suspicious_port（high）；
//   - Web 服务工作进程（w3wp/php-cgi/httpd…）连到非常规端口 →
//     net.web_process_outbound（medium）。Unix 的「web 用户」概念在这里
//     落到进程名上：IIS 应用池标识每站点一个，按进程名判定更直接。
//
// 每 key 30 分钟去重（内存态），与 OpsMini 一致。

package perception

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// netWatchIntervalWindows 是外联扫描间隔（对齐 OpsMini 20s）。
const netWatchIntervalWindows = 20 * time.Second

// netReReportWindows 每 key 的重复上报间隔（对齐 OpsMini 30min）。
const netReReportWindows = 30 * time.Minute

// benignRemotePorts 是 Web worker 打开的正常远端端口（对齐 OpsMini）。
var benignRemotePorts = map[int]bool{
	80: true, 443: true, 8080: true, 8443: true,
	3306: true, 5432: true, 6379: true, 27017: true,
	9200: true, 11211: true, 25: true, 587: true,
}

// suspiciousPorts 是几乎只出现在植入工具里的远端端口（对齐 OpsMini）。
var suspiciousPorts = map[int]bool{
	4444: true, 1337: true, 31337: true, 6667: true, 5555: true, 9999: true, 12345: true,
}

// netWatcherWindows 扫描 TCP 连接表。
type netWatcherWindows struct {
	opts     Options
	mu       sync.Mutex
	reported map[string]time.Time
}

// startNetWatch 是平台入口（worker 调用）。
func startNetWatch(ctx context.Context, opts Options, out func([]Signal)) {
	if out == nil {
		return
	}
	w := &netWatcherWindows{opts: opts, reported: map[string]time.Time{}}
	w.Run(ctx, out)
}

// Run 周期扫描直到 ctx 取消。
func (w *netWatcherWindows) Run(ctx context.Context, out func([]Signal)) {
	t := time.NewTicker(netWatchIntervalWindows)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.scan(out)
		}
	}
}

func (w *netWatcherWindows) scan(out func([]Signal)) {
	// "inet" 同时覆盖 v4 与 v6；gopsutil 在 Windows 上会顺带填好 Pid。
	conns, err := net.Connections("inet")
	if err != nil {
		return
	}
	var signals []Signal
	w.mu.Lock()
	now := time.Now()
	for k, t := range w.reported {
		if now.Sub(t) > netReReportWindows {
			delete(w.reported, k)
		}
	}
	for _, c := range conns {
		if c.Status != "ESTABLISHED" {
			continue
		}
		if c.Laddr.Port == 0 || c.Raddr.Port == 0 {
			continue
		}
		remote := c.Raddr.IP + ":" + strconv.Itoa(int(c.Raddr.Port))
		port := int(c.Raddr.Port)

		if suspiciousPorts[port] {
			key := "net.suspicious_port:" + remote
			if w.claim(key, now) {
				comm, pid := procOfConn(c.Pid)
				signals = append(signals,
					newSignal(SignalKindNet, FamilyNetAnomaly, "net.suspicious_port", remote, SeverityHigh,
						"外联到可疑端口 "+remote+"（"+comm+"）").
						withEvidence(map[string]any{"remote": remote, "port": port,
							"pid": pid, "comm": comm}).
						withTags("mitre:T1571", "scenario:egress"))
			}
			continue
		}

		comm, pid := procOfConn(c.Pid)
		if webProcNames[strings.ToLower(strings.TrimSuffix(comm, ".exe"))] && !benignRemotePorts[port] {
			key := "net.web_process_outbound:" + remote
			if w.claim(key, now) {
				signals = append(signals,
					newSignal(SignalKindNet, FamilyNetAnomaly, "net.web_process_outbound", remote, SeverityMedium,
						"Web 服务进程发起非常规外联 "+remote+"（"+comm+"）").
						withEvidence(map[string]any{"remote": remote, "port": port,
							"pid": pid, "comm": comm}).
						withTags("scenario:egress"))
			}
		}
	}
	w.mu.Unlock()
	if len(signals) > 0 {
		out(signals)
	}
}

// claim 抢占一个上报 key（调用方持有 w.mu）。
func (w *netWatcherWindows) claim(key string, now time.Time) bool {
	if _, seen := w.reported[key]; seen {
		return false
	}
	w.reported[key] = now
	return true
}

// procOfConn 返回连接归属进程名与 pid（查询失败返回 "-"）。
func procOfConn(pid int32) (string, int32) {
	if pid <= 0 {
		return "-", 0
	}
	p, err := process.NewProcess(pid)
	if err != nil {
		return "-", pid
	}
	name, err := p.Name()
	if err != nil || name == "" {
		return "-", pid
	}
	return name, pid
}
