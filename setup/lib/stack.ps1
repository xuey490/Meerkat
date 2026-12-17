#requires -Version 5.1
<#
.SYNOPSIS
    Meerkat Monitor 栈管理：按组件启停、状态与健康检查（服务端与 Agent 共用）。

.DESCRIPTION
    依赖 common.ps1（必须先加载）。组件分两类：

      task     —— 由计划任务 + supervise.ps1 托管的进程：influxdb / collector / webserver / console / agent
      service  —— 原生 Windows 服务：postgresql（仅"内置 PostgreSQL"模式）、telegraf

    启动顺序固定为 postgresql → influxdb → collector → webserver → console → agent → telegraf，
    停止时反过来。所有函数都通过 $State（config\installed.json 的内容）得知本机装了哪些组件。

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>

# 所有可能的组件，顺序即启动顺序。
$script:MonStackOrder = @("postgresql", "influxdb", "collector", "webserver", "console", "agent", "telegraf")
$script:MonTaskNames = @{ influxdb = "InfluxDB"; collector = "Collector"; webserver = "Webserver"; console = "Console"; agent = "Agent" }
$script:MonServiceNames = @{ postgresql = "PostgreSQL"; telegraf = "Telegraf" }
$script:MonComponentTitles = @{
    postgresql = "PostgreSQL（元数据 / 时序落库前的缓冲）"
    influxdb  = "InfluxDB（时序库）"
    collector = "Collector（Agent 接入，gRPC）"
    webserver = "Web API（登录 / 接口）"
    console   = "控制台站点（nginx）"
    agent     = "monitor-agent（本机采集上报）"
    telegraf  = "Telegraf（指标采集）"
}

function Get-MonitorTaskName { param([string]$Component) return $script:MonTaskNames[$Component] }

function Get-MonitorServiceName {
    param($State, [string]$Component)
    if ($Component -eq "postgresql") { return [string]$State.pgService }
    if ($Component -eq "telegraf") { return [string]$State.telegrafService }
    return $script:MonServiceNames[$Component]
}

# Get-MonitorComponents 返回本机已安装的组件（按启动顺序）。$Only 非空时取交集。
function Get-MonitorComponents {
    param($State, [string[]]$Only = @())
    $installed = @($State.components | ForEach-Object { [string]$_ })
    $result = New-Object System.Collections.Generic.List[string]
    foreach ($name in $script:MonStackOrder) {
        if ($installed -contains $name) { $result.Add($name) }
    }
    if ($Only.Count -gt 0) {
        $filtered = New-Object System.Collections.Generic.List[string]
        foreach ($name in $Only) {
            if ($name -eq "all") { return $result.ToArray() }
            if ($installed -contains $name) { $filtered.Add($name) }
            else { Fail "本机没有安装组件「$name」。可用组件：$($result -join ', ')" }
        }
        return $filtered.ToArray()
    }
    return $result.ToArray()
}

function Get-MonitorComponentExe {
    param($State, [string]$Component)
    $app = Join-Path $State.root "app"
    switch ($Component) {
        "influxdb"  { return (Join-Path $app "influxdb\influxd.exe") }
        "collector" { return (Join-Path $app "bin\collector.exe") }
        "webserver" { return (Join-Path $app "bin\webserver.exe") }
        "console"   { return (Join-Path $app "nginx\nginx.exe") }
        "agent"     { return (Join-Path $app "agent\monitor-agent.exe") }
        default     { return $null }
    }
}

function Get-MonitorComponentPort {
    param($State, [string]$Component)
    switch ($Component) {
        "postgresql" { return [int]$State.pgPort }
        "influxdb"   { return [int]$State.influxPort }
        "collector"  { return [int]$State.grpcPort }
        "webserver"  { return [int]$State.webPort }
        "console"    { return [int]$State.consolePort }
        "agent"      { return [int]$State.healthPort }
        default      { return $null }
    }
}

function Get-MonitorChildProcessId {
    param($State, [string]$Component)
    $pidFile = Join-Path (Join-Path $State.root "data\tasks") "$Component.pid"
    if (-not (Test-Path -LiteralPath $pidFile)) { return $null }
    $text = ([System.IO.File]::ReadAllText($pidFile)).Trim()
    $processId = 0
    if (-not [int]::TryParse($text, [ref]$processId)) { return $null }
    if (-not (Get-Process -Id $processId -ErrorAction SilentlyContinue)) { return $null }
    return $processId
}

