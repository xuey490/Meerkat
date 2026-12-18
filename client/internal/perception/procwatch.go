package perception

// procwatch 进程异常检测（对标 OpsMini sentinel/procwatch）：
// 周期轮询进程表，找「不该存在的进程树」。轮询（而非 eBPF）意味着极短命的
// 进程可能漏采，这是文档化的限制；看得见的每一条都按属主与父链评估，
// 误报率可控。每 fingerprint+pid 30 分钟只报一次，与 OpsMini 一致。
//
// 跨平台实现走 gopsutil（Linux 读 /proc，Windows 走 NtQuerySystemInformation），
// 与 OpsMini 在 Windows 上的做法相同——OpsMini 已验证该路线可用，无需
// 自研 IP Helper/ETW。信号经既有 PerceptionBatch 通道上报，协议零改动。

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// procWatchInterval 是进程表轮询间隔（对齐 OpsMini 的 PollInterval 默认 2s）。
const procWatchInterval = 2 * time.Second

// procReReport 每 fingerprint+pid 的重复上报间隔：一个挖矿进程不该每 2 秒
// 刷一条信号，事件中心按 30 分钟一次足够。
const procReReport = 30 * time.Minute

// minerNames 是常见挖矿/恶意样本进程名片段（对标 OpsMini）。
var minerNames = []string{"minerd", "kdevtmpfsi", "xmrig", "kinsing", "sysupdate", "networkservice"}

// reverseShellMarkers 是命令行里的反弹 shell 标记（对标 OpsMini）。
var reverseShellMarkers = []string{"/dev/tcp/", "bash -i", "sh -i", "nc -e", "ncat -e", "socat", "exec 5<>", "0<&196"}

// shellNames 是 Web 服务用户绝不该派生的解释器/下载器（对标 OpsMini）。
var shellNames = map[string]bool{
	"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true,
	"curl": true, "wget": true, "nc": true, "ncat": true, "netcat": true,
	"socat": true, "python": true, "python3": true, "perl": true, "ruby": true,
	"php": true, "lua": true, "telnet": true,
	// Windows 侧等价物：cmd 与 powershell 是 webshell 最常见的落地点。
	"cmd": true, "cmd.exe": true, "powershell": true, "powershell.exe": true,
	"pwsh": true, "pwsh.exe": true,
}

// webAccountNames 是 Unix 上的 Web 服务账号（按进程 username 匹配）。
// 注意与 netwatch_linux.go 的 webUserNames（[]string，供 UID 解析）区分：
// 这里是 map，按名直查。
var webAccountNames = map[string]bool{
	"www-data": true, "nginx": true, "apache": true, "httpd": true,
	"lighttpd": true, "tomcat": true,
}

// webProcNames 是 Windows 上的 Web 服务工作进程（进程名小写匹配）。
// Windows 没有与 Unix 对齐的「web 用户」概念（IIS 应用池标识形如
// IIS AppPool\xxx，每站点一个，枚举代价高），按进程名判定更直接。
var webProcNames = map[string]bool{
	"w3wp": true, "w3wp.exe": true, "php-cgi": true, "php-cgi.exe": true,
	"httpd": true, "httpd.exe": true, "nginx": true, "apache": true,
	"tomcat": true, "tomcat9": true, "tomcat10": true,
}

// procWatcher 轮询进程表并产出 proc.anomaly 信号。
type procWatcher struct {
	opts Options
	mu   sync.Mutex
	// reported 每 fingerprint+pid 的上次上报时间（内存态即可：重启后重复
	// 报一条是可接受的，中心总线与聚合器还会再折叠一次）。
	reported map[string]time.Time
}

// startProcWatch 是平台无关的入口（worker 调用）：启动进程检测协程。
func startProcWatch(ctx context.Context, opts Options, out func([]Signal)) {
	if out == nil {
		return
	}
	w := &procWatcher{opts: opts, reported: map[string]time.Time{}}
	w.Run(ctx, out)
}

