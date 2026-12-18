package remote

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// systemCommandTimeout 是「系统管理」页实时采集命令的执行超时。
//
// 网络/网卡速率需要采样两次（间隔 1 秒），Windows 侧 PowerShell 启动本身也要 1~3 秒，
// 因此比普通命令（15s）留更宽的余量。
const systemCommandTimeout = 25 * time.Second

// SystemProcess 是「系统管理 · 进程」列表的一条进程。
type SystemProcess struct {
	// PID 进程号。
	PID int `json:"pid"`
	// Name 进程名。
	Name string `json:"name"`
	// Kind 进程类型：app 应用进程 / system 系统进程。
	Kind string `json:"kind"`
	// User 进程属主（Windows 取不到时为空）。
	User string `json:"user"`
	// MemPerc 内存占用百分比。
	MemPerc float64 `json:"memPercent"`
	// RSSBytes 常驻内存字节数。
	RSSBytes uint64 `json:"rssBytes"`
	// Status 运行状态：running / sleeping / waiting / zombie / stopped / idle / not_responding / unknown。
	Status string `json:"status"`
	// Command 完整命令行（Windows 为可执行路径）。
	Command string `json:"command,omitempty"`
}

// SystemNetworkInterface 是「系统管理 · 网络」的一张网卡。
type SystemNetworkInterface struct {
	// Name 网卡名（Linux：eth0 / lo；Windows：适配器名）。
	Name string `json:"name"`
	// Description 网卡描述（Windows 适配器描述）。
	Description string `json:"description,omitempty"`
	// MAC MAC 地址。
	MAC string `json:"mac"`
	// IPv4 IPv4 地址（含前缀长度，如 192.168.1.18/24）。
	IPv4 []string `json:"ipv4"`
	// IPv6 IPv6 地址（含前缀长度）。
	IPv6 []string `json:"ipv6"`
	// RxRateBps 接收速率（字节/秒）。
	RxRateBps float64 `json:"rxRateBps"`
	// TxRateBps 发送速率（字节/秒）。
	TxRateBps float64 `json:"txRateBps"`
	// Up 是否已连接（启用且链路可用）。
	Up bool `json:"up"`
}

// SystemRoute 是「系统管理 · 网络」路由表的一行。
type SystemRoute struct {
	// Destination 目标网络（不含前缀，如 0.0.0.0、192.168.1.0）。
	Destination string `json:"destination"`
	// Gateway 网关（直连路由为空）。
	Gateway string `json:"gateway"`
	// Mask 子网掩码（IPv4 点分十进制；IPv6 用 /前缀）。
	Mask string `json:"mask"`
	// Metric 跃点数。
	Metric int `json:"metric"`
	// Iface 出口网卡。
	Iface string `json:"iface"`
}

// SystemNetwork 是「系统管理 · 网络」的完整数据。
type SystemNetwork struct {
	Interfaces []SystemNetworkInterface `json:"interfaces"`
	Routes     []SystemRoute            `json:"routes"`
}

// SystemPort 是「系统管理 · 端口」的一条监听端口。
type SystemPort struct {
	// Port 端口号。
	Port int `json:"port"`
	// Protocol 协议：tcp / udp。
	Protocol string `json:"protocol"`
	// Process 进程名（取不到为空）。
	Process string `json:"process"`
	// PID 进程号（取不到为 0）。
	PID int `json:"pid"`
	// Address 监听地址（0.0.0.0 / :: / 127.0.0.1 等）。
	Address string `json:"address"`
}

// SystemDisk 是「系统管理 · 磁盘」的一块挂载点。
type SystemDisk struct {
	// Device 设备（Linux：/dev/sda5；Windows：C:）。
	Device string `json:"device"`
	// MountPoint 挂载点（Windows 为盘符）。
	MountPoint string `json:"mountPoint"`
	// FSType 文件系统（ext4 / xfs / NTFS 等）。
	FSType string `json:"fsType"`
	// TotalBytes 总容量（字节）。
	TotalBytes uint64 `json:"totalBytes"`
	// UsedBytes 已用容量（字节）。
	UsedBytes uint64 `json:"usedBytes"`
	// UsagePercent 使用率百分比（0~100）。
	UsagePercent float64 `json:"usagePercent"`
}

// SystemUser 是「系统管理 · 用户」的一条用户。
type SystemUser struct {
	// Username 用户名。
	Username string `json:"username"`
	// UID Linux UID / Windows SID。
	UID string `json:"uid"`
	// GID Linux 主组 GID（Windows 为空）。
	GID string `json:"gid,omitempty"`
	// Home 主目录（Windows 为空）。
	Home string `json:"home"`
	// Shell 登录 Shell（Windows 为空）。
	Shell string `json:"shell"`
	// Description 说明（Linux GECOS / Windows 描述）。
	Description string `json:"description"`
	// Disabled 是否已禁用 / 不可登录。
	Disabled bool `json:"disabled"`
	// System 是否系统内置用户（Linux UID < 1000 或不可登录；Windows 恒 false）。
	System bool `json:"system"`
}

