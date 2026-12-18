#requires -Version 5.1
<#
.SYNOPSIS
    Meerkat Monitor 一键部署公共函数库（服务端 / Agent 的安装、管理、升级脚本共用）。

.DESCRIPTION
    由 install.ps1 / monitor.ps1 以点 sourcing 方式加载，自身不执行任何动作。
    调用方需先设置：$ErrorActionPreference = "Stop"。

    约定：
      - 所有写出的文本文件一律 UTF-8 无 BOM（Go 程序、nginx、Telegraf 都按无 BOM 读取）；
      - 计划任务统一放在 "\Meerkat Monitor" 文件夹下，以 SYSTEM 身份、开机触发；
      - 进程一律通过 supervise.ps1 托管（崩溃自拉起、日志滚动），不直接注册为服务。

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>

# ------------------------------------------------------------------ 输出
function Write-Step { param([string]$Message) Write-Host ""; Write-Host "==> $Message" -ForegroundColor Cyan }
function Write-Ok   { param([string]$Message) Write-Host "[OK ] $Message" -ForegroundColor Green }
function Write-Note { param([string]$Message) Write-Host "[INFO] $Message" -ForegroundColor Gray }
function Write-WarnM { param([string]$Message) Write-Host "[WARN] $Message" -ForegroundColor Yellow }
function Write-Bad  { param([string]$Message) Write-Host "[FAIL] $Message" -ForegroundColor Red }

# 统一的失败出口：抛出带中文提示的终止错误，由入口脚本的最外层 catch 打印并 exit 1。
function Fail {
    param([string]$Message)
    throw $Message
}

# ------------------------------------------------------------------ 文本 / 编码
$script:MonUtf8 = New-Object System.Text.UTF8Encoding $false

# Read-TextFile 以 UTF-8 读取文本（Windows PowerShell 5.1 的 Get-Content 对无 BOM 文件会按 ANSI 解码，中文会乱码）。
function Read-TextFile {
    param([Parameter(Mandatory = $true)][string]$Path)
    return [System.IO.File]::ReadAllText($Path, [System.Text.Encoding]::UTF8)
}

# Write-TextFile 以 UTF-8 无 BOM 写出文本。
function Write-TextFile {
    param([Parameter(Mandatory = $true)][string]$Path, [Parameter(Mandatory = $true)][AllowEmptyString()][string]$Text)
    $directory = Split-Path -Parent $Path
    if ($directory -and -not (Test-Path -LiteralPath $directory)) { New-Item -ItemType Directory -Force -Path $directory | Out-Null }
    [System.IO.File]::WriteAllText($Path, $Text, $script:MonUtf8)
}

# Expand-Template 把 {{Key}} 占位符替换为 $Model 中的值；模板里还有未提供的占位符时直接报错，避免把占位符写进配置。
function Expand-Template {
    param([Parameter(Mandatory = $true)][string]$Template, [Parameter(Mandatory = $true)][hashtable]$Model)
    $evaluator = [System.Text.RegularExpressions.MatchEvaluator] {
        param($match)
        $key = $match.Groups[1].Value
        if (-not $Model.ContainsKey($key)) { throw "模板占位符 {{$key}} 没有对应的值" }
        return [string]$Model[$key]
    }
    return [System.Text.RegularExpressions.Regex]::Replace($Template, "\{\{([A-Za-z0-9_]+)\}\}", $evaluator)
}

# ------------------------------------------------------------------ 随机值
# 字符集不含 0/O/1/l/I 等易混字符，也不含引号、分号、反斜杠等需要转义的字符，
# 因此同一个值可以安全地写进 YAML、JSON、环境变量、DSN 与 URL。
$script:MonSecretAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz23456789"

function New-RandomToken {
    param([int]$Length = 32)
    $bytes = New-Object byte[] $Length
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    $chars = New-Object System.Text.StringBuilder $Length
    for ($i = 0; $i -lt $Length; $i++) { $null = $chars.Append($script:MonSecretAlphabet[$bytes[$i] % $script:MonSecretAlphabet.Length]) }
    return $chars.ToString()
}

# ConvertTo-UlidString 把 16 字节（大端）编码成 26 位 Crockford Base32 的 ULID。
# ULID 是分段编码的：前 6 字节时间戳左侧补 2 个 0 凑成 50 位 → 10 个字符，
# 后 10 字节随机数 80 位 → 16 个字符；每 5 位取一个字符。结果与 monitor-agent 内部
# identity.go 的 encodeULID() 逐位展开写法完全一致。
function ConvertTo-UlidString {
    param([Parameter(Mandatory = $true)][byte[]]$Bytes)
    if ($Bytes.Length -ne 16) { Fail "ConvertTo-UlidString 需要 16 字节" }
    $chars = New-Object System.Text.StringBuilder 26
    $null = $chars.Append((ConvertTo-Base32Groups -Bytes $Bytes[0..5] -CharCount 10))
    $null = $chars.Append((ConvertTo-Base32Groups -Bytes $Bytes[6..15] -CharCount 16))
    return $chars.ToString()
}

