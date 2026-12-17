#requires -Version 5.1
<#
.SYNOPSIS
    Meerkat Monitor 体检（monitor.cmd doctor）。

.DESCRIPTION
    依赖 common.ps1、stack.ps1（必须先加载）；服务端还会用到 setup-server.ps1。

    逐项检查并用 [ OK ] / [WARN] / [FAIL] 标出结果，每个有问题的条目后面跟一条「处理」提示：

      服务端：运行环境 → 组件 → 网络暴露面 → PostgreSQL → InfluxDB → 控制台与 API → 证书与密钥 → Agent 上报情况
      Agent：  运行环境 → 组件 → 与中心的连接 → 本机采集链路 → 证书

    存在 [FAIL] 项时最后抛出错误，monitor.cmd 以非零码退出，方便接入定时巡检。

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>

function Invoke-MonitorDoctor {
    param($State)
    $script:MonDoctorErrors = 0
    $script:MonDoctorWarnings = 0
    $script:MonDoctorSection = 0
    $isServer = ([string]$State.role -eq "server")
    $root = [string]$State.root

    function Get-MonCheckLevel {
        param([bool]$BadCondition, [bool]$WarnCondition)
        if ($BadCondition) { return "Bad" }
        if ($WarnCondition) { return "Warn" }
        return "OK"
    }
    function Write-Check {
        param([string]$Label, [ValidateSet("OK", "Warn", "Bad")][string]$Level = "OK", [string]$Detail = "", [string]$Hint = "")
        $tag = "[ OK ]"; $color = "Green"
        if ($Level -eq "Warn") { $tag = "[WARN]"; $color = "Yellow"; $script:MonDoctorWarnings++ }
        if ($Level -eq "Bad") { $tag = "[FAIL]"; $color = "Red"; $script:MonDoctorErrors++ }
        Write-Host ("  {0} {1}" -f $tag, $Label) -ForegroundColor $color
        if ($Detail) { Write-Host "         $Detail" -ForegroundColor Gray }
        if ($Hint -and $Level -ne "OK") { Write-Host "         处理：$Hint" -ForegroundColor Gray }
    }
    function Write-Section {
        param([string]$Title)
        $script:MonDoctorSection++
        $title = "$($script:MonDoctorSection). $Title"
        Write-Host ""
        Write-Host ("-- {0} {1}" -f $title, ("-" * [Math]::Max(4, 66 - $title.Length))) -ForegroundColor Cyan
    }
    function Write-Info { param([string]$Text) Write-Host "         $Text" -ForegroundColor Gray }
    function Get-MonDirSize {
        param([string]$Path)
        if (-not (Test-Path -LiteralPath $Path)) { return $null }
        $items = @(Get-ChildItem -LiteralPath $Path -Recurse -File -Force -ErrorAction SilentlyContinue)
        # 空目录时 Measure-Object 的结果里没有 Sum 属性，先判空。
        if ($items.Count -eq 0) { return 0 }
        return ($items | Measure-Object -Property Length -Sum).Sum
    }
    function Format-MonSize {
        param($Bytes)
        if ($null -eq $Bytes) { return "-" }
        if ($Bytes -ge 1GB) { return ("{0:N1} GB" -f ($Bytes / 1GB)) }
        if ($Bytes -ge 1MB) { return ("{0:N0} MB" -f ($Bytes / 1MB)) }
        return ("{0:N0} KB" -f ($Bytes / 1KB))
    }
    # Get-MonLogIssues 读一个受管组件最新日志的末尾若干行，统计其中的 error / panic。
    function Get-MonLogIssues {
        param([string]$Component, [int]$Tail = 300)
        $logDir = Join-Path (Join-Path $root "logs") $Component
        $latest = @(Get-ChildItem -LiteralPath $logDir -Filter "$Component-*.log" -File -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending)
        if ($latest.Count -eq 0) { return $null }
        try { $lines = @(Get-Content -LiteralPath $latest[0].FullName -Tail $Tail -Encoding UTF8 -ErrorAction Stop) } catch { return $null }
        $panics = @($lines | Where-Object { $_ -match 'panic:|fatal error:' }).Count
        $errors = @($lines | Where-Object { $_ -match '"level"\s*:\s*"error"|\blevel=error\b|\bERROR\b|\[error\]|\bE!\b' }).Count
        return @{ Panics = $panics; Errors = $errors; Lines = $lines.Count; File = $latest[0].Name }
    }

    Write-Host ""
    Write-Host "================ Meerkat Monitor 体检 ================" -ForegroundColor Cyan
    Write-Host "角色：$(if ($isServer) { '服务端' } else { 'Agent' })    版本：$($State.version)    目录：$root"

    # ---------------------------------------------------------------- 1. 运行环境
    Write-Section "运行环境"
    $stateOk = ([string]$State.installState -eq "ok")
    $stateDetail = ""; if (-not $stateOk) { $stateDetail = "config\installed.json 里的状态是「$($State.installState)」" }
    Write-Check "安装状态完整" (Get-MonCheckLevel (-not $stateOk) $false) -Detail $stateDetail `
        -Hint "上一次安装 / 升级没有正常收尾：到发布包目录重新运行 install.ps1 接着完成。"
    try {
        $driveRoot = [System.IO.Path]::GetPathRoot($root)
        $drive = New-Object System.IO.DriveInfo $driveRoot
        $freeGb = $drive.AvailableFreeSpace / 1GB; $totalGb = $drive.TotalSize / 1GB
        $driveDetail = ("{0}  剩余 {1:N1} GB / 共 {2:N1} GB" -f $driveRoot, $freeGb, $totalGb)
        Write-Check "磁盘空间" (Get-MonCheckLevel ($freeGb -lt 5) ($freeGb -lt 20)) -Detail $driveDetail `
            -Hint "先清理 backup\ 下的旧备份；时序数据可在重新执行 install.ps1 时用 -InfluxRetentionDays 设保留天数。"
    }
    catch { Write-Check "磁盘空间" "Warn" -Detail $_.Exception.Message }
    foreach ($name in @("logs", "data", "backup")) {
        $dir = Join-Path $root $name
        if (Test-Path -LiteralPath $dir) { Write-Info ("目录占用  {0,-7} {1}" -f "$name\", (Format-MonSize (Get-MonDirSize $dir))) }
    }
    $os = Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue
    if ($os) {
        $up = (Get-Date) - $os.LastBootUpTime
        Write-Info ("系统      {0}，已开机 {1} 天 {2} 小时" -f $os.Caption, [int][Math]::Floor($up.TotalDays), $up.Hours)
    }

    # ---------------------------------------------------------------- 2. 组件
    Write-Section "组件"
    $rows = Get-MonitorStatus $State
    Write-Host (($rows | Format-Table Component, Kind, State, Pid, Started, Port -AutoSize | Out-String -Width 160).TrimEnd())
    foreach ($row in $rows) {
        $name = [string]$row.Component
        $logHint = "monitor.cmd logs $name"
        if ($row.Kind -eq "task") {
            $task = Get-MonitorTask (Get-MonitorTaskName $name) $State.namePrefix
            if (-not $task) {
                Write-Check "$name 的计划任务已登记" "Bad" -Hint "重新运行 install.ps1（会按升级流程重建计划任务，数据不受影响）。"
            }
            elseif ($task.Settings.Enabled -eq $false) {
                Write-Check "$name 的计划任务已启用" "Bad" -Hint "Enable-ScheduledTask -TaskPath '\$($State.namePrefix)Meerkat Monitor\' -TaskName $(Get-MonitorTaskName $name)"
            }
            $issues = Get-MonLogIssues $name
            if ($issues) {
                $label = "$name 最近 $($issues.Lines) 行日志（$($issues.File)）没有 panic"
                Write-Check $label (Get-MonCheckLevel ($issues.Panics -gt 0) ($issues.Errors -ge 50)) `
                    -Detail "error $($issues.Errors) 行，panic $($issues.Panics) 行" -Hint $logHint
            }
        }
        else {
            $serviceName = Get-MonitorServiceName $State $name
            $service = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
            if (-not $service) { Write-Check "Windows 服务 $serviceName 已注册" "Bad" -Hint "重新运行 install.ps1 即可重新注册。" }
            elseif ($service.StartType -ne "Automatic") {
                Write-Check "$name 服务 $(if ($service.Status -eq 'Running') { '在运行' } else { '已停止' })，启动类型为自动" "Warn" -Detail "当前启动类型：$($service.StartType)，重启电脑后不会自行启动。" `
                    -Hint "Set-Service -Name '$serviceName' -StartupType Automatic"
            }
        }
        if ($row.State -eq "stopped") { Write-Check "$name 在运行" "Bad" -Detail ([string]$row.Detail) -Hint "monitor.cmd start $name；仍起不来时看 $logHint" }
        elseif ($row.State -eq "degraded") { Write-Check "$name 健康检查通过" "Warn" -Detail "进程在，但健康检查未通过：$($row.Detail)" -Hint $logHint }
    }

    # ---------------------------------------------------------------- 3. 网络
    if ($isServer) {
        Write-Section "网络暴露面"
        $loopbackOnly = [ordered]@{ "InfluxDB" = [int]$State.influxPort; "Web API" = [int]$State.webPort; "管理 API" = [int]$State.adminApiPort }
        if ([string]$State.pgMode -eq "bundled") { $loopbackOnly["PostgreSQL"] = [int]$State.pgPort }
        foreach ($name in $loopbackOnly.Keys) {
            $port = $loopbackOnly[$name]
            $exposed = @(Get-ListeningTcp | Where-Object { $_.Port -eq $port -and $_.Local -notlike "127.0.0.1*" -and $_.Local -notlike "[[]::1]*" })
            $detail = ""; if ($exposed.Count -gt 0) { $detail = "监听地址：$(($exposed | ForEach-Object { $_.Local }) -join ', ')" }
            Write-Check "$name（:$port）只对本机开放" (Get-MonCheckLevel ($exposed.Count -gt 0) $false) -Detail $detail `
                -Hint "这个端口承载带凭据的内部接口，只能监听回环地址。检查 config 下对应配置的监听地址是否被改动，然后 monitor.cmd restart。"
        }
        $publicPorts = [ordered]@{ "Agent 接入 gRPC" = [int]$State.grpcPort; "控制台" = [int]$State.consolePort }
        foreach ($name in $publicPorts.Keys) {
            $port = $publicPorts[$name]
            $listeners = @(Get-ListeningTcp | Where-Object { $_.Port -eq $port })
            $wildcard = @($listeners | Where-Object { $_.Local -like "0.0.0.0*" -or $_.Local -like "[[]::*" })
            $detail = ""; if ($listeners.Count -gt 0) { $detail = "监听地址：$(($listeners | ForEach-Object { $_.Local }) -join ', ')" }
            Write-Check "$name（:$port）对外监听" (Get-MonCheckLevel ($listeners.Count -eq 0) ($listeners.Count -gt 0 -and $wildcard.Count -eq 0)) -Detail $detail
        }
        if ($State.firewall) {
            if (Get-Command Get-NetFirewallRule -ErrorAction SilentlyContinue) {
                $rules = Get-MonitorFirewallRuleNames $State
                foreach ($key in $rules.Keys) {
                    $port = if ($key -eq "Console") { [int]$State.consolePort } else { [int]$State.grpcPort }
                    $rule = Get-NetFirewallRule -DisplayName $rules[$key] -ErrorAction SilentlyContinue
                    Write-Check "防火墙放行 TCP $port" (Get-MonCheckLevel (-not $rule) $false) `
                        -Hint "以管理员身份重新运行 install.ps1 会补建规则；也可以手动新建入站规则放行 TCP $port。"
                }
            }
            else {
                Write-Check "防火墙" "Warn" -Detail "本机没有 NetSecurity 模块，无法确认防火墙规则。" -Hint "请手动确认已放行 TCP $($State.consolePort) 与 TCP $($State.grpcPort)。"
            }
        }
        else { Write-Info "防火墙    安装时选择了 -NoFirewall，未检查（请自行确认 TCP $($State.consolePort) / $($State.grpcPort) 的放行情况）" }
    }
    else {
        Write-Section "与中心的连接"
        $serverAddress = [string]$State.serverAddress
        $reachable = Test-TcpConnect $serverAddress ([int]$State.grpcPort) 4000
        Write-Check "TCP ${serverAddress}:$($State.grpcPort) 可达" (Get-MonCheckLevel (-not $reachable) $false) `
            -Hint "依次确认：服务端已启动（服务端执行 monitor.cmd status）；中间防火墙 / 安全组放行 TCP $($State.grpcPort)；中心地址是否正确（monitor.cmd set-server <地址>）。"
        $remote = $null
        if ($reachable) { $remote = Get-RemoteCertificateInfo -HostName $serverAddress -Port ([int]$State.grpcPort) }
        if ($remote) {
            $wanted = $serverAddress.ToLowerInvariant()
            $matched = ($remote.Dns -contains $wanted) -or ($remote.IPs -contains $wanted)
            Write-Check "中心证书包含本机使用的地址「$serverAddress」" (Get-MonCheckLevel (-not $matched) $false) `
                -Detail "中心证书 SAN：DNS=$($remote.Dns -join ',') IP=$($remote.IPs -join ',')" `
                -Hint "在服务端执行 monitor.cmd reissue-certs -Address $serverAddress，再给本机更新证书。"
            Write-Check "中心证书有效期" (Get-MonCheckLevel ($remote.DaysLeft -lt 0) ($remote.DaysLeft -lt 30)) `
                -Detail "中心证书 $($remote.NotAfter.ToString('yyyy-MM-dd')) 到期（剩余 $($remote.DaysLeft) 天）" `
                -Hint "到期前由服务端执行 monitor.cmd reissue-certs 重新签发，并用新的 Agent 包给所有 Agent 更新证书。"
        }
        else { Write-Check "读取中心证书" "Warn" -Detail "连上了端口但 TLS 握手没有返回证书。" -Hint "确认 $($State.grpcPort) 上运行的是服务端 Collector，而不是别的程序。" }
    }

    # ---------------------------------------------------------------- 服务端：数据层与站点
    if ($isServer) {
        $paths = Get-ServerPaths $root
        $files = Get-ServerSecretFiles $paths
        Write-Section "PostgreSQL（$($State.pgMode)，$($State.pgHost):$($State.pgPort)）"
        $version = Invoke-PgSql $State $paths "SELECT version();" -AllowFailure
        if ($version.ExitCode -ne 0) {
            $lastLine = (($version.Output.TrimEnd() -split "`r?`n") | Select-Object -Last 1)
            Write-Check "用应用账号 $($State.pgUser) 连接数据库" "Bad" -Detail $lastLine `
                -Hint "数据库没启动时：monitor.cmd start postgresql（内置模式）；复用外部实例时请确认该实例在运行、账号密码未变。"
        }
        else {
            $agentsTable = $false
            Write-Check "用应用账号 $($State.pgUser) 连接数据库" -Detail (($version.Output.Trim() -split "`r?`n")[0])
            $size = ((Invoke-PgSql $State $paths "SELECT pg_size_pretty(pg_database_size(current_database()));" -AllowFailure).Output).Trim()
            $conns = ((Invoke-PgSql $State $paths "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database();" -AllowFailure).Output).Trim()
            $tables = ((Invoke-PgSql $State $paths "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public';" -AllowFailure).Output).Trim()
            Write-Info "业务库 $($State.pgDatabase)：大小 $size，当前连接 $conns 个，业务表 $tables 张"
            $agentsTable = (((Invoke-PgSql $State $paths "SELECT to_regclass('public.agents') IS NOT NULL;" -AllowFailure).Output).Trim() -match "t")
            $userTable = (((Invoke-PgSql $State $paths "SELECT to_regclass('public.sa_system_user') IS NOT NULL;" -AllowFailure).Output).Trim() -match "t")
            Write-Check "Collector 的元数据表（agents）已建好" (Get-MonCheckLevel (-not $agentsTable) $false) -Hint "表由 Collector 首次启动时自动创建：monitor.cmd logs collector"
            Write-Check "控制台的业务表（sa_system_user 等）已建好" (Get-MonCheckLevel (-not $userTable) $false) -Hint "表由 webserver 首次启动时自动迁移：monitor.cmd logs webserver"
            if ($agentsTable) {
                Write-Section "Agent 上报情况"
                $sql = "SELECT hostname || '|' || online_state || '|' || telegraf_state || '|' || agent_version || '|' || COALESCE(to_char(last_heartbeat_at, 'MM-DD HH24:MI:SS'), '-') || '|' || COALESCE(to_char(last_metric_at, 'MM-DD HH24:MI:SS'), '-') FROM agents ORDER BY online_state DESC, hostname;"
                $result = Invoke-PgSql $State $paths $sql -AllowFailure
                $agentRows = New-Object System.Collections.Generic.List[object]
                $offline = 0
                foreach ($line in ($result.Output.TrimEnd() -split "`r?`n")) {
                    $parts = $line.Trim() -split '\|'
                    if ($parts.Count -lt 6) { continue }
                    if ($parts[1] -ne "online") { $offline++ }
                    $agentRows.Add([pscustomobject]@{ Hostname = $parts[0]; Online = $parts[1]; Telegraf = $parts[2]; Version = $parts[3]; LastHeartbeat = $parts[4]; LastMetric = $parts[5] })
                }
                if ($agentRows.Count -eq 0) { Write-Info "还没有任何 Agent 接入。在被监控机器上安装 Agent（安装包用 monitor.cmd bundle 生成）。" }
                else { Write-Host (($agentRows | Format-Table -AutoSize | Out-String -Width 160).TrimEnd()) }
                $offlineDetail = ""; if ($offline -gt 0) { $offlineDetail = "$offline / $($agentRows.Count) 台离线" }
                Write-Check "所有 Agent 在线" (Get-MonCheckLevel $false ($offline -gt 0)) -Detail $offlineDetail `
                    -Hint "到离线的 Agent 机器上执行 monitor.cmd doctor 看具体原因（多半是到中心的网络不通，或证书不匹配）。"
            }

            Write-Section "InfluxDB（127.0.0.1:$($State.influxPort)）"
            $health = Invoke-HttpProbe "http://127.0.0.1:$($State.influxPort)/health" -TimeoutSec 5
            if ($health.StatusCode -eq 200) {
                $info = $health.Content | ConvertFrom-Json
                Write-Check "InfluxDB 就绪" -Detail "版本 $($info.version)"
            }
            else { Write-Check "InfluxDB 就绪" "Bad" -Detail ([string]$health.Error) -Hint "monitor.cmd logs influxdb" }
            $secrets = Read-SecretTable $files.Admin
            $token = [string](Get-MapValue (Get-MapValue $secrets "influx") "operatorToken")
            if (-not $token) { Write-Check "InfluxDB 管理员 Token" "Bad" -Hint "config\secrets\admin.json 里缺少 influx.operatorToken：从 backup\ 下最近一次备份的 config\secrets 恢复。" }
            else {
                $orgQuery = [uri]::EscapeDataString([string]$State.influxOrg)
                $bucketResponse = Invoke-HttpProbe "http://127.0.0.1:$($State.influxPort)/api/v2/buckets?org=$orgQuery" -Headers @{ Authorization = "Token $token" } -TimeoutSec 8
                $bucket = $null
                if ($bucketResponse.StatusCode -eq 200) {
                    $bucket = @(($bucketResponse.Content | ConvertFrom-Json).buckets | Where-Object { $_.name -eq $State.influxBucket }) | Select-Object -First 1
                }
                if ($bucket) {
                    $seconds = 0
                    if ($bucket.retentionRules) { $seconds = [long](@($bucket.retentionRules)[0].everySeconds) }
                    $retention = "永久保留"; if ($seconds -gt 0) { $retention = "$([Math]::Round($seconds / 86400, 1)) 天" }
                    Write-Check "业务 bucket「$($State.influxBucket)」存在" -Detail "保留策略：$retention"
                }
                else {
                    $detail = "bucket 不存在"; if ($bucketResponse.StatusCode -ne 200) { $detail = [string]$bucketResponse.Error }
                    Write-Check "业务 bucket「$($State.influxBucket)」存在" "Bad" -Detail $detail -Hint "bucket 被删除后需要重新执行 install.ps1 重建，并重新签发业务 Token。"
                }
            }
            Write-Info ("时序数据占用 {0}（data\influxdb）" -f (Format-MonSize (Get-MonDirSize (Join-Path $paths.Data "influxdb"))))

            Write-Section "控制台与 API"
            $console = Invoke-HttpProbe "http://127.0.0.1:$($State.consolePort)/" -TimeoutSec 6
            $consoleOk = ($console.StatusCode -eq 200 -and $console.Content -match "<html")
            $consoleDetail = ""; if (-not $consoleOk) { $consoleDetail = "HTTP $($console.StatusCode) $($console.Error)" }
            Write-Check "控制台页面（:$($State.consolePort)）可以打开" (Get-MonCheckLevel (-not $consoleOk) $false) -Detail $consoleDetail -Hint "monitor.cmd logs console"
            $proxied = Invoke-HttpProbe "http://127.0.0.1:$($State.consolePort)/prod-api/healthz" -TimeoutSec 6
            $proxiedOk = ($proxied.StatusCode -eq 200 -and $proxied.Content -match '"code"\s*:\s*"00000"')
            $proxiedDetail = ""; if (-not $proxiedOk) { $proxiedDetail = "HTTP $($proxied.StatusCode) $($proxied.Error)" }
            Write-Check "经控制台访问后端 API（/prod-api/healthz）" (Get-MonCheckLevel (-not $proxiedOk) $false) -Detail $proxiedDetail -Hint "确认 webserver 在运行：monitor.cmd status webserver"
            $external = @($State.serverAddresses | Where-Object { $_ -ne "localhost" -and $_ -ne "127.0.0.1" })
            if ($external.Count -gt 0) {
                $probeHost = [string]$external[0]
                $externalResult = Invoke-HttpProbe "http://${probeHost}:$($State.consolePort)/console-healthz" -TimeoutSec 4
                $externalDetail = ""; if ($externalResult.StatusCode -ne 200) { $externalDetail = [string]$externalResult.Error }
                Write-Check "用对外地址 ${probeHost}:$($State.consolePort) 访问控制台" (Get-MonCheckLevel $false ($externalResult.StatusCode -ne 200)) -Detail $externalDetail `
                    -Hint "本机都不通时多半是控制台没有监听在这个地址上，或本机防火墙拦截；其它机器连不上时再查中间的防火墙 / 安全组。"
            }
        }
    }
    else {
        # ---------------------------------------------------------------- Agent：本机采集链路
        Write-Section "本机采集链路"
        $agent = Invoke-HttpProbe "http://127.0.0.1:$($State.healthPort)/healthz" -TimeoutSec 5
        if ($agent.StatusCode -ne 200) { Write-Check "Agent 健康接口" "Bad" -Detail ([string]$agent.Error) -Hint "monitor.cmd start agent" }
        else {
            $health = $agent.Content | ConvertFrom-Json
            $up = [TimeSpan]::FromSeconds([double]$health.uptime_seconds)
            Write-Check "Agent 运行中" -Detail ("已运行 {0} 天 {1} 小时 {2} 分，内存 {3:N0} MB" -f [int][Math]::Floor($up.TotalDays), $up.Hours, $up.Minutes, ([double]$health.memory_bytes / 1MB))
            $tg = $health.telegraf
            $tgDetail = [string]$tg.LastError
            Write-Check "Agent 已发现 Telegraf 在采集" (Get-MonCheckLevel (-not [bool]$tg.Running) $false) -Detail $tgDetail `
                -Hint "monitor.cmd start telegraf；Telegraf 自己的报错在「事件查看器 → Windows 日志 → 应用程序」里。"
            if ([double]$tg.RestartCount -gt 0) { Write-Info "Agent 本次运行期间自动拉起过 Telegraf $($tg.RestartCount) 次" }
            $lastMetric = [datetime]$tg.LastMetricAt
            if ($lastMetric.Kind -eq "Utc") { $lastMetric = $lastMetric.ToLocalTime() }
            $metricStale = ($lastMetric.Year -lt 2000) -or ($lastMetric -lt (Get-Date).AddMinutes(-2))
            $metricDetail = "从未收到"; if ($lastMetric.Year -ge 2000) { $metricDetail = "最近一批指标：$($lastMetric.ToString('HH:mm:ss'))" }
            Write-Check "Telegraf 在持续上报指标" (Get-MonCheckLevel $false $metricStale) -Detail $metricDetail -Hint "Telegraf 每 10 秒采集一批；长时间没有新指标说明它卡住了：monitor.cmd restart telegraf"
            $queue = $health.queue
            $usage = [double]$queue.Usage
            Write-Check "积压队列" (Get-MonCheckLevel $false ($usage -ge 0.8)) `
                -Detail ("占用 {0:N1} MB / {1:N0} MB（{2}%），累计丢弃 {3} 批" -f ([double]$queue.Bytes / 1MB), ([double]$queue.Capacity / 1MB), [Math]::Round($usage * 100, 1), $queue.Dropped) `
                -Hint "队列持续增长说明指标发不到中心：看上一节的连接与证书检查。"
        }
    }

    # ---------------------------------------------------------------- 证书与密钥
    Write-Section "证书与密钥"
    $certs = Join-Path $root "config\certs"
    $certNames = @("ca.pem", "client.pem"); if ($isServer) { $certNames = @("ca.pem", "server.pem", "client.pem") }
    foreach ($name in $certNames) {
        $certPath = Join-Path $certs $name
        if (-not (Test-Path -LiteralPath $certPath)) {
            Write-Check "证书 $name 存在" "Bad" -Hint $(if ($isServer) { "重新运行 install.ps1 可以补签缺失的证书。" } else { "用服务端重新生成的 Agent 包执行 monitor.cmd upgrade -Package <包.zip> -WithCerts。" })
            continue
        }
        $info = Get-CertificateInfo $certPath
        Write-Check ("证书 {0}（到期 {1}，剩余 {2} 天）" -f $name, $info.NotAfter.ToString('yyyy-MM-dd'), $info.DaysLeft) `
            (Get-MonCheckLevel ($info.DaysLeft -lt 0) ($info.DaysLeft -lt 30)) `
            -Hint "在服务端执行 monitor.cmd reissue-certs 重新签发，再用新的 Agent 包给所有 Agent 更新证书（-WithCerts）。"
    }
    if ($isServer) {
        $paths = Get-ServerPaths $root
        $files = Get-ServerSecretFiles $paths
        foreach ($name in $files.Keys) {
            Write-Check "密钥文件 $(Split-Path -Leaf $files[$name]) 存在" (Get-MonCheckLevel (-not (Test-Path -LiteralPath $files[$name])) $false) `
                -Hint "从 backup\ 下最近一次备份的 config\secrets 里恢复；没有任何备份时只能重新安装。"
        }
        if (Test-Path -LiteralPath $files.WebserverEnv) {
            $webEnv = Read-SecretTable $files.WebserverEnv
            Write-Check "控制台登录签名密钥（WEBSERVER_JWT_SECRET）已配置" (Get-MonCheckLevel (-not $webEnv["WEBSERVER_JWT_SECRET"]) $false) -Hint "重新运行 install.ps1 会重新生成（所有已登录会话随之失效）。"
            if ($webEnv["WEBSERVER_ADMIN_PASSWORD"]) {
                Write-Check "初始密码注入项已从密钥文件移除" "Bad" -Detail "env-webserver.json 里仍有 WEBSERVER_ADMIN_PASSWORD：每次重启都会把 admin 的密码重置成这个值。" `
                    -Hint "用记事本（管理员）打开该文件删掉这一行，然后 monitor.cmd restart webserver。"
            }
        }
        if (Test-Path -LiteralPath (Join-Path $paths.Config "INITIAL-ADMIN-PASSWORD.txt")) {
            Write-Info "提示      config\INITIAL-ADMIN-PASSWORD.txt 仍在。首次登录并改完密码后请删除它。"
        }
    }
    foreach ($configDir in @((Join-Path $root "config\server"), (Join-Path $root "config\agent"))) {
        $pending = @(Get-ChildItem -LiteralPath $configDir -Filter "*.new" -File -ErrorAction SilentlyContinue)
        if ($pending.Count -gt 0) {
            Write-Check "配置文件没有待合并的新模板" "Warn" -Detail "存在：$(($pending | ForEach-Object { $_.Name }) -join ', ')" `
                -Hint "这些配置被手工改过，升级时没有覆盖。请对照 .new 文件把新增的配置项合并进去，再删除 .new 文件。"
        }
    }

    # ---------------------------------------------------------------- 汇总
    Write-Host ""
    if ($script:MonDoctorErrors -eq 0 -and $script:MonDoctorWarnings -eq 0) { Write-Ok "体检通过：没有发现问题。" }
    elseif ($script:MonDoctorErrors -eq 0) { Write-WarnM "体检完成：有 $script:MonDoctorWarnings 项需要留意（上面标 [WARN] 的条目），没有异常。" }
    else { Write-Bad "体检完成：发现 $script:MonDoctorErrors 项异常、$script:MonDoctorWarnings 项警告。请按每条的「处理」提示逐一排查。" }
    if ($script:MonDoctorErrors -gt 0) { throw "体检发现 $script:MonDoctorErrors 项异常（详见上方标 [FAIL] 的条目）。" }
}