// SystemGroup 是「系统管理 · 用户组」的一条用户组。
type SystemGroup struct {
	// Name 组名。
	Name string `json:"name"`
	// GID Linux GID / Windows SID。
	GID string `json:"gid"`
	// Members 成员用户名列表。
	Members []string `json:"members"`
}

// SystemProcesses 实时采集目标主机的进程列表。
//
// 采集通道与远程终端一致：配置了启用中的 SSH 连接走 SSH，否则经 Collector 控制通道
// 在 Agent 本机执行；Linux 用 ps，Windows 用 PowerShell（Get-Process）。
//
// 参数 Parameters:
//   - agentID (string): 主机标识。
//
// 返回 Returns:
//   - processes ([]SystemProcess): 按内存占用降序，最多 500 条。
//   - err (error): 主机不存在或命令执行失败时返回非 nil。
func (s *Service) SystemProcesses(agentID string) ([]SystemProcess, error) {
	osType, err := s.requireAgentOS(agentID)
	if err != nil {
		return nil, err
	}
	if osType == "windows" {
		script := `[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue';
$os = Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue
$total = 0.0; if ($os) { $total = [double]$os.TotalVisibleMemorySize * 1024 }
$procs = @(Get-Process -IncludeUserName -ErrorAction SilentlyContinue)
if ($procs.Count -eq 0) { $procs = @(Get-Process -ErrorAction SilentlyContinue) }
$items = @($procs | ForEach-Object {
  $mem = 0.0; if ($total -gt 0) { $mem = [math]::Round($_.WorkingSet64 / $total * 100, 1) }
  $user = $_.UserName; if ($user) { $user = ($user -split '\\')[-1] }
  $status = 'running'; if ($_.Responding -eq $false) { $status = 'not_responding' }
  $kind = 'app'; if ($_.SessionId -eq 0) { $kind = 'system' }
  [pscustomobject]@{ pid = $_.Id; name = $_.ProcessName; kind = $kind; user = [string]$user; memPercent = $mem; rssBytes = [int64]$_.WorkingSet64; status = $status; command = [string]$_.Path }
} | Sort-Object memPercent -Descending | Select-Object -First 500)
ConvertTo-Json -InputObject $items -Depth 4 -Compress`
		output, runErr := s.RunCommand(agentID, windowsEncodedCommand(script), systemCommandTimeout)
		if runErr != nil {
			return nil, runErr
		}
		return parseWindowsSystemProcesses(output)
	}
	output, err := s.RunCommand(agentID, `ps -eo pid=,ppid=,user=,pcpu=,pmem=,rss=,stat=,args= 2>/dev/null`, systemCommandTimeout)
	if err != nil {
		return nil, err
	}
	return parseLinuxSystemProcesses(output), nil
}

// SystemNetwork 实时采集目标主机的网卡与路由表（含 1 秒采样的收发速率）。
//
// 参数 Parameters:
//   - agentID (string): 主机标识。
//
// 返回 Returns:
//   - network (*SystemNetwork): 网卡与路由表。
//   - err (error): 主机不存在或命令执行失败时返回非 nil。
func (s *Service) SystemNetwork(agentID string) (*SystemNetwork, error) {
	osType, err := s.requireAgentOS(agentID)
	if err != nil {
		return nil, err
	}
	if osType == "windows" {
		script := `[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue';
$s1 = @{}; Get-NetAdapterStatistics -ErrorAction SilentlyContinue | ForEach-Object { $s1[$_.Name] = @([double]$_.ReceivedBytes, [double]$_.SentBytes) }
Start-Sleep -Milliseconds 1000
$s2 = @{}; Get-NetAdapterStatistics -ErrorAction SilentlyContinue | ForEach-Object { $s2[$_.Name] = @([double]$_.ReceivedBytes, [double]$_.SentBytes) }
$ifaces = @(Get-NetAdapter -ErrorAction SilentlyContinue | ForEach-Object {
  $n = $_.Name
  $ips = @(Get-NetIPAddress -InterfaceIndex $_.ifIndex -ErrorAction SilentlyContinue)
  $v4 = @($ips | Where-Object { $_.AddressFamily -eq 'IPv4' } | ForEach-Object { "$($_.IPAddress)/$($_.PrefixLength)" })
  $v6 = @($ips | Where-Object { $_.AddressFamily -eq 'IPv6' } | ForEach-Object { "$($_.IPAddress)/$($_.PrefixLength)" })
  $rx = 0.0; $tx = 0.0
  if ($s1.ContainsKey($n) -and $s2.ContainsKey($n)) {
    $rx = [math]::Max(0, $s2[$n][0] - $s1[$n][0]); $tx = [math]::Max(0, $s2[$n][1] - $s1[$n][1])
  }
  $mac = ''; if ($_.MacAddress) { $mac = ($_.MacAddress -replace '-', ':') }
  [pscustomobject]@{ name = $n; description = [string]$_.InterfaceDescription; mac = $mac; ipv4 = $v4; ipv6 = $v6; rxRateBps = $rx; txRateBps = $tx; up = ($_.Status -eq 'Up') }
})
$routes = @(Get-NetRoute -AddressFamily IPv4 -ErrorAction SilentlyContinue | ForEach-Object {
  $gw = ''; if ($_.NextHop -and $_.NextHop -ne '0.0.0.0') { $gw = [string]$_.NextHop }
  [pscustomobject]@{ destination = [string]$_.DestinationPrefix; gateway = $gw; metric = [int]$_.RouteMetric; iface = [string]$_.InterfaceAlias }
})
ConvertTo-Json -InputObject @{ interfaces = $ifaces; routes = $routes } -Depth 5 -Compress`
		output, runErr := s.RunCommand(agentID, windowsEncodedCommand(script), systemCommandTimeout)
		if runErr != nil {
			return nil, runErr
		}
		return parseWindowsSystemNetwork(output)
	}
	// 一次命令取齐：两次 /proc/net/dev 采样（间隔 1 秒）算速率，再取链路、地址与路由。
	command := `echo '#T1'; date +%s%N; echo '#DEV1'; cat /proc/net/dev; sleep 1; echo '#T2'; date +%s%N; echo '#DEV2'; cat /proc/net/dev; echo '#LINK'; ip -o link show 2>/dev/null; echo '#ADDR'; ip -o addr show 2>/dev/null; echo '#ROUTE'; ip route show 2>/dev/null; true`
	output, err := s.RunCommand(agentID, command, systemCommandTimeout)
	if err != nil {
		return nil, err
	}
	return parseLinuxSystemNetwork(output), nil
}

