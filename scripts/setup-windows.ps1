#Requires -Version 5.1
# Install or reuse local dependencies and build the monitor stack on Windows.
# Already-installed PostgreSQL / InfluxDB / Telegraf are skipped.
# Listening ports or running processes are not started again.
# Encoding: UTF-8 with BOM (required by Windows PowerShell 5.1).
param(
  [switch]$SkipInstall,
  [switch]$BuildOnly
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

# 入口处统一锁定构建目标为 Windows，并贯穿整个脚本。
# 原因：GOOS/GOARCH 会从当前会话继承，而本脚本只产出 Windows 二进制。若之前在同一
# 终端里做过 Linux 交叉编译（$env:GOOS = "linux"）却忘记清理，后续的
# `go build -o xxx.exe` 会编译出 Linux ELF 却写进 .exe 路径——文件大小正常、名字正常，
# 直到 Start-Process 才报「指定的可执行文件不是此操作系统平台的有效应用程序」。
# 在入口显式声明后，构建段与 `go run .\cmd\certgen` 这类命令都一并受保护。
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"

function Write-Step($text) { Write-Host ""; Write-Host "==> $text" -ForegroundColor Cyan }
function Write-Skip($name, $reason) { Write-Host "[SKIP] $name - $reason" -ForegroundColor Green }
function Write-Need($name, $reason) { Write-Host "[NEED] $name - $reason" -ForegroundColor Yellow }

function Test-Port([int]$Port) {
  return [bool](Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue)
}

function Test-Cmd($Name) {
  return [bool](Get-Command $Name -ErrorAction SilentlyContinue)
}

function Test-Proc([string[]]$Names) {
  foreach ($name in $Names) {
    if (Get-Process -Name $name -ErrorAction SilentlyContinue) { return $true }
  }
  return $false
}

function Find-ServiceLike([string[]]$Patterns) {
  $services = Get-Service -ErrorAction SilentlyContinue
  if (-not $services) { return $null }
  foreach ($svc in $services) {
    foreach ($pat in $Patterns) {
      if ($svc.Name -like $pat -or $svc.DisplayName -like $pat) { return $svc }
    }
  }
  return $null
}

function Find-FirstFile([string[]]$Paths) {
  foreach ($path in $Paths) {
    if (-not $path) { continue }
    $hits = @(Get-Item -Path $path -ErrorAction SilentlyContinue)
    if ($hits.Count -gt 0) { return $hits[0].FullName }
  }
  return $null
}

function Resolve-CmdPath($Name) {
  $cmd = Get-Command $Name -ErrorAction SilentlyContinue
  if ($cmd -and $cmd.Source) { return $cmd.Source }
  return $null
}

function Ensure-WingetPackage($Id, $Name) {
  if ($SkipInstall) {
    Write-Skip $Name "SkipInstall switch set"
    return
  }
  if (-not (Test-Cmd winget)) {
    Write-Need $Name "winget not found, install $Id manually"
    return
  }
  Write-Step "winget install $Name ($Id)"
  winget install --id $Id -e --accept-package-agreements --accept-source-agreements
}

function Show-Port([int]$Port, $Label) {
  if (Test-Port $Port) {
    Write-Host "  port $Port $Label LISTEN" -ForegroundColor Green
    return $true
  }
  Write-Host "  port $Port $Label down" -ForegroundColor DarkYellow
  return $false
}

Write-Step "repo $Root"
Write-Step "check ports"
$pgUp = Show-Port 5432 "PostgreSQL"
$influxUp = Show-Port 8086 "InfluxDB"
Show-Port 9500 "Collector gRPC" | Out-Null
Show-Port 8090 "webserver" | Out-Null
Show-Port 9510 "Agent metrics" | Out-Null

$pgExe = Resolve-CmdPath "psql"
if (-not $pgExe) {
  $pgExe = Find-FirstFile @(
    "C:\Program Files\PostgreSQL\*\bin\psql.exe",
    "C:\Program Files (x86)\PostgreSQL\*\bin\psql.exe"
  )
}
$pgSvc = Find-ServiceLike @("postgresql*", "postgres*")
$pgInstalled = [bool]$pgExe -or [bool]$pgSvc -or $pgUp

$workspaceInflux = Join-Path $Root "influxdb2\influxdb2_windows_amd64\influxd.exe"
$influxExe = Resolve-CmdPath "influxd"
if (-not $influxExe) {
  $influxExe = Find-FirstFile @(
    $workspaceInflux,
    "C:\Program Files\InfluxData\influxdb\influxd.exe",
    "C:\Program Files\InfluxData\influxdb2\influxd.exe"
  )
}
$influxSvc = Find-ServiceLike @("influxdb*", "influxd*")
$influxRunning = $influxUp -or (Test-Proc @("influxd"))
$influxInstalled = [bool]$influxExe -or [bool]$influxSvc -or $influxRunning

$workspaceTelegraf = Join-Path $Root "Telegraf\telegraf.exe"
$telegrafExe = Resolve-CmdPath "telegraf"
if (-not $telegrafExe) {
  $telegrafExe = Find-FirstFile @(
    $workspaceTelegraf,
    "C:\Program Files\InfluxData\telegraf\telegraf.exe",
    "C:\Program Files\Telegraf\telegraf.exe"
  )
}
$telegrafSvc = Find-ServiceLike @("telegraf*")
$telegrafRunning = (Test-Proc @("telegraf")) -or ($telegrafSvc -and $telegrafSvc.Status -eq "Running")
$telegrafInstalled = [bool]$telegrafExe -or [bool]$telegrafSvc -or $telegrafRunning

$pgWhere = "-"
if ($pgExe) { $pgWhere = $pgExe } elseif ($pgSvc) { $pgWhere = $pgSvc.Name }
$influxWhere = "-"
if ($influxExe) { $influxWhere = $influxExe } elseif ($influxSvc) { $influxWhere = $influxSvc.Name }
$tgWhere = "-"
if ($telegrafExe) { $tgWhere = $telegrafExe } elseif ($telegrafSvc) { $tgWhere = $telegrafSvc.Name }

Write-Host ""
Write-Host "  PostgreSQL  installed=$pgInstalled  port5432=$pgUp  $pgWhere"
Write-Host "  InfluxDB    installed=$influxInstalled  port8086=$influxUp  $influxWhere"
Write-Host "  Telegraf    installed=$telegrafInstalled  running=$telegrafRunning  $tgWhere"

if (-not $BuildOnly) {
  if (-not (Test-Cmd go)) {
    Ensure-WingetPackage "GoLang.Go" "Go"
    $env:Path = [Environment]::GetEnvironmentVariable("Path", "Machine") + ";" + [Environment]::GetEnvironmentVariable("Path", "User")
  }
  if (Test-Cmd go) { go version } else { throw "go not found. Install Go 1.27+ and reopen the terminal." }

  $protoc = Join-Path $Root "protoc64\bin\protoc.exe"
  if (Test-Path $protoc) {
    $env:Path = "$(Split-Path $protoc);$env:Path"
    & $protoc --version
  } else {
    Write-Need "protoc" "missing protoc64\bin\protoc.exe"
  }

  if (-not (Test-Cmd node)) { Ensure-WingetPackage "OpenJS.NodeJS.LTS" "Node.js LTS" }
  if (-not (Test-Cmd pnpm) -and (Test-Cmd npm)) { npm install -g pnpm }

  if (-not $SkipInstall) {
    Write-Step "frontend dependencies (web/)"
    if (-not (Test-Cmd pnpm)) {
      throw "pnpm not found. Install Node.js LTS, then: npm install -g pnpm"
    }
    $webDir = Join-Path $Root "web"
    if (-not (Test-Path -LiteralPath (Join-Path $webDir "package.json"))) {
      throw "missing $webDir\package.json"
    }
    Set-Location -LiteralPath $webDir
    pnpm install
    if ($LASTEXITCODE -ne 0) { throw "pnpm install failed in web/" }
    Set-Location -LiteralPath $Root
  } else {
    Write-Skip "pnpm install" "SkipInstall switch set"
  }

  Write-Step "PostgreSQL"
  if ($pgUp) {
    Write-Skip "PostgreSQL" "port 5432 already listening"
  } elseif ($pgInstalled) {
    Write-Skip "PostgreSQL install" "already installed"
    if ($pgSvc -and $pgSvc.Status -ne "Running") {
      Write-Host "starting service $($pgSvc.Name)"
      try { Start-Service -Name $pgSvc.Name } catch { Write-Need "PostgreSQL" "Start-Service failed: $_" }
      Start-Sleep 2
      if (Test-Port 5432) { Write-Skip "PostgreSQL" "port 5432 is now listening" }
      else { Write-Need "PostgreSQL" "installed but port 5432 is still down" }
    } else {
      Write-Need "PostgreSQL" "installed but port 5432 is down; start the service manually"
    }
  } else {
    Ensure-WingetPackage "PostgreSQL.PostgreSQL.16" "PostgreSQL 16"
    Write-Need "PostgreSQL" "set the postgres password in the installer, then confirm localhost:5432"
  }

  Write-Step "InfluxDB"
  # Do not start influxd here. setup used to launch workspace --bolt-path, which conflicts with
  # server\start.ps1 (uses %USERPROFILE%\.influxdbv2). Start InfluxDB via scripts\windows\server\start.ps1.
  if ($influxUp -or (Test-Proc @("influxd"))) {
    Write-Skip "InfluxDB" "port 8086 or influxd already running (stop before server start if token fails)"
  } elseif ($influxInstalled) {
    Write-Skip "InfluxDB install" "influxd present; start with scripts\windows\server\start.ps1"
    if ($influxSvc -and $influxSvc.Status -eq "Running") {
      Write-Need "InfluxDB" "Windows service is running; server start.ps1 will restart :8086 for profile .influxdbv2"
    }
  } else {
    Write-Need "InfluxDB" "not found. Unpack the Windows zip to influxdb2\influxdb2_windows_amd64\ and rerun"
  }

  Write-Step "Telegraf"
  if ($telegrafRunning) {
    Write-Skip "Telegraf" "process or service already running"
  } elseif ($telegrafInstalled) {
    Write-Skip "Telegraf install" "telegraf.exe already present; start it after Agent"
  } else {
    Write-Need "Telegraf" "telegraf.exe not found. Put it in Telegraf\ or install the official Windows build"
  }
}

Write-Step "create runtime dirs"
New-Item -ItemType Directory -Force @(
  "$Root\client\configs",
  "$Root\client\state",
  "$Root\client\certs",
  "$Root\Telegraf\buffer",
  "$Root\dist\windows-amd64"
) | Out-Null

if (-not (Test-Path "$Root\client\certs\ca.pem")) {
  Write-Step "generate local test certs"
  Set-Location "$Root\client"
  go run .\cmd\certgen -out "$Root\client\certs"
  Set-Location $Root
} else {
  Write-Skip "certs" "client\certs\ca.pem already exists"
}

Write-Step "build Agent / Collector / Webserver"
# 必须显式声明目标平台。本脚本产出的是 Windows 二进制，而 GOOS/GOARCH 会从当前会话
# 继承：若之前在同一终端里做过 Linux 交叉编译（$env:GOOS = "linux"）却忘记清理，
# 这里就会编译出 Linux ELF 却写进 .exe 路径——文件大小正常、名字正常，
# 直到 Start-Process 才报「指定的可执行文件不是此操作系统平台的有效应用程序」。
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
Set-Location "$Root\client"
go build -trimpath -ldflags "-s -w" -o "$Root\client\monitor-agent.exe" .\cmd\monitor-agent
go build -trimpath -ldflags "-s -w" -o "$Root\dist\windows-amd64\monitor-agent.exe" .\cmd\monitor-agent
Set-Location "$Root\server"
go build -trimpath -ldflags "-s -w" -o "$Root\server\collector.exe" .\cmd\collector
go build -trimpath -ldflags "-s -w" -o "$Root\dist\windows-amd64\collector.exe" .\cmd\collector
Set-Location "$Root\webserver"
go build -trimpath -ldflags "-s -w" -o "$Root\webserver\webserver.exe" .\cmd\webserver
Set-Location $Root
Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue

# 构建结果自检：把「静默产出错误架构的二进制」变成「构建当场失败并说明原因」。
# 只比对文件头（PE 以 "MZ" 开头；Linux ELF 以 0x7F 'E' 开头），不依赖任何外部工具。
Write-Step "verify binaries"
$foreign = @()
foreach ($rel in @("client\monitor-agent.exe", "server\collector.exe", "webserver\webserver.exe",
                   "dist\windows-amd64\monitor-agent.exe", "dist\windows-amd64\collector.exe")) {
  $full = Join-Path $Root $rel
  $fs = [System.IO.File]::OpenRead($full)
  try {
    $head = New-Object byte[] 2
    $null = $fs.Read($head, 0, 2)
  } finally { $fs.Close() }
  if ($head[0] -eq 0x4D -and $head[1] -eq 0x5A) {
    Write-Host "  [OK ] $rel" -ForegroundColor Green
  } else {
    Write-Host "  [BAD] $rel 不是 Windows 可执行文件（疑似交叉编译残留）" -ForegroundColor Red
    $foreign += $rel
  }
}
if ($foreign.Count -gt 0) {
  throw "以下产物不是 Windows 可执行文件，请检查会话里的 GOOS/GOARCH：$($foreign -join ', ')"
}

Write-Host ""
Write-Host "recheck ports" -ForegroundColor Cyan
Show-Port 5432 "PostgreSQL" | Out-Null
Show-Port 8086 "InfluxDB" | Out-Null

Write-Host ""
Write-Host "Done." -ForegroundColor Green
Write-Host "1. powershell -File .\scripts\windows\server\start.ps1  (InfluxDB + Collector + webserver + pnpm dev)"
Write-Host "2. If InfluxDB is not initialized yet, open http://localhost:8086  org=hkc  bucket=bucket, set token in server.local.yaml"
Write-Host '3. $env:WEBSERVER_ADMIN_PASSWORD = "Monitor123!"  (optional; start.ps1 has a default)'
Write-Host "4. powershell -File .\scripts\windows\agent\start.ps1"
