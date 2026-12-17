#requires -Version 5.1
<#
.SYNOPSIS
    服务端一键安装 / 升级 / 回滚 / 卸载 / 生成 Agent 分发包。

.DESCRIPTION
    依赖 common.ps1、package.ps1、stack.ps1、setup-agent.ps1（必须先加载）。

    服务端目录约定（默认 C:\monitor）：
      monitor.cmd / monitor.ps1        管理入口
      app\                             程序文件（升级时整体替换）
        bin\{collector,webserver,certgen}.exe   influxdb\influxd.exe   nginx\
        postgresql\{bin,lib,share}              agent\{monitor-agent,telegraf}.exe   console\（前端）
        lib\                                   公共函数、守护脚本、模板、文档
      config\                          配置（升级永不覆盖手工修改过的文件）
        installed.json  rendered.json  secrets\  certs\  server\{collector.yaml,webserver.yaml,nginx.conf}
        agent\{agent.yaml,telegraf.conf}（装了本机 Agent 时）
      data\                            数据：postgresql\  influxdb\  webserver\  nginx\  agent\  tasks\
      logs\                            日志：按组件分目录；supervisor 的滚动日志在 logs\<组件>\
      backup\                          升级前的自动备份（程序 + 配置 + 数据库导出）
      bundle\                          生成的 Agent 分发包

    组件与托管方式：
      postgresql  原生服务（仅"内置 PostgreSQL"模式）
      influxdb / collector / webserver / console / agent   计划任务 + supervise.ps1
      telegraf    原生服务（装了本机 Agent 时）

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>

function Get-ServerPaths {
    param([Parameter(Mandatory = $true)][string]$Root)
    $agent = Get-AgentPaths $Root
    return [ordered]@{
        Root = $Root
        App = "$Root\app"; Lib = "$Root\app\lib"
        Config = "$Root\config"; ServerConfig = "$Root\config\server"; AgentConfig = $agent.AgentConfig
        Certs = "$Root\config\certs"; Secrets = "$Root\config\secrets"; Tasks = "$Root\config\tasks"
        Data = "$Root\data"; Logs = "$Root\logs"; Backup = "$Root\backup"; Bundle = "$Root\bundle"
        TaskState = "$Root\data\tasks"
        Bin = "$Root\app\bin"; Collector = "$Root\app\bin\collector.exe"; Webserver = "$Root\app\bin\webserver.exe"
        Certgen = "$Root\app\bin\certgen.exe"
        Influxd = "$Root\app\influxdb\influxd.exe"; NginxHome = "$Root\app\nginx"; Nginx = "$Root\app\nginx\nginx.exe"
        PgBin = "$Root\app\postgresql\bin"; PgData = "$Root\data\postgresql"
        AgentExe = $agent.AgentExe; TelegrafExe = $agent.TelegrafExe; Supervisor = $agent.Supervisor
        ConsoleRoot = "$Root\app\console"; NginxData = "$Root\data\nginx"; WebData = "$Root\data\webserver"
    }
}

function Get-ServerSecretFiles {
    param($Paths)
    return [ordered]@{
        Admin = "$($Paths.Secrets)\admin.json"
        CollectorEnv = "$($Paths.Secrets)\env-collector.json"
        WebserverEnv = "$($Paths.Secrets)\env-webserver.json"
    }
}

function Read-SecretTable {
    param([string]$Path)
    $table = ConvertTo-MonitorHashtable (Read-JsonObject $Path)
    if ($null -eq $table) { $table = [ordered]@{} }
    return $table
}

function Save-SecretTable {
    param([string]$Path, $Table)
    Save-JsonObject $Path $Table
}

# Get-EnsureSecret 读出密钥；不存在时生成一个新的随机值并写回哈希表（调用方负责保存）。
function Get-EnsureSecret {
    param($Table, [string]$Key, [int]$Length = 32)
    if (-not $Table[$Key]) { $Table[$Key] = New-RandomToken $Length }
    return [string]$Table[$Key]
}

# ------------------------------------------------------------------ PostgreSQL
# Get-PgToolCandidates 列出可能装有 PostgreSQL 客户端工具的 bin 目录：发布包自带的优先，
# 其次是本机其它 PostgreSQL 安装（复用现有实例时发布包里可能没带 PostgreSQL）。
function Get-PgToolCandidates {
    param($Paths)
    $candidates = New-Object System.Collections.Generic.List[string]
    if (Test-Path -LiteralPath $Paths.PgBin) { $candidates.Add($Paths.PgBin) }
    foreach ($service in @(Get-CimInstance Win32_Service -ErrorAction SilentlyContinue | Where-Object { $_.Name -match "^postgres" -and $_.PathName })) {
        $match = [regex]::Match($service.PathName, '^"?([A-Za-z]:\\[^"]*?\\bin)\\', "IgnoreCase")
        if ($match.Success) { $candidates.Add($match.Groups[1].Value) }
    }
    foreach ($pattern in @("C:\Program Files\PostgreSQL\*\bin", "C:\Program Files (x86)\PostgreSQL\*\bin")) {
        foreach ($dir in @(Get-Item -Path $pattern -ErrorAction SilentlyContinue)) { $candidates.Add($dir.FullName) }
    }
    return $candidates.ToArray()
}

# Resolve-PgClientTool 找到某个 PostgreSQL 客户端工具（psql / pg_dump / pg_restore …）的完整路径。
function Resolve-PgClientTool {
    param([Parameter(Mandatory = $true)][string]$Tool, $Paths)
    $own = Join-Path $Paths.PgBin $Tool
    if (Test-Path -LiteralPath $own) { return $own }
    foreach ($bin in (Get-PgToolCandidates $Paths)) {
        $candidate = Join-Path $bin $Tool
        if (Test-Path -LiteralPath $candidate) { return $candidate }
    }
    $onPath = Get-Command $Tool -ErrorAction SilentlyContinue
    if ($onPath) { return [string]$onPath.Source }
    Fail "找不到 PostgreSQL 客户端工具 $Tool：发布包里没有内置 PostgreSQL，本机也没有安装。重新打包时带上 PostgreSQL（build-release.ps1 -PostgresHome），或在这台机器上安装 PostgreSQL 客户端工具后重试。"
}

# Invoke-PgTool 以指定账号运行 PostgreSQL 客户端工具（psql / pg_dump / pg_restore …），密码通过 PGPASSWORD 传入。
function Invoke-PgTool {
    param(
        $State, $Paths, [string]$Tool, [string]$User, [string]$Password, [string]$Database = "",
        [string[]]$Arguments = @(), [switch]$Quiet
    )
    $all = @("-h", [string]$State.pgHost, "-p", "$($State.pgPort)", "-U", $User, "--no-psqlrc")
    if ($Database) { $all += @("-d", $Database) }
    $all += $Arguments
    $previous = $env:PGPASSWORD; $previousEncoding = $env:PGCLIENTENCODING
    $env:PGPASSWORD = $Password; $env:PGCLIENTENCODING = "UTF8"
    try { return Invoke-Native (Resolve-PgClientTool $Tool $Paths) $all -CaptureOutput -Quiet:$Quiet }
    finally { $env:PGPASSWORD = $previous; $env:PGCLIENTENCODING = $previousEncoding }
}

