#Requires -Version 5.1
# Start agent host only: monitor-agent + Telegraf.
# Encoding: UTF-8 with BOM (required by Windows PowerShell 5.1).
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
  $hits = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
    $_.Name -match '^(powershell|pwsh)\.exe$' -and
    $_.ProcessId -ne $PID -and
    $_.CommandLine -and
    ($_.CommandLine -match 'Telegraf\\run\.txt' -or $_.CommandLine -match "WindowTitle = 'Monitor Telegraf'")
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

$agentExe = Join-Path $Root "client\monitor-agent.exe"
$agentCfg = Join-Path $Root "client\configs\agent.yaml"
$runTxt = Join-Path $Root "Telegraf\run.txt"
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
  if (-not (Test-Path $runTxt)) { throw "missing $runTxt" }
  Write-Host "starting Telegraf via Telegraf\run.txt (visible console)"
  $cmd = "`$Host.UI.RawUI.WindowTitle = 'Monitor Telegraf'; Set-Location -LiteralPath '$Root'; Invoke-Expression (Get-Content -LiteralPath '$runTxt' -Raw)"
  Start-Process -FilePath "powershell.exe" -ArgumentList @(
    "-NoProfile", "-ExecutionPolicy", "Bypass", "-NoExit", "-Command", $cmd
  ) -WindowStyle Normal
  if (-not (Wait-Proc "telegraf" 15)) {
    throw "Telegraf did not stay up. Look at the Monitor Telegraf window for the error."
  }
}

Write-Host "done. Agent health: http://127.0.0.1:9511/healthz"
Write-Host "stop: powershell -File .\scripts\windows\agent\stop.ps1"
