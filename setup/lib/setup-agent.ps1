#requires -Version 5.1
<#
.SYNOPSIS
    Agent 端安装 / 升级 / 卸载逻辑。服务端安装"本机 Agent"时也复用这里。

.DESCRIPTION
    依赖 common.ps1、package.ps1、stack.ps1（必须先加载）。

    Agent 在一台机器上由两个进程组成：
      monitor-agent —— 计划任务 + supervise.ps1 托管（收本机 Telegraf 指标，mTLS gRPC 上报中心）
      telegraf      —— 原生 Windows 服务（Agent 自带的看护会发现它不在时自动 sc start 拉起）

    目录约定（相对安装根，服务端内嵌本机 Agent 时用的是同样的子路径）：
      app\agent\{monitor-agent.exe,telegraf.exe}   app\lib\...       monitor.cmd / monitor.ps1
      config\agent\{agent.yaml,telegraf.conf}      config\certs\*    config\tasks\agent.json   config\installed.json
      data\agent\（SQLite 积压队列）                data\telegraf-buffer\
      logs\agent\

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>

function Get-AgentPaths {
    param([Parameter(Mandatory = $true)][string]$Root)
    return [ordered]@{
        Root = $Root
        App = "$Root\app"; Lib = "$Root\app\lib"
        Config = "$Root\config"; AgentConfig = "$Root\config\agent"; Certs = "$Root\config\certs"
        Tasks = "$Root\config\tasks"
        Data = "$Root\data"; Logs = "$Root\logs"; Backup = "$Root\backup"; TaskState = "$Root\data\tasks"
        AgentExe = "$Root\app\agent\monitor-agent.exe"; TelegrafExe = "$Root\app\agent\telegraf.exe"
        StateDir = "$Root\data\agent"; BufferDir = "$Root\data\telegraf-buffer"
        Supervisor = "$Root\app\lib\supervise.ps1"
    }
}

function Add-MonitorDirectories {
    param([string[]]$Paths)
    foreach ($path in $Paths) {
        if ($path -and -not (Test-Path -LiteralPath $path)) { New-Item -ItemType Directory -Force -Path $path | Out-Null }
    }
}

# Protect-AgentDirectories 收紧 Agent 敏感目录的权限（只留 SYSTEM 与管理员；组件都以 SYSTEM 身份运行）：
#   config  证书与私钥、数据库连接串    data  积压队列    logs  日志    backup  升级前的备份
# app 目录里只有程序文件，保持继承来的权限即可。
function Protect-AgentDirectories {
    param($Paths)
    foreach ($dir in @($Paths.Config, $Paths.Data, $Paths.Logs, $Paths.Backup)) {
        if (Test-Path -LiteralPath $dir) { Protect-Directory $dir }
    }
}

# Assert-PortsFree 确认一组端口没被"本安装目录之外"的进程占用（断点续装时本安装自己的进程不算冲突）。
function Assert-PortsFree {
    param([int[]]$Ports, [string]$Root, [string]$Label)
    foreach ($port in $Ports) {
        foreach ($item in (Get-ListeningTcp)) {
            if ($item.Port -ne $port) { continue }
            $process = Get-CimInstance Win32_Process -Filter "ProcessId=$($item.Pid)" -ErrorAction SilentlyContinue
            $owner = [string]$process.ExecutablePath
            if ($Root -and $owner -and $owner.StartsWith($Root, [System.StringComparison]::OrdinalIgnoreCase)) { continue }
            Fail "$Label：端口 $port 已被其它程序占用（$(($process.Name) + ' pid=' + $item.Pid)）。请先停掉它，或换一个端口参数后重试。"
        }
    }
}

# Get-RemoteCertificateInfo 连到中心的 gRPC 端口，在 TLS 握手里取回服务端证书（不做校验，只读取信息）。
# 用于提前发现"Agent 填的地址不在服务端证书 SAN 里"——这是 Agent 连不上中心时最常见的原因。
function Get-RemoteCertificateInfo {
    param([Parameter(Mandatory = $true)][string]$HostName, [int]$Port = 9500, [int]$TimeoutMs = 4000)
    $script:MonRemoteCertificate = $null
    $callback = [System.Net.Security.RemoteCertificateValidationCallback] {
        param($sender, $certificate, $chain, $errors)
        try { $script:MonRemoteCertificate = New-Object System.Security.Cryptography.X509Certificates.X509Certificate2 $certificate } catch { }
        return $true
    }
    $client = New-Object System.Net.Sockets.TcpClient
    try {
        $async = $client.BeginConnect($HostName, $Port, $null, $null)
        if (-not $async.AsyncWaitHandle.WaitOne($TimeoutMs, $false)) { return $null }
        $client.EndConnect($async)
        $stream = New-Object System.Net.Security.SslStream -ArgumentList @($client.GetStream(), $false, $callback)
        try { $stream.AuthenticateAsClient($HostName) } catch { }
        $stream.Dispose()
    }
    catch { return $null }
    finally { $client.Close() }
    if ($null -eq $script:MonRemoteCertificate) { return $null }
    $certificate = $script:MonRemoteCertificate
    $info = Get-CertificateInfo -Certificate $certificate
    return $info
}