// SystemPorts 实时采集目标主机的监听端口（TCP / UDP）。
//
// 参数 Parameters:
//   - agentID (string): 主机标识。
//
// 返回 Returns:
//   - ports ([]SystemPort): 按端口升序。
//   - err (error): 主机不存在或命令执行失败时返回非 nil。
func (s *Service) SystemPorts(agentID string) ([]SystemPort, error) {
	osType, err := s.requireAgentOS(agentID)
	if err != nil {
		return nil, err
	}
	if osType == "windows" {
		script := `[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue';
$names = @{}; Get-Process -ErrorAction SilentlyContinue | ForEach-Object { $names[[int]$_.Id] = $_.ProcessName }
$tcp = @(Get-NetTCPConnection -State Listen -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{ port = [int]$_.LocalPort; protocol = 'tcp'; process = [string]$names[[int]$_.OwningProcess]; pid = [int]$_.OwningProcess; address = [string]$_.LocalAddress } })
$udp = @(Get-NetUDPEndpoint -ErrorAction SilentlyContinue | ForEach-Object { [pscustomobject]@{ port = [int]$_.LocalPort; protocol = 'udp'; process = [string]$names[[int]$_.OwningProcess]; pid = [int]$_.OwningProcess; address = [string]$_.LocalAddress } })
$all = @($tcp + $udp | Sort-Object port, protocol)
ConvertTo-Json -InputObject $all -Depth 3 -Compress`
		output, runErr := s.RunCommand(agentID, windowsEncodedCommand(script), systemCommandTimeout)
		if runErr != nil {
			return nil, runErr
		}
		return parseWindowsSystemPorts(output)
	}
	output, err := s.RunCommand(agentID, `ss -lntupH 2>/dev/null`, systemCommandTimeout)
	if err != nil {
		return nil, err
	}
	return parseLinuxSystemPorts(output), nil
}

// SystemDisks 实时采集目标主机的磁盘挂载与容量。
//
// 参数 Parameters:
//   - agentID (string): 主机标识。
//
// 返回 Returns:
//   - disks ([]SystemDisk): 磁盘列表。
//   - err (error): 主机不存在或命令执行失败时返回非 nil。
func (s *Service) SystemDisks(agentID string) ([]SystemDisk, error) {
	osType, err := s.requireAgentOS(agentID)
	if err != nil {
		return nil, err
	}
	if osType == "windows" {
		script := `[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue';
$items = @(Get-CimInstance Win32_LogicalDisk -Filter "DriveType=3" -ErrorAction SilentlyContinue | ForEach-Object {
  $total = [double]$_.Size; $used = $total - [double]$_.FreeSpace; $pct = 0.0
  if ($total -gt 0) { $pct = [math]::Round($used / $total * 100, 1) }
  [pscustomobject]@{ device = [string]$_.DeviceID; mountPoint = [string]$_.DeviceID; fsType = [string]$_.FileSystem; totalBytes = [int64]$total; usedBytes = [int64]$used; usagePercent = $pct }
})
ConvertTo-Json -InputObject $items -Depth 3 -Compress`
		output, runErr := s.RunCommand(agentID, windowsEncodedCommand(script), systemCommandTimeout)
		if runErr != nil {
			return nil, runErr
		}
		return parseWindowsSystemDisks(output)
	}
	output, err := s.RunCommand(agentID, `df -PT -B1 2>/dev/null`, systemCommandTimeout)
	if err != nil {
		return nil, err
	}
	return parseLinuxSystemDisks(output), nil
}