# Get-MonitorHealth 探测一个组件是否就绪，返回 @{ Ok; Detail }。
function Get-MonitorHealth {
    param($State, [string]$Component)
    switch ($Component) {
        "postgresql" {
            $service = Get-Service -Name (Get-MonitorServiceName $State $Component) -ErrorAction SilentlyContinue
            $portOk = Test-PortListening ([int]$State.pgPort)
            $statusText = if ($service) { [string]$service.Status } else { "missing" }
            if ($service -and $service.Status -eq "Running" -and $portOk) { return @{ Ok = $true; Detail = "服务 Running，端口 $($State.pgPort) 在监听" } }
            return @{ Ok = $false; Detail = "服务 $statusText，端口 $($State.pgPort) $(if ($portOk) { '在监听' } else { '未监听' })" }
        }
        "influxdb" {
            $r = Invoke-HttpProbe "http://127.0.0.1:$($State.influxPort)/health" -TimeoutSec 3
            if ($r.StatusCode -eq 200) { return @{ Ok = $true; Detail = "GET /health 200" } }
            return @{ Ok = $false; Detail = "GET /health 失败：$($r.Error)" }
        }
        "collector" {
            $grpc = Test-PortListening ([int]$State.grpcPort)
            $admin = Test-PortListening ([int]$State.adminApiPort)
            if ($grpc -and $admin) { return @{ Ok = $true; Detail = "gRPC :$($State.grpcPort) / 管理端口 :$($State.adminApiPort) 在监听" } }
            return @{ Ok = $false; Detail = "gRPC :$($State.grpcPort)=$grpc 管理 :$($State.adminApiPort)=$admin" }
        }
        "webserver" {
            $r = Invoke-HttpProbe "http://127.0.0.1:$($State.webPort)/healthz" -TimeoutSec 3
            if ($r.StatusCode -eq 200 -and $r.Content -match '"code"\s*:\s*"00000"') { return @{ Ok = $true; Detail = "GET /healthz 200 / 00000" } }
            return @{ Ok = $false; Detail = "GET /healthz 失败（$($r.StatusCode)）：$($r.Error)" }
        }
        "console" {
            $r = Invoke-HttpProbe "http://127.0.0.1:$($State.consolePort)/console-healthz" -TimeoutSec 3
            if ($r.StatusCode -eq 200) { return @{ Ok = $true; Detail = "GET /console-healthz 200" } }
            return @{ Ok = $false; Detail = "GET /console-healthz 失败（$($r.StatusCode)）：$($r.Error)" }
        }
        "agent" {
            $r = Invoke-HttpProbe "http://127.0.0.1:$($State.healthPort)/healthz" -TimeoutSec 3
            if ($r.StatusCode -eq 200) { return @{ Ok = $true; Detail = "GET /healthz 200" } }
            return @{ Ok = $false; Detail = "GET /healthz 失败（$($r.StatusCode)）：$($r.Error)" }
        }
        "telegraf" {
            $service = Get-Service -Name (Get-MonitorServiceName $State $Component) -ErrorAction SilentlyContinue
            if ($service -and $service.Status -eq "Running") { return @{ Ok = $true; Detail = "服务 Running" } }
            return @{ Ok = $false; Detail = "服务 $(if ($service) { $service.Status } else { 'missing' })" }
        }
    }
    return @{ Ok = $false; Detail = "未知组件" }
}

function Test-MonitorComponentRunning {
    param($State, [string]$Component)
    if ($Component -eq "postgresql" -or $Component -eq "telegraf") {
        $service = Get-Service -Name (Get-MonitorServiceName $State $Component) -ErrorAction SilentlyContinue
        return [bool]($service -and $service.Status -eq "Running")
    }
    $task = Get-MonitorTask (Get-MonitorTaskName $Component) $State.namePrefix
    if (-not $task -or $task.State -ne "Running") { return $false }
    return ($null -ne (Get-MonitorChildProcessId $State $Component))
}