# Invoke-PgSql 执行一段 SQL。-AsAdmin 用管理员账号连 postgres 库；否则用应用账号连业务库。
function Invoke-PgSql {
    param($State, $Paths, [string]$Sql, [switch]$AsAdmin, [string]$Database = "", [switch]$AllowFailure)
    $files = Get-ServerSecretFiles $Paths
    $admin = Read-SecretTable $files.Admin
    $credential = if ($AsAdmin) { $admin["pg"] } else { $admin["pgApp"] }
    $db = if ($Database) { $Database } elseif ($AsAdmin) { "postgres" } else { [string]$credential["database"] }
    Add-MonitorDirectories @($Paths.TaskState)
    $temp = Join-Path $Paths.TaskState ("pgsql-" + [guid]::NewGuid().ToString("N") + ".sql")
    Write-TextFile $temp $Sql
    try {
        # 始终 -Quiet：成功时不回显 SQL 结果（结果通过返回值取用），出错时 Invoke-Native 仍会把 psql 的报错打印出来。
        $result = Invoke-PgTool $State $Paths "psql.exe" ([string]$credential["user"]) ([string]$credential["password"]) $db `
            -Arguments @("-X", "-q", "-tA", "-v", "ON_ERROR_STOP=1", "-f", $temp) -Quiet
    }
    finally { Remove-Item -LiteralPath $temp -Force -ErrorAction SilentlyContinue }
    if ($result.ExitCode -ne 0 -and -not $AllowFailure) {
        Fail "PostgreSQL 语句执行失败：`n   " + (($result.Output.TrimEnd() -split "`r?`n" | Select-Object -Last 4) -join "`n   ")
    }
    return $result
}

function Resolve-PgMode {
    param($Options, $State, $Paths, [string]$PackageDir = "")
    $mode = ([string]$Options.PgMode).ToLowerInvariant()
    # 安装计划阶段程序文件还没落位到 app\，所以要看发布包里有没有；续装时看安装目录里有没有。
    $hasBundle = $false
    if ($PackageDir) { $hasBundle = Test-Path -LiteralPath (Join-Path $PackageDir "payload\postgresql\bin\initdb.exe") }
    if (-not $hasBundle) { $hasBundle = Test-Path -LiteralPath (Join-Path $Paths.PgBin "initdb.exe") }
    $isLocal = @("127.0.0.1", "localhost") -contains ([string]$State.pgHost).ToLowerInvariant()
    $reachable = if ($isLocal) { Test-PortListening ([int]$State.pgPort) } else { Test-TcpConnect ([string]$State.pgHost) ([int]$State.pgPort) 3000 }
    if ($mode -eq "bundled") {
        if (-not $hasBundle) { Fail "发布包里没有内置 PostgreSQL，无法使用 -PgMode Bundled。请改用 -PgMode Existing 并提供现有数据库的管理员账号。" }
        if ($reachable) { Fail "-PgMode Bundled 要求 TCP $($State.pgPort) 空闲，但该端口已被占用（$(Get-PortOwnerNames ([int]$State.pgPort))）。请换 -PgPort，或改用 -PgMode Existing 复用现有数据库。" }
        return "bundled"
    }
    if ($mode -eq "existing") {
        if (-not $reachable) { Fail "指定了 -PgMode Existing，但连不上 PostgreSQL $($State.pgHost):$($State.pgPort)。请确认数据库已启动，或用 -PgHost / -PgPort 指定正确地址。" }
        return "existing"
    }
    if ($mode -ne "auto") { Fail "-PgMode 只能是 Auto、Bundled 或 Existing。" }
    if ($reachable) { return "existing" }
    if ($hasBundle) { return "bundled" }
    Fail @"
没有可用的 PostgreSQL：TCP $($State.pgPort) 上没有数据库在监听，发布包里也没有内置 PostgreSQL。
解决办法（二选一）：
  1. 重新打包时带上 PostgreSQL（build-release.ps1 -PostgresHome 或 -PostgresZip）；
  2. 自行安装 PostgreSQL 16+ 后，用 -PgMode Existing -PgAdminUser postgres -PgAdminPassword <密码> 复用它。
"@
}

# Initialize-ServerPostgres 准备数据库：内置模式初始化一个私有集群并注册为服务；两种模式都会创建
# 应用专用账号与数据库（应用不以超级用户身份连库）。可重复执行。
function Initialize-ServerPostgres {
    param($State, $Paths, $Options)
    $files = Get-ServerSecretFiles $Paths
    $admin = Read-SecretTable $files.Admin
    if (-not $admin["pg"]) { $admin["pg"] = [ordered]@{} }
    if (-not $admin["pgApp"]) { $admin["pgApp"] = [ordered]@{} }
    $pg = $admin["pg"]; $app = $admin["pgApp"]
    $app["user"] = [string]$State.pgUser
    $app["database"] = [string]$State.pgDatabase
    $app["password"] = Get-EnsureSecret $app "password" 32
    Save-SecretTable $files.Admin $admin
    Protect-Directory $Paths.Secrets

    if ($State.pgMode -eq "bundled") {
        $pg["host"] = [string]$State.pgHost; $pg["port"] = [int]$State.pgPort; $pg["user"] = "postgres"
        $pg["password"] = Get-EnsureSecret $pg "password" 32
        Save-SecretTable $files.Admin $admin
        $dataDir = $Paths.PgData
        if (-not (Test-Path -LiteralPath (Join-Path $dataDir "PG_VERSION"))) {
            if ((Test-Path -LiteralPath $dataDir) -and @(Get-ChildItem -LiteralPath $dataDir -Force).Count -gt 0) {
                Fail "数据目录 $dataDir 已存在但不是有效的 PostgreSQL 数据目录。请清空它以后重试（如里面有需要保留的数据，请先移走）。"
            }
            Write-Step "初始化 PostgreSQL 数据目录（UTF8 / scram-sha-256）"
            Add-MonitorDirectories @($dataDir)
            # initdb 发现自己是管理员身份时，会用"受限令牌"（相当于未提权的当前用户）重新启动自己来执行。
            # 所以数据目录必须让当前用户的未提权身份也能读写：这里先给目录本身加一条可继承的授权
            #（initdb 新建的文件靠继承拿到权限），初始化完成后把这条授权去掉。
            $currentUser = "*" + [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
            Grant-DirectoryAccess $dataDir $currentUser -NoRecurse
            $pwfile = Join-Path $Paths.Data "postgresql-initdb.password"
            Write-TextFile $pwfile $pg["password"]
            try {
                $code = Invoke-Native (Join-Path $Paths.PgBin "initdb.exe") @("-D", $dataDir, "-U", "postgres", "--pwfile", $pwfile, "-E", "UTF8", "--locale=C", "--auth=scram-sha-256")
            }
            finally { Remove-Item -LiteralPath $pwfile -Force -ErrorAction SilentlyContinue }
            # 无论成败都收回刚才给未提权身份的授权。
            $null = Invoke-Native "icacls.exe" @($dataDir, "/remove:g", $currentUser, "/C", "/Q") -Quiet -SuccessMaxExitCode 0
            if ($code -ne 0 -or -not (Test-Path -LiteralPath (Join-Path $dataDir "PG_VERSION"))) { Fail "initdb 失败（退出码 $code），详见上方输出。" }
            # 运行参数写 postgresql.auto.conf（ALTER SYSTEM 使用的文件），不去动 initdb 生成的主配置。
            $logDir = (Join-Path $Paths.Logs "postgresql").Replace("\", "/")
            $lines = @(
                "", "# ---- Meerkat Monitor 一键部署写入 ----",
                "listen_addresses = '127.0.0.1'",
                "port = $($State.pgPort)",
                "timezone = '$($State.timeZone)'",
                "log_timezone = '$($State.timeZone)'",
                "logging_collector = on",
                "log_directory = '$logDir'",
                "log_filename = 'postgresql-%a.log'",
                "log_truncate_on_rotation = on",
                "log_rotation_age = 1d",
                "log_rotation_size = '0'"
            )
            [System.IO.File]::AppendAllText((Join-Path $dataDir "postgresql.auto.conf"), (($lines -join "`n") + "`n"), $script:MonUtf8)
        }
        # 数据目录只允许 SYSTEM / 管理员 / 运行服务的 NetworkService 访问。
        Protect-Directory $dataDir
        Grant-DirectoryAccess $dataDir "NT AUTHORITY\NETWORK SERVICE"
        $serviceName = [string]$State.pgService
        if (-not (Test-WindowsService $serviceName)) {
            Write-Step "注册 PostgreSQL 服务 $serviceName"
            $code = Invoke-Native (Join-Path $Paths.PgBin "pg_ctl.exe") @("register", "-N", $serviceName, "-D", $dataDir, "-U", "NT AUTHORITY\NetworkService", "-S", "auto")
            if (-not (Test-WindowsService $serviceName)) { Fail "PostgreSQL 服务注册失败（退出码 $code）。" }
        }
        # PostgreSQL 自己的日志目录：服务以 NetworkService 身份运行，要能往里写（logs 目录整体只对管理员与 SYSTEM 开放）。
        Add-MonitorDirectories @((Join-Path $Paths.Logs "postgresql"))
        Grant-DirectoryAccess (Join-Path $Paths.Logs "postgresql") "NT AUTHORITY\NETWORK SERVICE"
        $null = Start-MonitorComponent $State "postgresql" 90
    }
    else {
        $pg["host"] = [string]$State.pgHost; $pg["port"] = [int]$State.pgPort
        if ($Options.PgAdminUser) { $pg["user"] = [string]$Options.PgAdminUser }
        if (-not $pg["user"]) { $pg["user"] = "postgres" }
        if ($Options.PgAdminPassword) { $pg["password"] = [string]$Options.PgAdminPassword }
        if (-not $pg["password"]) {
            if ($Options.Yes -or [Console]::IsInputRedirected) { Fail "-PgMode Existing 需要 -PgAdminPassword 指定现有 PostgreSQL 管理员（如 postgres）的密码。" }
            $secure = Read-Host "请输入 PostgreSQL 管理员账号 $($pg["user"]) 的密码" -AsSecureString
            $pg["password"] = (New-Object System.Management.Automation.PSCredential "x", $secure).GetNetworkCredential().Password
        }
        Save-SecretTable $files.Admin $admin
    }

    # ---- 应用账号与数据库
    Write-Step "准备应用数据库账号与数据库"
    $probe = Invoke-PgSql $State $Paths "SELECT 1;" -AsAdmin -AllowFailure
    if ($probe.ExitCode -ne 0) {
        Fail "无法用管理员账号连接 PostgreSQL $($State.pgHost):$($State.pgPort)：`n   " + (($probe.Output.TrimEnd() -split "`r?`n" | Select-Object -Last 2) -join "`n   ")
    }
    if ($State.pgMode -eq "bundled") {
        # 以保存的密码为准，保证 admin.json 与集群里的口令始终一致。
        $null = Invoke-PgSql $State $Paths ("ALTER USER postgres WITH PASSWORD '" + $pg["password"] + "';") -AsAdmin
    }
    $user = $app["user"]; $database = $app["database"]
    $roleExists = ((Invoke-PgSql $State $Paths "SELECT 1 FROM pg_roles WHERE rolname='$user';" -AsAdmin).Output).Trim()
    if ($roleExists -match "1") {
        $null = Invoke-PgSql $State $Paths "ALTER ROLE $user WITH LOGIN PASSWORD '$($app["password"])';" -AsAdmin
    }
    else {
        $null = Invoke-PgSql $State $Paths "CREATE ROLE $user LOGIN PASSWORD '$($app["password"])';" -AsAdmin
    }
    $dbExists = ((Invoke-PgSql $State $Paths "SELECT 1 FROM pg_database WHERE datname='$database';" -AsAdmin).Output).Trim()
    if ($dbExists -notmatch "1") {
        # 用 template0 显式指定 UTF8 + C 排序，避免现有实例的 template1 是 GBK 排序规则。
        $null = Invoke-PgSql $State $Paths "CREATE DATABASE $database OWNER $user TEMPLATE template0 ENCODING 'UTF8' LC_COLLATE 'C' LC_CTYPE 'C';" -AsAdmin
        Write-Ok "已创建数据库 $database（属主 $user）"
    }
    else {
        $owner = ((Invoke-PgSql $State $Paths "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname='$database';" -AsAdmin).Output).Trim()
        if ($owner -ne $user) { Fail "数据库 $database 已存在，但属主是「$owner」而不是「$user」。为避免影响现有业务，请换一个 -PgDatabase 名称。" }
        Write-Ok "数据库 $database 已存在，沿用"
    }
    $appLogin = Invoke-PgSql $State $Paths "SELECT current_user;" -AllowFailure
    if ($appLogin.ExitCode -ne 0) { Fail "应用账号 $user 无法登录数据库 $database：`n   " + (($appLogin.Output.TrimEnd() -split "`r?`n" | Select-Object -Last 2) -join "`n   ") }
    Write-Ok "应用账号 $user / 数据库 $database 就绪（PostgreSQL $($State.pgHost):$($State.pgPort)，模式：$($State.pgMode)）"
}

# Get-PostgresMajorVersion 取某个 PostgreSQL bin 目录的主版本号（18.4 -> 18）。
function Get-PostgresMajorVersion {
    param([string]$BinDir)
    $postgres = Join-Path $BinDir "postgres.exe"
    if (-not (Test-Path -LiteralPath $postgres)) { return 0 }
    $result = Invoke-NativeWithTimeout $postgres @("--version") 20
    $match = [regex]::Match($result.Output, '\)\s*([0-9]+)\.')
    if ($match.Success) { return [int]$match.Groups[1].Value }
    return 0
}

# Find-PgDumpTool 选一把能导出目标服务器的 pg_dump：优先服务端自带的，其次正在运行的 PostgreSQL 服务所在目录。
# pg_dump 的版本不能低于服务器版本，所以复用"现有 PostgreSQL"模式时可能需要借用对方安装目录里的工具。
function Find-PgDumpTool {
    param($State, $Paths)
    $serverVersion = ((Invoke-PgSql $State $Paths "SHOW server_version_num;" -AsAdmin -AllowFailure).Output).Trim()
    $serverMajor = 0
    if ($serverVersion) { $serverMajor = [int][Math]::Floor(([double]$serverVersion) / 10000) }
    foreach ($bin in (Get-PgToolCandidates $Paths)) {
        $dump = Join-Path $bin "pg_dump.exe"
        if (-not (Test-Path -LiteralPath $dump)) { continue }
        if ((Get-PostgresMajorVersion $bin) -ge $serverMajor) { return $bin }
    }
    return $null
}

function Backup-ServerDatabase {
    param($State, $Paths, [string]$OutputFile)
    $files = Get-ServerSecretFiles $Paths
    $app = (Read-SecretTable $files.Admin)["pgApp"]
    $bin = Find-PgDumpTool $State $Paths
    if (-not $bin) { Fail "找不到版本匹配的 pg_dump（服务器主版本见上方）。可跳过数据库导出（-SkipDbBackup），或在机器上安装与服务器同主版本的 PostgreSQL 客户端工具。" }
    $previous = $env:PGPASSWORD; $previousEncoding = $env:PGCLIENTENCODING
    $env:PGPASSWORD = [string]$app["password"]; $env:PGCLIENTENCODING = "UTF8"
    try {
        $result = Invoke-Native (Join-Path $bin "pg_dump.exe") @("-h", [string]$State.pgHost, "-p", "$($State.pgPort)", "-U", [string]$app["user"], "-d", [string]$app["database"], "-Fc", "-f", $OutputFile) -CaptureOutput
    }
    finally { $env:PGPASSWORD = $previous; $env:PGCLIENTENCODING = $previousEncoding }
    if ($result.ExitCode -ne 0 -or -not (Test-Path -LiteralPath $OutputFile)) { Fail "数据库导出失败：`n   " + (($result.Output.TrimEnd() -split "`r?`n" | Select-Object -Last 3) -join "`n   ") }
    Write-Ok "数据库已导出：$OutputFile（$([int]((Get-Item -LiteralPath $OutputFile).Length / 1KB)) KB）"
}

function Restore-ServerDatabase {
    param($State, $Paths, [string]$DumpFile)
    if (-not (Test-Path -LiteralPath $DumpFile)) { Fail "找不到数据库导出文件：$DumpFile" }
    $files = Get-ServerSecretFiles $Paths
    $app = (Read-SecretTable $files.Admin)["pgApp"]
    $previous = $env:PGPASSWORD; $previousEncoding = $env:PGCLIENTENCODING
    $env:PGPASSWORD = [string]$app["password"]; $env:PGCLIENTENCODING = "UTF8"
    try {
        $result = Invoke-Native (Resolve-PgClientTool "pg_restore.exe" $Paths) @("-h", [string]$State.pgHost, "-p", "$($State.pgPort)", "-U", [string]$app["user"], "-d", [string]$app["database"], "--clean", "--if-exists", "--no-owner", $DumpFile) -CaptureOutput
    }
    finally { $env:PGPASSWORD = $previous; $env:PGCLIENTENCODING = $previousEncoding }
    if ($result.ExitCode -ne 0) { Fail "数据库恢复失败：`n   " + (($result.Output.TrimEnd() -split "`r?`n" | Select-Object -Last 3) -join "`n   ") }
    Write-Ok "数据库已恢复：$DumpFile"
}

# ------------------------------------------------------------------ InfluxDB
# Test-InfluxToken 用一枚 Token 往业务 bucket 写一条探测数据再删掉，确认它确实有读写权限。
function Test-InfluxToken {
    param([string]$BaseUrl, [string]$Token, $Influx)
    $encoded = "org=$([uri]::EscapeDataString([string]$Influx["org"]))&bucket=$([uri]::EscapeDataString([string]$Influx["bucket"]))"
    $headers = @{ Authorization = "Token $Token" }
    $write = Invoke-HttpProbe "$BaseUrl/api/v2/write?$encoded" -Method POST -Headers $headers `
        -Body "setup_probe,agent_id=`"setup-probe`" value=1i" -ContentType "text/plain; charset=utf-8"
    if ($write.StatusCode -ne 204) { return $false }
    $delete = [ordered]@{ start = "2000-01-01T00:00:00Z"; stop = "2100-01-01T00:00:00Z"; predicate = 'agent_id="setup-probe"' } | ConvertTo-Json
    $null = Invoke-HttpProbe "$BaseUrl/api/v2/delete?$encoded" -Method POST -Headers $headers -Body $delete
    return $true
}

# Initialize-InfluxDb 首次运行时通过 /api/v2/setup 自动完成初始化（org / bucket / 管理员），
# 并创建一枚仅对业务 bucket 有读写权限的 Token 交给 Collector 与 webserver；可重复执行。
function Initialize-InfluxDb {
    param($State, $Paths)
    $files = Get-ServerSecretFiles $Paths
    $admin = Read-SecretTable $files.Admin
    if (-not $admin["influx"]) { $admin["influx"] = [ordered]@{} }
    $influx = $admin["influx"]
    $influx["org"] = [string]$State.influxOrg
    $influx["bucket"] = [string]$State.influxBucket
    if (-not $influx["username"]) { $influx["username"] = "meerkat" }
    $influx["password"] = Get-EnsureSecret $influx "password" 24
    Save-SecretTable $files.Admin $admin
    Protect-Directory $Paths.Secrets

    # InfluxDB 的工作目录、数据目录要先建好（守护进程只负责创建日志目录与状态目录）。
    Add-MonitorDirectories @((Join-Path $Paths.Data "influxdb"))
    $null = Start-MonitorComponent $State "influxdb" 120
    $base = "http://127.0.0.1:$($State.influxPort)"
    $setupState = Invoke-HttpProbe "$base/api/v2/setup"
    if ($setupState.Content -match '"allowed"\s*:\s*true') {
        Write-Step "初始化 InfluxDB（org=$($influx.org)  bucket=$($influx.bucket)）"
        $body = [ordered]@{
            username = $influx["username"]; password = $influx["password"]
            org = $influx["org"]; bucket = $influx["bucket"]; retentionPeriodSeconds = [int]$State.influxRetentionDays * 86400
        } | ConvertTo-Json
        $response = Invoke-HttpProbe "$base/api/v2/setup" -Method POST -Body $body
        if ($response.StatusCode -ne 201) { Fail "InfluxDB 初始化失败：$($response.Error)" }
        $created = $response.Content | ConvertFrom-Json
        $influx["orgId"] = [string]$created.org.id
        $influx["bucketId"] = [string]$created.bucket.id
        $influx["operatorToken"] = [string]$created.auth.token
        Save-SecretTable $files.Admin $admin
        Write-Ok "InfluxDB 已初始化"
    }
    elseif (-not $influx["operatorToken"]) {
        Fail "InfluxDB 数据目录里已经有初始化过的数据，但本安装没有对应的管理员 Token（config\secrets 丢失，或 data\influxdb 被别处复制来）。请恢复原来的 config 目录，或清空 data\influxdb 后重新安装。"
    }
    $operatorHeaders = @{ Authorization = "Token $($influx["operatorToken"])" }
    $orgList = Invoke-HttpProbe "$base/api/v2/orgs" -Headers $operatorHeaders
    if ($orgList.StatusCode -ne 200) { Fail "InfluxDB 管理员 Token 无效（HTTP $($orgList.StatusCode)）：$($orgList.Error)" }
    $orgs = $orgList.Content | ConvertFrom-Json

    # ---- 业务 Token：仅对本 bucket 读写
    # InfluxDB 的列表接口不返回 Token 明文，所以先看上次保存在环境变量文件里的 Token 还能不能用：能用就沿用；
    # 没有或已失效才创建新的（并把旧的同类 Token 停用，避免每重装一次就多出一枚没人认识的 Token）。
    $tokenDescription = "meerkat-monitor"
    $app = (Read-SecretTable $files.Admin)["pgApp"]
    $token = [string](Get-MapValue (Read-SecretTable $files.CollectorEnv) "MONITOR_INFLUX_TOKEN")
    $tokenValid = $false
    if ($token) {
        $tokenValid = Test-InfluxToken $base $token $influx
        if (-not $tokenValid) { Write-WarnM "之前保存的 InfluxDB 业务 Token 已失效，重新创建一枚" }
    }
    if (-not $tokenValid) {
        Write-Step "创建 InfluxDB 业务 Token（对 bucket「$($influx["bucket"])」读写）"
        $authorizations = (Invoke-HttpProbe "$base/api/v2/authorizations?org=$($influx["org"])" -Headers $operatorHeaders).Content | ConvertFrom-Json
        foreach ($authorization in @($authorizations.authorizations)) {
            if ($authorization.description -eq $tokenDescription -and $authorization.status -eq "active") {
                $null = Invoke-HttpProbe "$base/api/v2/authorizations/$($authorization.id)" -Method PATCH -Headers $operatorHeaders -Body '{"status":"inactive"}'
            }
        }
        $orgId = [string]$influx["orgId"]
        if (-not $orgId) { $orgId = [string](@($orgs.orgs | Where-Object { $_.name -eq $influx["org"] })[0].id) }
        $bucketId = [string]$influx["bucketId"]
        if (-not $bucketId) {
            $buckets = (Invoke-HttpProbe "$base/api/v2/buckets?org=$($influx["org"])" -Headers $operatorHeaders).Content | ConvertFrom-Json
            $bucketId = [string](@($buckets.buckets | Where-Object { $_.name -eq $influx["bucket"] })[0].id)
        }
        if (-not $orgId -or -not $bucketId) { Fail "InfluxDB 里找不到 org「$($influx["org"])」或 bucket「$($influx["bucket"])」。请与现有数据保持一致，或更换 -InfluxOrg / -InfluxBucket。" }
        $resource = [ordered]@{ orgID = $orgId; type = "buckets"; id = $bucketId; name = $influx["bucket"]; org = $influx["org"] }
        $body = [ordered]@{ orgID = $orgId; description = $tokenDescription; permissions = @(
                [ordered]@{ action = "read"; resource = $resource }, [ordered]@{ action = "write"; resource = $resource }) } | ConvertTo-Json -Depth 6
        $response = Invoke-HttpProbe "$base/api/v2/authorizations" -Method POST -Headers $operatorHeaders -Body $body
        if ($response.StatusCode -ne 201) { Fail "创建 InfluxDB 业务 Token 失败：$($response.Error)" }
        $token = [string](($response.Content | ConvertFrom-Json).token)
        $tokenValid = Test-InfluxToken $base $token $influx
    }
    if (-not $tokenValid) {
        Fail "InfluxDB 业务 Token 通不过写入验证（写一条探测数据再删掉）。请查看 logs\influxdb，或在 InfluxDB 里删除描述为「$tokenDescription」的旧 Token 后重试。"
    }
    Write-Ok "InfluxDB 业务 Token 已验证可读写"

    # ---- 写入两份环境变量文件（守护进程启动子进程时注入）
    $collectorEnv = [ordered]@{ MONITOR_POSTGRES_PASSWORD = [string]$app["password"]; MONITOR_INFLUX_TOKEN = $token }
    # P0-3：webserver↔collector 管理 API 共用令牌（collector 校验 / webserver 携带）。
    # 生成一次写入两端，同机也强制鉴权（消除回环裸奔）；重装沿用已有值不轮换。
    $priorCollectorEnv = Read-SecretTable $files.CollectorEnv
    $adminToken = [string](Get-MapValue $priorCollectorEnv "MONITOR_COLLECTOR_ADMIN_TOKEN")
    if (-not $adminToken) { $adminToken = New-RandomToken 48 }
    $collectorEnv["MONITOR_COLLECTOR_ADMIN_TOKEN"] = $adminToken
    $webEnv = Read-SecretTable $files.WebserverEnv
    $webEnv["MONITOR_POSTGRES_PASSWORD"] = [string]$app["password"]
    $webEnv["MONITOR_INFLUX_TOKEN"] = $token
    $webEnv["MONITOR_COLLECTOR_ADMIN_TOKEN"] = $adminToken
    Save-JsonObject $files.CollectorEnv $collectorEnv
    Save-JsonObject $files.WebserverEnv $webEnv
    Protect-Directory $Paths.Secrets
    Write-Ok "InfluxDB 就绪（org=$($influx["org"]) bucket=$($influx["bucket"])，业务 Token 已验证）"
}

# ------------------------------------------------------------------ mTLS 证书
function Resolve-ServerAddresses {
    param([string[]]$Addresses)
    $dns = New-Object System.Collections.Generic.List[string]
    $ips = New-Object System.Collections.Generic.List[string]
    foreach ($raw in $Addresses) {
        $address = ([string]$raw).Trim()
        if (-not $address) { continue }
        if ($address -match '^[A-Za-z]:\\' -or $address -match '[:/\s]') { Fail "-ServerAddress 只填 IP 或域名（不带协议、不带端口、不含空格）：$address" }
        $parsed = $null
        if ([System.Net.IPAddress]::TryParse($address, [ref]$parsed)) { if (-not $ips.Contains($address)) { $ips.Add($address) } }
        else { if (-not $dns.Contains($address.ToLowerInvariant())) { $dns.Add($address.ToLowerInvariant()) } }
    }
    if (-not $dns.Contains("localhost")) { $dns.Insert(0, "localhost") }
    if (-not $ips.Contains("127.0.0.1")) { $ips.Insert(0, "127.0.0.1") }
    return @{ Dns = $dns.ToArray(); Ips = $ips.ToArray() }
}

# Initialize-ServerCerts 首次安装时签发整套 mTLS 证书；已有证书时不做任何改动（升级、重装都不碰证书）。
function Initialize-ServerCerts {
    param($State, $Paths)
    $required = @("ca.pem", "ca-key.pem", "server.pem", "server-key.pem", "client.pem", "client-key.pem")
    $complete = $true
    foreach ($name in $required) { if (-not (Test-Path -LiteralPath (Join-Path $Paths.Certs $name))) { $complete = $false } }
    if ($complete) {
        Write-Ok "mTLS 证书已存在，沿用（SAN：$(Get-CertificateInfo (Join-Path $Paths.Certs 'server.pem') | ForEach-Object { 'DNS=' + ($_.Dns -join ',') + ' IP=' + ($_.IPs -join ',') })）"
        return
    }
    $sans = Resolve-ServerAddresses @($State.serverAddresses)
    Write-Step "签发 mTLS 证书（服务端 SAN：DNS=$($sans.Dns -join ',')  IP=$($sans.Ips -join ',')）"
    Add-MonitorDirectories @($Paths.Certs)
    $code = Invoke-Native $Paths.Certgen @("-out", $Paths.Certs, "-dns", ($sans.Dns -join ","), "-ip", ($sans.Ips -join ","))
    if ($code -ne 0) { Fail "证书签发失败（退出码 $code）。" }
    foreach ($name in $required) { if (-not (Test-Path -LiteralPath (Join-Path $Paths.Certs $name))) { Fail "证书签发后缺少 $name。" } }
    Protect-Directory $Paths.Certs
    Write-Ok "证书已签发（叶子证书有效期 1 年；到期前用 monitor.cmd reissue-certs 重新签发）"
}

# ------------------------------------------------------------------ 配置与任务
function Get-ServerConfigModel {
    param($State, $Paths)
    $forward = {
        param([string]$Path) return $Path.Replace("\", "/")
    }
    return @{
        GeneratedAt = (Get-Date -Format "yyyy-MM-dd HH:mm:ss")
        GrpcPort = [int]$State.grpcPort; AdminApiPort = [int]$State.adminApiPort; WebPort = [int]$State.webPort
        InfluxPort = [int]$State.influxPort; ConsolePort = [int]$State.consolePort
        PgHost = [string]$State.pgHost; PgPort = [int]$State.pgPort; PgUser = [string]$State.pgUser
        PgDatabase = [string]$State.pgDatabase; PgSslMode = [string]$State.pgSslMode; TimeZone = [string]$State.timeZone
        InfluxOrg = [string]$State.influxOrg; InfluxBucket = [string]$State.influxBucket
        CertsDir = (& $forward $Paths.Certs); DataDir = (& $forward $Paths.Data)
        NgxErrorLog = (& $forward (Join-Path $Paths.NginxData "logs\error.log")); NgxPid = (& $forward (Join-Path $Paths.NginxData "logs\nginx.pid"))
        NgxMimeTypes = (& $forward (Join-Path $Paths.NginxHome "conf\mime.types")); NgxTemp = (& $forward (Join-Path $Paths.NginxData "temp"))
        ConsoleRoot = (& $forward $Paths.ConsoleRoot); UploadLimitMb = "64"
        GuacEnabled = $(if ($State.guacAddress) { "true" } else { "false" }); GuacAddress = [string]$State.guacAddress
        RedisEnabled = $(if ($State.redisAddr) { "true" } else { "false" }); RedisAddr = [string]$State.redisAddr
        RedisPassword = [string]$State.redisPassword
    }
}

function Write-ServerConfigs {
    param($State, $Paths)
    $model = Get-ServerConfigModel $State $Paths
    $recordPath = Join-Path $Paths.Config "rendered.json"
    foreach ($name in @("collector.yaml", "webserver.yaml", "nginx.conf")) {
        $text = Expand-Template (Read-TextFile (Join-Path $Paths.Lib "templates\server\$name.tmpl")) $model
        Write-RenderedConfig -Path (Join-Path $Paths.ServerConfig $name) -Text $text -RecordPath $recordPath -Key $name
    }
    # nginx for Windows 不会递归创建 temp 子目录，这里把它配置里用到的目录先建好。
    $nginxDirs = New-Object System.Collections.Generic.List[string]
    $nginxDirs.Add((Join-Path $Paths.NginxData "logs"))
    foreach ($name in @("client_body", "proxy", "fastcgi", "uwsgi", "scgi")) { $nginxDirs.Add((Join-Path $Paths.NginxData "temp\$name")) }
    $nginxDirs.Add($Paths.WebData)
    $nginxDirs.Add((Join-Path $Paths.Data "influxdb"))
    Add-MonitorDirectories $nginxDirs.ToArray()
}

function Get-ServerTaskSpecs {
    param($State, $Paths)
    $files = Get-ServerSecretFiles $Paths
    $common = [ordered]@{ stateDir = $Paths.TaskState; logKeepDays = 14; minUptimeSec = 60; graceful = $true }
    $specs = [ordered]@{}
    $specs["influxdb"] = [ordered]@{
        exe = $Paths.Influxd
        args = 'run --bolt-path "{0}\influxd.bolt" --engine-path "{0}\engine" --sqlite-path "{0}\influxd.sqlite" --http-bind-address 127.0.0.1:{1} --reporting-disabled --log-level info' -f (Join-Path $Paths.Data "influxdb"), $State.influxPort
        cwd = (Join-Path $Paths.Data "influxdb"); logDir = "$($Paths.Logs)\influxdb"; logMaxMb = 50; stopTimeoutSec = 30
    } + $common
    $specs["collector"] = [ordered]@{
        exe = $Paths.Collector; args = '-config "{0}"' -f (Join-Path $Paths.ServerConfig "collector.yaml")
        cwd = $Paths.Root; logDir = "$($Paths.Logs)\collector"; logMaxMb = 100; stopTimeoutSec = 20; envFile = $files.CollectorEnv
    } + $common
    $specs["webserver"] = [ordered]@{
        exe = $Paths.Webserver; args = '-config "{0}"' -f (Join-Path $Paths.ServerConfig "webserver.yaml")
        cwd = $Paths.WebData; logDir = "$($Paths.Logs)\webserver"; logMaxMb = 50; stopTimeoutSec = 20; envFile = $files.WebserverEnv
    } + $common
    $specs["console"] = [ordered]@{
        exe = $Paths.Nginx
        args = '-p "{0}/" -c "{1}"' -f $Paths.NginxData.Replace("\", "/"), (Join-Path $Paths.ServerConfig "nginx.conf")
        cwd = $Paths.NginxHome; logDir = "$($Paths.Logs)\console"; logMaxMb = 20; stopTimeoutSec = 15
    } + $common
    return $specs
}

# Register-ServerTasks 写出各守护任务的启动参数并注册计划任务（幂等）。
function Register-ServerTasks {
    param($State, $Paths, [string[]]$Components = @("influxdb", "collector", "webserver", "console"))
    Add-MonitorDirectories @($Paths.Tasks, $Paths.TaskState)
    $specs = Get-ServerTaskSpecs $State $Paths
    $titles = @{ influxdb = "InfluxDB"; collector = "Collector"; webserver = "Webserver"; console = "Console" }
    $descriptions = @{
        influxdb  = "Meerkat Monitor 时序库 InfluxDB。由 supervise.ps1 守护，崩溃自动重启。管理命令：monitor.cmd"
        collector = "Meerkat Monitor Collector：接收 Agent 的 mTLS gRPC 上报。由 supervise.ps1 守护，崩溃自动重启。管理命令：monitor.cmd"
        webserver = "Meerkat Monitor Web API（登录、接口、SSE）。由 supervise.ps1 守护，崩溃自动重启。管理命令：monitor.cmd"
        console   = "Meerkat Monitor 控制台站点（nginx 托管前端并反代 Web API）。由 supervise.ps1 守护，崩溃自动重启。管理命令：monitor.cmd"
    }
    $delays = @{ influxdb = 15; collector = 25; webserver = 35; console = 45 }
    foreach ($name in $Components) {
        Save-JsonObject (Join-Path $Paths.Tasks "$name.json") $specs[$name]
        $arguments = '-NoProfile -NonInteractive -ExecutionPolicy Bypass -WindowStyle Hidden -File "{0}" -Role {1} -Root "{2}"' -f $Paths.Supervisor, $name, $Paths.Root
        Register-MonitorTask -Name $titles[$name] -Exe (Get-PowerShellExe) -Arguments $arguments -WorkingDirectory $Paths.Root `
            -Description $descriptions[$name] -BootDelaySeconds $delays[$name] -Prefix $State.namePrefix
    }
}