// SystemUsers 实时采集目标主机的系统用户。
//
// 参数 Parameters:
//   - agentID (string): 主机标识。
//
// 返回 Returns:
//   - users ([]SystemUser): 用户列表。
//   - err (error): 主机不存在或命令执行失败时返回非 nil。
func (s *Service) SystemUsers(agentID string) ([]SystemUser, error) {
	osType, err := s.requireAgentOS(agentID)
	if err != nil {
		return nil, err
	}
	if osType == "windows" {
		script := `[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue';
$items = @(Get-LocalUser -ErrorAction SilentlyContinue | ForEach-Object {
  [pscustomobject]@{ username = [string]$_.Name; uid = [string]$_.SID.Value; gid = ''; home = ''; shell = ''; description = [string]$_.Description; disabled = (-not $_.Enabled); system = $false }
})
ConvertTo-Json -InputObject $items -Depth 3 -Compress`
		output, runErr := s.RunCommand(agentID, windowsEncodedCommand(script), systemCommandTimeout)
		if runErr != nil {
			return nil, runErr
		}
		return parseWindowsSystemUsers(output)
	}
	output, err := s.RunCommand(agentID, `(getent passwd 2>/dev/null || cat /etc/passwd)`, systemCommandTimeout)
	if err != nil {
		return nil, err
	}
	return parseLinuxSystemUsers(output), nil
}

// SystemGroups 实时采集目标主机的用户组。
//
// 参数 Parameters:
//   - agentID (string): 主机标识。
//
// 返回 Returns:
//   - groups ([]SystemGroup): 用户组列表。
//   - err (error): 主机不存在或命令执行失败时返回非 nil。
func (s *Service) SystemGroups(agentID string) ([]SystemGroup, error) {
	osType, err := s.requireAgentOS(agentID)
	if err != nil {
		return nil, err
	}
	if osType == "windows" {
		script := `[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue';
$items = @(Get-LocalGroup -ErrorAction SilentlyContinue | ForEach-Object {
  $g = $_
  $members = @(Get-LocalGroupMember -Group $g.Name -ErrorAction SilentlyContinue | ForEach-Object { ($_.Name -split '\\')[-1] })
  [pscustomobject]@{ name = [string]$g.Name; gid = [string]$g.SID.Value; members = $members }
})
ConvertTo-Json -InputObject $items -Depth 4 -Compress`
		output, runErr := s.RunCommand(agentID, windowsEncodedCommand(script), systemCommandTimeout)
		if runErr != nil {
			return nil, runErr
		}
		return parseWindowsSystemGroups(output)
	}
	output, err := s.RunCommand(agentID, `(getent group 2>/dev/null || cat /etc/group)`, systemCommandTimeout)
	if err != nil {
		return nil, err
	}
	return parseLinuxSystemGroups(output), nil
}

// requireAgentOS 返回主机操作系统标识；主机不存在时返回明确错误。
func (s *Service) requireAgentOS(agentID string) (string, error) {
	osType, err := s.agentOS(agentID)
	if err != nil {
		return "", err
	}
	if osType == "" {
		return "", errors.New("主机不存在或尚未上报操作系统")
	}
	return osType, nil
}

// WindowsEncodedCommand 把 PowerShell 脚本编码成 -EncodedCommand 形式。
//
// 导出供批量管理等模块复用：脚本既可能经 Windows OpenSSH 的 cmd.exe 执行，
// 也可能经 Agent 控制通道（cmd /c）执行，EncodedCommand 可彻底避开多层引号转义。
func WindowsEncodedCommand(script string) string {
	return windowsEncodedCommand(script)
}

// windowsEncodedCommand 把 PowerShell 脚本编码成 -EncodedCommand 形式。
//
// 为什么用 EncodedCommand 而不是 -Command "..."：命令既可能经 Windows OpenSSH 的
// cmd.exe 执行，也可能经 Agent 控制通道（cmd /c）执行，多层引号转义极易出错；
// -EncodedCommand 接收 UTF-16LE 的 Base64，脚本里可以自由使用单双引号。
func windowsEncodedCommand(script string) string {
	units := utf16.Encode([]rune(script))
	raw := make([]byte, 0, len(units)*2)
	for _, u := range units {
		raw = append(raw, byte(u), byte(u>>8))
	}
	return "powershell -NoProfile -NonInteractive -EncodedCommand " + base64.StdEncoding.EncodeToString(raw)
}

// ---------- Linux 解析 ---------------------------------------------------------

// linuxProcessPattern 匹配 `ps -eo pid=,ppid=,user=,pcpu=,pmem=,rss=,stat=,args=` 的输出行。
var linuxProcessPattern = regexp.MustCompile(`^\s*(\d+)\s+(\d+)\s+(\S+)\s+([\d.]+)\s+([\d.]+)\s+(\d+)\s+(\S+)\s*(.*)$`)