# Start-MonitorComponent 启动一个组件并等待其就绪；失败时抛出带排查提示的错误。
function Start-MonitorComponent {
    param($State, [string]$Component, [int]$TimeoutSec = 90)
    if (Test-MonitorComponentRunning $State $Component) {
        Write-Note "$Component 已在运行"
        return $true
    }
    $title = $script:MonComponentTitles[$Component]
    Write-Step "启动 $Component"
    if ($Component -eq "postgresql" -or $Component -eq "telegraf") {
        $serviceName = Get-MonitorServiceName $State $Component
        if (-not (Test-WindowsService $serviceName)) { Fail "Windows 服务 $serviceName 不存在，无法启动 $Component。" }
        Start-Service -Name $serviceName
    }
    else {
        $exe = Get-MonitorComponentExe $State $Component
        if (-not (Test-Path -LiteralPath $exe)) { Fail "找不到程序文件：$exe。安装目录可能已损坏，请重新执行一键部署（升级）修复。" }
        # 上一次异常退出留下的停止标记要先清掉，否则守护进程会立刻退出。
        $stopFile = Join-Path (Join-Path $State.root "data\tasks") "$Component.stop"
        Remove-Item -LiteralPath $stopFile -Force -ErrorAction SilentlyContinue
        Start-ScheduledTask -TaskName (Get-MonitorTaskName $Component) -TaskPath (Get-MonitorTaskPath $State.namePrefix)
    }

    $startedAt = Get-Date
    $deadline = $startedAt.AddSeconds($TimeoutSec)
    $last = $null
    while ((Get-Date) -lt $deadline) {
        $last = Get-MonitorHealth $State $Component
        if ($last.Ok) { Write-Ok "$Component 就绪（$($last.Detail)）"; return $true }
        # 守护进程已经退出（例如配置错误导致子进程反复崩溃、或任务被禁用）时不用干等。
        if ($Component -ne "postgresql" -and $Component -eq "telegraf") {
            $service = Get-Service -Name (Get-MonitorServiceName $State $Component) -ErrorAction SilentlyContinue
            if ($service -and $service.Status -ne "StartPending" -and $service.Status -ne "Running" -and ((Get-Date) - $startedAt).TotalSeconds -gt 8) { break }
        }
        elseif ($Component -ne "postgresql") {
            $task = Get-MonitorTask (Get-MonitorTaskName $Component) $State.namePrefix
            if ((-not $task -or $task.State -ne "Running") -and ((Get-Date) - $startedAt).TotalSeconds -gt 8) { break }
        }
        Start-Sleep -Milliseconds 900
    }
    $detail = if ($last) { $last.Detail } else { "无响应" }
    $logHint = if ($Component -eq "postgresql" -or $Component -eq "telegraf") { "" } else { "`n   查看日志：monitor.cmd logs $Component" }
    Fail "$Component 在 ${TimeoutSec}s 内未就绪：$detail$logHint"
}

# Stop-MonitorComponent 停止一个组件：受管进程先走优雅停止（守护进程发 Ctrl+Break），超时再强制结束并清理残留。
function Stop-MonitorComponent {
    param($State, [string]$Component, [int]$TimeoutSec = 60)
    if ($Component -eq "postgresql" -or $Component -eq "telegraf") {
        $serviceName = Get-MonitorServiceName $State $Component
        if (Test-WindowsService $serviceName) {
            Write-Step "停止服务 $serviceName"
            Stop-Service -Name $serviceName -Force -ErrorAction SilentlyContinue
            (Get-Service -Name $serviceName).WaitForStatus("Stopped", [TimeSpan]::FromSeconds($TimeoutSec))
        }
        return
    }

    $taskName = Get-MonitorTaskName $Component
    $task = Get-MonitorTask $taskName $State.namePrefix
    if (-not $task) { return }
    $running = $task.State -eq "Running"
    if ($running) {
        Write-Step "停止 $Component"
        $taskStateDir = Join-Path $State.root "data\tasks"
        New-Item -ItemType Directory -Force -Path $taskStateDir | Out-Null
        $stopFile = Join-Path $taskStateDir "$Component.stop"
        Write-TextFile $stopFile "stop"
        $deadline = (Get-Date).AddSeconds($TimeoutSec)
        while ((Get-Date) -lt $deadline) {
            $task = Get-MonitorTask $taskName $State.namePrefix
            if (-not $task -or $task.State -ne "Running") { break }
            Start-Sleep -Milliseconds 700
        }
        if ($task -and $task.State -eq "Running") {
            Write-WarnM "$Component 未在 ${TimeoutSec}s 内优雅退出，强制结束"
            Stop-ScheduledTask -TaskName $taskName -TaskPath (Get-MonitorTaskPath $State.namePrefix) -ErrorAction SilentlyContinue
            Start-Sleep -Seconds 2
        }
        Remove-Item -LiteralPath $stopFile -Force -ErrorAction SilentlyContinue
    }

    # 兜底：按可执行文件路径清掉任何残留进程（例如 nginx 的工作进程）。
    $exe = Get-MonitorComponentExe $State $Component
    if ($exe -and (Test-Path -LiteralPath $exe)) {
        foreach ($left in @(Get-ProcessByExePath $exe)) { Stop-ProcessTree $left.ProcessId $Component }
        $deadline = (Get-Date).AddSeconds(15)
        while ((Get-Date) -lt $deadline -and @(Get-ProcessByExePath $exe).Count -gt 0) { Start-Sleep -Milliseconds 500 }
    }
}

