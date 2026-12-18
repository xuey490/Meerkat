#requires -Version 5.1
<#
.SYNOPSIS
    Meerkat Monitor 进程守护（由计划任务在开机时以 SYSTEM 身份拉起，常驻）。

.DESCRIPTION
    每个受管进程（influxdb / collector / webserver / console / agent）对应一个计划任务，
    任务动作就是本脚本。职责：

      1. 按 config\tasks\<Role>.json 启动子进程，并把 stdout / stderr 写入滚动日志；
      2. 子进程退出后自动拉起（连续崩溃时按 5s、10s … 120s 退避，避免刷屏）；
      3. 收到停止标记（data\tasks\<Role>.stop）后：先发 Ctrl+C 让子进程优雅退出，
         超时再强杀，然后自身退出；
      4. 守护进程自己无论怎样消失，子进程都会被 Job Object 一并结束，不会留下孤儿。

    另有一个辅助模式：-SendCtrlC <pid>，由主循环以独立进程调用，向指定进程投递 Ctrl+C。

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。本脚本不依赖 common.ps1，
    运行时只读取安装目录下的文件，因此升级时可直接整目录替换。
#>
param(
    [string]$Role = "",
    [string]$Root = "",
    [uint32]$SendCtrlC = 0
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0

$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$helperSource = Join-Path $here "Supervisor.cs"
if (-not (Test-Path -LiteralPath $helperSource)) {
    [Console]::Error.WriteLine("supervise.ps1: Supervisor.cs not found next to the script ($helperSource)")
    exit 2
}
try {
    Add-Type -Path $helperSource -ErrorAction Stop
}
catch {
    [Console]::Error.WriteLine("supervise.ps1: cannot compile Supervisor.cs: $($_.Exception.Message)")
    exit 3
}

# ---------------------------------------------------------------- 辅助模式：投递 Ctrl+C
if ($SendCtrlC -gt 0) {
    try {
        $code = [Meerkat.Native]::SendCtrlBreak($SendCtrlC)
        if ($code -ne 0) { [Console]::Error.WriteLine("SendCtrlBreak failed, win32 error=$code") }
        exit ([int]$code)
    }
    catch {
        [Console]::Error.WriteLine("SendCtrlC exception: $($_.Exception.Message)")
        exit 1
    }
}

if (-not $Role -or -not $Root) {
    [Console]::Error.WriteLine("usage: supervise.ps1 -Role <influxdb|collector|webserver|console|agent> -Root <installRoot>  |  -SendCtrlC <pid>")
    exit 2
}

$Root = [System.IO.Path]::GetFullPath($Root)
$specPath = Join-Path $Root (Join-Path "config\tasks" "$Role.json")
if (-not (Test-Path -LiteralPath $specPath)) {
    [Console]::Error.WriteLine("supervise.ps1: task spec not found: $specPath")
    exit 2
}
$spec = [System.IO.File]::ReadAllText($specPath, [System.Text.Encoding]::UTF8) | ConvertFrom-Json

$utf8 = New-Object System.Text.UTF8Encoding $false
$stateDir = [string]$spec.stateDir
$logDir = [string]$spec.logDir
New-Item -ItemType Directory -Force -Path $stateDir, $logDir | Out-Null
$stopFile = Join-Path $stateDir "$Role.stop"
$pidFile = Join-Path $stateDir "$Role.pid"

function Get-SpecValue([string]$Name, $Default) {
    $property = $spec.PSObject.Properties[$Name]
    if ($null -eq $property -or $null -eq $property.Value -or "$($property.Value)" -eq "") { return $Default }
    return $property.Value
}

$logMaxMb = [long](Get-SpecValue "logMaxMb" 50)
$logKeepDays = [int](Get-SpecValue "logKeepDays" 14)
$minUptimeSec = [int](Get-SpecValue "minUptimeSec" 60)
$stopTimeoutSec = [int](Get-SpecValue "stopTimeoutSec" 20)
$graceful = [bool](Get-SpecValue "graceful" $true)

function Write-SupervisorLog([Meerkat.RollingLog]$Log, [string]$Message) {
    $line = "[supervisor][" + (Get-Date -Format "yyyy-MM-dd HH:mm:ss") + "] " + $Message + "`r`n"
    $bytes = $utf8.GetBytes($line)
    $Log.Write($bytes, 0, $bytes.Length)
}

function Stop-Child([System.Diagnostics.Process]$Child, [Meerkat.RollingLog]$Log) {
    if ($Child.HasExited) { return }
    $id = $Child.Id
    if ($graceful) {
        # Ctrl+C 必须从"另一个进程"投递（投递方需要先脱离自己的控制台），
        # 所以这里临时再起一个本脚本的实例，只做一件事：-SendCtrlC <pid>。
        $argumentList = @(
            "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
            "-File", "`"$PSCommandPath`"", "-SendCtrlC", "$id"
        )
        try {
            $helper = Start-Process -FilePath "powershell.exe" -ArgumentList $argumentList -WindowStyle Hidden -PassThru
            $null = $helper.WaitForExit(15000)
        }
        catch {
            Write-SupervisorLog $Log "graceful stop helper failed: $($_.Exception.Message)"
        }
    }
    if (-not $Child.WaitForExit($stopTimeoutSec * 1000)) {
        Write-SupervisorLog $Log "child pid=$id did not exit within ${stopTimeoutSec}s, killing"
        try { $Child.Kill() } catch { }
        $null = $Child.WaitForExit(15000)
    }
}

# 上一次守护进程异常消失时留下的同名进程（同一路径的可执行文件）先清掉，
# 否则新子进程会因端口被占而"启动即退出"，进入无意义的重启循环。
function Remove-OrphanProcess([string]$ExePath) {
    if (-not $ExePath -or -not (Test-Path -LiteralPath $ExePath)) { return }
    $hits = Get-CimInstance Win32_Process -Filter "Name='$(Split-Path -Leaf $ExePath)'" -ErrorAction SilentlyContinue |
        Where-Object { $_.ExecutablePath -and ([System.IO.Path]::GetFullPath($_.ExecutablePath) -ieq [System.IO.Path]::GetFullPath($ExePath)) }
    foreach ($hit in $hits) {
        $prevEap = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try { & taskkill.exe /F /T /PID $hit.ProcessId 2>$null | Out-Null } finally { $ErrorActionPreference = $prevEap }
    }
}

# 日志文件可能还被"上一次正在退出的守护进程"占着（停止后立刻启动、或升级切换时），
# 这里最多等 15 秒再放弃。
$log = $null
for ($attempt = 1; $attempt -le 15; $attempt++) {
    try {
        $log = New-Object Meerkat.RollingLog $logDir, $Role, ([long]$logMaxMb * 1MB), $logKeepDays
        break
    }
    catch {
        Start-Sleep -Seconds 1
    }
}
if ($null -eq $log) {
    [Console]::Error.WriteLine("supervise.ps1: cannot open log directory $logDir (still in use?)")
    exit 1
}
try {
    Remove-Item -LiteralPath $stopFile -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue
    Remove-OrphanProcess ([string]$spec.exe)
    Write-SupervisorLog $log "supervisor started (role=$Role, pid=$PID)"

    $consecutive = 0
    while (-not (Test-Path -LiteralPath $stopFile)) {
        $startedAt = Get-Date
        $startInfo = New-Object System.Diagnostics.ProcessStartInfo
        $startInfo.FileName = [string]$spec.exe
        $startInfo.Arguments = [string]$spec.args
        $startInfo.WorkingDirectory = [string]$spec.cwd
        $startInfo.UseShellExecute = $false
        $startInfo.CreateNoWindow = $true
        $startInfo.RedirectStandardOutput = $true
        $startInfo.RedirectStandardError = $true
        # 子进程只继承这里显式给出的环境变量 + PATH 等系统变量，不继承守护进程自己的临时变量。
        $envFile = [string](Get-SpecValue "envFile" "")
        if ($envFile -and (Test-Path -LiteralPath $envFile)) {
            $pairs = [System.IO.File]::ReadAllText($envFile, [System.Text.Encoding]::UTF8) | ConvertFrom-Json
            foreach ($property in $pairs.PSObject.Properties) {
                $startInfo.EnvironmentVariables[$property.Name] = [string]$property.Value
            }
        }

        $child = [System.Diagnostics.Process]::Start($startInfo)
        $null = [Meerkat.Native]::KillChildrenOnExit($child.Handle)
        [System.IO.File]::WriteAllText($pidFile, "$($child.Id)", $utf8)
        Write-SupervisorLog $log "child started pid=$($child.Id) exe=$($startInfo.FileName) $($startInfo.Arguments)"

        $stdoutPump = [Meerkat.Pump]::Copy($child.StandardOutput.BaseStream, $log)
        $stderrPump = [Meerkat.Pump]::Copy($child.StandardError.BaseStream, $log)

        while (-not $child.WaitForExit(500)) {
            if (Test-Path -LiteralPath $stopFile) { break }
        }
        $stopRequested = Test-Path -LiteralPath $stopFile
        Stop-Child $child $log
        $child.WaitForExit()
        $null = $stdoutPump.Wait(10000)
        $null = $stderrPump.Wait(10000)
        $exitCode = $child.ExitCode
        $uptime = ((Get-Date) - $startedAt).TotalSeconds
        Remove-Item -LiteralPath $pidFile -Force -ErrorAction SilentlyContinue
        $child.Dispose()

        if ($stopRequested -or (Test-Path -LiteralPath $stopFile)) {
            Write-SupervisorLog $log "child stopped by request (exit=$exitCode), supervisor exiting"
            break
        }
        if ($uptime -lt $minUptimeSec) {
            $consecutive++
            $delay = [Math]::Min(5 * $consecutive, 120)
        }
        else {
            $consecutive = 0
            $delay = 3
        }
        Write-SupervisorLog $log "child exited unexpectedly (exit=$exitCode, uptime=$([int]$uptime)s), restart in ${delay}s"
        Start-Sleep -Seconds $delay
    }
}
catch {
    try { Write-SupervisorLog $log "supervisor error: $($_.Exception.Message)" } catch { }
    [Console]::Error.WriteLine("supervise.ps1: $($_.Exception.Message)")
    $log.Dispose()
    exit 1
}
$log.Dispose()
exit 0
