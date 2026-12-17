//go:build !windows

package security

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Unix 的威胁扫描检查四类落点：进程表（挖矿关键词与临时目录内的可执行文件）、
// crontab（下载执行命令）、/etc/rc.local 与 systemd 自启动服务。
// Windows 专属的检查（Run 键 / 危险进程名 / Defender）在 threat_windows.go。

// minerKeywords 是常见挖矿程序的特征关键词（匹配进程名与命令行，小写比较）。
var minerKeywords = []string{
	"xmrig", "minerd", "cpuminer", "kdevtmpfsi", "kinsing", "kthreaddi",
	"cryptonight", "stratum", "minergate", "nanominer", "xmr-stak",
}

// ScanThreats 执行一轮威胁扫描，返回本轮命中的全部 findings。
//
// 功能（Unix）：
//   - 进程：进程名/命令行命中挖矿关键词 → critical；可执行文件位于 /tmp 或
//     /dev/shm → warning；
//   - 计划任务：命令含 curl/wget/base64 -d//dev/shm → warning；
//   - 启动项：/etc/rc.local 中可疑的下载执行行 → warning；systemd 已启用服务
//     名含 miner/xmrig/kdevtmpfs → critical。
//
// 返回：findings 与错误。单个数据源读取失败按"该源无发现"处理（尽力而为），
// 只有在枚举完全不可用时才返回错误。去重与 FirstSeen/LastSeen 由调用方维护，
// 返回条目的时间字段为零值。
func ScanThreats() ([]ThreatFinding, error) {
	var out []ThreatFinding
	out = append(out, scanMinerProcesses()...)
	out = append(out, scanSuspiciousCron()...)
	out = append(out, scanSuspiciousStartup()...)
	return out, nil
}

// procProcess 是从 /proc 读取到的一个进程的概要信息。
type procProcess struct {
	pid     int    // 进程号
	name    string // 进程名（/proc/<pid>/comm 首行）
	cmdline string // 完整命令行（NUL 分隔已转空格）
	exe     string // 可执行文件真实路径（readlink /proc/<pid>/exe，读不到为空）
}

// listProcesses 枚举 /proc 下的数字目录并读取每个进程的 comm/cmdline/exe。
// 单个进程读失败（恰好退出、权限不足）跳过该进程，不影响其余。
func listProcesses() []procProcess {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []procProcess
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid := atoiOrZero(e.Name())
		if pid <= 0 {
			continue
		}
		dir := filepath.Join("/proc", e.Name())
		p := procProcess{
			pid:     pid,
			name:    readTrim(filepath.Join(dir, "comm")),
			cmdline: strings.ReplaceAll(readProcBytes(filepath.Join(dir, "cmdline")), "\x00", " "),
			exe:     procExe(dir),
		}
		p.cmdline = strings.TrimSpace(p.cmdline)
		if p.name == "" && p.cmdline == "" {
			continue
		}
		out = append(out, p)
	}
	return out
}

// readProcBytes 读取文件原始内容，读失败返回空串。
func readProcBytes(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// procExe 返回进程可执行文件的真实路径；无权限或进程已退出时返回空串。
func procExe(procDir string) string {
	if s, err := os.Readlink(filepath.Join(procDir, "exe")); err == nil {
		return s
	}
	return ""
}

// scanMinerProcesses 扫描进程表：挖矿关键词命中为 critical，临时目录内的
// 可执行文件为 warning。
func scanMinerProcesses() []ThreatFinding {
	var out []ThreatFinding
	for _, p := range listProcesses() {
		lower := strings.ToLower(p.name + " " + p.cmdline)
		matched := ""
		for _, k := range minerKeywords {
			if strings.Contains(lower, k) {
				matched = k
				break
			}
		}
		if matched != "" {
			out = append(out, ThreatFinding{
				Kind: "process", Name: p.name, Severity: "critical",
				Detail: "检测到挖矿关键词「" + matched + "」：" + p.cmdline,
			})
			continue
		}
		// 可执行文件位于临时目录的进程（/tmp、/dev/shm）
		if p.exe != "" && (strings.HasPrefix(p.exe, "/tmp/") || strings.HasPrefix(p.exe, "/dev/shm/")) {
			out = append(out, ThreatFinding{
				Kind: "process", Name: p.name, Severity: "warning",
				Detail: "进程可执行文件位于临时目录：" + p.exe,
			})
		}
	}
	return out
}

// scanSuspiciousCron 扫描系统与用户 crontab 中的可疑下载执行命令。
func scanSuspiciousCron() []ThreatFinding {
	all := cronAllJobs()
	patterns := []string{"curl", "wget", "base64 -d", "/dev/shm"}
	var out []ThreatFinding
	for _, job := range all {
		lower := strings.ToLower(job.Command)
		for _, p := range patterns {
			if strings.Contains(lower, p) {
				out = append(out, ThreatFinding{
					Kind: "cron", Name: job.Command, Severity: "warning",
					Detail: "计划任务包含可疑下载执行：" + job.Command,
				})
				break
			}
		}
	}
	return out
}

// scanSuspiciousStartup 扫描启动项：/etc/rc.local 的可疑行与 systemd 已启用服务
// 中的挖矿痕迹。
func scanSuspiciousStartup() []ThreatFinding {
	var out []ThreatFinding
	// /etc/rc.local 中的可疑命令
	if data, err := os.ReadFile("/etc/rc.local"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "exit") {
				continue
			}
			lower := strings.ToLower(line)
			if strings.Contains(lower, "curl") || strings.Contains(lower, "wget") || strings.Contains(lower, "/tmp/") {
				out = append(out, ThreatFinding{
					Kind: "startup", Name: "rc.local", Severity: "warning",
					Detail: "可疑启动项：" + line,
				})
			}
		}
	}
	// systemd 已启用服务中指向可疑名称的项
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	data, err := exec.CommandContext(ctx, "systemctl", "list-unit-files", "--type=service", "--state=enabled", "--no-pager", "--no-legend").Output()
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) == 0 {
				continue
			}
			lower := strings.ToLower(f[0])
			if strings.Contains(lower, "miner") || strings.Contains(lower, "xmrig") || strings.Contains(lower, "kdevtmpfs") {
				out = append(out, ThreatFinding{
					Kind: "startup", Name: f[0], Severity: "critical",
					Detail: "可疑自启动服务：" + f[0],
				})
			}
		}
	}
	return out
}
