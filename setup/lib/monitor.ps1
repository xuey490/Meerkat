#requires -Version 5.1
<#
.SYNOPSIS
    Meerkat Monitor 管理入口（服务端与 Agent 通用）。日常通过 monitor.cmd 调用。

.DESCRIPTION
    用法：monitor.cmd <命令> [参数]

      status                            各组件状态、端口、健康检查、版本、证书有效期
      start   [组件|all]                按依赖顺序启动并等待就绪
      stop    [组件|all]                按相反顺序优雅停止（默认不停 PostgreSQL）
      restart [组件|all]                重启
      logs    <组件> [-Tail 200] [-Follow]   查看某个组件的滚动日志
      doctor                            体检：磁盘、端口暴露面、数据库、时序库、证书、Agent 上报情况
      open                              在浏览器里打开控制台（仅服务端）

      upgrade  -Package <zip|目录> [-UpgradeThirdParty] [-SkipDbBackup] [-WithCerts] [-ServerAddress 地址]
                                      用新发布包升级（自动备份 + 健康检查 + 失败自动回滚）
      rollback [-To 备份ID] [-RestoreDatabase]   回滚到升级前（仅服务端）
      backup   [-OutputDir 目录]               手动备份配置与数据库（仅服务端）
      bundle                                     重新生成 Agent 分发包（仅服务端）
      reissue-certs [-Address 地址1,地址2]       重新签发证书（仅服务端；之后所有 Agent 需更新证书）
      set-server <地址>                          修改 Agent 连接的中心地址（仅 Agent）
      uninstall [-Purge]                         卸载（-Purge 连同配置与数据一起删除）

    组件名：postgresql  influxdb  collector  webserver  console  agent  telegraf

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>
param(
    [Parameter(Position = 0)][string]$Verb = "status",
    [Parameter(Position = 1, ValueFromRemainingArguments = $true)][string[]]$Rest = @(),
    [string]$Root = ""
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0
try { $OutputEncoding = New-Object System.Text.UTF8Encoding $false } catch { }

if (-not $Root) { $Root = Split-Path -Parent $MyInvocation.MyCommand.Path }
$Root = [System.IO.Path]::GetFullPath($Root)

function Write-MonitorUsage {
    $usage = @'
Meerkat Monitor 管理命令（monitor.cmd <命令>）

  status                            各组件状态、端口、健康检查、版本
  start   [组件|all]                启动（按依赖顺序，等待就绪）
  stop    [组件|all]                停止（默认不停 PostgreSQL；停库用：stop postgresql）
  restart [组件|all]                重启
  logs    <组件> [-Tail N] [-Follow]     查看日志
  doctor                            体检
  open                              打开控制台（服务端）

  upgrade  -Package <zip|目录>      升级（自动备份、健康检查、失败回滚）
  rollback [-To 备份ID] [-RestoreDatabase]
  backup   [-OutputDir 目录]
  bundle                           重新生成 Agent 分发包（服务端）
  reissue-certs [-Address a,b]      重新签发证书（服务端）
  set-server <地址>                 Agent 修改中心地址
  uninstall [-Purge]

组件名：postgresql influxdb collector webserver console agent telegraf
'@
    Write-Host $usage
}

# ConvertTo-OptionTable 把 "-Key Value" / "-Switch" 形式的剩余参数转成哈希表。
function ConvertTo-OptionTable {
    param([string[]]$Tokens, [string[]]$Switches)
    $table = @{}
    for ($i = 0; $i -lt $Tokens.Length; $i++) {
        $token = $Tokens[$i]
        if ($token -like "-*") {
            $key = $token.TrimStart("-")
            $isSwitch = $Switches -contains $key
            if (-not $isSwitch -and $i + 1 -lt $Tokens.Length -and $Tokens[$i + 1] -notlike "-*") { $table[$key] = $Tokens[$i + 1]; $i++ }
            else { $table[$key] = $true }
        }
        else { $table[$token] = $true }
    }
    return $table
}

function Get-OptionValue {
    param($Table, [string]$Key, $Default = $null)
    if ($Table.ContainsKey($Key)) { return $Table[$Key] }
    return $Default
}

function Expand-PackageToTemp {
    param([string]$ZipPath)
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $target = Join-Path $env:TEMP ("monitor-pkg-" + [guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Force -Path $target | Out-Null
    [System.IO.Compression.ZipFile]::ExtractToDirectory($ZipPath, $target)
    if (-not (Test-Path -LiteralPath (Join-Path $target "release.json"))) {
        $inner = @(Get-ChildItem -LiteralPath $target -Directory)
        if ($inner.Count -eq 1) { return $inner[0].FullName }
    }
    return $target
}

try {
    if ($Verb -in @("help", "-h", "--help", "/?")) { Write-MonitorUsage; exit 0 }

    $libDir = Join-Path $Root "app\lib"
    if (-not (Test-Path -LiteralPath (Join-Path $libDir "common.ps1"))) {
        throw "在 $Root 下找不到 app\lib：这里不是 Meerkat Monitor 的安装目录。请在安装目录里运行 monitor.cmd（默认服务端 C:\monitor，Agent C:\monitor-agent）。"
    }
    . (Join-Path $libDir "common.ps1")
    . (Join-Path $libDir "package.ps1")
    . (Join-Path $libDir "stack.ps1")
    . (Join-Path $libDir "setup-agent.ps1")
    . (Join-Path $libDir "doctor.ps1")

    $state = Read-InstalledState $Root
    if (-not $state) { throw "$Root\config\installed.json 不存在：安装尚未完成。请在发布包目录里重新运行 install.ps1 接着完成安装。" }
    $isServer = ($state.role -eq "server")
    if ($isServer) { . (Join-Path $libDir "setup-server.ps1") }

    # 安装目录只对管理员与 SYSTEM 开放：非提权状态下读不到状态文件、也停不了服务，所以所有命令都要求管理员身份。
    if (-not (Test-IsAdmin)) { throw "monitor.cmd 需要管理员权限：请右键以「管理员身份运行」打开 PowerShell 或命令提示符后重试。" }

    $knownVerbs = @("status", "start", "stop", "restart", "logs", "doctor", "open", "upgrade", "rollback", "backup", "bundle", "reissue-certs", "set-server", "uninstall")
    if ($knownVerbs -notcontains $Verb) { Write-MonitorUsage; throw "未知命令：$Verb" }

    $positional = @($Rest | Where-Object { $_ -notlike "-*" })

    switch ($Verb) {
        "status" {
            Write-Host ""
            Write-Host "Meerkat Monitor $(if ($isServer) { '服务端' } else { 'Agent' })    版本 $($state.version)    目录 $($state.root)" -ForegroundColor Cyan
            if ($state.installState -ne "ok") { Write-WarnM "安装状态为「$($state.installState)」：上一次安装 / 升级没有完成，请在发布包目录重新运行 install.ps1。" }
            $rows = Get-MonitorStatus $state
            $table = ($rows | Format-Table Component, Kind, State, Pid, Started, Port, Detail -AutoSize | Out-String -Width 220).TrimEnd()
            Write-Host ""
            Write-Host $table
            foreach ($row in $rows) { if ($row.State -ne "running") { Write-WarnM "$($row.Component)：$($row.State)（$($row.Detail)）" } }
            if ($isServer) {
                Write-Host ""
                Write-Host "控制台：    $((Get-ConsoleUrls $state) -join '   ')"
                Write-Host "Agent 接入：$((@($state.serverAddresses) | Where-Object { $_ -ne 'localhost' -and $_ -ne '127.0.0.1' }) -join ' 或 '):$($state.grpcPort)    PostgreSQL：$($state.pgMode)（$($state.pgHost):$($state.pgPort)）"
                $initialPwdFile = Join-Path $state.root "config\INITIAL-ADMIN-PASSWORD.txt"
                if (Test-Path -LiteralPath $initialPwdFile) {
                    Write-WarnM "管理员初始密码：$initialPwdFile（首次登录修改密码后请删除该文件）"
                } else {
                    Write-Host "管理员密码：不落盘（安装摘要仅展示一次）。忘记时：install.ps1 -AdminPassword <新密码> 重置"
                }
                Write-Host "内部密钥：  config\secrets\env-collector.json / env-webserver.json（PG/InfluxDB/JWT/凭据加密/管理 API 令牌）"
                $serverCert = Join-Path $state.root "config\certs\server.pem"
                if (Test-Path -LiteralPath $serverCert) {
                    $certInfo = Get-CertificateInfo $serverCert
                    $color = if ($certInfo.DaysLeft -lt 30) { "Red" } else { "Gray" }
                    Write-Host "服务端证书：$($certInfo.NotAfter.ToString('yyyy-MM-dd')) 到期（剩余 $($certInfo.DaysLeft) 天）  SAN：DNS=$($certInfo.Dns -join ',') IP=$($certInfo.IPs -join ',')" -ForegroundColor $color
                    if ($certInfo.DaysLeft -lt 30) { Write-WarnM "证书即将到期：请执行 monitor.cmd reissue-certs 重新签发，并给所有 Agent 更新证书。" }
                }
            }
            else {
                Write-Host ""
                Write-Host "中心：      $($state.serverAddress):$($state.grpcPort)    agent_id：$($state.agentId)"
                if ($state.serverCertNotAfter) { Write-Host "中心证书：  $($state.serverCertNotAfter) 到期（到期后需由服务端重签并更新本机证书）" }
            }
            Write-Host ""
        }
        "start" {
            Start-MonitorStack $state $positional
            Write-Ok "启动完成"
        }
        "stop" {
            if ($positional -contains "postgresql") { Stop-MonitorStack $state $positional -IncludePostgres } else { Stop-MonitorStack $state $positional }
            Write-Ok "已停止"
        }
        "restart" {
            # 先全部停止、再按依赖顺序启动，避免出现"有依赖关系的组件新旧进程同时在跑"。
            # 只有明确写了 postgresql 才会动数据库（stop all / restart all 都不包含它）。
            $targets = @($positional)
            $includePg = ($targets -contains "postgresql")
            Stop-MonitorStack $state $targets -IncludePostgres:$includePg
            Start-MonitorStack $state $targets -IncludePostgres:$includePg
            Write-Ok "重启完成"
        }
        "logs" {
            $target = ""; if ($positional.Count -gt 0) { $target = [string]$positional[0] }
            if (-not $target) { $target = $(if ($isServer) { "collector" } else { "agent" }) }
            if (@("postgresql", "influxdb", "collector", "webserver", "console", "agent", "telegraf") -notcontains $target) { throw "未知的组件：$target" }
            $options = ConvertTo-OptionTable $Rest @("Follow")
            $tail = [int](Get-OptionValue $options "Tail" 200)
            $follow = [bool](Get-OptionValue $options "Follow" $false)
            if ($target -eq "telegraf") {
                Write-Host "Telegraf 以 Windows 服务方式运行，它的日志写入 Windows 事件日志：事件查看器 → Windows 日志 → 应用程序。"
                Write-Host "Agent 对 Telegraf 的看护情况记录在 agent 日志里：monitor.cmd logs agent"
                break
            }
            $pattern = if ($target -eq "postgresql") { "postgresql-*.log" } else { "$target-*.log" }
            $logDir = Join-Path $state.root "logs\$target"
            $latest = @(Get-ChildItem -LiteralPath $logDir -Filter $pattern -ErrorAction SilentlyContinue | Where-Object { -not $_.PSIsContainer } | Sort-Object LastWriteTime -Descending)
            if ($latest.Count -eq 0) { Write-Note "还没有日志（$logDir）" } else {
                Write-Host "（$($latest[0].FullName)，按 Ctrl+C 退出）" -ForegroundColor DarkGray
                Get-Content -LiteralPath $latest[0].FullName -Tail $tail -Wait:$follow -Encoding UTF8
            }
        }
        "doctor" { Invoke-MonitorDoctor $state }
        "open" {
            if (-not $isServer) { throw "Agent 没有 Web 控制台。" }
            Start-Process ((Get-ConsoleUrls $state)[0])
        }
        "upgrade" {
            $options = ConvertTo-OptionTable $Rest @("UpgradeThirdParty", "SkipDbBackup", "WithCerts", "Yes", "SkipVerify")
            $packagePath = [string](Get-OptionValue $options "Package")
            if (-not $packagePath) { throw "请用 -Package 指定新的发布包（zip 文件或解压后的目录）。示例：monitor.cmd upgrade -Package D:\pkg\monitor-server-1.2.0-win-x64.zip" }
            $tempDir = $null
            try {
                if (Test-Path -LiteralPath $packagePath -PathType Leaf) {
                    Write-Step "解压 $packagePath"
                    $tempDir = Expand-PackageToTemp $packagePath
                    $packagePath = $tempDir
                }
                # 把升级用到的全部参数都列出来：安装器开启了 StrictMode，访问哈希表里不存在的键会报错。
                $upgradeOptions = [ordered]@{
                    PackageDir = $packagePath
                    AdminPassword = [string](Get-OptionValue $options "AdminPassword")
                    UpgradeThirdParty = [bool](Get-OptionValue $options "UpgradeThirdParty" $false)
                    SkipDbBackup = [bool](Get-OptionValue $options "SkipDbBackup" $false)
                    WithCerts = [bool](Get-OptionValue $options "WithCerts" $false)
                    WithLocalAgent = $false
                    ServerAddress = [string](Get-OptionValue $options "ServerAddress")
                    CertsDir = [string](Get-OptionValue $options "CertsDir")
                    Yes = [bool](Get-OptionValue $options "Yes" $false)
                    SkipVerify = [bool](Get-OptionValue $options "SkipVerify" $false)
                }
                if ($isServer) { Update-Server $state $packagePath $upgradeOptions } else { Update-AgentComponents $state $packagePath $upgradeOptions }
            }
            finally {
                if ($tempDir -and (Test-Path -LiteralPath $tempDir)) { Remove-TreeRobust $tempDir }
            }
        }
        "rollback" {
            if (-not $isServer) { throw "rollback 仅服务端可用。Agent 升级失败时会自动回滚。" }
            $options = ConvertTo-OptionTable $Rest @("RestoreDatabase", "Yes")
            $backupId = [string](Get-OptionValue $options "To")
            if (-not $backupId) {
                $backups = Get-ServerUpgradeBackups (Join-Path $state.root "backup")
                Write-Host ""
                Write-Host "可用的升级备份（新 -> 旧）。不带 -To 时回滚到最近一次升级之前：" -ForegroundColor Cyan
                foreach ($backup in $backups) { Write-Host ("  {0}   升级前 {1}  ->  升级后 {2}" -f $backup.Id, $backup.FromVersion, $backup.ToVersion) }
                Write-Host ""
            }
            Invoke-ServerRollback $state $backupId -RestoreDatabase:([bool](Get-OptionValue $options "RestoreDatabase" $false)) -Yes:([bool](Get-OptionValue $options "Yes" $false))
        }
        "backup" {
            if (-not $isServer) { throw "backup 仅服务端可用（Agent 没有需要备份的数据库）。" }
            $options = ConvertTo-OptionTable $Rest @()
            Invoke-ServerBackup $state ([string](Get-OptionValue $options "OutputDir"))
        }
        "bundle" {
            if (-not $isServer) { throw "bundle 仅服务端可用。" }
            $options = ConvertTo-OptionTable $Rest @()
            $os = ([string](Get-OptionValue $options "OS" "all")).ToLowerInvariant()
            $paths = Get-ServerPaths $state.root
            switch ($os) {
                "linux" {
                    $out = New-AgentBundleLinux $state $paths
                    Write-Host "把 $out 拷到被监控的 Linux 机器，tar xzf 解压后 sudo bash install.sh 即可。" -ForegroundColor Cyan
                }
                "windows" {
                    $out = New-AgentBundle $state $paths
                    Write-Host "把 $out 拷到被监控机器，解压后以管理员身份运行 install.ps1 即可。" -ForegroundColor Cyan
                }
                "all" {
                    $bundles = New-AgentBundlesAll $state $paths
                    Write-Host "" -ForegroundColor Cyan
                    Write-Host "Linux  机器：拷过去 tar xzf 解压后 sudo bash install.sh" -ForegroundColor Cyan
                    Write-Host "Windows 机器：拷过去解压后以管理员身份运行 install.ps1" -ForegroundColor Cyan
                }
                default { throw "-OS 只能是 all / windows / linux" }
            }
        }
        "reissue-certs" {
            if (-not $isServer) { throw "reissue-certs 仅服务端可用。" }
            $options = ConvertTo-OptionTable $Rest @("Yes")
            Invoke-CertReissue $state ([string](Get-OptionValue $options "Address")) -Yes:([bool](Get-OptionValue $options "Yes" $false))
        }
        "set-server" {
            if ($isServer) { throw "set-server 用于 Agent。" }
            $address = ""; if ($positional.Count -gt 0) { $address = [string]$positional[0] }
            if (-not $address) { throw "用法：monitor.cmd set-server <中心地址>    例如：monitor.cmd set-server 192.168.1.100" }
            Set-AgentServerAddress $state $address
            # 新地址不在中心证书的 SAN 里时 Agent 重启后照样连不上，这里提前告警（不阻止修改，方便先改后重签）。
            Assert-ServerAddressInCert $state
            # Telegraf 只跟本机 Agent 通信，不需要重启；它会把这段时间的指标先缓存在内存里。
            $null = Stop-MonitorComponent $state "agent" 30
            Start-AgentComponents $state
            Write-Ok "中心地址已改为 ${address}:$($state.grpcPort)"
        }
        "uninstall" {
            $options = ConvertTo-OptionTable $Rest @("Purge", "Yes")
            $uninstallOptions = [ordered]@{ Purge = [bool](Get-OptionValue $options "Purge" $false); Yes = [bool](Get-OptionValue $options "Yes" $false) }
            if ($isServer) { Remove-Server $state $uninstallOptions }
            else {
                $message = @"
将卸载 Meerkat Monitor Agent：$($state.root)
  会移除   计划任务、Telegraf 服务、app 目录、管理脚本
  会保留   config\（配置与证书）  data\（待补传的积压数据）  logs\
$(if ($uninstallOptions.Purge) { "  -Purge   同时删除整个安装目录（包括配置与数据，不可恢复）！" } else { "  如需连同配置与数据一并删除，请加 -Purge。" })
"@
                if (-not (Read-Confirmed $message -Yes:([bool]$uninstallOptions.Yes))) { throw "已取消。" }
                if ($uninstallOptions.Purge -and -not $uninstallOptions.Yes) {
                    $answer = Read-Host "再次确认：输入 yes 删除 $($state.root) 下的全部配置与数据"
                    if ($answer -notmatch '^yes$') { throw "已取消。" }
                }
                Remove-AgentComponents $state (Get-AgentPaths $state.root)
                Remove-TaskFolderIfEmpty $state.namePrefix
                if ($uninstallOptions.Purge) {
                    # 清空目录但保留入口脚本（外层 cmd 还在读），入口脚本由后台进程延迟删除。
                    Remove-TreeExceptMonitorEntry $state.root
                    Remove-MonitorEntryScripts $state.root
                }
                else {
                    # 留着 installed.json 并标记为 uninstalled：之后在保留的配置上重新运行 install.ps1 时走"续装"流程。
                    $state.installState = "uninstalled"
                    Save-InstalledState $state
                    Remove-TreeRobust (Join-Path $state.root "app")
                    Remove-MonitorEntryScripts $state.root
                }
                Write-Ok "Agent 已卸载"
            }
        }
    }
    exit 0
}
catch {
    Write-Host ""
    Write-Bad $_.Exception.Message
    if ($Rest -contains "-Debug") { Write-Host ($_.ScriptStackTrace -join "`n") -ForegroundColor DarkGray }
    exit 1
}