// parseLinuxSystemProcesses 解析 Linux ps 输出。
func parseLinuxSystemProcesses(output string) []SystemProcess {
	list := make([]SystemProcess, 0, 64)
	for _, line := range strings.Split(output, "\n") {
		m := linuxProcessPattern.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		pid, _ := strconv.Atoi(m[1])
		ppid, _ := strconv.Atoi(m[2])
		memPerc, _ := strconv.ParseFloat(m[5], 64)
		rssKB, _ := strconv.ParseUint(m[6], 10, 64)
		stat := m[7]
		args := strings.TrimSpace(m[8])
		kind := "app"
		if pid <= 2 || ppid == 2 || strings.HasPrefix(args, "[") {
			kind = "system"
		}
		status := "unknown"
		if stat != "" {
			switch stat[0] {
			case 'R':
				status = "running"
			case 'S', 'D', 'I':
				if stat[0] == 'S' {
					status = "sleeping"
				} else if stat[0] == 'D' {
					status = "waiting"
				} else {
					status = "idle"
				}
			case 'Z':
				status = "zombie"
			case 'T', 't':
				status = "stopped"
			}
		}
		name := processName(args)
		if strings.HasPrefix(name, "[") && strings.HasSuffix(name, "]") {
			name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "]")
		}
		list = append(list, SystemProcess{
			PID:      pid,
			Name:     name,
			Kind:     kind,
			User:     m[3],
			MemPerc:  memPerc,
			RSSBytes: rssKB * 1024,
			Status:   status,
			Command:  args,
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].MemPerc != list[j].MemPerc {
			return list[i].MemPerc > list[j].MemPerc
		}
		return list[i].RSSBytes > list[j].RSSBytes
	})
	if len(list) > processListLimit {
		list = list[:processListLimit]
	}
	return list
}

// parseLinuxSystemNetwork 解析 SystemNetwork 的 Linux 组合输出。
func parseLinuxSystemNetwork(output string) *SystemNetwork {
	sections := splitHashSections(output)
	result := &SystemNetwork{Interfaces: []SystemNetworkInterface{}, Routes: []SystemRoute{}}

	// 采样时间差（纳秒 → 秒）。
	dt := 1.0
	t1, err1 := strconv.ParseFloat(strings.TrimSpace(sections["T1"]), 64)
	t2, err2 := strconv.ParseFloat(strings.TrimSpace(sections["T2"]), 64)
	if err1 == nil && err2 == nil && t2 > t1 {
		dt = (t2 - t1) / 1e9
	}
	dev1 := parseNetDev(sections["DEV1"])
	dev2 := parseNetDev(sections["DEV2"])

	// 链路：名称 / MAC / UP 标志。
	type linkInfo struct {
		mac string
		up  bool
	}
	links := map[string]linkInfo{}
	linkPattern := regexp.MustCompile(`^\d+:\s+([^:@\s]+)(?:@[^:\s]+)?:\s+<([^>]*)>.*?link/(\w+)\s+([0-9a-fA-F:]{17})?`)
	for _, line := range strings.Split(sections["LINK"], "\n") {
		m := linkPattern.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		name := m[1]
		flags := m[2]
		mac := m[4]
		if mac == "" {
			// lo 等无 MAC 的接口：兜底抓取 "link/ether 00:00:..." 之后的内容
			if idx := strings.Index(line, "link/"); idx >= 0 {
				fields := strings.Fields(line[idx:])
				if len(fields) >= 2 && fields[0] != "link/none" {
					mac = fields[1]
				}
			}
		}
		links[name] = linkInfo{mac: strings.ToUpper(mac), up: strings.Contains(flags, "UP")}
	}

	// 地址。
	addrPattern := regexp.MustCompile(`^\d+:\s+(\S+)\s+(inet6?)\s+(\S+)`)
	v4 := map[string][]string{}
	v6 := map[string][]string{}
	order := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(sections["ADDR"], "\n") {
		m := addrPattern.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		name := strings.Split(m[1], "@")[0]
		if !seen[name] {
			seen[name] = true
			order = append(order, name)
		}
		if m[2] == "inet" {
			v4[name] = append(v4[name], m[3])
		} else {
			v6[name] = append(v6[name], m[3])
		}
	}
	// 链路层有而地址层没有的接口（如未配置地址的网卡）也补上。
	for name := range links {
		if !seen[name] {
			seen[name] = true
			order = append(order, name)
		}
	}
	sort.Strings(order)
	for _, name := range order {
		info := links[name]
		rxRate, txRate := 0.0, 0.0
		if a, ok := dev1[name]; ok {
			if b, ok2 := dev2[name]; ok2 && dt > 0 {
				if b[0] >= a[0] {
					rxRate = float64(b[0]-a[0]) / dt
				}
				if b[1] >= a[1] {
					txRate = float64(b[1]-a[1]) / dt
				}
			}
		}
		ipv4 := v4[name]
		ipv6 := v6[name]
		if ipv4 == nil {
			ipv4 = []string{}
		}
		if ipv6 == nil {
			ipv6 = []string{}
		}
		result.Interfaces = append(result.Interfaces, SystemNetworkInterface{
			Name:      name,
			MAC:       info.mac,
			IPv4:      ipv4,
			IPv6:      ipv6,
			RxRateBps: math.Round(rxRate),
			TxRateBps: math.Round(txRate),
			Up:        info.up,
		})
	}

	// 路由表。
	for _, line := range strings.Split(sections["ROUTE"], "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		route := SystemRoute{Destination: fields[0], Gateway: "", Metric: 0, Iface: ""}
		for i := 0; i < len(fields)-1; i++ {
			switch fields[i] {
			case "via":
				route.Gateway = fields[i+1]
			case "dev":
				route.Iface = fields[i+1]
			case "metric":
				route.Metric, _ = strconv.Atoi(fields[i+1])
			}
		}
		dest, mask := splitDestination(route.Destination)
		route.Destination = dest
		route.Mask = mask
		result.Routes = append(result.Routes, route)
	}
	return result
}