// Run 周期执行扫描直到 ctx 取消。
func (w *procWatcher) Run(ctx context.Context, out func([]Signal)) {
	t := time.NewTicker(procWatchInterval)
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

// scan 执行一轮进程检测。
//
// 签名借 gopsutil.Process 缓存句柄：先枚举 pid，再对每个 pid 按需取
// name/cmdline/username/ppid，短命进程在两次查询之间消失时逐字段容错跳过。
func (w *procWatcher) scan(out func([]Signal)) {
	pids, err := process.Pids()
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	for k, t := range w.reported {
		if now.Sub(t) > procReReport {
			delete(w.reported, k)
		}
	}

	var signals []Signal
	// parents 缓存 pid → 短名，同一条父链在多轮扫描间重复查询代价高。
	for _, pid := range pids {
		p, err := process.NewProcess(pid)
		if err != nil {
			continue
		}
		comm, err := p.Name()
		if err != nil || comm == "" {
			continue
		}
		comm = strings.TrimSuffix(comm, ".exe")
		lower := strings.ToLower(comm)

		// 1. 已知挖矿/恶意样本进程名。
		for _, m := range minerNames {
			if strings.Contains(lower, m) {
				cmdline, _ := p.Cmdline()
				signals = append(signals, w.emit(out, "proc.miner", pid, comm,
					SeverityCritical,
					"发现疑似挖矿进程："+comm+" (pid "+itoa64(int64(pid))+")",
					map[string]any{"pid": pid, "comm": comm, "cmdline": cmdline})...)
				break
			}
		}

		cmdline, _ := p.Cmdline()
		lowerCmd := strings.ToLower(cmdline)

		// 2. 命令行反弹 shell 标记。
		for _, marker := range reverseShellMarkers {
			if strings.Contains(lowerCmd, marker) {
				ppid := parentOf(p)
				signals = append(signals, w.emit(out, "proc.reverse_shell", pid, comm,
					SeverityCritical,
					"疑似反弹 Shell："+truncStr(cmdline, 120),
					map[string]any{"pid": pid, "comm": comm, "cmdline": cmdline,
						"ppid": ppid, "parent": procNameByPid(ppid)})...)
				break
			}
		}

		// 3. Web 服务用户/进程派生解释器或下载器。
		if shellNames[lower] && w.isWebSpawned(p) {
			ppid := parentOf(p)
			signals = append(signals, w.emit(out, "proc.web_shell_spawn", pid, comm,
				SeverityCritical,
				"Web 服务派生危险子进程："+comm+" (pid "+itoa64(int64(pid))+")",
				map[string]any{"pid": pid, "comm": comm, "cmdline": cmdline,
					"parent": procNameByPid(ppid)})...)
		}
	}
	if len(signals) > 0 {
		out(signals)
	}
}

// isWebSpawned 判断进程是否由 Web 服务身份派生。
//
// Unix 按属主 username 匹配 web 账号；Windows 没有「web 用户」，改按
// 父进程名匹配 IIS/Apache/Nginx 工作进程。两者都失败时返回 false——
// 判定不了就闭嘴，不误报。
func (w *procWatcher) isWebSpawned(p *process.Process) bool {
	if u, err := p.Username(); err == nil {
		if i := strings.IndexByte(u, '\\'); i >= 0 {
			u = u[i+1:] // Windows 域名前缀（NT AUTHORITY\...）
		}
		if webAccountNames[strings.ToLower(u)] {
			return true
		}
	}
	return webProcNames[strings.ToLower(procNameByPid(parentOf(p)))]
}

// parentOf 返回父 pid（查询失败返回 0）。
func parentOf(p *process.Process) int32 {
	ppid, err := p.Ppid()
	if err != nil {
		return 0
	}
	return ppid
}

// procNameByPid 按短名查询进程名（失败返回空串）。
func procNameByPid(pid int32) string {
	if pid <= 0 {
		return ""
	}
	p, err := process.NewProcess(pid)
	if err != nil {
		return ""
	}
	name, err := p.Name()
	if err != nil {
		return ""
	}
	return name
}

// emit 按 fingerprint+pid 去重后产出信号（30 分钟内同一进程同一指纹只报一次）。
func (w *procWatcher) emit(out func([]Signal), fp string, pid int32, comm, sev, msg string, evidence map[string]any) []Signal {
	key := fp + ":" + strconv.Itoa(int(pid))
	if _, ok := w.reported[key]; ok {
		return nil
	}
	w.reported[key] = time.Now()
	subj := comm + ":" + strconv.Itoa(int(pid))
	sig := newSignal(SignalKindProc, FamilyProcAnomaly, fp, subj, sev, msg).
		withEvidence(evidence).
		withTags("scenario:proc_anomaly")
	return []Signal{sig}
}
