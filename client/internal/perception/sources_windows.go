//go:build windows

// Windows 平台的感知采集源：文件（collect_files_windows.go）、服务、软件包、
// 账号、防火墙、定时任务 —— 与 Linux 六源一一对应。
package perception

import (
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// builtinSources 返回 Windows 平台的采集器清单（文件源走 collectFiles 专用路径）。
func builtinSources(opts Options) []namedSource {
	return []namedSource{
		{name: "services", kind: ChangeKindService, run: runServicesSource},
		// packages 清单快照只更新基线不产信号（对齐 OpsMini 的 snapshotPackages）。
		{name: "packages", kind: ChangeKindPackage, silent: true, run: runPackagesSource},
		{name: "accounts", kind: ChangeKindAccount, run: runAccountsSource},
		{name: "firewall", kind: ChangeKindFirewall, run: runFirewallSource},
		{name: "cron", kind: ChangeKindCron, run: runCronSource},
	}
}

// authWatchSupported Windows 暂不支持 auth.log 解析（登录事件走 EventLog，Phase 2）。
func authWatchSupported() bool { return false }

// runServicesSource 快照 Windows 服务状态（Name=State@ProcessId）。
//
// 带 ProcessId：服务重启后 State 可能仍是 Running，但 PID 必变 —— 与 Linux 侧
// 用 ActiveEnterTimestampMonotonic 抓「原地重启」是同一个思路。
func runServicesSource(opts Options) (Snapshot, error) {
	out, err := runPS(`Get-CimInstance Win32_Service | ForEach-Object { $_.Name + '=' + $_.State + '@' + $_.ProcessId }`)
	if err != nil {
		return nil, err
	}
	return snapshotLines(out), nil
}

// runPackagesSource 快照已安装软件（卸载注册表键，Name=Version）。
//
// key 用 DisplayName（不带 pkg: 前缀），与 Linux 侧 pkglog 的纯包名对齐。
func runPackagesSource(opts Options) (Snapshot, error) {
	const script = `
$paths = @(
  'HKLM:/SOFTWARE/Microsoft/Windows/CurrentVersion/Uninstall/*',
  'HKLM:/SOFTWARE/WOW6432Node/Microsoft/Windows/CurrentVersion/Uninstall/*'
)
foreach ($p in $paths) {
  Get-ItemProperty $p -ErrorAction SilentlyContinue | ForEach-Object {
    if ($_.DisplayName) { Write-Output ($_.DisplayName + '=' + $_.DisplayVersion) }
  }
}`
	out, err := runPS(script)
	if err != nil {
		return nil, err
	}
	return snapshotLines(out), nil
}

// runAccountsSource 快照本地用户、启用状态与 Administrators 组成员。
//
// 对齐 Linux 侧账号源：用户清单 + 特权组成员 —— 「新增一个本地用户并加进
// Administrators」是 Windows 上最典型的持久化形状。
func runAccountsSource(opts Options) (Snapshot, error) {
	const script = `
Get-LocalUser -ErrorAction SilentlyContinue | ForEach-Object {
  'account:user:' + $_.Name + '=' + $_.Enabled
}
Get-LocalGroupMember -Group 'Administrators' -ErrorAction SilentlyContinue | ForEach-Object {
  'account:admin:' + $_.Name + '=member'
}`
	out, err := runPS(script)
	if err != nil {
		return nil, err
	}
	return snapshotLines(out), nil
}

// runFirewallSource 快照 Windows 防火墙：各配置文件开关 + 已启用规则。
//
// 规则 key 用唯一的 Name（DisplayName 会重名，实测 473 条启用规则只映射出
// 321 个 key —— 同名的规则互相覆盖，用户改的规则可能根本不在快照里）。
// value 里带 DisplayName 供人读。
func runFirewallSource(opts Options) (Snapshot, error) {
	const script = `
$profiles = Get-NetFirewallProfile -ErrorAction SilentlyContinue | ForEach-Object {
  'fw:profile:' + $_.Name + '=' + $_.Enabled
}
$profiles
Get-NetFirewallRule -ErrorAction SilentlyContinue | Where-Object { $_.Enabled -eq 'True' } | ForEach-Object {
  'fw:rule:' + $_.Name + '=' + $_.DisplayName + '|' + $_.Direction + '|' + $_.Action
}`
	out, err := runPS(script)
	if err != nil {
		return nil, err
	}
	return snapshotLines(out), nil
}

// runCronSource 快照 Windows 计划任务（非 Disabled）：任务名 + 动作命令。
//
// 动作命令是关键：对齐 Linux crontab 的「新增任务：* * * * * curl ...」，
// 能看出任务到底在执行什么（可疑命令行会被复核规则加分）。
func runCronSource(opts Options) (Snapshot, error) {
	// 除 State 外还带 LastRunTime / LastTaskResult：任务「启动」后往往几秒就
	// 跑完回到 Ready，60s 轮询抓不到 Running 状态 —— 只看 State 的话
	// 「停止」有记录、「启动」永远没有。LastRunTime 每次运行都会更新，
	// 用它才能把「任务被执行过」记下来。
	const script = `
$tasks = @(Get-ScheduledTask -ErrorAction SilentlyContinue | Where-Object { $_.State -ne 'Disabled' })
$infoMap = @{}
$tasks | Get-ScheduledTaskInfo -ErrorAction SilentlyContinue | ForEach-Object {
  $infoMap[$_.TaskPath + '|' + $_.TaskName] = $_
}
foreach ($t in $tasks) {
  $info = $infoMap[$t.TaskPath + '|' + $t.TaskName]
  $last = ''
  if ($info -and $info.LastRunTime) { $last = $info.LastRunTime.ToString('yyyy-MM-dd HH:mm:ss') }
  $result = ''
  if ($info) { $result = [string]$info.LastTaskResult }
  $actions = ($t.Actions | ForEach-Object { ($_.Execute + ' ' + $_.Arguments).Trim() }) -join '; '
  'task:' + $t.TaskPath + $t.TaskName + '=' + $t.State + '|' + $last + '|' + $result + '|' + $actions
}`
	out, err := runPS(script)
	if err != nil {
		return nil, err
	}
	return snapshotLines(out), nil
}

// snapshotLines 把 "key=value" 文本逐行装进快照（Windows 版本无前缀转换）。
func snapshotLines(text string) Snapshot {
	snap := Snapshot{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i := strings.IndexByte(line, '='); i > 0 {
			snap[line[:i]] = line[i+1:]
		}
	}
	if len(snap) == 0 {
		return nil
	}
	return snap
}

// psMu 串行化 PS 调用。
//
// 多个采集源（accounts / firewall / cron / packages）各自独立 goroutine，
// 同一秒一起启动 PS 进程会并发冲突，实测 4 个源同时报 exit status 5
// （Access is denied）。串行化后每个脚本几十毫秒到几秒，总耗时可接受。
var psMu sync.Mutex

// runPS 执行一段 PS 脚本并返回 stdout（超时 60s：注册表枚举较慢）。
func runPS(script string) (string, error) {
	psMu.Lock()
	defer psMu.Unlock()
	// 强制以 UTF-8 输出：中文版 Windows 的控制台默认代码页是 GBK(936)，
	// 直接 CombinedOutput 拿到的是 GBK 字节，Go 按 UTF-8 解会变成乱码
	// （实测：注册表里的「微软输入法」变成 "΢�����뷨"）。
	const utf8Prelude = "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; "
	// 绝对路径 + ExecutionPolicy Bypass：PATH 被污染时仍能启动；某些机器上
	// 受限执行策略会让 -Command 直接以 exit status 5 退出且无输出。
	cmd := exec.Command(`C://Windows//System32//WindowsPowerShell//v1.0//powershell.exe`,
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", utf8Prelude+script)
	type psResult struct {
		out []byte
		err error
	}
	done := make(chan psResult, 1)
	go func() {
		b, err := cmd.CombinedOutput()
		done <- psResult{out: b, err: err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			// 带上 PS 的输出（stderr 已合并）：只报 "exit status 5" 看不到任何
			// 线索，排障时只能猜。
			msg := strings.TrimSpace(string(r.out))
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return "", fmt.Errorf("ps: %v: %s", r.err, msg)
		}
		return string(r.out), nil
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		return "", fmt.Errorf("powershell: timeout")
	}
}

// collectPkgLogSignals Windows 没有 dpkg/dnf 日志源（包变更由静默包清单基线承担）。
func collectPkgLogSignals(_ Options) []Signal { return nil }