// splitHashSections 按 "#KEY" 行把组合命令输出切成多段。
func splitHashSections(output string) map[string]string {
	sections := map[string]string{}
	current := ""
	var buf strings.Builder
	flush := func() {
		if current != "" {
			sections[current] = buf.String()
		}
		buf.Reset()
	}
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") && len(trimmed) > 1 && !strings.ContainsAny(trimmed[1:], " \t") {
			flush()
			current = trimmed[1:]
			continue
		}
		if current != "" {
			buf.WriteString(line)
			buf.WriteString("\n")
		}
	}
	flush()
	return sections
}

// parseNetDev 解析 /proc/net/dev，返回 网卡 → [rxBytes, txBytes]。
func parseNetDev(section string) map[string][2]uint64 {
	out := map[string][2]uint64{}
	for _, line := range strings.Split(section, "\n") {
		idx := strings.Index(line, ":")
		if idx <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:idx])
		fields := strings.Fields(line[idx+1:])
		if len(fields) < 9 {
			continue
		}
		rx, _ := strconv.ParseUint(fields[0], 10, 64)
		tx, _ := strconv.ParseUint(fields[8], 10, 64)
		out[name] = [2]uint64{rx, tx}
	}
	return out
}

// splitDestination 把 "192.168.1.0/24" 或 "default" 拆成网络地址与子网掩码。
//
// IPv4 掩码转成点分十进制（与截图一致）；IPv6 保留 "/前缀" 形式。
func splitDestination(raw string) (network, mask string) {
	if raw == "" {
		return "", ""
	}
	if raw == "default" {
		return "0.0.0.0", "0.0.0.0"
	}
	addr, prefix, hasPrefix := strings.Cut(raw, "/")
	if !hasPrefix {
		if strings.Contains(addr, ":") {
			return addr, "/128"
		}
		return addr, "255.255.255.255"
	}
	n, err := strconv.Atoi(prefix)
	if err != nil {
		return addr, prefix
	}
	if strings.Contains(addr, ":") {
		return addr, "/" + prefix
	}
	return addr, prefixToMask(n)
}

// prefixToMask 把 IPv4 前缀长度转成点分十进制掩码。
func prefixToMask(prefix int) string {
	if prefix < 0 {
		prefix = 0
	}
	if prefix > 32 {
		prefix = 32
	}
	var mask uint32
	if prefix > 0 {
		mask = ^uint32(0) << (32 - prefix)
	}
	return fmt.Sprintf("%d.%d.%d.%d", byte(mask>>24), byte(mask>>16), byte(mask>>8), byte(mask))
}

// parseLinuxSystemPorts 解析 `ss -lntupH` 输出为统一端口列表。
func parseLinuxSystemPorts(output string) []SystemPort {
	ports := make([]SystemPort, 0, 32)
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if proto != "tcp" && proto != "udp" {
			continue
		}
		local := fields[4]
		addr, port := splitHostPortText(local)
		if port <= 0 {
			continue
		}
		processField := strings.Join(fields[6:], " ")
		matches := portProcessPattern.FindAllStringSubmatch(processField, -1)
		if len(matches) == 0 {
			ports = append(ports, SystemPort{Port: port, Protocol: proto, Process: "", PID: 0, Address: addr})
			continue
		}
		seen := map[string]bool{}
		for _, m := range matches {
			key := m[2]
			if seen[key] {
				continue
			}
			seen[key] = true
			pid, _ := strconv.Atoi(m[2])
			ports = append(ports, SystemPort{Port: port, Protocol: proto, Process: m[1], PID: pid, Address: addr})
		}
	}
	sort.SliceStable(ports, func(i, j int) bool {
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		return ports[i].Protocol < ports[j].Protocol
	})
	return ports
}