# Assert-ServerAddressInCert 检查 Agent 用来连接中心的地址是否包含在中心服务端证书的 SAN 里；不在时给出醒目警告。
function Assert-ServerAddressInCert {
    param($State)
    $info = Get-RemoteCertificateInfo -HostName ([string]$State.serverAddress) -Port ([int]$State.grpcPort)
    if ($null -eq $info) { return }
    $wanted = ([string]$State.serverAddress).ToLowerInvariant()
    $matched = ($info.Dns -contains $wanted) -or ($info.IPs -contains $wanted)
    if (-not $matched) {
        Write-WarnM "中心服务端证书的 SAN 不包含「$($State.serverAddress)」，Agent 将因 TLS 校验失败而连不上中心！"
        Write-WarnM "证书当前包含：DNS=$($info.Dns -join ',') IP=$($info.IPs -join ',')"
        Write-WarnM "解决办法：在服务端执行  monitor.cmd reissue-certs -Address $($State.serverAddress)  重新签发，再给所有 Agent 更新证书。"
    }
}

function Get-AgentExtraInputsText {
    param($DbInputs)
    $lines = New-Object System.Collections.Generic.List[string]
    if ($DbInputs -and $DbInputs.postgres) {
        $lines.Add("[[inputs.postgresql]]"); $lines.Add('  interval = "30s"')
        $lines.Add("  address = " + (ConvertTo-TomlQuoted ([string]$DbInputs.postgres)))
        $lines.Add("  prepared_statements = true"); $lines.Add("")
    }
    if ($DbInputs -and $DbInputs.mysql) {
        $lines.Add("[[inputs.mysql]]"); $lines.Add('  interval = "30s"')
        $lines.Add("  servers = [" + (ConvertTo-TomlQuoted ([string]$DbInputs.mysql)) + "]")
        $lines.Add("  metric_version = 2"); $lines.Add("")
    }
    if ($DbInputs -and $DbInputs.redis) {
        $lines.Add("[[inputs.redis]]"); $lines.Add('  interval = "30s"')
        $lines.Add("  servers = [" + (ConvertTo-TomlQuoted ([string]$DbInputs.redis)) + "]")
        if ($DbInputs.redisPassword) { $lines.Add("  password = " + (ConvertTo-TomlQuoted ([string]$DbInputs.redisPassword))) }
        $lines.Add("")
    }
    if ($lines.Count -eq 0) {
        return @'
# （当前未启用数据库采集）需要时用安装参数 -PostgresAddress / -MysqlDsn / -RedisUrl 重新执行安装，
# 或参照下面的格式取消注释并填写连接串：
#
# [[inputs.postgresql]]
#   interval = "30s"
#   address = "postgres://user:password@127.0.0.1:5432/db?sslmode=disable"
#   prepared_statements = true
#
# [[inputs.mysql]]
#   interval = "30s"
#   servers = ["user:password@tcp(127.0.0.1:3306)/?tls=false"]
#   metric_version = 2
#
# [[inputs.redis]]
#   interval = "30s"
#   servers = ["tcp://127.0.0.1:6379"]
'@
    }
    return ($lines -join "`n")
}

