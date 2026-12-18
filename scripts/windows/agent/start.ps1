#Requires -Version 5.1
<#
.SYNOPSIS
  Start the agent host: monitor-agent + Telegraf (Windows).

.DESCRIPTION
  Default: make sure monitor-agent is listening on :9510, then start Telegraf in
  its own visible "Monitor Telegraf" console window.

  -TelegrafOnly: skip monitor-agent and run Telegraf in the CURRENT console.
  This is what the spawned "Monitor Telegraf" window runs. It keeps the
  Telegraf launcher logic (env vars, agent identity, single-instance mutex,
  buffer repair) in one file instead of a separate Telegraf\run.txt. The
  spawned window adds powershell.exe's own -NoExit so it stays open.

.ENCODING
  UTF-8 with BOM (required by Windows PowerShell 5.1).
#>
param(
  [switch]$TelegrafOnly
)
$ErrorActionPreference = "Stop"
# Package root = this file, up 3 levels (scripts/windows/agent -> package).
$Root = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot "..\..\.."))
if (-not (Test-Path -LiteralPath (Join-Path $Root "scripts"))) {
  throw "package root not found (script=$PSScriptRoot, expected 3 levels up)"
}
$env:MONITOR_ROOT = $Root
Set-Location -LiteralPath $Root

function Test-Port([int]$Port) {
  try {
    $hit = Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction Stop
    if ($hit) { return $true }
  } catch {}
  $pattern = ":$Port\s+\S+\s+LISTENING"
  return [bool](netstat -ano | Select-String -Pattern $pattern)
}

function Wait-Port([int]$Port, [int]$Seconds = 15) {
  for ($i = 0; $i -lt $Seconds; $i++) {
    if (Test-Port $Port) { return $true }
    Start-Sleep -Seconds 1
  }
  return $false
}

function Test-Proc([string]$Name) {
  return [bool](Get-Process -Name $Name -ErrorAction SilentlyContinue)
}

function Wait-Proc([string]$Name, [int]$Seconds = 15) {
  for ($i = 0; $i -lt $Seconds; $i++) {
    if (Test-Proc $Name) { return $true }
    Start-Sleep -Seconds 1
  }
  return $false
}

function Stop-TelegrafConsoles {
  # Match the console window started by this script (-TelegrafOnly) as well as
  # the old Telegraf\run.txt window, so upgrades clean up leftover windows.
  $hits = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
    $_.Name -match '^(powershell|pwsh)\.exe$' -and
    $_.ProcessId -ne $PID -and
    $_.CommandLine -and
    ($_.CommandLine -match 'Telegraf\\run\.txt' -or
     $_.CommandLine -match '-TelegrafOnly' -or
     $_.CommandLine -match "WindowTitle = 'Monitor Telegraf'")
  }
  if (-not $hits) { return }
  $hits | ForEach-Object {
    $targetId = $_.ProcessId
    # 枚举与实际 kill 之间进程可能已自行退出，此时 taskkill 会往 stderr 报
    # "process not found"，而 $ErrorActionPreference = "Stop" 会把它当成终止错误
    # 中断启动。这里先判存活，再局部降级并吞掉 stderr。
    if (-not (Get-Process -Id $targetId -ErrorAction SilentlyContinue)) { return }
    Write-Host ("closing leftover Telegraf console pid={0}" -f $targetId)
    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
      & taskkill.exe /F /T /PID $targetId 2>$null | Out-Null
    } finally {
      $ErrorActionPreference = $prevEap
    }
  }
}

function Ensure-Go() {
  if (Get-Command go -ErrorAction SilentlyContinue) { return }
  $env:Path = [Environment]::GetEnvironmentVariable("Path", "Machine") + ";" + [Environment]::GetEnvironmentVariable("Path", "User")
  if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw "go not found. Install Go 1.27+ and rerun."
  }
}

function Test-WindowsExe([string]$Path) {
  # 校验是不是 Windows 可执行文件（PE 以 "MZ" 开头；交叉编译残留的 Linux ELF 以 0x7F 'E' 开头）。
  try {
    $fs = [System.IO.File]::OpenRead($Path)
    try {
      $head = New-Object byte[] 2
      if ($fs.Read($head, 0, 2) -lt 2) { return $false }
      return ($head[0] -eq 0x4D -and $head[1] -eq 0x5A)
    } finally { $fs.Close() }
  } catch { return $false }
}

function Ensure-Built([string]$Exe, [string]$PackageDir, [string]$PackagePath) {
  # 不能只判断「文件是否存在」：若上次构建是在残留 GOOS=linux 的会话里跑的，
  # 文件会存在但内容是 Linux ELF，旧逻辑会跳过重建，于是永远修不好它，
  # 只在 Start-Process 时报「不是此操作系统平台的有效应用程序」。
  if ((Test-Path $Exe) -and (Test-WindowsExe $Exe)) { return }
  Ensure-Go
  if (Test-Path $Exe) { Write-Host "$Exe is not a Windows executable; rebuilding" }
  New-Item -ItemType Directory -Force (Split-Path $Exe) | Out-Null
  Write-Host "building $Exe"
  $prev = Get-Location
  Set-Location $PackageDir
  # 显式声明平台：GOOS/GOARCH 会从会话继承，不声明就可能产出错误平台的二进制。
  $env:CGO_ENABLED = "0"
  $env:GOOS = "windows"
  $env:GOARCH = "amd64"
  go build -trimpath -ldflags "-s -w" -o $Exe $PackagePath
  $code = $LASTEXITCODE
  Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
  Set-Location $prev
  if ($code -ne 0) { throw "go build failed for $Exe" }
  if (-not (Test-WindowsExe $Exe)) { throw "built $Exe is not a Windows executable" }
}