// splitHostPortText 拆分 ss 的本地地址列（如 0.0.0.0:22、[::]:22、*:22、127.0.0.53%lo:53）。
func splitHostPortText(local string) (addr string, port int) {
	idx := strings.LastIndex(local, ":")
	if idx < 0 {
		return local, 0
	}
	addr = local[:idx]
	port, _ = strconv.Atoi(local[idx+1:])
	addr = strings.TrimPrefix(addr, "[")
	addr = strings.TrimSuffix(addr, "]")
	if i := strings.Index(addr, "%"); i >= 0 {
		addr = addr[:i]
	}
	return addr, port
}

// pseudoFSTypes 是 df 输出里不面向用户的伪文件系统类型（不展示）。
var pseudoFSTypes = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "proc": true, "sysfs": true, "cgroup": true, "cgroup2": true,
	"pstore": true, "securityfs": true, "debugfs": true, "tracefs": true, "configfs": true,
	"fusectl": true, "mqueue": true, "hugetlbfs": true, "bpf": true, "autofs": true, "ramfs": true,
	"nsfs": true, "devpts": true, "efivarfs": true, "rpc_pipefs": true, "squashfs": true,
}

// parseLinuxSystemDisks 解析 `df -PT -B1` 输出。
func parseLinuxSystemDisks(output string) []SystemDisk {
	disks := make([]SystemDisk, 0, 8)
	for i, line := range strings.Split(output, "\n") {
		if i == 0 {
			continue // 表头
		}
		fields := strings.Fields(line)
		if len(fields) < 7 {
			continue
		}
		device, fsType := fields[0], fields[1]
		if pseudoFSTypes[fsType] {
			continue
		}
		total, err1 := strconv.ParseUint(fields[2], 10, 64)
		used, err2 := strconv.ParseUint(fields[3], 10, 64)
		if err1 != nil || err2 != nil || total == 0 {
			continue
		}
		mount := strings.Join(fields[6:], " ")
		pct := math.Round(float64(used)/float64(total)*1000) / 10
		disks = append(disks, SystemDisk{
			Device:       device,
			MountPoint:   mount,
			FSType:       fsType,
			TotalBytes:   total,
			UsedBytes:    used,
			UsagePercent: pct,
		})
	}
	return disks
}

// parseLinuxSystemUsers 解析 getent passwd / /etc/passwd 输出。
func parseLinuxSystemUsers(output string) []SystemUser {
	users := make([]SystemUser, 0, 32)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) < 7 {
			continue
		}
		uid, _ := strconv.Atoi(parts[2])
		shell := parts[6]
		noLogin := shell == "" || strings.HasSuffix(shell, "nologin") || strings.HasSuffix(shell, "/false")
		users = append(users, SystemUser{
			Username:    parts[0],
			UID:         parts[2],
			GID:         parts[3],
			Description: parts[4],
			Home:        parts[5],
			Shell:       shell,
			Disabled:    noLogin,
			System:      uid < 1000 || uid >= 65534 || noLogin,
		})
	}
	sort.SliceStable(users, func(i, j int) bool {
		ui, _ := strconv.Atoi(users[i].UID)
		uj, _ := strconv.Atoi(users[j].UID)
		return ui < uj
	})
	return users
}

// parseLinuxSystemGroups 解析 getent group / /etc/group 输出。
func parseLinuxSystemGroups(output string) []SystemGroup {
	groups := make([]SystemGroup, 0, 32)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, ":", 4)
		if len(parts) < 4 {
			continue
		}
		members := []string{}
		for _, m := range strings.Split(parts[3], ",") {
			if m = strings.TrimSpace(m); m != "" {
				members = append(members, m)
			}
		}
		groups = append(groups, SystemGroup{Name: parts[0], GID: parts[2], Members: members})
	}
	sort.SliceStable(groups, func(i, j int) bool {
		gi, _ := strconv.Atoi(groups[i].GID)
		gj, _ := strconv.Atoi(groups[j].GID)
		return gi < gj
	})
	return groups
}

// ---------- Windows 解析（PowerShell ConvertTo-Json 输出） ----------------------

// parseWindowsSystemProcesses 解析 PowerShell 进程 JSON。
func parseWindowsSystemProcesses(output string) ([]SystemProcess, error) {
	var rows []struct {
		PID        int     `json:"pid"`
		Name       string  `json:"name"`
		Kind       string  `json:"kind"`
		User       string  `json:"user"`
		MemPercent float64 `json:"memPercent"`
		RSSBytes   uint64  `json:"rssBytes"`
		Status     string  `json:"status"`
		Command    string  `json:"command"`
	}
	if err := decodeJSONList(output, &rows); err != nil {
		return nil, err
	}
	list := make([]SystemProcess, 0, len(rows))
	for _, r := range rows {
		kind := r.Kind
		if kind == "" {
			kind = "app"
		}
		status := r.Status
		if status == "" {
			status = "unknown"
		}
		list = append(list, SystemProcess{
			PID: r.PID, Name: r.Name, Kind: kind, User: r.User,
			MemPerc: r.MemPercent, RSSBytes: r.RSSBytes, Status: status, Command: r.Command,
		})
	}
	return list, nil
}