# ConvertTo-Base32Groups 把大端字节序列当作整数，从高位起按 Crockford Base32 取 CharCount 个字符。
# 位数不能被 5 整除时（48 位时间戳取 10 个字符），首个字符只占剩下的 3 位，其余每个字符 5 位——
# 这正是 oklog/ulid 与 identity.go 的排布方式。
function ConvertTo-Base32Groups {
    param([byte[]]$Bytes, [int]$CharCount)
    # BigInteger(byte[]) 按小端补码解析：把大端字节倒过来，末尾再补一个 0 作为符号字节，保证是正数。
    $little = New-Object System.Collections.Generic.List[byte]
    for ($i = $Bytes.Length - 1; $i -ge 0; $i--) { $little.Add($Bytes[$i]) }
    $little.Add([byte]0)
    $value = New-Object System.Numerics.BigInteger (, $little.ToArray())
    $enc = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
    $leadBits = $Bytes.Length * 8 - 5 * ($CharCount - 1)
    $leadMask = [System.Numerics.BigInteger]::Pow(2, $leadBits) - 1
    $buffer = New-Object System.Text.StringBuilder $CharCount
    $null = $buffer.Append($enc[[int](($value -shr (5 * ($CharCount - 1))) -band $leadMask)])
    for ($i = 1; $i -lt $CharCount; $i++) {
        $index = [int](($value -shr (5 * ($CharCount - 1 - $i))) -band 31)
        $null = $buffer.Append($enc[$index])
    }
    return $buffer.ToString()
}