function Get-ThirdPartyVersions {
    param($Paths)
    $versions = [ordered]@{}
    $probes = @(
        @{ Key = "nginx"; Exe = $Paths.Nginx; Arguments = @("-v"); Pattern = "nginx/([0-9][0-9A-Za-z.\-]*)" },
        @{ Key = "influxdb"; Exe = $Paths.Influxd; Arguments = @("version"); Pattern = "v([0-9][0-9A-Za-z.\-]*)" },
        @{ Key = "telegraf"; Exe = $Paths.TelegrafExe; Arguments = @("--version"); Pattern = "Telegraf\s+v?([0-9][0-9A-Za-z.\-]*)" }
    )
    foreach ($probe in $probes) {
        if (-not (Test-Path -LiteralPath $probe.Exe)) { continue }
        $match = [regex]::Match((Invoke-NativeWithTimeout $probe.Exe $probe.Arguments 20).Output, $probe.Pattern)
        if ($match.Success) { $versions[$probe.Key] = $match.Groups[1].Value }
    }
    $pgVersion = Get-PostgresMajorVersion $Paths.PgBin
    if ($pgVersion -gt 0) { $versions["postgresql"] = "$pgVersion" }
    return $versions
}

function Get-ConsoleUrls {
    param($State)
    $urls = New-Object System.Collections.Generic.List[string]
    foreach ($address in @($State.serverAddresses)) { $urls.Add("http://${address}:$($State.consolePort)/") }
    return $urls.ToArray()
}