# ---------------------------------------------------------------------------
# Telegraf launcher (merged from the former Telegraf\run.txt).
# Sets MONITOR_* env, per-agent buffer dir, single-instance mutex, then runs
# telegraf.exe in the current console.
# ---------------------------------------------------------------------------

function Test-PlaceholderAgentId([string]$Id) {
  $Id = if ($null -eq $Id) { "" } else { $Id.Trim() }
  return ($Id -eq "" -or $Id -eq "replace-with-stable-ulid" -or $Id -eq "local-windows-002" -or $Id -eq "local-linux-001")
}

function Read-AgentIdentity([string]$Path) {
  $result = @{ agent_id = ""; environment = ""; site = ""; role = "" }
  if (-not (Test-Path -LiteralPath $Path)) { return $result }
  $inLabels = $false
  foreach ($line in [System.IO.File]::ReadAllLines($Path)) {
    $trim = $line.Trim()
    if ($trim -eq "" -or $trim.StartsWith("#")) { continue }
    if ($line -match '^agent_id:\s*"?([^"#]+)"?\s*$') {
      $result.agent_id = $Matches[1].Trim()
      $inLabels = $false
      continue
    }
    if ($line -match '^labels:\s*$') { $inLabels = $true; continue }
    if ($inLabels -and $line -match '^  (environment|site|role):\s*"?([^"#]*)"?\s*$') {
      $result[$Matches[1]] = $Matches[2].Trim()
      continue
    }
    if ($inLabels -and $line -match '^\S') { $inLabels = $false }
  }
  return $result
}

function Resolve-AgentYaml {
  $candidates = @(
    (Join-Path $Root "client\configs\agent.yaml"),
    (Join-Path $Root "client\configs\agent.windows.yaml"),
    (Join-Path $Root "client\configs\agent.example.yaml")
  )
  foreach ($c in $candidates) {
    if (Test-Path -LiteralPath $c) { return $c }
  }
  return $candidates[0]
}