// parseWindowsSystemNetwork 解析 PowerShell 网络 JSON。
func parseWindowsSystemNetwork(output string) (*SystemNetwork, error) {
	var raw struct {
		Interfaces []struct {
			Name        string   `json:"name"`
			Description string   `json:"description"`
			MAC         string   `json:"mac"`
			IPv4        []string `json:"ipv4"`
			IPv6        []string `json:"ipv6"`
			RxRateBps   float64  `json:"rxRateBps"`
			TxRateBps   float64  `json:"txRateBps"`
			Up          bool     `json:"up"`
		} `json:"interfaces"`
		Routes []struct {
			Destination string `json:"destination"`
			Gateway     string `json:"gateway"`
			Metric      int    `json:"metric"`
			Iface       string `json:"iface"`
		} `json:"routes"`
	}
	if err := decodeJSONObject(output, &raw); err != nil {
		return nil, err
	}
	result := &SystemNetwork{Interfaces: []SystemNetworkInterface{}, Routes: []SystemRoute{}}
	for _, it := range raw.Interfaces {
		ipv4, ipv6 := it.IPv4, it.IPv6
		if ipv4 == nil {
			ipv4 = []string{}
		}
		if ipv6 == nil {
			ipv6 = []string{}
		}
		result.Interfaces = append(result.Interfaces, SystemNetworkInterface{
			Name: it.Name, Description: it.Description, MAC: strings.ToUpper(it.MAC),
			IPv4: ipv4, IPv6: ipv6, RxRateBps: math.Round(it.RxRateBps), TxRateBps: math.Round(it.TxRateBps), Up: it.Up,
		})
	}
	for _, r := range raw.Routes {
		dest, mask := splitDestination(r.Destination)
		result.Routes = append(result.Routes, SystemRoute{
			Destination: dest, Gateway: r.Gateway, Mask: mask, Metric: r.Metric, Iface: r.Iface,
		})
	}
	return result, nil
}

// parseWindowsSystemPorts 解析 PowerShell 端口 JSON。
func parseWindowsSystemPorts(output string) ([]SystemPort, error) {
	var rows []SystemPort
	if err := decodeJSONList(output, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []SystemPort{}
	}
	return rows, nil
}

// parseWindowsSystemDisks 解析 PowerShell 磁盘 JSON。
func parseWindowsSystemDisks(output string) ([]SystemDisk, error) {
	var rows []SystemDisk
	if err := decodeJSONList(output, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []SystemDisk{}
	}
	return rows, nil
}

// parseWindowsSystemUsers 解析 PowerShell 用户 JSON。
func parseWindowsSystemUsers(output string) ([]SystemUser, error) {
	var rows []SystemUser
	if err := decodeJSONList(output, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []SystemUser{}
	}
	return rows, nil
}

// parseWindowsSystemGroups 解析 PowerShell 用户组 JSON。
func parseWindowsSystemGroups(output string) ([]SystemGroup, error) {
	var rows []SystemGroup
	if err := decodeJSONList(output, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []SystemGroup{}
	}
	for i := range rows {
		if rows[i].Members == nil {
			rows[i].Members = []string{}
		}
	}
	return rows, nil
}

// extractJSONPayload 从命令输出里截出 JSON 正文。
//
// Windows 上 Agent 控制通道用 CombinedOutput 合并 stdout/stderr，脚本宿主首次运行
// 可能往 stderr 写 CLIXML 进度/警告；ConvertTo-Json -Compress 的结果是独立一行，
// 因此优先取第一行以 "[" 或 "{" 开头的行，其次再退回全文找第一个括号。
func extractJSONPayload(output string) string {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return ""
	}
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") || strings.HasPrefix(line, "{") {
			return line
		}
	}
	if start := strings.IndexAny(trimmed, "[{"); start >= 0 {
		return trimmed[start:]
	}
	return ""
}

// decodeJSONList 容错解析 JSON 数组（兼容单对象 / 空输出）。
func decodeJSONList[T any](output string, out *[]T) error {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		*out = nil
		return nil
	}
	body := extractJSONPayload(trimmed)
	if body == "" {
		return fmt.Errorf("无法解析命令输出：%s", truncateText(trimmed, 120))
	}
	if strings.HasPrefix(body, "{") {
		var single T
		if err := json.Unmarshal([]byte(body), &single); err != nil {
			return fmt.Errorf("解析 JSON 失败: %w", err)
		}
		*out = []T{single}
		return nil
	}
	if err := json.Unmarshal([]byte(body), out); err != nil {
		return fmt.Errorf("解析 JSON 失败: %w", err)
	}
	return nil
}

// decodeJSONObject 容错解析 JSON 对象。
func decodeJSONObject(output string, out any) error {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil
	}
	body := extractJSONPayload(trimmed)
	if body == "" {
		return fmt.Errorf("无法解析命令输出：%s", truncateText(trimmed, 120))
	}
	if err := json.Unmarshal([]byte(body), out); err != nil {
		return fmt.Errorf("解析 JSON 失败: %w", err)
	}
	return nil
}