# Write-AgentConfigs 渲染 agent.yaml 与 telegraf.conf（遵循 Write-RenderedConfig 的"未改动才覆盖"策略）。
function Write-AgentConfigs {
    param($State, $Paths, $DbInputs, [string[]]$ExtraProbeUrls = @())
    $templateDir = Join-Path $Paths.Lib "templates\agent"
    $recordPath = Join-Path $Paths.Config "rendered.json"
    $rootForward = $Paths.Root.Replace("\", "/")
    $probe = ""
    foreach ($url in $ExtraProbeUrls) { $probe += "`n    `"$url`"," }
    $model = @{
        GeneratedAt = (Get-Date -Format "yyyy-MM-dd HH:mm:ss")
        AgentId = [string]$State.agentId; AgentVersion = [string]$State.agentVersion
        Environment = [string]$State.environment; Site = [string]$State.site; Role = [string]$State.agentRole
        MetricsPort = [int]$State.metricsPort; HealthPort = [int]$State.healthPort
        ServerAddress = [string]$State.serverAddress; GrpcPort = [int]$State.grpcPort
        ReportIpLine = $(if ($State.reportIp) { 'report_ip: "' + $State.reportIp + '"' } else { '# report_ip: "203.0.113.10"' })
        CertsDir = "$rootForward/config/certs"; StateDir = "$rootForward/data/agent"
        InstallRoot = $rootForward; TelegrafService = [string]$State.telegrafService
        TelegrafBin = "$($Paths.TelegrafExe.Replace('\', '/'))"
        BufferDir = (Join-Path $Paths.BufferDir ([string]$State.agentId))
        ExtraInputs = (Get-AgentExtraInputsText $DbInputs); ExtraProbeUrls = $probe
    }
    Write-RenderedConfig -Path (Join-Path $Paths.AgentConfig "agent.yaml") `
        -Text (Expand-Template (Read-TextFile (Join-Path $templateDir "agent.yaml.tmpl")) $model) `
        -RecordPath $recordPath -Key "agent.yaml"
    Write-RenderedConfig -Path (Join-Path $Paths.AgentConfig "telegraf.conf") `
        -Text (Expand-Template (Read-TextFile (Join-Path $templateDir "telegraf.conf.tmpl")) $model) `
        -RecordPath $recordPath -Key "telegraf.conf"
    # agent.yaml 被手工改过时模板不会覆盖，这里单独把版本号对齐，方便在控制台里看出哪些 Agent 是旧版本。
    $agentYaml = Join-Path $Paths.AgentConfig "agent.yaml"
    if ((Get-YamlScalar $agentYaml "agent_version") -ne [string]$State.agentVersion) {
        Set-YamlScalar $agentYaml "agent_version" ([string]$State.agentVersion)
    }
}

# Resolve-AgentId 确定本机 agent_id：显式指定 > 已有配置里的值 > 新生成 ULID。
function Resolve-AgentId {
    param($State, [string]$Requested, $Paths)
    if ($Requested) {
        if ($Requested -notmatch '^[A-Za-z0-9_-]{1,64}$') { Fail "-AgentId 只允许字母、数字、下划线、中划线，长度 1~64。" }
        return $Requested
    }
    $existing = Get-YamlScalar (Join-Path $Paths.AgentConfig "agent.yaml") "agent_id"
    $placeholders = @("", "replace-with-stable-ulid", "local-windows-002", "local-linux-001", $null)
    if ($placeholders -notcontains $existing) { return $existing }
    return (New-Ulid)
}

function Test-AgentCertificates {
    param([string]$Directory)
    foreach ($name in @("ca.pem", "client.pem", "client-key.pem")) {
        if (-not (Test-Path -LiteralPath (Join-Path $Directory $name))) { return $false }
    }
    return $true
}

function Copy-AgentCertificates {
    param([string]$Source, [string]$Destination)
    if (-not (Test-AgentCertificates $Source)) {
        Fail "目录 $Source 里缺少 Agent 证书（需要 ca.pem、client.pem、client-key.pem）。`n请使用服务端生成的 Agent 包（包内自带证书），或用 -CertsDir 指定证书所在目录。"
    }
    Add-MonitorDirectories @($Destination)
    foreach ($name in @("ca.pem", "client.pem", "client-key.pem")) {
        Copy-Item -LiteralPath (Join-Path $Source $name) -Destination (Join-Path $Destination $name) -Force
    }
    Protect-Directory $Destination
}

# Test-TelegrafConfig 用 telegraf --test 跑一轮采集来验证配置（只跑输入插件，不发送任何数据）。
function Test-TelegrafConfig {
    param([string]$TelegrafExe, [string]$Config)
    Write-Step "校验 Telegraf 配置"
    $result = Invoke-NativeWithTimeout $TelegrafExe @("--config", $Config, "--test") 90
    if ($result.ExitCode -ne 0) {
        # Telegraf 的报错行以 E! 开头；不能只匹配 "error"，否则 errors=0i 这类指标字段也会被当成错误。
        $tail = (($result.Output -split "`r?`n") | Where-Object { $_ -match '(^|[\s\]])E!' } | Select-Object -Last 6) -join "`n   "
        Fail "Telegraf 配置校验失败（退出码 $($result.ExitCode)）：`n   $tail`n配置文件：$Config"
    }
    Write-Ok "Telegraf 配置可用"
}

function Register-AgentTask {
    param($State, $Paths)
    Add-MonitorDirectories @($Paths.TaskState, "$($Paths.Logs)\agent")
    $spec = [ordered]@{
        exe = $Paths.AgentExe
        args = '--config "' + (Join-Path $Paths.AgentConfig "agent.yaml") + '"'
        cwd = $Paths.Root
        stateDir = $Paths.TaskState
        logDir = "$($Paths.Logs)\agent"
        logMaxMb = 20; logKeepDays = 14; minUptimeSec = 60; stopTimeoutSec = 15; graceful = $true
    }
    Save-JsonObject (Join-Path $Paths.Tasks "agent.json") $spec
    $arguments = '-NoProfile -NonInteractive -ExecutionPolicy Bypass -WindowStyle Hidden -File "{0}" -Role agent -Root "{1}"' -f $Paths.Supervisor, $Paths.Root
    Register-MonitorTask -Name "Agent" -Exe (Get-PowerShellExe) -Arguments $arguments -WorkingDirectory $Paths.Root `
        -Description "Meerkat Monitor Agent：接收本机 Telegraf 指标并经 mTLS gRPC 上报中心。由 supervise.ps1 守护，崩溃自动重启。管理命令：monitor.cmd" `
        -BootDelaySeconds 30 -Prefix $State.namePrefix
}

# Install-AgentTelegrafService 把 Telegraf 注册为原生 Windows 服务（配置路径写入服务命令行，崩溃自动重启）。
# 幂等：服务已存在且指向本安装的配置时只确保启动类型为自动。
function Install-AgentTelegrafService {
    param($State, $Paths)
    $service = [string]$State.telegrafService
    $conf = Join-Path $Paths.AgentConfig "telegraf.conf"
    $existing = Get-CimInstance Win32_Service -Filter "Name='$service'" -ErrorAction SilentlyContinue
    if ($existing) {
        $pathName = [string]$existing.PathName
        if ($pathName -notmatch [regex]::Escape($conf) -or $pathName -notmatch [regex]::Escape($Paths.TelegrafExe)) {
            Write-WarnM "Telegraf 服务 $service 指向的不是本安装的配置，重新注册"
            Stop-Service -Name $service -Force -ErrorAction SilentlyContinue
            $null = Invoke-Native $Paths.TelegrafExe @("--service-name", $service, "service", "uninstall")
            Start-Sleep -Seconds 1
        }
        else {
            Set-Service -Name $service -StartupType Automatic
            Write-Ok "Telegraf 服务已存在：$service"
            return
        }
    }
    if ($service -ne "telegraf" -and (Test-WindowsService "telegraf")) {
        Write-WarnM "本机还有一个名为 telegraf 的系统服务（不是本安装创建的）。它若按默认配置运行会重复采集，建议停用："
        Write-WarnM "  Stop-Service telegraf; Set-Service telegraf -StartupType Disabled"
    }
    $displayName = "$($State.namePrefix)Meerkat Monitor Telegraf"
    $code = Invoke-Native $Paths.TelegrafExe @("--config", $conf, "--service-name", $service, "service", "install", "--display-name", $displayName, "--auto-restart", "--restart-delay", "10s")
    if (-not (Test-WindowsService $service)) { Fail "Telegraf 服务注册失败（退出码 $code）。" }
    Write-Ok "Telegraf 已注册为 Windows 服务：$service"
}

function Get-TelegrafVersion {
    param([string]$TelegrafExe)
    if (-not (Test-Path -LiteralPath $TelegrafExe)) { return "" }
    $result = Invoke-NativeWithTimeout $TelegrafExe @("--version") 20
    $match = [regex]::Match($result.Output, "Telegraf\s+v?([0-9][0-9A-Za-z.\-]*)")
    if ($match.Success) { return $match.Groups[1].Value }
    return ""
}

# Assert-AgentPrerequisites 在全新安装前检查：没有别的 Telegraf 在跑、端口没被占、能连到中心。
function Assert-AgentPrerequisites {
    param($State, $Paths)
    foreach ($process in @(Get-CimInstance Win32_Process -Filter "Name='telegraf.exe'" -ErrorAction SilentlyContinue)) {
        $owner = [string]$process.ExecutablePath
        if ($owner -and -not $owner.StartsWith($Paths.Root, [System.StringComparison]::OrdinalIgnoreCase)) {
            Fail "本机已有另一个 Telegraf 在运行（pid=$($process.ProcessId)，$owner）。一台机器只能有一个 Telegraf 向本机 Agent 上报，请先停止它再安装。"
        }
    }
    Assert-PortsFree -Ports @([int]$State.metricsPort, [int]$State.healthPort) -Root $Paths.Root -Label "Agent"
    if (-not (Test-TcpConnect ([string]$State.serverAddress) ([int]$State.grpcPort) 4000)) {
        Fail @"
无法连接中心 Collector $($State.serverAddress):$($State.grpcPort)。
请依次确认：
  1. 服务端已经安装并启动（在服务端执行 monitor.cmd status）；
  2. Agent 到服务端之间的防火墙 / 安全组放行了 TCP $($State.grpcPort)；
  3. -ServerAddress 填写的是 Agent 所在网络能访问到的服务端地址。
"@
    }
    Write-Ok "可以连通中心 $($State.serverAddress):$($State.grpcPort)"
}

function Start-AgentComponents {
    param($State)
    $null = Start-MonitorComponent $State "agent" 60
    if ((Get-MonitorComponents $State) -contains "telegraf") {
        $null = Start-MonitorComponent $State "telegraf" 60
        # 等 Agent 的看护逻辑看到 Telegraf（最多 20 秒），这样装完即可确认整条链路是通的。
        $deadline = (Get-Date).AddSeconds(20)
        do {
            $r = Invoke-HttpProbe "http://127.0.0.1:$($State.healthPort)/healthz" -TimeoutSec 3
            if ($r.StatusCode -eq 200 -and $r.Content -match '"running"\s*:\s*true') { Write-Ok "Agent 已看到 Telegraf 在运行"; return }
            Start-Sleep -Milliseconds 1500
        } while ((Get-Date) -lt $deadline)
        Write-WarnM "Agent 暂未报告 Telegraf 运行状态，稍后用 monitor.cmd status 确认；Telegraf 服务日志在「事件查看器 → Windows 日志 → 应用程序」里。"
    }
}

# Set-AgentServerAddress 修改 Agent 连接的中心地址（服务端 IP / 域名变化时使用）。
function Set-AgentServerAddress {
    param($State, [string]$Address, [int]$Port = 0)
    if ($Address -notmatch '^[A-Za-z0-9.\-]+$') { Fail "地址不合法：$Address（只填 IP 或域名，不带协议和端口）" }
    if ($Port -le 0) { $Port = [int]$State.grpcPort }
    $State.serverAddress = $Address
    $State.grpcPort = $Port
    Save-InstalledState $State
    $paths = Get-AgentPaths $State.root
    Set-YamlScalar (Join-Path $paths.AgentConfig "agent.yaml") "server_address" "${Address}:$Port"
    $records = ConvertTo-MonitorHashtable (Read-JsonObject (Join-Path $paths.Config "rendered.json"))
    if ($records) { $records["agent.yaml"] = (Get-FileSha256 (Join-Path $paths.AgentConfig "agent.yaml")); Save-JsonObject (Join-Path $paths.Config "rendered.json") $records }
}

# ------------------------------------------------------------------ 升级（独立 Agent 与服务端内嵌 Agent 共用）
function Update-AgentComponents {
    param($State, [string]$PackageDir, [hashtable]$Options)
    $paths = Get-AgentPaths $State.root
    $package = Resolve-PackageDir $PackageDir "agent"
    Assert-PayloadIntegrity $package.Dir $package.Release -SkipVerify:([bool]$Options.SkipVerify)
    $targetVersion = [string]$package.Release.version
    $compare = Compare-VersionString $targetVersion ([string]$State.agentVersion)
    $relation = switch ($compare) { -1 { "（降级）" } 0 { "（同版本，仅修复程序文件）" } default { "" } }
    Write-Host ""
    Write-Host "Agent 升级：$($State.agentVersion)  ->  $targetVersion $relation"
    Write-Host "安装目录：$($State.root)    agent_id：$($State.agentId)"
    if (-not (Read-Confirmed "升级会重启本机的 monitor-agent 与 Telegraf（中断约 10~30 秒，期间指标由缓存补传）；配置、证书、agent_id、积压数据都会保留。" -Yes:([bool]$Options.Yes))) {
        Fail "已取消。"
    }

    $id = "pre-upgrade-" + (Get-Date -Format "yyyyMMdd-HHmmss")
    $backupDir = Join-Path $paths.Backup $id
    Add-MonitorDirectories @($backupDir)
    Protect-Directory $paths.Backup
    # 先停 Agent 再停 Telegraf：Agent 的看护每 5 秒检查一次，发现 Telegraf 不在会把它拉起来。
    Stop-MonitorComponent $State "agent"
    Stop-MonitorComponent $State "telegraf"
    Write-Step "备份当前程序与配置到 $backupDir"
    Copy-Tree $paths.App (Join-Path $backupDir "app")
    Copy-Tree $paths.Config (Join-Path $backupDir "config")
    Save-JsonObject (Join-Path $backupDir "backup.json") ([ordered]@{ id = $id; kind = "agent"; fromVersion = $State.agentVersion; toVersion = $targetVersion; createdAt = (Get-Date -Format "o") })

    try {
        Publish-PackageFiles $package.Dir $State.root
        $paths = Get-AgentPaths $State.root
        # 第三方组件默认不跟着升级：Telegraf 小版本差异不必要引入风险，需要时显式加 -UpgradeThirdParty。
        $oldTelegraf = Join-Path $backupDir "app\agent\telegraf.exe"
        if (-not $Options.UpgradeThirdParty -and (Test-Path -LiteralPath $oldTelegraf) -and (Get-FileSha256 $oldTelegraf) -ne (Get-FileSha256 $paths.TelegrafExe)) {
            Copy-Item -LiteralPath $oldTelegraf -Destination $paths.TelegrafExe -Force
            Write-WarnM "新包里的 Telegraf 版本与当前不同，已保留当前版本；如需一并升级请加 -UpgradeThirdParty"
        }

        if ($Options.WithCerts) {
            $certSource = if ($Options.CertsDir) { $Options.CertsDir } else { Join-Path $package.Dir "certs" }
            Copy-AgentCertificates $certSource $paths.Certs
            Write-Ok "已更新 Agent 证书"
        }
        if ($Options.ServerAddress) { Set-AgentServerAddress $State $Options.ServerAddress }
        $State.version = $targetVersion
        $State.agentVersion = $targetVersion
        $State.updatedAt = Get-Date -Format "o"
        $State.telegrafVersion = Get-TelegrafVersion $paths.TelegrafExe
        $State.installState = "upgrading"
        Save-InstalledState $State
        Write-AgentConfigs $State $paths $State.dbInputs
        Test-TelegrafConfig $paths.TelegrafExe (Join-Path $paths.AgentConfig "telegraf.conf")
        Register-AgentTask $State $paths
        Install-AgentTelegrafService $State $paths
        Start-AgentComponents $State
        Protect-AgentDirectories $paths
        $State.installState = "ok"
        Save-InstalledState $State
    }
    catch {
        Write-Bad "升级失败：$($_.Exception.Message)"
        Write-WarnM "正在回滚到升级前的程序与配置……"
        Stop-MonitorComponent $State "agent"
        Stop-MonitorComponent $State "telegraf"
        Copy-Tree (Join-Path $backupDir "app") $paths.App -Mirror
        Copy-Tree (Join-Path $backupDir "config") $paths.Config -Mirror
        try {
            $null = Start-MonitorComponent $State "agent" 60
            $null = Start-MonitorComponent $State "telegraf" 60
            Write-Ok "已回滚并恢复运行"
        }
        catch { Write-Bad "回滚后仍未能启动：$($_.Exception.Message)。请查看 monitor.cmd logs agent" }
        Fail "升级未完成，已恢复到升级前状态。备份目录：$backupDir"
    }
    Remove-OldBackups $State $paths.Backup
    Write-Ok "Agent 已升级到 $targetVersion"
}

# Remove-OldBackups 只保留最近 N 份升级备份（每份含完整程序文件，体积不小）。
function Remove-OldBackups {
    param($State, [string]$BackupDir, [int]$Keep = 5)
    if (-not (Test-Path -LiteralPath $BackupDir)) { return }
    $folders = @(Get-ChildItem -LiteralPath $BackupDir -Directory | Where-Object { $_.Name -match '^pre-upgrade-' } | Sort-Object Name -Descending)
    foreach ($old in ($folders | Select-Object -Skip $Keep)) {
        Write-Note "清理过期升级备份 $($old.Name)"
        Remove-Item -LiteralPath $old.FullName -Recurse -Force -ErrorAction SilentlyContinue
    }
}

# ------------------------------------------------------------------ 卸载
function Remove-AgentComponents {
    param($State, $Paths)
    # 先停 Agent（看护者）再停 Telegraf，否则 Agent 会把 Telegraf 重新拉起。
    Stop-MonitorComponent $State "agent"
    Stop-MonitorComponent $State "telegraf"
    $service = [string]$State.telegrafService
    if (Test-WindowsService $service) {
        if (Test-Path -LiteralPath $Paths.TelegrafExe) {
            $null = Invoke-Native $Paths.TelegrafExe @("--service-name", $service, "service", "uninstall")
        }
        if (Test-WindowsService $service) {
            $null = Invoke-Native "sc.exe" @("delete", $service)
        }
        Write-Ok "已卸载 Telegraf 服务 $service"
    }
    $null = Unregister-MonitorTask "Agent" $State.namePrefix
    Write-Ok "已注销 Agent 计划任务"
}

# ------------------------------------------------------------------ 独立 Agent 一键安装
function Install-Agent {
    param([hashtable]$Options)
    Assert-Platform
    $package = Resolve-PackageDir ([string]$Options.PackageDir) "agent"
    Assert-PayloadIntegrity $package.Dir $package.Release -SkipVerify:([bool]$Options.SkipVerify)
    $root = Assert-SafeInstallRoot $(if ($Options.InstallRoot) { $Options.InstallRoot } else { "C:\monitor-agent" })
    $current = Read-InstalledState $root
    if ($current) {
        if ($current.role -ne "agent") { Fail "$root 已经是「$($current.role)」安装目录。Agent 请安装到另一个目录（例如 -InstallRoot C:\monitor-agent）。" }
        if ($current.installState -eq "ok") {
            if ($Options.ServerAddress -and -not $Options.CertsDir -and -not (Test-AgentCertificates (Join-Path $package.Dir "certs"))) {
                # 只改地址、不带新证书：不必走升级流程
                Set-AgentServerAddress $current $Options.ServerAddress
                Assert-ServerAddressInCert $current
                $null = Stop-MonitorComponent $current "agent" 30
                Start-AgentComponents $current
                Write-Ok "中心地址已改为 $($Options.ServerAddress):$($current.grpcPort)"
                return
            }
            return Update-AgentComponents $current $package.Dir $Options
        }
    }
    $release = $package.Release

    # ---- 取值优先级：本次显式传入 > 上次安装保存的值（续装 / 卸载后重装）> 服务端生成的 Agent 包里的 bundle.json > 默认值
    $bundle = ConvertTo-MonitorHashtable (Read-JsonObject (Join-Path $package.Dir "bundle.json"))
    $saved = $current
    $serverAddress = [string]$Options.ServerAddress
    if (-not $serverAddress -and $saved) { $serverAddress = [string]$saved["serverAddress"] }
    if (-not $serverAddress) { $serverAddress = [string](Get-MapValue $bundle "serverAddress") }
    if (-not $serverAddress) {
        Fail "必须用 -ServerAddress 指定中心 Collector 的地址（Agent 能访问到的服务端 IP 或域名），例如：`n  .\install.ps1 -ServerAddress 192.168.1.100"
    }
    if ($serverAddress -match '[:/]' -or $serverAddress -notmatch '^[A-Za-z0-9.\-]+$') {
        Fail "-ServerAddress 只填 IP 或域名（不带协议、不带端口）：$serverAddress"
    }
    $grpcPort = 0
    if ($Options.GrpcPort) { $grpcPort = [int]$Options.GrpcPort }
    elseif ($saved -and $saved["grpcPort"]) { $grpcPort = [int]$saved["grpcPort"] }
    elseif (Get-MapValue $bundle "grpcPort") { $grpcPort = [int](Get-MapValue $bundle "grpcPort") }
    else { $grpcPort = 9500 }

    $prefix = ""
    if ($Options.NamePrefix) { $prefix = [string]$Options.NamePrefix } elseif ($saved) { $prefix = [string]$saved["namePrefix"] }
    $environment = Get-AgentInstallValue $Options $saved "Environment" "environment" "production"
    $site = Get-AgentInstallValue $Options $saved "Site" "site" "local"
    $agentRole = Get-AgentInstallValue $Options $saved "Role" "agentRole" "windows"
    Assert-MonitorLabel $environment "environment"; Assert-MonitorLabel $site "site"; Assert-MonitorLabel $agentRole "role"
    $reportIp = ""
    if ($Options.ReportIp) { $reportIp = [string]$Options.ReportIp } elseif ($saved) { $reportIp = [string]$saved["reportIp"] }
    $metricsPort = 0; $healthPort = 0
    if ($Options.MetricsPort) { $metricsPort = [int]$Options.MetricsPort } elseif ($saved -and $saved["metricsPort"]) { $metricsPort = [int]$saved["metricsPort"] } else { $metricsPort = 9510 }
    if ($Options.HealthPort) { $healthPort = [int]$Options.HealthPort } elseif ($saved -and $saved["healthPort"]) { $healthPort = [int]$saved["healthPort"] } else { $healthPort = 9511 }
    $dbInputs = [ordered]@{ postgres = ""; mysql = ""; redis = ""; redisPassword = "" }
    if ($saved -and $saved["dbInputs"]) {
        foreach ($key in @("postgres", "mysql", "redis", "redisPassword")) { if ($saved["dbInputs"][$key]) { $dbInputs[$key] = [string]$saved["dbInputs"][$key] } }
    }
    if ($Options.PostgresAddress) { $dbInputs["postgres"] = [string]$Options.PostgresAddress }
    if ($Options.MysqlDsn) { $dbInputs["mysql"] = [string]$Options.MysqlDsn }
    if ($Options.RedisUrl) { $dbInputs["redis"] = [string]$Options.RedisUrl }
    if ($Options.RedisPassword) { $dbInputs["redisPassword"] = [string]$Options.RedisPassword }

    $state = [ordered]@{
        role = "agent"; version = $release.version; agentVersion = $release.version; installState = "installing"
        installedAt = $(if ($saved -and $saved["installedAt"]) { [string]$saved["installedAt"] } else { Get-Date -Format "o" })
        updatedAt = (Get-Date -Format "o")
        root = $root; namePrefix = $prefix
        components = @("agent", "telegraf")
        serverAddress = $serverAddress; grpcPort = $grpcPort
        metricsPort = $metricsPort; healthPort = $healthPort
        environment = $environment; site = $site; agentRole = $agentRole
        reportIp = $reportIp
        telegrafService = "${prefix}monitor-telegraf"
        serverVersion = [string](Get-MapValue $bundle "serverVersion")
        serverCertNotAfter = [string](Get-MapValue $bundle "serverCertNotAfter")
        dbInputs = $dbInputs
    }
    if ($state.reportIp -and $state.reportIp -notmatch '^\d{1,3}(\.\d{1,3}){3}$') { Fail "-ReportIp 必须是 IPv4 地址。" }
    $certSource = if ($Options.CertsDir) { $Options.CertsDir } else { Join-Path $package.Dir "certs" }
    $paths = Get-AgentPaths $root
    Assert-AgentPrerequisites $state $paths

    $plan = @"
Meerkat Monitor Agent 安装计划
  安装目录     $root
  版本         $($release.version)
  中心地址     ${serverAddress}:$grpcPort
  标签         environment=$environment  site=$site  role=$agentRole
  上报 IP      $(if ($state.reportIp) { $state.reportIp } else { "自动探测" })
  证书来源     $certSource
  数据库采集   $(if ($dbInputs.postgres -or $dbInputs.mysql -or $dbInputs.redis) { "已启用（见 config\agent\telegraf.conf）" } else { "未启用（仅系统指标）" })
"@
    if ($saved) {
        if ($saved["installState"] -eq "uninstalled") { $plan += "  说明         这里之前卸载过 Agent，沿用保留下来的配置、agent_id 与积压数据`n" }
        else { $plan += "  说明         上一次安装没有完成，这次按已保存的参数接着装`n" }
    }
    if (-not (Read-Confirmed $plan -Yes:([bool]$Options.Yes))) { Fail "已取消。" }

    Add-MonitorDirectories @($paths.Root, $paths.Config, $paths.AgentConfig, $paths.Tasks, $paths.Data, $paths.Logs, $paths.TaskState, $paths.StateDir, $paths.BufferDir, $paths.Backup)
    $transcript = Join-Path $paths.Logs ("install-" + (Get-Date -Format "yyyyMMdd-HHmmss") + ".log")
    try { Start-Transcript -Path $transcript | Out-Null } catch { }
    try {
        Write-Host "安装日志：$transcript"
        Assert-PortsFree -Ports @($metricsPort, $healthPort) -Root $root -Label "Agent"
        Publish-PackageFiles $package.Dir $root
        $paths = Get-AgentPaths $root
        # config 里有 Agent 证书与私钥、数据库连接串，从一开始就只允许 SYSTEM 与管理员访问。
        Protect-Directory $paths.Config
        Copy-AgentCertificates $certSource $paths.Certs
        $state.agentId = Resolve-AgentId $state ([string]$Options.AgentId) $paths
        $state.telegrafVersion = Get-TelegrafVersion $paths.TelegrafExe
        Save-InstalledState $state
        Write-AgentConfigs $state $paths $state.dbInputs
        Test-TelegrafConfig $paths.TelegrafExe (Join-Path $paths.AgentConfig "telegraf.conf")
        Register-AgentTask $state $paths
        Install-AgentTelegrafService $state $paths
        Assert-ServerAddressInCert $state
        Start-AgentComponents $state
        Protect-AgentDirectories $paths
        $state.installState = "ok"
        $state.updatedAt = Get-Date -Format "o"
        Save-InstalledState $state
    }
    catch {
        Write-Bad "安装失败：$($_.Exception.Message)"
        Write-WarnM "修复上面的问题后重新执行本脚本即可（安装步骤可重复执行，不会破坏已生成的配置、证书与数据）。"
        throw
    }
    finally {
        try { Stop-Transcript | Out-Null } catch { }
    }

    Write-Host ""
    Write-Host "================ Agent 安装完成 ================" -ForegroundColor Green
    Write-Host "  版本        $($state.agentVersion)"
    Write-Host "  agent_id    $($state.agentId)"
    Write-Host "  中心        ${serverAddress}:$grpcPort"
    Write-Host "  安装目录    $root"
    Write-Host "  健康检查    http://127.0.0.1:$($state.healthPort)/healthz"
    Write-Host ""
    Write-Host "  稍等 1~2 分钟，控制台的「服务器列表」里就会出现这台机器。"
    Write-Host "  常用命令（在 $root 下）：monitor.cmd status | restart | logs agent | upgrade -Package <新包.zip>"
    Write-Host ""
}

# Get-AgentInstallValue 取一个标签类安装参数：本次显式传入 > 上次保存的值 > 默认值。
function Get-AgentInstallValue {
    param($Options, $Saved, [string]$OptionKey, [string]$StateKey, [string]$DefaultValue)
    if ($Options[$OptionKey]) { return [string]$Options[$OptionKey] }
    if ($Saved -and $Saved[$StateKey]) { return [string]$Saved[$StateKey] }
    return $DefaultValue
}