function Show-ServerSummary {
    param($State, $Paths, [string]$BundlePath, [string]$AdminPassword, [string]$PasswordNote = "")
    Write-Host ""
    Write-Host "================ Meerkat Monitor 服务端安装完成 ================" -ForegroundColor Green
    Write-Host "  版本          $($State.version)"
    Write-Host "  安装目录      $($State.root)"
    Write-Host ""
    Write-Host "  控制台        $((Get-ConsoleUrls $State) -join '   ')" -ForegroundColor Cyan
    if ($AdminPassword) {
        Write-Host "  初始管理员    admin / $AdminPassword" -ForegroundColor Cyan
        Write-Host "                （首次登录后请立即在「个人中心」修改；密码同时保存在 config\INITIAL-ADMIN-PASSWORD.txt）"
    }
    if ($PasswordNote) { Write-Host "  管理员        $PasswordNote" -ForegroundColor Yellow }
    Write-Host "  Agent 接入    $((@($State.serverAddresses) | Where-Object { $_ -ne 'localhost' -and $_ -ne '127.0.0.1' }) -join ' 或 '):$($State.grpcPort)（mTLS gRPC）"
    Write-Host ""
    Write-Host "  给被监控机器安装 Agent：把下面这个包拷过去，解压后以管理员身份运行 install.ps1"
    if ($BundlePath) { Write-Host "      $BundlePath" -ForegroundColor Yellow }
    Write-Host ""
    Write-Host "  常用命令（在服务端以管理员身份打开 PowerShell，进入安装目录）："
    Write-Host "      monitor.cmd status | start | stop | restart | logs <组件> | doctor"
    Write-Host "      monitor.cmd upgrade -Package <新的服务端包.zip>      monitor.cmd rollback"
    Write-Host "      monitor.cmd backup                                        monitor.cmd uninstall"
    Write-Host ""
}