function Initialize-TelegrafEnv {
  # TOML double-quoted paths treat \U as a unicode escape. Keep the env value slash-safe.
  $env:MONITOR_ROOT = $Root.Replace('\', '/')
  $agentYaml = Resolve-AgentYaml
  $ident = Read-AgentIdentity $agentYaml
  if (Test-PlaceholderAgentId $env:MONITOR_AGENT_ID) {
    if (-not (Test-PlaceholderAgentId $ident.agent_id)) { $env:MONITOR_AGENT_ID = $ident.agent_id }
  }
  if (-not $env:MONITOR_ENVIRONMENT) {
    if ($ident.environment) { $env:MONITOR_ENVIRONMENT = $ident.environment } else { $env:MONITOR_ENVIRONMENT = "test" }
  }
  if (-not $env:MONITOR_SITE) {
    if ($ident.site) { $env:MONITOR_SITE = $ident.site } else { $env:MONITOR_SITE = "local" }
  }
  if (-not $env:MONITOR_ROLE) {
    if ($ident.role) { $env:MONITOR_ROLE = $ident.role } else { $env:MONITOR_ROLE = "windows" }
  }
  if (Test-PlaceholderAgentId $env:MONITOR_AGENT_ID) {
    throw "agent_id missing in $agentYaml. Start monitor-agent once so it writes a stable id."
  }
  $env:MONITOR_MYSQL_DSN = "root:root@tcp(127.0.0.1:3306)/?parseTime=true"
  $env:MONITOR_REDIS_URL = "tcp://127.0.0.1:6379"
  $env:MONITOR_POSTGRES_ADDRESS = "postgres://postgres:123456@127.0.0.1:5432/postgres?sslmode=disable"
  return $agentYaml
}

function Repair-TelegrafBuffer([string]$path) {
  # Detect corrupted WAL/disk buffer segments and rotate them away BEFORE starting
  # Telegraf, otherwise Telegraf 1.40 can panic in wal.(*Log).Read with
  # "index out of range [0] with length 0" on Windows experimental disk buffer.
  if (-not (Test-Path -LiteralPath $path)) { return $false }
  $items = Get-ChildItem -LiteralPath $path -Force -Recurse -ErrorAction SilentlyContinue
  $damaged = $false
  if ($items) {
    $damaged = $false
    $suspicious = $items | Where-Object { $_.PSIsContainer -and $_.Name -match '^[a-f0-9]{64}$' }
    $damaged = [bool]$suspicious
    if (-not $damaged) {
      foreach ($file in ($items | Where-Object { -not $_.PSIsContainer })) {
        try {
          if ($file.Length -eq 0) { $damaged = $true; break }
          $name = $file.Name
          if ($name -match '^0+$') { $damaged = $true; break }
        } catch {
          $damaged = $true; break
        }
      }
    }
  }
  if ($damaged) {
    $rotated = "$path.corrupted-$(Get-Date -Format yyyyMMdd-HHmmss)"
    Rename-Item -LiteralPath $path -NewName ([System.IO.Path]::GetFileName($rotated)) -ErrorAction Stop
    Write-Host "[Telegraf] Rotated damaged buffer directory to $rotated"
    return $true
  }
  return $false
}

function Start-TelegrafHost {
  $telegrafExe = Join-Path $Root "Telegraf\telegraf.exe"
  $telegrafCfg = Join-Path $Root "Telegraf\telegraf.conf"
  if (-not (Test-Path -LiteralPath $telegrafExe)) { throw "missing $telegrafExe" }
  if (-not (Test-Path -LiteralPath $telegrafCfg)) { throw "missing $telegrafCfg" }

  $agentYaml = Initialize-TelegrafEnv

  $mutex = New-Object System.Threading.Mutex($false, "Global\MonitorTelegraf-$($env:MONITOR_AGENT_ID)")
  $owned = $false
  try {
    try {
      $owned = $mutex.WaitOne(0)
    } catch [System.Threading.AbandonedMutexException] {
      $owned = $true
    }
    if (-not $owned) {
      throw "Telegraf is already running for agent $($env:MONITOR_AGENT_ID)"
    }

    $bufferRoot = Join-Path $Root "Telegraf\buffer"
    $buffer = Join-Path $bufferRoot $env:MONITOR_AGENT_ID
    if ((Test-Path $bufferRoot) -and -not (Test-Path $buffer)) {
      $legacy = Get-ChildItem $bufferRoot -Force -ErrorAction SilentlyContinue
      if ($legacy.Count -gt 0) {
        Rename-Item $bufferRoot "$bufferRoot.legacy-$(Get-Date -Format yyyyMMdd-HHmmss)"
      }
    }
    New-Item -ItemType Directory -Force $buffer | Out-Null
    $null = Repair-TelegrafBuffer $buffer
    New-Item -ItemType Directory -Force -Path $buffer -ErrorAction SilentlyContinue | Out-Null

    Write-Host ("Telegraf starting: agent_id={0} root={1} config={2}" -f $env:MONITOR_AGENT_ID, $env:MONITOR_ROOT, $agentYaml)
    & $telegrafExe --config $telegrafCfg --non-strict-env-handling
  } finally {
    if ($owned) {
      try { $mutex.ReleaseMutex() } catch {}
    }
    $mutex.Dispose()
  }
}

# ---------------------------------------------------------------------------
# Entry points
# ---------------------------------------------------------------------------

if ($TelegrafOnly) {
  # Run Telegraf in this console (the spawned "Monitor Telegraf" window).
  # The window is kept open by powershell.exe -NoExit; errors are printed here
  # instead of closing the window.
  try {
    Start-TelegrafHost
  } catch {
    Write-Host "[Telegraf] $($_.Exception.Message)"
    if ($Host.Name -eq "ConsoleHost" -and -not [Console]::IsInputRedirected) {
      Read-Host "Press Enter to close this window" | Out-Null
    }
  }
  return
}

$agentExe = Join-Path $Root "client\monitor-agent.exe"
$agentCfg = Join-Path $Root "client\configs\agent.yaml"
Ensure-Built $agentExe (Join-Path $Root "client") ".\cmd\monitor-agent"
if (-not (Test-Path $agentCfg)) { throw "missing $agentCfg" }

Write-Host "==> agent host start  $Root"

if (-not (Test-Port 9510)) {
  Write-Host "starting monitor-agent"
  Start-Process -FilePath $agentExe -ArgumentList @("--config", $agentCfg) -WorkingDirectory $Root -WindowStyle Normal
} else {
  Write-Host "[SKIP] Agent port 9510 already listening"
}

if (-not (Wait-Port 9510 15)) {
  throw "Agent :9510 did not come up; Telegraf not started"
}

if (Test-Proc "telegraf") {
  Write-Host "[SKIP] Telegraf process already running"
} else {
  Stop-TelegrafConsoles
  Write-Host "starting Telegraf (visible console)"
  $scriptPath = $PSCommandPath
  $cmd = "`$Host.UI.RawUI.WindowTitle = 'Monitor Telegraf'; & '$scriptPath' -TelegrafOnly"
  Start-Process -FilePath "powershell.exe" -ArgumentList @(
    "-NoProfile", "-ExecutionPolicy", "Bypass", "-NoExit", "-Command", $cmd
  ) -WindowStyle Normal
  if (-not (Wait-Proc "telegraf" 15)) {
    throw "Telegraf did not stay up. Look at the Monitor Telegraf window for the error."
  }
}

Write-Host "done. Agent health: http://127.0.0.1:9511/healthz"
Write-Host "stop: powershell -File .\scripts\windows\agent\stop.ps1"