# New-Ulid 生成与 monitor-agent 内部 newULID() 完全同格式的 ULID：前 6 字节是毫秒时间戳，后 10 字节随机。
# 安装时就确定 agent_id，Telegraf 的 global_tags 才能提前写死同一个值。
function New-Ulid {
    $bytes = New-Object byte[] 16
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    $ms = [uint64][DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
    for ($i = 0; $i -lt 6; $i++) { $bytes[5 - $i] = [byte](($ms -shr (8 * $i)) -band 0xFF) }
    return (ConvertTo-UlidString $bytes)
}

# ------------------------------------------------------------------ YAML 标量
# ConvertTo-YamlQuoted 把字符串转成 YAML 双引号标量（转义反斜杠与双引号）。
function ConvertTo-YamlQuoted {
    param([AllowEmptyString()][string]$Value = "")
    return '"' + ($Value -replace '\\', '\\' -replace '"', '\"') + '"'
}

# Get-YamlScalar 读取"key: value"形式的顶层（或指定缩进下的）标量，返回去掉引号与行尾注释后的值；找不到返回 $null。
# 只服务于本安装器生成的配置文件，不做通用 YAML 解析。
function Get-YamlScalar {
    param([Parameter(Mandatory = $true)][string]$Path, [Parameter(Mandatory = $true)][string]$Key, [string]$Indent = "")
    if (-not (Test-Path -LiteralPath $Path)) { return $null }
    $pattern = '^' + [regex]::Escape($Indent) + [regex]::Escape($Key) + ':\s*(.*)$'
    foreach ($line in (Read-TextFile $Path) -split "`r?`n") {
        $match = [regex]::Match($line, $pattern)
        if (-not $match.Success) { continue }
        $value = $match.Groups[1].Value.Trim()
        if ($value.StartsWith('"')) {
            $end = $value.IndexOf('"', 1)
            if ($end -gt 0) { return ($value.Substring(1, $end - 1) -replace '\\"', '"' -replace '\\\\', '\') }
        }
        $hash = $value.IndexOf(' #')
        if ($hash -ge 0) { $value = $value.Substring(0, $hash).Trim() }
        if ($value.StartsWith("'") -and $value.EndsWith("'") -and $value.Length -ge 2) { return $value.Substring(1, $value.Length - 2) }
        return $value
    }
    return $null
}

# Set-YamlScalar 原地改写"key: value"这一行（保留文件其余内容与注释）；该 key 不存在时追加到文件末尾。
# 与 monitor-agent 自带的 identity.go 里 rewriteScalar 的做法一致，适合改 agent_version、server_address 这类单值。
function Set-YamlScalar {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][string]$Key,
        [AllowEmptyString()][string]$Value = "",
        [string]$Indent = ""
    )
    $text = if (Test-Path -LiteralPath $Path) { Read-TextFile $Path } else { "" }
    $newline = if ($text.Contains("`r`n")) { "`r`n" } else { "`n" }
    $pattern = '^' + [regex]::Escape($Indent) + [regex]::Escape($Key) + ':'
    $lines = $text -split "`r?`n"
    $replaced = $false
    for ($i = 0; $i -lt $lines.Length; $i++) {
        if ([regex]::IsMatch($lines[$i], $pattern)) {
            $lines[$i] = $Indent + $Key + ': ' + (ConvertTo-YamlQuoted $Value)
            $replaced = $true
            break
        }
    }
    if (-not $replaced) {
        $body = if ($lines.Length -eq 1 -and $lines[0] -eq "") { @() } else { $lines }
        if ($Indent -ne "") { Fail "Set-YamlScalar: $Path 中找不到父节点，无法追加缩进键 $Key" }
        $lines = @($body) + @($Key + ': ' + (ConvertTo-YamlQuoted $Value))
    }
    Write-TextFile $Path (($lines -join $newline))
}

# ------------------------------------------------------------------ 系统
function Test-IsAdmin {
    $identity = [System.Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object System.Security.Principal.WindowsPrincipal $identity
    return $principal.IsInRole([System.Security.Principal.WindowsBuiltInRole]::Administrator)
}

# Assert-Platform 校验一键部署的前提：64 位、Windows 10 / Server 2016 及以上、管理员权限。
function Assert-Platform {
    if (-not [Environment]::Is64BitOperatingSystem) { Fail "一键部署只支持 64 位 Windows。" }
    if ([Environment]::OSVersion.Version.Major -lt 10) { Fail "一键部署需要 Windows 10 / Windows Server 2016 或更高版本（当前 $([Environment]::OSVersion.Version)）。" }
    if (-not (Test-IsAdmin)) { Fail "需要管理员权限：请右键以「管理员身份运行」打开 PowerShell 后重试。" }
}

# Get-ListeningTcp 返回所有处于 LISTENING 状态的 TCP 端口（用 netstat，不依赖可能因权限失败的 Get-NetTCPConnection）。
function Get-ListeningTcp {
    $items = New-Object System.Collections.Generic.List[object]
    $lines = & netstat.exe -ano -p TCP
    foreach ($line in $lines) {
        $match = [regex]::Match($line, '^\s*TCP\s+(\S+):(\d+)\s+\S+\s+LISTENING\s+(\d+)\s*$')
        if ($match.Success) {
            $items.Add([pscustomobject]@{ Local = $match.Groups[1].Value; Port = [int]$match.Groups[2].Value; Pid = [int]$match.Groups[3].Value })
        }
    }
    return $items
}

function Test-PortListening {
    param([Parameter(Mandatory = $true)][int]$Port)
    foreach ($item in (Get-ListeningTcp)) { if ($item.Port -eq $Port) { return $true } }
    return $false
}

function Get-PortOwnerNames {
    param([Parameter(Mandatory = $true)][int]$Port)
    $names = New-Object System.Collections.Generic.List[string]
    foreach ($item in (Get-ListeningTcp)) {
        if ($item.Port -ne $Port) { continue }
        $process = Get-Process -Id $item.Pid -ErrorAction SilentlyContinue
        $names.Add(($(if ($process) { $process.ProcessName } else { "pid=$($item.Pid)" })) + "(pid=$($item.Pid))")
    }
    return ($names | Select-Object -Unique)
}

# Wait-Port 等待端口进入监听，超时返回 $false。
function Wait-Port {
    param([Parameter(Mandatory = $true)][int]$Port, [int]$TimeoutSec = 60)
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    while ((Get-Date) -lt $deadline) {
        if (Test-PortListening $Port) { return $true }
        Start-Sleep -Milliseconds 700
    }
    return $false
}

# Test-TcpConnect 主动连一次 host:port，用于部署 Agent 前确认能到达中心 Collector。
function Test-TcpConnect {
    param([Parameter(Mandatory = $true)][string]$HostName, [Parameter(Mandatory = $true)][int]$Port, [int]$TimeoutMs = 3000)
    $client = New-Object System.Net.Sockets.TcpClient
    try {
        $async = $client.BeginConnect($HostName, $Port, $null, $null)
        if (-not $async.AsyncWaitHandle.WaitOne($TimeoutMs, $false)) { return $false }
        $client.EndConnect($async)
        return $true
    }
    catch { return $false }
    finally { $client.Close() }
}

# Invoke-HttpProbe 发 HTTP 请求并返回状态码与正文，任何失败都以 Error 字段返回而不抛异常。
function Invoke-HttpProbe {
    param(
        [Parameter(Mandatory = $true)][string]$Uri,
        [ValidateSet("GET", "POST", "PUT", "PATCH", "DELETE")][string]$Method = "GET",
        [hashtable]$Headers = @{},
        [string]$Body = "",
        [string]$ContentType = "application/json",
        [int]$TimeoutSec = 5
    )
    try {
        $parameters = @{ Uri = $Uri; Method = $Method; Headers = $Headers; UseBasicParsing = $true; TimeoutSec = $TimeoutSec; ErrorAction = "Stop" }
        if ($PSBoundParameters.ContainsKey("Body") -and $Body -ne "") { $parameters.Body = $Body; $parameters.ContentType = $ContentType }
        $response = Invoke-WebRequest @parameters
        return [pscustomobject]@{ StatusCode = [int]$response.StatusCode; Content = [string]$response.Content; Error = $null }
    }
    catch {
        $status = $null
        if ($_.Exception.Response) { $status = [int]$_.Exception.Response.StatusCode }
        return [pscustomobject]@{ StatusCode = $status; Content = ""; Error = $_.Exception.Message }
    }
}

# Get-ProcessByExePath 按"可执行文件完整路径"找正在运行的进程（比按进程名准确，不会误杀同名的其它程序）。
function Get-ProcessByExePath {
    param([Parameter(Mandatory = $true)][string]$ExePath)
    $leaf = Split-Path -Leaf $ExePath
    $full = [System.IO.Path]::GetFullPath($ExePath)
    return @(Get-CimInstance Win32_Process -Filter "Name='$leaf'" -ErrorAction SilentlyContinue | Where-Object {
        $_.ExecutablePath -and ([System.IO.Path]::GetFullPath($_.ExecutablePath) -ieq $full)
    })
}

# Stop-ProcessTree 结束进程及其子进程。目标已不存在时静默返回（不是失败）。
function Stop-ProcessTree {
    param([Parameter(Mandatory = $true)][int]$TargetId, [string]$Label = "")
    if ($TargetId -le 0) { return }
    if (-not (Get-Process -Id $TargetId -ErrorAction SilentlyContinue)) { return }
    if ($Label) { Write-Note "停止 $Label (pid=$TargetId)" }
    $previous = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try { & taskkill.exe /F /T /PID $TargetId 2>$null | Out-Null } finally { $ErrorActionPreference = $previous }
}

# Invoke-Native 运行外部命令并返回退出码；$ErrorActionPreference = "Stop" 时原生命令写到 stderr 会被当成终止错误，
# 所以这里统一在 Continue 模式下执行，需要输出时再收集。
function Invoke-Native {
    param(
        [Parameter(Mandatory = $true)][string]$FilePath,
        [string[]]$Arguments = @(),
        [switch]$CaptureOutput,
        [switch]$Quiet,
        # 退出码不超过这个值都算成功（robocopy 用 1~7 表示"有文件被复制 / 删除"等成功状态）。
        [int]$SuccessMaxExitCode = 0
    )
    $previous = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        # 始终捕获输出（PowerShell 自己会同时读 stdout / stderr，不会像 Start-Process 那样因单侧管道写满而死锁）。
        # 原生命令写到 stderr 的行在 2>&1 里是 ErrorRecord 对象，这里取回纯文本，
        # 避免它们在控制台里被渲染成一大段红色的"所在位置"错误。
        $merged = (& $FilePath @Arguments 2>&1 | ForEach-Object { if ($_ -is [System.Management.Automation.ErrorRecord]) { $_.Exception.Message } else { $_ } } | Out-String)
        $code = $LASTEXITCODE
        $merged = [string]$merged
        # -Quiet：成功时不回显输出（SQL、版本探测这类调用不需要刷屏），失败时仍然打印出来便于排查。
        $show = $merged.Trim() -and ((-not $Quiet) -or $code -gt $SuccessMaxExitCode)
        if ($show) { $merged.TrimEnd() -split "`r?`n" | ForEach-Object { Write-Host "      $_" -ForegroundColor DarkGray } }
        if ($CaptureOutput) { return [pscustomobject]@{ ExitCode = $code; Output = $merged } }
        return $code
    }
    finally { $ErrorActionPreference = $previous }
}

# Remove-TreeRobust 稳妥地删除整棵目录：先用 robocopy /MIR 以空目录镜像（不受长路径影响），再删掉空壳。
function Remove-TreeRobust {
    param([Parameter(Mandatory = $true)][string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) { return }
    $empty = Join-Path $env:TEMP ("monitor-empty-" + [guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Force -Path $empty | Out-Null
    $null = Invoke-Native "robocopy.exe" @($empty, $Path, "/MIR", "/NFL", "/NDL", "/NJH", "/NJS", "/NP", "/R:1", "/W:1") -Quiet -SuccessMaxExitCode 7
    Remove-Item -LiteralPath $empty -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath $Path -Recurse -Force -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $Path) { Fail "无法删除目录 $Path（可能有文件正被占用）。" }
}

# Get-PrimaryIPv4 取本机首个非回环、非虚拟网卡的 IPv4；取不到返回 $null。
function Get-PrimaryIPv4 {
    $candidates = Get-NetIPConfiguration -ErrorAction SilentlyContinue |
        Where-Object { $_.IPv4Address -and $_.NetAdapter.Status -eq "Up" } |
        Sort-Object { $_.InterfaceAlias -match "vEthernet|Loopback|WSL|Bluetooth|TAP|Docker" }
    foreach ($candidate in $candidates) {
        $address = [string]($candidate.IPv4Address | Select-Object -First 1).IPAddress
        if ($address -and $address -notlike "169.254.*") { return $address }
    }
    return $null
}

# Assert-SafeInstallRoot 限制安装目录：必须是盘符开头的绝对路径，只含字母数字与 . _ -，
# 不能是盘符根、不能在 Windows 目录下。带空格或中文的路径会让 nginx 前缀、PostgreSQL 数据目录、
# TOML/YAML 里的路径各种出问题，这里提前拦住。
function Assert-SafeInstallRoot {
    param([Parameter(Mandatory = $true)][string]$Path)
    if ($Path -notmatch '^[A-Za-z]:\\') { Fail "安装目录必须是带盘符的绝对路径：$Path（例如 C:\monitor）。「C:monitor」这种不带反斜杠的写法是相对于当前目录的，不接受。" }
    $full = [System.IO.Path]::GetFullPath($Path).TrimEnd("\")
    if ($full -notmatch '^[A-Za-z]:\\[A-Za-z0-9._\-\\]+$') {
        Fail "安装目录不合规：$Path`n允许的形态如 C:\monitor 或 D:\monitor（盘符开头的绝对路径，只含字母、数字、. _ -，不能带空格或中文）。"
    }
    if ($full -match '^[A-Za-z]:$' -or ($full -split '\\').Length -lt 2) { Fail "安装目录不能是盘符根目录：$Path" }
    if ($full -match '^[A-Za-z]:\\Windows(\\|$)') { Fail "安装目录不能放在 Windows 目录下：$Path" }
    return $full
}

# Protect-Directory 把目录 ACL 收紧为"仅 SYSTEM 与管理员可访问"（用 SID 而不是账户名，兼容非英文系统）。
# 只去掉继承来的权限、并把这两个账户的权限设为完全控制；目录上已有的显式授权（如给 NetworkService 的）保留。
function Protect-Directory {
    param([Parameter(Mandatory = $true)][string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) { return }
    $null = Invoke-Native "icacls.exe" @($Path, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "/grant:r", "*S-1-5-32-544:(OI)(CI)F", "/Q") -Quiet -SuccessMaxExitCode 0
}

# Grant-DirectoryAccess 给指定账户对目录的访问权（用于 NetworkService 运行的 PostgreSQL：
# 数据目录需要完全控制，程序目录用 -ReadExecute 只给读取与执行）。已有权限会被更新，不会重复叠加。
# 默认递归（/T，目录下已有的每个文件都显式授权）；目录还是空的、或只需要可继承的授权时用 -NoRecurse，
# 这样新文件靠继承获得权限，不会在所有子项上留下显式 ACE。
function Grant-DirectoryAccess {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][string]$Account,
        [switch]$ReadExecute,
        [switch]$NoRecurse
    )
    if (-not (Test-Path -LiteralPath $Path)) { return }
    $right = "F"; if ($ReadExecute) { $right = "RX" }
    $arguments = @($Path, "/grant", "${Account}:(OI)(CI)$right", "/C", "/Q")
    if (-not $NoRecurse) { $arguments += "/T" }
    $null = Invoke-Native "icacls.exe" $arguments -Quiet -SuccessMaxExitCode 0
}

# Remove-MonitorEntryScripts 卸载收尾时安排删除 monitor.ps1 / monitor.cmd 这两个入口脚本。
# 用户一般是用 monitor.cmd 调起来的：外层 cmd 一直读着这个批处理文件，当前进程里无论删除还是
# 改名都会让它报「找不到批处理文件」并以非零码退出。所以这里不动文件，只安排一个后台进程，
# 等 3 秒（外层 cmd 读完最后一行早就退出了）再删；顺带尝试删掉已经空了的安装目录（Purge 场景）。
function Remove-MonitorEntryScripts {
    param([Parameter(Mandatory = $true)][string]$Root)
    $rootText = $Root.Replace("`"", "")
    $cleanup = 'Start-Sleep -Seconds 8; ' +
        'Remove-Item -LiteralPath (Join-Path "' + $rootText + '" "monitor.ps1"), (Join-Path "' + $rootText + '" "monitor.cmd") -Force -ErrorAction SilentlyContinue; ' +
        'Remove-Item -LiteralPath "' + $rootText + '" -Force -ErrorAction SilentlyContinue'
    $encoded = [Convert]::ToBase64String([System.Text.Encoding]::Unicode.GetBytes($cleanup))
    Start-Process -FilePath (Get-PowerShellExe) -ArgumentList @("-NoProfile", "-WindowStyle", "Hidden", "-EncodedCommand", $encoded) -WindowStyle Hidden
}

# Remove-TreeExceptMonitorEntry 清空一棵目录，但保留 monitor.ps1 / monitor.cmd（卸载时它们正被
# 外层 cmd 读着，不能同步删除；入口脚本由 Remove-MonitorEntryScripts 安排后台删除）。
function Remove-TreeExceptMonitorEntry {
    param([Parameter(Mandatory = $true)][string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) { return }
    $empty = Join-Path $env:TEMP ("monitor-empty-" + [guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Force -Path $empty | Out-Null
    $null = Invoke-Native "robocopy.exe" @($empty, $Path, "/MIR", "/XF", "monitor.ps1", "monitor.cmd", "/NFL", "/NDL", "/NJH", "/NJS", "/NP", "/R:1", "/W:1") -Quiet -SuccessMaxExitCode 7
    Remove-Item -LiteralPath $empty -Force -ErrorAction SilentlyContinue
}

# ------------------------------------------------------------------ 计划任务
$script:MonTaskFolder = "Meerkat Monitor"
# 受管进程的显示顺序即启动顺序；停止时按相反顺序。
$script:MonTaskOrder = @("influxdb", "collector", "webserver", "console", "agent")
$script:MonTaskDisplay = @{
    influxdb  = "Meerkat Monitor - InfluxDB"
    collector = "Meerkat Monitor - Collector (gRPC :{0})"
    webserver = "Meerkat Monitor - Web API (:{0})"
    console   = "Meerkat Monitor - 控制台 (nginx :{0})"
    agent     = "Meerkat Monitor - Agent"
}

function Get-MonitorTaskPath { param([string]$Prefix = "") return "\$Prefix$($script:MonTaskFolder)\" }

# Ensure-TaskFolder 创建任务计划程序里的分组文件夹（ScheduledTasks 模块没有建文件夹的命令，只能走 COM）。
function Ensure-TaskFolder {
    param([string]$Prefix = "")
    $name = "$Prefix$($script:MonTaskFolder)"
    $service = New-Object -ComObject "Schedule.Service"
    $service.Connect()
    $root = $service.GetFolder("\")
    try { $null = $root.GetFolder($name) }
    catch { $null = $root.CreateFolder($name) }
    $null = [System.Runtime.InteropServices.Marshal]::ReleaseComObject($root)
    $null = [System.Runtime.InteropServices.Marshal]::ReleaseComObject($service)
}

# Remove-TaskFolderIfEmpty 删除空的分组文件夹（卸载时用）。
function Remove-TaskFolderIfEmpty {
    param([string]$Prefix = "")
    $name = "$Prefix$($script:MonTaskFolder)"
    try {
        $service = New-Object -ComObject "Schedule.Service"
        $service.Connect()
        $folder = $service.GetFolder("\$name")
        if ($folder.GetTasks(1).Count -eq 0) { $service.GetFolder("\").DeleteFolder($name, 0) }
    }
    catch { }
}

# Register-MonitorTask 注册（或覆盖）一个开机自启的计划任务：SYSTEM 身份、开机后延迟启动、
# 无运行时长上限、禁止多实例、守护脚本异常退出后由任务计划程序再拉起。
# 不设 ExecutionTimeLimit=0 的话，任务计划程序会在默认 72 小时后把进程杀掉。
function Register-MonitorTask {
    param(
        [Parameter(Mandatory = $true)][string]$Name,
        [Parameter(Mandatory = $true)][string]$Exe,
        [string]$Arguments = "",
        [string]$WorkingDirectory = "",
        [string]$Description = "",
        [int]$BootDelaySeconds = 20,
        [string]$Prefix = ""
    )
    Ensure-TaskFolder $Prefix
    $action = New-ScheduledTaskAction -Execute $Exe -Argument $Arguments -WorkingDirectory $WorkingDirectory
    $trigger = New-ScheduledTaskTrigger -AtStartup
    $trigger.Delay = "PT${BootDelaySeconds}S"
    $settings = New-ScheduledTaskSettingsSet -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1) `
        -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew -StartWhenAvailable `
        -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -Priority 4
    $principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
    Register-ScheduledTask -TaskName $Name -TaskPath (Get-MonitorTaskPath $Prefix) -Action $action -Trigger $trigger `
        -Settings $settings -Principal $principal -Description $Description -Force | Out-Null
}

function Get-MonitorTask {
    param([Parameter(Mandatory = $true)][string]$Name, [string]$Prefix = "")
    return Get-ScheduledTask -TaskName $Name -TaskPath (Get-MonitorTaskPath $Prefix) -ErrorAction SilentlyContinue
}

# Unregister-MonitorTask 先结束再注销任务；任务不存在时静默返回。
function Unregister-MonitorTask {
    param([Parameter(Mandatory = $true)][string]$Name, [string]$Prefix = "")
    $task = Get-MonitorTask $Name $Prefix
    if (-not $task) { return $false }
    Stop-ScheduledTask -TaskName $Name -TaskPath (Get-MonitorTaskPath $Prefix) -ErrorAction SilentlyContinue
    Unregister-ScheduledTask -TaskName $Name -TaskPath (Get-MonitorTaskPath $Prefix) -Confirm:$false -ErrorAction SilentlyContinue
    return $true
}

# ------------------------------------------------------------------ Windows 服务（Telegraf / PostgreSQL 这类自带服务能力的程序）
function Test-WindowsService {
    param([Parameter(Mandatory = $true)][string]$Name)
    return [bool](Get-Service -Name $Name -ErrorAction SilentlyContinue)
}

function Get-WindowsServiceState {
    param([Parameter(Mandatory = $true)][string]$Name)
    $service = Get-Service -Name $Name -ErrorAction SilentlyContinue
    if (-not $service) { return "missing" }
    return [string]$service.Status
}

# ------------------------------------------------------------------ 安装状态
# Save-JsonObject / Read-JsonObject 读写安装器的 JSON 状态文件（installed.json、settings.json、secrets）。
function Save-JsonObject {
    param([Parameter(Mandatory = $true)][string]$Path, [Parameter(Mandatory = $true)]$Object, [int]$Depth = 8)
    Write-TextFile $Path ($Object | ConvertTo-Json -Depth $Depth)
}

function Read-JsonObject {
    param([Parameter(Mandatory = $true)][string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) { return $null }
    return (Read-TextFile $Path) | ConvertFrom-Json
}

# 版本号比较：把 "1.2.3"、"20261212.1030" 这类点分数字串逐段比较，返回 -1 / 0 / 1。
function Compare-VersionString {
    param([string]$Left, [string]$Right)
    $leftParts = @("$Left" -split '\.' | ForEach-Object { [long]($_ -replace '\D.*$', '' ) })
    $rightParts = @("$Right" -split '\.' | ForEach-Object { [long]($_ -replace '\D.*$', '' ) })
    $count = [Math]::Max($leftParts.Length, $rightParts.Length)
    for ($i = 0; $i -lt $count; $i++) {
        $l = if ($i -lt $leftParts.Length) { $leftParts[$i] } else { 0 }
        $r = if ($i -lt $rightParts.Length) { $rightParts[$i] } else { 0 }
        if ($l -lt $r) { return -1 }
        if ($l -gt $r) { return 1 }
    }
    return 0
}

# ConvertTo-MonitorHashtable 把 ConvertFrom-Json 得到的 PSCustomObject 递归转成有序哈希表。
# 统一用哈希表承载安装状态：读取方便（缺键返回 $null 而不是抛错），修改后可直接 ConvertTo-Json 写回。
function ConvertTo-MonitorHashtable {
    param($Object)
    if ($null -eq $Object) { return $null }
    if ($Object -is [System.Management.Automation.PSCustomObject]) {
        $table = [ordered]@{}
        foreach ($property in $Object.PSObject.Properties) { $table[$property.Name] = ConvertTo-MonitorHashtable $property.Value }
        return ,$table
    }
    if ($Object -is [System.Collections.IList] -and $Object -isnot [string]) {
        $items = New-Object System.Collections.Generic.List[object]
        foreach ($element in $Object) { $items.Add((ConvertTo-MonitorHashtable $element)) }
        return ,$items.ToArray()
    }
    return $Object
}

# Read-InstalledState 读取 config\installed.json 并转成有序哈希表；文件不存在返回 $null。
function Read-InstalledState {
    param([Parameter(Mandatory = $true)][string]$Root)
    $path = Join-Path $Root "config\installed.json"
    if (-not (Test-Path -LiteralPath $path)) { return $null }
    $state = ConvertTo-MonitorHashtable (Read-JsonObject $path)
    if ($state -is [System.Collections.IList]) { $state = $state[0] }
    return $state
}

function Save-InstalledState {
    param([Parameter(Mandatory = $true)]$State)
    Save-JsonObject (Join-Path $State.root "config\installed.json") $State
}

# Get-TextSha256 / Get-FileSha256 返回小写十六进制 SHA256。
function Get-TextSha256 {
    param([Parameter(Mandatory = $true)][AllowEmptyString()][string]$Text)
    $sha = [System.Security.Cryptography.SHA256]::Create()
    try { $bytes = $sha.ComputeHash($script:MonUtf8.GetBytes($Text)) } finally { $sha.Dispose() }
    return (($bytes | ForEach-Object { $_.ToString("x2") }) -join "")
}

function Get-FileSha256 {
    param([Parameter(Mandatory = $true)][string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) { return $null }
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
}

# Write-RenderedConfig 落位一份"由模板渲染出来的配置"，策略：
#   - 目标不存在                      → 写入；
#   - 目标存在且与上次渲染结果一致     → 视为未被手工修改，用新模板覆盖（升级时自动跟进新配置项）；
#   - 目标被手工改过                  → 保留不动；若新模板内容不同，另存为 <文件>.new 供对照合并。
# $RecordPath 是记录"上次渲染结果哈希"的 JSON（config\rendered.json），$Key 是配置文件名。
function Write-RenderedConfig {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][string]$Text,
        [Parameter(Mandatory = $true)][string]$RecordPath,
        [Parameter(Mandatory = $true)][string]$Key
    )
    $renderedHash = Get-TextSha256 $Text
    $records = ConvertTo-MonitorHashtable (Read-JsonObject $RecordPath)
    if ($null -eq $records) { $records = [ordered]@{} }
    $currentHash = Get-FileSha256 $Path
    if ($null -eq $currentHash) {
        Write-TextFile $Path $Text
        $records[$Key] = $renderedHash
    }
    elseif ($records[$Key] -and $currentHash -eq $records[$Key]) {
        if ($currentHash -ne $renderedHash) { Write-TextFile $Path $Text }
        $records[$Key] = $renderedHash
    }
    else {
        if ($currentHash -ne $renderedHash) {
            Write-TextFile "$Path.new" $Text
            Write-WarnM "$Key 被手工修改过，已保留；新版本的模板另存为 $Key.new，请对照合并需要的新配置项"
        }
        return
    }
    Save-JsonObject $RecordPath $records
}

# ConvertTo-TomlQuoted 转成 TOML 基本字符串（转义反斜杠与双引号）。
function ConvertTo-TomlQuoted {
    param([AllowEmptyString()][string]$Value = "")
    return '"' + ($Value -replace '\\', '\\' -replace '"', '\"') + '"'
}

# Assert-MonitorLabel 校验 environment / site / role 标签：这些值会同时写进 YAML、TOML 与 InfluxDB tag。
function Assert-MonitorLabel {
    param([AllowEmptyString()][string]$Value, [string]$Name)
    if ($Value -notmatch '^[A-Za-z0-9._-]{1,64}$') {
        Fail "标签 $Name 的取值「$Value」不合法：只允许字母、数字、. _ -，长度 1~64。"
    }
}

# Invoke-NativeWithTimeout 运行外部命令，超过超时仍未结束则结束进程树并返回 -1。输出合并到 Output。
function Invoke-NativeWithTimeout {
    param(
        [Parameter(Mandatory = $true)][string]$FilePath,
        [string[]]$Arguments = @(),
        [int]$TimeoutSeconds = 60
    )
    $previous = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $process = Start-Process -FilePath $FilePath -ArgumentList $Arguments -NoNewWindow -PassThru -RedirectStandardOutput "$env:TEMP\monitor-native-$PID.out" -RedirectStandardError "$env:TEMP\monitor-native-$PID.err"
        # 不先碰一下 Handle 的话，进程退出后 ExitCode 会是 null（PowerShell 的已知行为）。
        $null = $process.Handle
        if (-not $process.WaitForExit($TimeoutSeconds * 1000)) {
            Stop-ProcessTree $process.Id
            Start-Sleep -Milliseconds 500
            $process.Dispose()
            return [pscustomobject]@{ ExitCode = -1; Output = "(超过 ${TimeoutSeconds}s 未结束，已终止)" }
        }
        $output = ""
        foreach ($file in @("$env:TEMP\monitor-native-$PID.out", "$env:TEMP\monitor-native-$PID.err")) {
            if (Test-Path -LiteralPath $file) { $output += [System.IO.File]::ReadAllText($file); Remove-Item -LiteralPath $file -Force -ErrorAction SilentlyContinue }
        }
        $code = $process.ExitCode
        if ($null -eq $code) { $code = -1 }
        $process.Dispose()
        return [pscustomobject]@{ ExitCode = [int]$code; Output = $output }
    }
    finally { $ErrorActionPreference = $previous }
}

function Get-PowerShellExe {
    return Join-Path $env:SystemRoot "System32\WindowsPowerShell\v1.0\powershell.exe"
}

# Get-MapValue 安全取值：$Map 可以是哈希表、PSCustomObject 或 $null，键不存在时返回 $Default。
# 脚本开启了 StrictMode，直接点访问不存在的键会抛错，所以"可能缺失的字段"一律用这个函数取。
function Get-MapValue {
    param($Map, [Parameter(Mandatory = $true)][string]$Key, $Default = $null)
    if ($null -eq $Map) { return $Default }
    if ($Map -is [System.Collections.IDictionary]) {
        if ($Map.Contains($Key)) { return $Map[$Key] }
        return $Default
    }
    $property = $Map.PSObject.Properties[$Key]
    if ($property) { return $property.Value }
    return $Default
}

# Get-CertificateInfo 读取 PEM 证书（或已加载的 X509Certificate2 对象）的到期时间与 SAN（IP / DNS）。
function Get-CertificateInfo {
    param([string]$Path, $Certificate)
    if (-not $Certificate) {
        if (-not $Path) { Fail "Get-CertificateInfo 需要 -Path 或 -Certificate" }
        $Certificate = New-Object System.Security.Cryptography.X509Certificates.X509Certificate2 $Path
    }
    $sans = @{ IPs = @(); Dns = @() }
    foreach ($extension in $Certificate.Extensions) {
        if ($extension.Oid.Value -ne "2.5.29.17") { continue }
        # Format($false) 的输出形如 "DNS Name=localhost, IP Address=127.0.0.1"（中文系统上也是英文关键字）。
        $text = $extension.Format($false)
        $sans.Dns = @([regex]::Matches($text, 'DNS Name[=:]\s*([^,\s]+)') | ForEach-Object { $_.Groups[1].Value })
        $sans.IPs = @([regex]::Matches($text, 'IP Address[=:]\s*([^,\s]+)') | ForEach-Object { $_.Groups[1].Value })
    }
    return [pscustomobject]@{
        Subject = $Certificate.Subject
        NotBefore = $Certificate.NotBefore
        NotAfter = $Certificate.NotAfter
        DaysLeft = [int][Math]::Floor(($Certificate.NotAfter - (Get-Date)).TotalDays)
        Dns = $sans.Dns
        IPs = $sans.IPs
    }
}

# Read-Confirmed 输出一段待确认的计划并询问是否继续；-Yes 时直接放行。
function Read-Confirmed {
    param([string]$Message, [switch]$Yes)
    if ($Yes) { return $true }
    Write-Host ""
    Write-Host $Message -ForegroundColor White
    $answer = Read-Host "确认无误并继续？输入 Y 继续，其它任意键取消"
    return ($answer -match '^(y|yes)$')
}