# Wait-MonitorHealth 轮询直到组件就绪或超时（用于升级后的校验）。
function Wait-MonitorHealth {
    param($State, [string]$Component, [int]$TimeoutSec = 90)
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    do {
        $health = Get-MonitorHealth $State $Component
        if ($health.Ok) { return $true }
        Start-Sleep -Milliseconds 900
    } while ((Get-Date) -lt $deadline)
    return $false
}

# Start-MonitorStack 按依赖顺序启动组件（默认全部），逐个等待就绪。postgresql 默认不动（它由 Windows 自己开机启动）。
function Start-MonitorStack {
    param($State, [string[]]$Only = @(), [switch]$IncludePostgres)
    $components = Get-MonitorComponents $State $Only
    foreach ($name in $components) {
        if ($name -eq "postgresql" -and -not $IncludePostgres) {
            if (-not (Test-MonitorComponentRunning $State "postgresql")) { Fail "PostgreSQL（$($State.pgService)）没有运行。请先执行：monitor.cmd start postgresql" }
            continue
        }
        $null = Start-MonitorComponent $State $name
    }
}

# Stop-MonitorStack 按相反顺序停止组件。postgresql 默认不停（数据库留给系统服务管理，升级时要靠它做备份）。
function Stop-MonitorStack {
    param($State, [string[]]$Only = @(), [switch]$IncludePostgres)
    $components = @(Get-MonitorComponents $State $Only)
    [array]::Reverse($components)
    foreach ($name in $components) {
        if ($name -eq "postgresql" -and -not $IncludePostgres) { continue }
        Stop-MonitorComponent $State $name
    }
}

# Get-MonitorStatus 返回状态表所需的行集合。
function Get-MonitorStatus {
    param($State)
    $rows = New-Object System.Collections.Generic.List[object]
    foreach ($name in (Get-MonitorComponents $State)) {
        $running = Test-MonitorComponentRunning $State $name
        $health = Get-MonitorHealth $State $name
        $processId = Get-MonitorChildProcessId $State $name
        $kind = if ($name -eq "postgresql" -or $name -eq "telegraf") { "service" } else { "task" }
        $uptime = "-"
        if ($null -ne $processId) {
            $process = Get-Process -Id $processId -ErrorAction SilentlyContinue
            if ($process) { $uptime = [string]$process.StartTime.ToString("MM-dd HH:mm") }
        }
        elseif ($running) {
            $service = Get-Service -Name (Get-MonitorServiceName $State $name) -ErrorAction SilentlyContinue
            if ($service) {
                try {
                    $info = Get-CimInstance Win32_Service -Filter "Name='$($service.Name)'" -ErrorAction SilentlyContinue
                    if ($info -and $info.ProcessId) { $processId = [int]$info.ProcessId; $process = Get-Process -Id $processId -ErrorAction SilentlyContinue; if ($process) { $uptime = $process.StartTime.ToString("MM-dd HH:mm") } }
                }
                catch { }
            }
        }
        $stateText = if ($health.Ok) { "running" } elseif ($running) { "degraded" } else { "stopped" }
        $rows.Add([pscustomobject]@{
                Component = $name; Kind = $kind; State = $stateText; Pid = $(if ($processId) { $processId } else { "-" })
                Started   = $uptime; Port = (Get-MonitorComponentPort $State $name); Detail = $health.Detail
            })
    }
    return $rows.ToArray()
}