# ------------------------------------------------------------------ 安装
function Install-Server {
    param([hashtable]$Options)
    Assert-Platform
    $package = Resolve-PackageDir ([string]$Options.PackageDir) "server"
    $root = Assert-SafeInstallRoot $(if ($Options.InstallRoot) { $Options.InstallRoot } else { "C:\monitor" })
    $paths = Get-ServerPaths $root
    $current = Read-InstalledState $root
    if ($current) {
        if ($current.role -ne "server") { Fail "$root 已经是「$($current.role)」安装目录。服务端请安装到另一个目录（例如 -InstallRoot C:\monitor）。" }
        # 已安装好的机器：等价于升级（Update-Server 里会做发布包完整性校验）。
        if ($current.installState -eq "ok") { return Update-Server $current $package.Dir $Options }
    }
    Assert-PayloadIntegrity $package.Dir $package.Release -SkipVerify:([bool]$Options.SkipVerify)
    $resuming = ($null -ne $current)
    $state = $null

    $release = $package.Release
    $prefix = [string]$Options.NamePrefix
    if ($resuming) {
        $state = $current
        if ($state.installState -eq "uninstalled") {
            Write-Note "检测到之前卸载时保留下来的配置与数据（$root）：在它们的基础上重新安装，证书、密钥与数据都沿用。"
        }
        else {
            Write-WarnM "检测到上一次未完成的安装（$root），按已保存的参数继续。如需从头开始，请删除 $root\config\installed.json。"
        }
    }
    else {
        $addresses = @($Options.ServerAddress | Where-Object { $_ })
        $autoAddress = $false
        if ($addresses.Count -eq 0) {
            $primary = Get-PrimaryIPv4
            if (-not $primary) { Fail "无法自动探测本机 IP，请用 -ServerAddress 指定 Agent 访问中心所用的地址。" }
            $addresses = @($primary); $autoAddress = $true
        }
        $state = [ordered]@{
            role = "server"; version = $release.version; installState = "installing"
            installedAt = (Get-Date -Format "o"); updatedAt = (Get-Date -Format "o")
            root = $root; namePrefix = $prefix
            components = @("influxdb", "collector", "webserver", "console")
            serverAddresses = @($addresses)
            consolePort = [int]$Options.ConsolePort; grpcPort = [int]$Options.GrpcPort; webPort = [int]$Options.WebPort
            influxPort = [int]$Options.InfluxPort; adminApiPort = [int]$Options.AdminApiPort
            pgMode = "auto"; pgService = "${prefix}MonitorPostgreSQL"; pgHost = [string]$Options.PgHost; pgPort = [int]$Options.PgPort
            pgDatabase = ([string]$Options.PgDatabase).ToLowerInvariant(); pgUser = ([string]$Options.PgUser).ToLowerInvariant()
            pgSslMode = [string]$Options.PgSslMode
            influxOrg = [string]$Options.InfluxOrg; influxBucket = [string]$Options.InfluxBucket
            influxRetentionDays = [int]$Options.InfluxRetentionDays
            timeZone = [string]$Options.TimeZone
            redisAddr = [string]$Options.RedisAddr; redisPassword = [string]$Options.RedisPassword
            guacAddress = [string]$Options.GuacdAddress
            firewall = (-not [bool]$Options.NoFirewall)
            localAgent = $false; telegrafService = "${prefix}monitor-telegraf"
            agentVersion = $release.version
            thirdParty = [ordered]@{}
        }
        # ---- 参数合法性
        foreach ($pair in @(@("consolePort", $state.consolePort), @("grpcPort", $state.grpcPort), @("webPort", $state.webPort), @("influxPort", $state.influxPort), @("adminApiPort", $state.adminApiPort), @("pgPort", $state.pgPort))) {
            if ($pair[1] -lt 1 -or $pair[1] -gt 65535) { Fail "-$($pair[0]) 超出范围（1~65535）。" }
        }
        $used = @($state.consolePort, $state.grpcPort, $state.webPort, $state.influxPort, $state.adminApiPort) | Group-Object | Where-Object { $_.Count -gt 1 }
        if ($used) { Fail "端口参数重复：$(($used | ForEach-Object { $_.Name }) -join ', ')。请为控制台、gRPC、Web API、InfluxDB、管理 API 指定互不相同的端口。" }
        foreach ($pair in @(@("pgDatabase", $state.pgDatabase), @("pgUser", $state.pgUser))) {
            if ($pair[1] -notmatch '^[a-z_][a-z0-9_]{0,62}$') { Fail "-$($pair[0]) 只能使用小写字母、数字、下划线，且以字母或下划线开头：$($pair[1])" }
        }
        if ($state.influxRetentionDays -lt 0) { Fail "-InfluxRetentionDays 不能为负数（0 表示永久保留）。" }
        $state.pgMode = Resolve-PgMode $Options $state $paths $package.Dir
        if ($state.pgMode -eq "bundled") {
            if (([string]$state.pgHost) -ne "127.0.0.1") { Fail "-PgMode Bundled 时 -PgHost 必须是 127.0.0.1。" }
            $state.components = @("postgresql") + @($state.components)
        }
        $null = Resolve-ServerAddresses $addresses
        Assert-PortsFree -Ports @([int]$state.consolePort, [int]$state.grpcPort, [int]$state.webPort, [int]$state.influxPort, [int]$state.adminApiPort) -Root $root -Label "服务端"
        $pgInUse = if ($state.pgMode -eq "bundled") { Test-PortListening ([int]$state.pgPort) } else { $false }
        if ($pgInUse) { Fail "TCP $($state.pgPort) 已被占用，内置 PostgreSQL 无法启动。请换 -PgPort。" }

        $plan = @"
Meerkat Monitor 服务端安装计划
  安装目录      $root
  版本          $($release.version)
  PostgreSQL    $(if ($state.pgMode -eq 'bundled') { "内置 $($state.pgPort) 端口（私有实例，数据在 $root\data\postgresql）" } else { "复用现有实例 $($state.pgHost):$($state.pgPort)，库名 $($state.pgDatabase)，账号 $($state.pgUser)" })
  InfluxDB      127.0.0.1:$($state.influxPort)   org=$($state.influxOrg) bucket=$($state.influxBucket) 保留 $(if ($state.influxRetentionDays) { "$($state.influxRetentionDays) 天" } else { "永久" })
  Collector     gRPC :$($state.grpcPort)   管理 API 127.0.0.1:$($state.adminApiPort)
  Web API       127.0.0.1:$($state.webPort)
  控制台        http://<本机IP>:$($state.consolePort)/
  中心地址      $($addresses -join ', ')（写入服务端证书 SAN，Agent 用它连接中心）
  本机 Agent    $(if ($Options.WithLocalAgent) { "安装（把服务端自己也作为被监控主机）" } else { "不安装" })
  防火墙        $(if ($state.firewall) { "放行 TCP $($state.consolePort) 与 $($state.grpcPort)" } else { "不改动" })
"@
        if ($autoAddress) { $plan += "`n  提示：未指定 -ServerAddress，自动使用了本机首个 IPv4；如需用域名或其它网卡地址，请加 -ServerAddress 重新执行。`n" }
        if (-not (Read-Confirmed $plan -Yes:([bool]$Options.Yes))) { Fail "已取消。" }
    }

    Add-MonitorDirectories @($paths.Root, $paths.Config, $paths.ServerConfig, $paths.Tasks, $paths.Data, $paths.Logs, $paths.TaskState, $paths.Backup, $paths.Bundle)
    # 安装目录本身保持继承来的权限，并显式给当前用户完全控制：initdb 会以"受限令牌"（未提权的当前用户）
    # 重新启动自己，需要能读取 app\postgresql 下的程序与 DLL。敏感目录（config / data / backup / logs）在安装收尾时统一收紧。
    Grant-DirectoryAccess $paths.Root ("*" + [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value) -NoRecurse
    $transcript = Join-Path $paths.Logs ("install-" + (Get-Date -Format "yyyyMMdd-HHmmss") + ".log")
    try { Start-Transcript -Path $transcript | Out-Null } catch { }
    $files = Get-ServerSecretFiles $paths
    $firstInstall = -not (Test-Path -LiteralPath $files.WebserverEnv)
    try {
        Write-Host "安装日志：$transcript"
        if ($resuming) { Assert-PortsFree -Ports @([int]$state.consolePort, [int]$state.grpcPort, [int]$state.webPort, [int]$state.influxPort, [int]$state.adminApiPort) -Root $root -Label "服务端" }
        Publish-PackageFiles $package.Dir $root
        $paths = Get-ServerPaths $root
        $files = Get-ServerSecretFiles $paths
        if ($state.pgMode -eq "bundled") {
            # PostgreSQL 以 NetworkService 身份运行，需要读取自己的程序文件（数据目录的权限在初始化时单独授予）。
            Grant-DirectoryAccess "$($paths.App)\postgresql" "NT AUTHORITY\NETWORK SERVICE" -ReadExecute
        }
        if ($resuming) { $state.updatedAt = Get-Date -Format "o" } else { $state.installedAt = Get-Date -Format "o" }
        $state.installState = "installing"
        Save-InstalledState $state

        Initialize-ServerPostgres $state $paths $Options

        # ---- 密钥：首次安装时生成；续装 / 升级时沿用
        $admin = Read-SecretTable $files.Admin
        $webEnv = Read-SecretTable $files.WebserverEnv
        $webEnv["WEBSERVER_JWT_SECRET"] = Get-EnsureSecret $webEnv "WEBSERVER_JWT_SECRET" 64
        $webEnv["WEBSERVER_SECRET_KEY"] = Get-EnsureSecret $webEnv "WEBSERVER_SECRET_KEY" 32
        # WEBSERVER_ADMIN_PASSWORD 非空时 webserver 每次启动都会把 admin 的密码重置成它，所以只在"第一次启动 webserver"
        # 之前写进环境变量文件，启动成功后立刻移除。三种情况需要写入：全新安装（生成随机密码）；
        # 上一次装到一半、webserver 还没启动过（沿用已生成的密码）；本次显式传了 -AdminPassword（用于重置密码）。
        $bootstrapPassword = ""
        if ($Options.AdminPassword) { $bootstrapPassword = [string]$Options.AdminPassword }
        elseif ($firstInstall) { $bootstrapPassword = New-RandomToken 12 }
        elseif ($webEnv["WEBSERVER_ADMIN_PASSWORD"]) { $bootstrapPassword = [string]$webEnv["WEBSERVER_ADMIN_PASSWORD"] }
        if ($bootstrapPassword) {
            if ($bootstrapPassword.Length -lt 6) { Fail "-AdminPassword 长度不能少于 6 位。" }
            $webEnv["WEBSERVER_ADMIN_PASSWORD"] = $bootstrapPassword
            Write-TextFile (Join-Path $paths.Config "INITIAL-ADMIN-PASSWORD.txt") ("admin / $bootstrapPassword`r`n（首次登录后请立即修改密码，并删除本文件）`r`n")
        }
        Save-SecretTable $files.WebserverEnv $webEnv
        Protect-Directory $paths.Secrets

        # 守护任务的启动参数与计划任务要先登记：下一步启动 InfluxDB 就是靠它拉起来的。
        Register-ServerTasks $state $paths
        Initialize-InfluxDb $state $paths
        Initialize-ServerCerts $state $paths
        Write-ServerConfigs $state $paths
        $state.thirdParty = Get-ThirdPartyVersions $paths
        if ($state.firewall) { Set-MonitorFirewallRules $state }
        # 续装时本机 Agent 可能已经登记过：重新写配置、重建计划任务与 Telegraf 服务（都是幂等的）。
        if ($state.localAgent) {
            $agentPaths = Get-AgentPaths $root
            Write-AgentConfigs $state $agentPaths $state.dbInputs @("http://127.0.0.1:$($state.webPort)/healthz")
            Test-TelegrafConfig $agentPaths.TelegrafExe (Join-Path $agentPaths.AgentConfig "telegraf.conf")
            Register-AgentTask $state $agentPaths
            Install-AgentTelegrafService $state $agentPaths
        }

        # ---- 启动并等待就绪
        if ($Options.AdminPassword) { Stop-MonitorComponent $state "webserver" }
        $null = Start-MonitorComponent $state "collector" 90
        $null = Start-MonitorComponent $state "webserver" 120
        $null = Start-MonitorComponent $state "console" 60

        # ---- 初始密码只在首次启动时注入：此后从环境变量文件里移除，避免每次重启都把 admin 密码重置回去
        $webEnv = Read-SecretTable $files.WebserverEnv
        $webEnv.Remove("WEBSERVER_ADMIN_PASSWORD")
        Save-SecretTable $files.WebserverEnv $webEnv
        Protect-Directory $paths.Secrets

        if ($state.localAgent) { Start-AgentComponents $state }
        elseif ($Options.WithLocalAgent) { Add-LocalAgentToServer $state $paths $Options }
        # 全部组件就绪后收紧敏感目录的权限。
        Protect-ServerDirectories $paths $state
        $state.installState = "ok"
        $state.updatedAt = Get-Date -Format "o"
        Save-InstalledState $state

        $passwordNote = ""
        if (-not $bootstrapPassword) { $passwordNote = "管理员密码沿用之前设置的（忘记时：.\install.ps1 -AdminPassword 新密码，会走一次升级流程并重置密码）" }
        $bundles = New-AgentBundlesAll $state $paths
        $bundlePath = $bundles[0]
        Show-ServerSummary $state $paths $bundlePath $bootstrapPassword $passwordNote
    }
    catch {
        Write-Bad "安装失败：$($_.Exception.Message)"
        if ($state) { try { Save-InstalledState $state } catch { } }
        Write-WarnM "修复上面的问题后重新执行本脚本即可接着完成（已生成的数据、证书、密钥都会沿用）。"
        throw
    }
    finally {
        try { Stop-Transcript | Out-Null } catch { }
    }
}

# Protect-ServerDirectories 收紧敏感目录的权限（只留 SYSTEM 与管理员；各目录下已有的显式授权——
# 例如 PostgreSQL 数据目录与日志目录给 NetworkService 的权限——不受影响）：
#   config   密钥、CA 私钥、Agent 证书        data    PostgreSQL / InfluxDB 数据、Agent 积压队列
#   backup   升级前的程序与配置、数据库导出    bundle  Agent 分发包（含客户端证书）      logs  运行日志
# app 目录不收紧：initdb 会以"受限令牌"（未提权的当前用户）重新启动自己，需要能读取程序文件与 DLL。
function Protect-ServerDirectories {
    param($Paths, $State)
    foreach ($dir in @($Paths.Config, $Paths.Data, $Paths.Backup, $Paths.Bundle, $Paths.Logs)) {
        if (Test-Path -LiteralPath $dir) { Protect-Directory $dir }
    }
    if ([string]$State.pgMode -eq "bundled") {
        # PostgreSQL 以 NetworkService 身份运行：它要穿过 data 与 logs 目录才能到达自己的数据目录和日志目录
        #（这两个目录已有各自的显式授权）。系统默认的"跳过遍历检查"权限通常已经够用，这里再显式授予穿过权限。
        foreach ($dir in @($Paths.Data, $Paths.Logs)) {
            $null = Invoke-Native "icacls.exe" @($dir, "/grant", "NT AUTHORITY\NETWORK SERVICE:(RX)") -Quiet -SuccessMaxExitCode 0
        }
    }
}

# Add-LocalAgentToServer 把服务端自己也注册为一台被监控主机（复用 Agent 安装逻辑，目录仍在服务端根下）。
function Add-LocalAgentToServer {
    param($State, $Paths, $Options)
    $agentPaths = Get-AgentPaths $State.root
    Assert-PortsFree -Ports @([int]$State.metricsPort, [int]$State.healthPort) -Root $State.root -Label "本机 Agent"
    Write-Step "安装本机 Agent（把服务端自己也纳入监控）"
    $admin = Read-SecretTable (Get-ServerSecretFiles $Paths).Admin
    $app = $admin["pgApp"]
    $dbInputs = [ordered]@{
        postgres = "postgres://$($app["user"]):$($app["password"])@127.0.0.1:$($State.pgPort)/$($app["database"])?sslmode=$($State.pgSslMode)"
        mysql = [string]$Options.MysqlDsn
        redis = $(if ($State.redisAddr) { "tcp://" + ($State.redisAddr -replace '^tcp://') } else { "" })
        redisPassword = [string]$State.redisPassword
    }
    $State["localAgent"] = $true
    $State["agentVersion"] = $State.version
    $State["serverAddress"] = "127.0.0.1"
    $State["metricsPort"] = $(if ($Options.MetricsPort) { [int]$Options.MetricsPort } else { 9510 })
    $State["healthPort"] = $(if ($Options.HealthPort) { [int]$Options.HealthPort } else { 9511 })
    $State["environment"] = $(if ($Options.Environment) { [string]$Options.Environment } else { "production" })
    $State["site"] = $(if ($Options.Site) { [string]$Options.Site } else { "local" })
    $State["agentRole"] = $(if ($Options.Role) { [string]$Options.Role } else { "server" })
    Assert-MonitorLabel $State["environment"] "environment"; Assert-MonitorLabel $State["site"] "site"; Assert-MonitorLabel $State["agentRole"] "role"
    $State["reportIp"] = [string]$Options.ReportIp
    $State["dbInputs"] = $dbInputs
    $State["agentId"] = Resolve-AgentId $State ([string]$Options.AgentId) $agentPaths
    $components = @($State.components)
    foreach ($name in @("agent", "telegraf")) { if ($components -notcontains $name) { $components += $name } }
    $State["components"] = $components
    Save-InstalledState $State
    Add-MonitorDirectories @($agentPaths.AgentConfig, $agentPaths.StateDir, $agentPaths.BufferDir)
    Write-AgentConfigs $State $agentPaths $dbInputs @("http://127.0.0.1:$($State.webPort)/healthz")
    Test-TelegrafConfig $agentPaths.TelegrafExe (Join-Path $agentPaths.AgentConfig "telegraf.conf")
    Register-AgentTask $State $agentPaths
    Install-AgentTelegrafService $State $agentPaths
    Start-AgentComponents $State
    Write-Ok "本机 Agent 已加入监控（agent_id=$($State.agentId)）"
}

# New-AgentBundlesAll 生成两平台的 Agent 分发包（Windows zip + Linux tar.gz）。
# Linux 载荷来自服务端包内嵌的 app\agent-linux；没有内嵌时跳过并提示。
function New-AgentBundlesAll {
    param($State, $Paths)
    $result = @(New-AgentBundle $State $Paths)
    if (Test-Path -LiteralPath (Join-Path $Paths.App "agent-linux\install.sh")) {
        $result += @(New-AgentBundleLinux $State $Paths)
    }
    else {
        Write-WarnM "本服务端包没有内嵌 Linux Agent 载荷：Linux Agent 请使用发布产物里的 monitor-agent-*-linux-x64.tar.gz + --certs-dir 安装。"
    }
    return $result
}

# ------------------------------------------------------------------ 升级
# Test-ServerStackHealth 等待除 telegraf 外的所有组件就绪，返回未就绪组件名（空数组表示全部正常）。
function Test-ServerStackHealth {
    param($State, [int]$TimeoutSec = 150)
    $pending = New-Object System.Collections.Generic.List[string]
    foreach ($name in (Get-MonitorComponents $State)) {
        if ($name -ne "telegraf") { $pending.Add($name) }
    }
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    while ($pending.Count -gt 0 -and (Get-Date) -lt $deadline) {
        foreach ($name in @($pending.ToArray())) {
            if ((Get-MonitorHealth $State $name).Ok) { $null = $pending.Remove($name) }
        }
        if ($pending.Count -gt 0) { Start-Sleep -Seconds 2 }
    }
    return $pending.ToArray()
}

function Update-Server {
    param($State, [string]$PackageDir, [hashtable]$Options)
    $paths = Get-ServerPaths $State.root
    $package = Resolve-PackageDir $PackageDir "server"
    Assert-PayloadIntegrity $package.Dir $package.Release -SkipVerify:([bool]$Options.SkipVerify)
    $targetVersion = [string]$package.Release.version
    $compare = Compare-VersionString $targetVersion ([string]$State.version)
    $relation = switch ($compare) { -1 { "（降级）" } 0 { "（同版本，仅修复程序文件）" } default { "" } }
    Write-Host ""
    Write-Host "服务端升级：$($State.version)  ->  $targetVersion $relation"
    Write-Host "安装目录：$($State.root)"
    $message = @"
升级会依次：导出数据库 -> 停止服务 -> 备份当前程序与配置 -> 替换程序文件 -> 重新启动并做健康检查。
中断约 1~3 分钟（Agent 端会把这段时间的指标缓存在本地，恢复后自动补传）。
配置文件、证书、密钥、时序数据都会保留；手工修改过的配置不会被覆盖。
升级后健康检查不通过时会自动回滚到升级前的版本。
"@
    if (-not (Read-Confirmed $message -Yes:([bool]$Options.Yes))) { Fail "已取消。" }

    $id = "pre-upgrade-" + (Get-Date -Format "yyyyMMdd-HHmmss")
    $backupDir = Join-Path $paths.Backup $id
    Add-MonitorDirectories @($backupDir)
    Protect-Directory $paths.Backup
    $transcript = Join-Path $paths.Logs ("upgrade-" + (Get-Date -Format "yyyyMMdd-HHmmss") + ".log")
    $thirdPartyNote = @()
    try { Start-Transcript -Path $transcript | Out-Null } catch { }
    $files = Get-ServerSecretFiles $paths
    # 显式给了 -AdminPassword：借升级重启 webserver 的机会把 admin 的密码重置成这个值（忘记密码时的找回办法）。
    $resetAdminPassword = ""
    if ($Options.AdminPassword) {
        $resetAdminPassword = [string]$Options.AdminPassword
        if ($resetAdminPassword.Length -lt 6) { Fail "-AdminPassword 长度不能少于 6 位。" }
        $webEnv = Read-SecretTable $files.WebserverEnv
        $webEnv["WEBSERVER_ADMIN_PASSWORD"] = $resetAdminPassword
        Save-SecretTable $files.WebserverEnv $webEnv
    }
    try {
        # ---- 1. 数据库导出（服务还在跑，PostgreSQL 保持运行）
        if ($Options.SkipDbBackup) { Write-WarnM "已跳过数据库导出（-SkipDbBackup）" }
        else {
            Write-Step "导出数据库"
            try { Backup-ServerDatabase $State $paths (Join-Path $backupDir "database.dump") }
            catch {
                Write-Bad $_.Exception.Message
                Fail "数据库导出失败，已中止升级（未做任何改动）。确认数据库正常后重试，或确认不需要数据库备份时加 -SkipDbBackup。"
            }
        }
        Save-JsonObject (Join-Path $backupDir "backup.json") ([ordered]@{ id = $id; kind = "server"; fromVersion = $State.version; toVersion = $targetVersion; createdAt = (Get-Date -Format "o") })

        # ---- 2. 停止服务。内置 PostgreSQL 也一起停：它的程序文件在 app\postgresql 下，不停掉的话正在被
        #      占用的 exe / dll 没法被新包替换（数据库导出已经在第 1 步完成）。
        Stop-MonitorStack $State -IncludePostgres
        Write-Step "备份当前程序与配置到 $backupDir"
        Copy-Tree $paths.App (Join-Path $backupDir "app")
        Copy-Tree $paths.Config (Join-Path $backupDir "config")
        foreach ($name in @("monitor.ps1", "monitor.cmd")) { Copy-Item -LiteralPath (Join-Path $paths.Root $name) -Destination (Join-Path $backupDir $name) -Force }

        # ---- 3. 替换程序文件
        Publish-PackageFiles $package.Dir $State.root
        $paths = Get-ServerPaths $State.root
        if ($State.pgMode -eq "bundled") { Grant-DirectoryAccess "$($paths.App)\postgresql" "NT AUTHORITY\NETWORK SERVICE" -ReadExecute }
        $thirdPartyNote = Protect-ThirdPartyOnUpgrade $paths $backupDir ([bool]$Options.UpgradeThirdParty)

        # ---- 4. 配置与任务
        $State.installState = "upgrading"
        $State.version = $targetVersion
        $State.agentVersion = $targetVersion
        $State.updatedAt = Get-Date -Format "o"
        $State.thirdParty = Get-ThirdPartyVersions $paths
        Write-ServerConfigs $State $paths
        Register-ServerTasks $State $paths
        if ($State.firewall) { Set-MonitorFirewallRules $State }
        if ($State.localAgent) {
            $agentPaths = Get-AgentPaths $State.root
            Write-AgentConfigs $State $agentPaths $State.dbInputs @("http://127.0.0.1:$($State.webPort)/healthz")
            Test-TelegrafConfig $agentPaths.TelegrafExe (Join-Path $agentPaths.AgentConfig "telegraf.conf")
            Register-AgentTask $State $agentPaths
            Install-AgentTelegrafService $State $agentPaths
        }
        Save-InstalledState $State

        # ---- 5. 启动并校验
        Start-MonitorStack $State -IncludePostgres
        $failed = @(Test-ServerStackHealth $State 150)
        if ($failed.Count -gt 0) { throw "升级后以下组件未通过健康检查：$($failed -join ', ')" }
        if ($resetAdminPassword) {
            # 密码只在这一次启动时注入；再留在环境变量文件里的话，以后每次重启都会把 admin 密码重置回去。
            $webEnv = Read-SecretTable $files.WebserverEnv
            $webEnv.Remove("WEBSERVER_ADMIN_PASSWORD")
            Save-SecretTable $files.WebserverEnv $webEnv
            Protect-Directory $paths.Secrets
            Write-Ok "管理员 admin 的密码已重置为 -AdminPassword 指定的值"
        }
        Protect-ServerDirectories $paths $State
        $State.installState = "ok"
        Save-InstalledState $State
    }
    catch {
        Write-Bad "升级失败：$($_.Exception.Message)"
        Write-WarnM "正在回滚到升级前的程序与配置……"
        try {
            Stop-MonitorStack $State -IncludePostgres
            Copy-Tree (Join-Path $backupDir "app") $paths.App -Mirror
            Copy-Tree (Join-Path $backupDir "config") $paths.Config -Mirror
            foreach ($name in @("monitor.ps1", "monitor.cmd")) { Copy-Item -LiteralPath (Join-Path $backupDir $name) -Destination (Join-Path $paths.Root $name) -Force }
            $restored = Read-InstalledState $State.root
            Start-MonitorStack $restored -IncludePostgres
            $null = Test-ServerStackHealth $restored 150
            Write-Ok "已回滚到 $($restored.version) 并恢复运行"
        }
        catch { Write-Bad "回滚后仍未能完全恢复：$($_.Exception.Message)。请执行 monitor.cmd status 查看状态，或用 monitor.cmd rollback -To $id 重试。" }
        Fail "升级未完成，已恢复到升级前状态。备份目录：$backupDir"
    }
    finally {
        try { Stop-Transcript | Out-Null } catch { }
    }
    foreach ($note in $thirdPartyNote) { Write-WarnM $note }
    Remove-OldBackups $State $paths.Backup
    # 升级时才选择"把服务端自己也纳入监控"（或之前没装成本机 Agent）的情况。
    if ([bool](Get-MapValue $Options "WithLocalAgent") -and -not $State.localAgent) {
        Add-LocalAgentToServer $State $paths $Options
        Save-InstalledState $State
    }
    $bundles = New-AgentBundlesAll $State $paths
    $bundlePath = $bundles[0]
    Write-Ok "服务端已升级到 $targetVersion"
    Write-Host ""
    Write-Host "Agent 分发包已按新版本重新生成：" -ForegroundColor Cyan
    foreach ($bundle in $bundles) { Write-Host "  $bundle" }
    Write-Host "各 Agent 机器升级：把新包拷过去，执行  monitor.cmd / monitor.sh upgrade -Package <新包>"
    Write-Host ""
}

# Protect-ThirdPartyOnUpgrade 升级时默认保留机器上已有的第三方组件（InfluxDB / nginx / Telegraf / PostgreSQL）版本，
# 只有显式加 -UpgradeThirdParty 才一并替换；PostgreSQL 主版本不同时永远保留旧版（跨主版本需要专门迁移）。
function Protect-ThirdPartyOnUpgrade {
    param($Paths, [string]$BackupDir, [bool]$UpgradeThirdParty)
    $notes = New-Object System.Collections.Generic.List[string]
    $items = @(
        @{ Name = "InfluxDB"; Rel = "influxdb\influxd.exe" },
        @{ Name = "nginx"; Rel = "nginx\nginx.exe" },
        @{ Name = "Telegraf"; Rel = "agent\telegraf.exe" }
    )
    $oldPgMajor = Get-PostgresMajorVersion (Join-Path $BackupDir "app\postgresql\bin")
    $newPgMajor = Get-PostgresMajorVersion $Paths.PgBin
    if ($oldPgMajor -gt 0 -and $newPgMajor -gt 0 -and $oldPgMajor -ne $newPgMajor) {
        Copy-Tree (Join-Path $BackupDir "app\postgresql") $Paths.PgBin.Substring(0, $Paths.PgBin.Length - 4) -Mirror
        $notes.Add("新包里的 PostgreSQL 是 $newPgMajor 主版本，与当前的 $oldPgMajor 不同，已保留当前版本。跨主版本升级需要单独迁移数据目录，请参考 PostgreSQL 官方的 pg_upgrade 流程。")
    }
    foreach ($item in $items) {
        $oldFile = Join-Path (Join-Path $BackupDir "app") $item.Rel
        $newFile = Join-Path $Paths.App $item.Rel
        if (-not (Test-Path -LiteralPath $oldFile) -or -not (Test-Path -LiteralPath $newFile)) { continue }
        if ((Get-FileSha256 $oldFile) -eq (Get-FileSha256 $newFile)) { continue }
        if ($UpgradeThirdParty) { $notes.Add("$($item.Name) 已随本次升级一并更新。"); continue }
        Copy-Item -LiteralPath $oldFile -Destination $newFile -Force
        $notes.Add("新包里的 $($item.Name) 与当前版本不同，已保留当前版本；如需一并升级请加 -UpgradeThirdParty。")
    }
    return $notes.ToArray()
}

# ------------------------------------------------------------------ 回滚 / 备份
function Get-ServerUpgradeBackups {
    param([string]$BackupDir)
    $result = New-Object System.Collections.Generic.List[object]
    if (-not (Test-Path -LiteralPath $BackupDir)) { return $result.ToArray() }
    foreach ($dir in @(Get-ChildItem -LiteralPath $BackupDir -Directory | Where-Object { $_.Name -match '^pre-upgrade-' } | Sort-Object Name -Descending)) {
        $meta = ConvertTo-MonitorHashtable (Read-JsonObject (Join-Path $dir.FullName "backup.json"))
        $result.Add([pscustomobject]@{ Id = $dir.Name; Path = $dir.FullName; FromVersion = [string](Get-MapValue $meta "fromVersion"); ToVersion = [string](Get-MapValue $meta "toVersion") })
    }
    return $result.ToArray()
}

function Invoke-ServerRollback {
    param($State, [string]$BackupId, [switch]$RestoreDatabase, [switch]$Yes)
    $paths = Get-ServerPaths $State.root
    $backups = @(Get-ServerUpgradeBackups $paths.Backup)
    if ($backups.Count -eq 0) { Fail "没有可用的升级备份（$($paths.Backup)）。" }
    $target = $null
    if ($BackupId) { $target = @($backups | Where-Object { $_.Id -eq $BackupId -or $_.Id -match [regex]::Escape($BackupId) }) | Select-Object -First 1 }
    else { $target = $backups[0] }
    if (-not $target) { Fail "找不到备份「$BackupId」。可用备份：`n   " + (($backups | ForEach-Object { "$($_.Id)  ($($_.ToVersion) -> $($_.FromVersion))" }) -join "`n   ") }
    $message = @"
将把程序与配置恢复到升级前：$($target.FromVersion)（当前 $($State.version)）
  备份目录   $($target.Path)
  恢复数据库 $(if ($RestoreDatabase) { "是——当前数据库里的数据会被备份时刻的数据覆盖！" } else { "否（保留当前数据）" })
执行过程会停止服务 1~2 分钟。
"@
    if (-not (Read-Confirmed $message -Yes:$Yes)) { Fail "已取消。" }
    # PostgreSQL 的程序文件也在 app\ 下，要先停掉才能被回滚覆盖；需要恢复数据库时再把它单独先拉起来。
    Stop-MonitorStack $State -IncludePostgres
    Write-Step "恢复程序与配置"
    Copy-Tree (Join-Path $target.Path "app") $paths.App -Mirror
    Copy-Tree (Join-Path $target.Path "config") $paths.Config -Mirror
    foreach ($name in @("monitor.ps1", "monitor.cmd")) { Copy-Item -LiteralPath (Join-Path $target.Path $name) -Destination (Join-Path $paths.Root $name) -Force }
    $restored = Read-InstalledState $State.root
    Protect-ServerDirectories $paths $restored
    if ([string]$State.pgMode -eq "bundled") { $null = Start-MonitorComponent $restored "postgresql" 90 }
    if ($RestoreDatabase) { Restore-ServerDatabase $restored $paths (Join-Path $target.Path "database.dump") }
    Start-MonitorStack $restored -IncludePostgres
    $failed = @(Test-ServerStackHealth $restored 150)
    if ($failed.Count -gt 0) { Fail "回滚后以下组件未就绪：$($failed -join ', ')。请执行 monitor.cmd status 并查看日志。" }
    Write-Ok "已回滚到 $($restored.version)"
}

function Invoke-ServerBackup {
    param($State, [string]$OutputDir)
    $paths = Get-ServerPaths $State.root
    $id = "manual-" + (Get-Date -Format "yyyyMMdd-HHmmss")
    $target = if ($OutputDir) { Join-Path ([System.IO.Path]::GetFullPath($OutputDir)) $id } else { Join-Path $paths.Backup $id }
    Add-MonitorDirectories @($target)
    Protect-Directory $target
    Copy-Tree $paths.Config (Join-Path $target "config")
    Backup-ServerDatabase $State $paths (Join-Path $target "database.dump")
    $bundle = New-AgentBundle $State $paths
    Write-Ok "备份完成：$target"
    Write-Host "  包含：config\（配置、证书、密钥——请妥善保管）与 database.dump（元数据、账号、告警规则）"
    Write-Host "  不含：InfluxDB 时序数据（体量大，需要时请停服后直接复制 data\influxdb 目录）"
}

# ------------------------------------------------------------------ 卸载
function Remove-Server {
    param($State, [hashtable]$Options)
    $paths = Get-ServerPaths $State.root
    $purge = [bool]$Options.Purge
    $message = @"
将卸载 Meerkat Monitor 服务端：$($State.root)
  会移除   计划任务、Telegraf 服务、内置 PostgreSQL 服务注册、防火墙规则、app 目录、管理脚本
  会保留   config\（配置、证书、密钥）  data\（全部数据）  logs\  backup\
$(if ($purge) { "  -Purge   同时删除整个安装目录（包括 config 与 data 里的全部数据，不可恢复）！" } else { "  如需连同配置与数据一并删除，请加 -Purge。" })
"@
    if (-not (Read-Confirmed $message -Yes:([bool]$Options.Yes))) { Fail "已取消。" }
    if ($purge) {
        $dataNote = "时序数据、PostgreSQL 数据库、证书与密钥都将被删除，且无法恢复。"
        $answer = if ($Options.Yes) { "yes" } else { Read-Host "再次确认：输入 yes 删除 $((Get-MonitorComponents $State).Count) 个组件的全部数据" }
        if ($answer -notmatch '^yes$') { Fail "已取消。" }
        Write-WarnM $dataNote
    }
    # 留下 installed.json 并标记为 uninstalled：之后在保留的配置与数据上重新运行 install.ps1 时，
    # 安装器据此走"续装"流程而不是升级流程（程序文件、计划任务、服务都已经不在了）。
    try { $State.installState = "uninstalled"; Save-InstalledState $State } catch { }
    Stop-MonitorStack $State -IncludePostgres
    foreach ($name in @("console", "webserver", "collector", "influxdb")) { $null = Unregister-MonitorTask (Get-MonitorTaskName $name) $State.namePrefix }
    if ($State.localAgent) {
        if (Test-Path -LiteralPath $paths.TelegrafExe) {
            $service = [string]$State.telegrafService
            if (Test-WindowsService $service) { $null = Invoke-Native $paths.TelegrafExe @("--service-name", $service, "service", "uninstall") }
        }
        $null = Unregister-MonitorTask "Agent" $State.namePrefix
    }
    Remove-TaskFolderIfEmpty $State.namePrefix
    if ($State.pgMode -eq "bundled" -and (Test-WindowsService ([string]$State.pgService))) {
        $null = Invoke-Native (Join-Path $paths.PgBin "pg_ctl.exe") @("unregister", "-N", [string]$State.pgService)
        Write-Ok "已注销 PostgreSQL 服务 $($State.pgService)"
    }
    Set-MonitorFirewallRules $State -Remove
    if ($purge) {
        Start-Sleep -Seconds 2
        # 清空目录但保留入口脚本（外层 cmd 还在读），入口脚本由后台进程延迟删除。
        Remove-TreeExceptMonitorEntry $State.root
        Remove-MonitorEntryScripts $State.root
        Write-Ok "已删除整个安装目录 $($State.root)"
    }
    else {
        Remove-TreeRobust $paths.App
        Remove-MonitorEntryScripts $State.root
        Write-Ok "已移除程序文件；配置与数据保留在 $($State.root)（config\、data\、logs\、backup\）"
    }
    Write-Ok "服务端已卸载"
}

# ------------------------------------------------------------------ Agent 分发包
# New-AgentBundle 用服务端自己的程序文件 + 签发好的 Agent 证书，组装一个"开箱即用"的 Agent 分发包。
# 被监控机器拿到它后只需要跑 install.ps1，不用再单独拷证书。
function New-AgentBundle {
    param($State, $Paths)
    Write-Step "生成 Agent 分发包"
    $name = "monitor-agent-$($State.version)-win-x64"
    $staging = Join-Path $Paths.Bundle ("staging-" + [guid]::NewGuid().ToString("N"))
    $packageDir = Join-Path $staging $name
    $lib = Join-Path $packageDir "lib"
    try {
        Add-MonitorDirectories @($lib, "$lib\templates\agent", "$packageDir\payload\agent", "$packageDir\certs", "$packageDir\docs")
        foreach ($file in @("common.ps1", "package.ps1", "stack.ps1", "doctor.ps1", "setup-agent.ps1", "supervise.ps1", "Supervisor.cs")) {
            Copy-Item -LiteralPath (Join-Path $Paths.Lib $file) -Destination (Join-Path $lib $file) -Force
        }
        foreach ($file in @(Get-ChildItem -LiteralPath (Join-Path $Paths.Lib "templates\agent") -File)) {
            Copy-Item -LiteralPath $file.FullName -Destination (Join-Path $lib ("templates\agent\" + $file.Name)) -Force
        }
        if (Test-Path -LiteralPath (Join-Path $Paths.Lib "docs")) {
            Copy-Tree (Join-Path $Paths.Lib "docs") (Join-Path $packageDir "docs")
        }
        Copy-Item -LiteralPath (Join-Path $Paths.Root "monitor.ps1") -Destination (Join-Path $packageDir "monitor.ps1") -Force
        Copy-Item -LiteralPath (Join-Path $Paths.Root "monitor.cmd") -Destination (Join-Path $packageDir "monitor.cmd") -Force
        # Agent 的安装入口来自服务端包的 lib\agent（打包时放进去的）。
        foreach ($file in @("install.ps1", "install.cmd")) {
            $entry = Join-Path $Paths.Lib "agent\$file"
            if (Test-Path -LiteralPath $entry) { Copy-Item -LiteralPath $entry -Destination (Join-Path $packageDir $file) -Force }
            elseif ($file -eq "install.ps1") { Fail "找不到 Agent 安装入口 $entry：请用完整的服务端发布包重新执行一次升级（monitor.cmd upgrade）。" }
        }
        foreach ($file in @("monitor-agent.exe", "telegraf.exe")) {
            Copy-Item -LiteralPath (Join-Path $Paths.App "agent\$file") -Destination (Join-Path $packageDir "payload\agent\$file") -Force
        }
        # 只放 Agent 需要的三张证书；CA 私钥与服务端证书绝不出服务端。
        foreach ($file in @("ca.pem", "client.pem", "client-key.pem")) {
            Copy-Item -LiteralPath (Join-Path $Paths.Certs $file) -Destination (Join-Path $packageDir "certs\$file") -Force
        }
        $external = @($State.serverAddresses | Where-Object { $_ -ne "localhost" -and $_ -ne "127.0.0.1" })
        $defaultAddress = if ($external.Count -gt 0) { $external[0] } else { @($State.serverAddresses)[0] }
        $certInfo = Get-CertificateInfo (Join-Path $Paths.Certs "server.pem")
        Save-JsonObject (Join-Path $packageDir "bundle.json") ([ordered]@{
                serverAddress = $defaultAddress; grpcPort = [int]$State.grpcPort; serverVersion = $State.version
                serverAddresses = @($State.serverAddresses); serverCertNotAfter = $certInfo.NotAfter.ToString("yyyy-MM-dd")
                issuedAt = (Get-Date -Format "o")
            })
        $files = @(New-ReleaseManifest $packageDir @("payload", "certs", "lib", "docs", "install.ps1", "install.cmd", "monitor.ps1", "monitor.cmd", "bundle.json"))
        Save-JsonObject (Join-Path $packageDir "release.json") ([ordered]@{
                role = "agent"; version = $State.version; builtAt = (Get-Date -Format "o"); files = $files
            })
        $zip = New-ZipFromDirectory $packageDir (Join-Path $Paths.Bundle "$name.zip")
        Write-Ok "Agent 分发包：$zip（$([int]((Get-Item -LiteralPath $zip).Length / 1MB)) MB）"
        return $zip
    }
    finally {
        Remove-TreeRobust $staging
    }
}

# New-AgentBundleLinux —— 组装 Linux Agent 分发包（tar.gz）。
# 载荷来自服务端包内嵌的 app\agent-linux（打包时放进去的完整 Linux Agent 包目录），
# 证书与中心地址在生成时注入；Linux 侧的可执行权限由包内 install.sh / monitor.sh 自行 chmod 保证。
function New-AgentBundleLinux {
    param($State, $Paths)
    $src = Join-Path $Paths.App "agent-linux"
    if (-not (Test-Path -LiteralPath (Join-Path $src "install.sh"))) {
        Fail "本服务端包没有内嵌 Linux Agent 载荷（app\agent-linux）。请用完整的服务端发布包重新升级（monitor.cmd upgrade），Linux Agent 改用发布产物里的 monitor-agent-*-linux-x64.tar.gz + --certs-dir 安装。"
    }
    $name = "monitor-agent-$($State.version)-linux-x64"
    $staging = Join-Path $Paths.Bundle ("staging-" + [guid]::NewGuid().ToString("N"))
    $packageDir = Join-Path $staging $name
    try {
        Add-MonitorDirectories @($packageDir)
        Copy-Tree $src $packageDir -Mirror
        Remove-TreeRobust (Join-Path $packageDir "certs")
        Add-MonitorDirectories @((Join-Path $packageDir "certs"))
        foreach ($file in @("ca.pem", "client.pem", "client-key.pem")) {
            Copy-Item -LiteralPath (Join-Path $Paths.Certs $file) -Destination (Join-Path $packageDir "certs\$file") -Force
        }
        $external = @($State.serverAddresses | Where-Object { $_ -ne "localhost" -and $_ -ne "127.0.0.1" })
        $defaultAddress = if ($external.Count -gt 0) { $external[0] } else { @($State.serverAddresses)[0] }
        $certInfo = Get-CertificateInfo (Join-Path $Paths.Certs "server.pem")
        Save-JsonObject (Join-Path $packageDir "bundle.json") ([ordered]@{
                serverAddress = $defaultAddress; grpcPort = [int]$State.grpcPort; serverVersion = $State.version
                serverAddresses = @($State.serverAddresses); serverCertNotAfter = $certInfo.NotAfter.ToString("yyyy-MM-dd")
                issuedAt = (Get-Date -Format "o")
            })
        $files = @(New-ReleaseManifest $packageDir @("payload", "lib", "docs", "certs", "install.sh", "monitor.sh", "bundle.json"))
        Save-JsonObject (Join-Path $packageDir "release.json") ([ordered]@{
                role = "agent"; version = $State.version; builtAt = (Get-Date -Format "o"); files = $files
            })
        $tarOut = Join-Path $Paths.Bundle "$name.tar.gz"
        if (Test-Path -LiteralPath $tarOut) { Remove-Item -LiteralPath $tarOut -Force }
        $tarExe = Join-Path $env:SystemRoot "System32\tar.exe"
        if (-not (Test-Path -LiteralPath $tarExe)) { Fail "找不到 tar.exe（Windows 10 / Server 2019 自带）。无法生成 Linux 分发包。" }
        $null = Invoke-Native $tarExe @("-czf", $tarOut, "-C", $staging, $name) -CaptureOutput
        if (-not (Test-Path -LiteralPath $tarOut)) { Fail "Linux Agent 分发包生成失败。" }
        Write-Ok "Agent 分发包（Linux）：$tarOut（$([int]((Get-Item -LiteralPath $tarOut).Length / 1MB)) MB）"
        return $tarOut
    }
    finally {
        Remove-TreeRobust $staging
    }
}

# ------------------------------------------------------------------ 证书重签
# Invoke-CertReissue 重新签发整套证书（CA 一并更换），用于证书到期或中心地址变化。
# 换 CA 之后旧证书全部失效，所以所有 Agent 都必须更新证书才能重新上报。
function Invoke-CertReissue {
    param($State, [string]$NewAddresses, [switch]$Yes)
    $paths = Get-ServerPaths $State.root
    $addresses = @($State.serverAddresses)
    if ($NewAddresses) {
        $addresses = @($NewAddresses -split '[,;\s]+' | Where-Object { $_.Trim() })
        $State.serverAddresses = $addresses
    }
    $sans = Resolve-ServerAddresses $addresses
    $message = @"
重新签发 mTLS 证书，服务端 SAN：DNS=$($sans.Dns -join ',')  IP=$($sans.Ips -join ',')
注意：CA 会一并更换。Collector 重启之后，所有 Agent 手里的旧证书立即失效——
必须给每一台 Agent 更新证书（monitor.cmd upgrade -Package <新 Agent 包.zip> -WithCerts）它们才能重新上报。
请安排在可以批量更新 Agent 的时间执行。
"@
    if (-not (Read-Confirmed $message -Yes:$Yes)) { Fail "已取消。" }
    $certBackup = Join-Path $paths.Backup ("certs-" + (Get-Date -Format "yyyyMMdd-HHmmss"))
    Add-MonitorDirectories @($certBackup)
    Protect-Directory $paths.Backup
    Copy-Tree $paths.Certs $certBackup
    # 先停 Agent（看护者）再停 Telegraf，否则 Agent 会把 Telegraf 重新拉起。
    Stop-MonitorComponent $State "agent"
    Stop-MonitorComponent $State "telegraf"
    Stop-MonitorComponent $State "collector"
    try {
        foreach ($name in @("ca.pem", "ca-key.pem", "server.pem", "server-key.pem", "client.pem", "client-key.pem")) {
            Remove-Item -LiteralPath (Join-Path $paths.Certs $name) -Force -ErrorAction SilentlyContinue
        }
        $code = Invoke-Native $paths.Certgen @("-out", $Paths.Certs, "-dns", ($sans.Dns -join ","), "-ip", ($sans.Ips -join ","))
        if ($code -ne 0) { Fail "证书签发失败（退出码 $code）。" }
        Protect-Directory $paths.Certs
        $State.updatedAt = Get-Date -Format "o"
        Save-InstalledState $State
        $null = Start-MonitorComponent $State "collector" 90
        if ($State.localAgent) {
            $null = Start-MonitorComponent $State "agent" 60
            $null = Start-MonitorComponent $State "telegraf" 60
        }
        $bundles = New-AgentBundlesAll $State $paths
        $bundlePath = $bundles[0]
        Write-Ok "证书已重新签发，有效期至 $((Get-CertificateInfo (Join-Path $paths.Certs 'server.pem')).NotAfter.ToString('yyyy-MM-dd'))"
        Write-Host "新的 Agent 分发包（含新证书）：" -ForegroundColor Cyan
        foreach ($bundle in $bundles) { Write-Host "  $bundle" }
        Write-Host "已安装的 Agent 更新证书：monitor.cmd / monitor.sh upgrade -Package <上面的包> -WithCerts"
    }
    catch {
        Write-Bad "重签失败：$($_.Exception.Message)。正在恢复旧证书……"
        Copy-Tree $certBackup $paths.Certs -Mirror
        $null = Start-MonitorComponent $State "collector" 90
        throw
    }
}
