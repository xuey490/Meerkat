#Requires -Version 5.1
# Start center host: PostgreSQL, InfluxDB, Collector, webserver.
# Encoding: UTF-8 with BOM (required by Windows PowerShell 5.1).
$ErrorActionPreference = "Stop"
# Package root = this file, up 3 levels (scripts/windows/server -> package).
$Root = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot "..\..\.."))
if (-not (Test-Path -LiteralPath (Join-Path $Root "scripts"))) {
  throw "package root not found (script=$PSScriptRoot, expected 3 levels up)"
}
$env:MONITOR_ROOT = $Root
Set-Location -LiteralPath $Root

function Read-YamlToken([string]$Path) {
  if (-not (Test-Path $Path)) { return $null }
  foreach ($line in Get-Content -LiteralPath $Path) {
    if ($line -match '^\s*token:\s*"([^"]+)"') { return $Matches[1] }
    if ($line -match "^\s*token:\s*'([^']+)'") { return $Matches[1] }
    if ($line -match '^\s*token:\s*(\S+)\s*$') {
      # 防御 `token: ""` 这类空置行：(\S+) 会把两个引号字符当值捕获（曾导致
      # 「loaded from yaml」却拿引号串去请求 InfluxDB 得到 unauthorized）。
      $value = $Matches[1]
      if ($value -notmatch '^["'']+$') { return $value }
    }
  }
  return $null
}

function Read-DotEnvValue([string]$Path, [string]$Key) {
  if (-not (Test-Path $Path)) { return $null }
  foreach ($line in Get-Content -LiteralPath $Path) {
    if ($line -match ('^\s*' + $Key + '\s*=\s*(.+?)\s*$')) {
      $value = $Matches[1]
      if (($value.StartsWith('"') -and $value.EndsWith('"') -and $value.Length -ge 2) -or
          ($value.StartsWith("'") -and $value.EndsWith("'") -and $value.Length -ge 2)) {
        $value = $value.Substring(1, $value.Length - 2)
      }
      if ($value) { return $value }
      return $null
    }
  }
  return $null
}

function Test-Port([int]$Port) {
  # Get-NetTCPConnection often throws "Access is denied" without elevation.
  # netstat works for the same user and is enough to see LISTENING.
  try {
    $hit = Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction Stop
    if ($hit) { return $true }
  } catch {}
  $pattern = ":$Port\s+\S+\s+LISTENING"
  return [bool](netstat -ano | Select-String -Pattern $pattern)
}

function Test-InfluxUp {
  try {
    $r = Invoke-WebRequest -Uri "http://127.0.0.1:8086/health" -UseBasicParsing -TimeoutSec 2
    if ($r.StatusCode -ge 200) { return $true }
  } catch {}
  return $false
}

function Wait-Influx([int]$Seconds = 25) {
  for ($i = 0; $i -lt $Seconds; $i++) {
    if (Test-InfluxUp) { return $true }
    Start-Sleep -Seconds 1
  }
  return $false
}

function Wait-Port([int]$Port, [int]$Seconds = 60) {
  for ($i = 0; $i -lt $Seconds; $i++) {
    if (Test-Port $Port) { return $true }
    Start-Sleep -Seconds 1
  }
  return $false
}

function Ensure-Pnpm {
  if (Get-Command pnpm -ErrorAction SilentlyContinue) { return }
  $env:Path = [Environment]::GetEnvironmentVariable("Path", "Machine") + ";" + [Environment]::GetEnvironmentVariable("Path", "User")
  if (Get-Command pnpm -ErrorAction SilentlyContinue) { return }
  if (Get-Command npm -ErrorAction SilentlyContinue) {
    npm install -g pnpm
    if ($LASTEXITCODE -ne 0) { throw "npm install -g pnpm failed" }
    return
  }
  throw "pnpm not found. Run scripts\setup-windows.ps1 or install Node.js + pnpm."
}

function Test-InfluxToken([string]$Token) {
  if (-not $Token) { return $false }
  try {
    $r = Invoke-WebRequest -Uri "http://127.0.0.1:8086/api/v2/orgs" -Headers @{ Authorization = "Token $Token" } -UseBasicParsing -TimeoutSec 3
    return $r.StatusCode -lt 400
  } catch {
    return $false
  }
}

function Get-PidsOnPort([int]$Port) {
  $found = New-Object 'System.Collections.Generic.List[int]'
  $pattern = ":$Port\s+\S+\s+LISTENING\s+(\d+)"
  netstat -ano | ForEach-Object {
    if ($_ -match $pattern) {
      $id = [int]$Matches[1]
      if ($id -gt 0 -and $id -ne $PID -and -not $found.Contains($id)) { $found.Add($id) }
    }
  }
  return $found
}

function Stop-ProcessTree([int]$TargetId, [string]$Label) {
  # taskkill 对已经不存在的进程会往 stderr 写错误，而脚本开头设了
  # $ErrorActionPreference = "Stop"：PowerShell 5.1 会把原生命令的 stderr 包装成
  # 终止错误并中断整个启动流程。但「进程已经不在了」恰恰是本函数要达成的结果，
  # 不该算失败——同一个 influxd 会同时被「按端口」和「按进程名」扫到，第二次必撞。
  # 因此先确认进程仍在，再局部降级并吞掉 stderr。
  if ($TargetId -le 0 -or $TargetId -eq $PID) { return }
  if (-not (Get-Process -Id $TargetId -ErrorAction SilentlyContinue)) { return }
  Write-Host ("stopping {0} pid={1}" -f $Label, $TargetId)
  $prevEap = $ErrorActionPreference
  $ErrorActionPreference = "Continue"
  try {
    & taskkill.exe /F /T /PID $TargetId 2>$null | Out-Null
  } finally {
    $ErrorActionPreference = $prevEap
  }
}

function Stop-InfluxRunning {
  foreach ($id in (Get-PidsOnPort 8086)) { Stop-ProcessTree $id "influxd(:8086)" }
  # 再扫一遍按名字残留的实例（可能没有监听 8086，例如上次启动失败留下的）。
  Get-Process -Name influxd -ErrorAction SilentlyContinue | ForEach-Object { Stop-ProcessTree $_.Id "influxd" }
  for ($i = 0; $i -lt 20; $i++) {
    if (-not (Test-InfluxUp) -and -not (Test-Port 8086)) { return }
    Start-Sleep -Seconds 1
  }
  if (Test-Port 8086) {
    throw "InfluxDB port 8086 is still in use after stop. Run scripts\windows\server\stop.ps1 or close influxd manually."
  }
}

function Start-InfluxProcess([string]$Influxd, [string]$InfluxDir) {
  if (-not (Test-Path -LiteralPath $Influxd)) {
    throw "InfluxDB binary missing: $Influxd"
  }
  try { Unblock-File -LiteralPath $Influxd -ErrorAction SilentlyContinue } catch {}
  Write-Host "starting $Influxd  (data: $env:USERPROFILE\.influxdbv2)"
  Start-Process -FilePath $env:ComSpec -ArgumentList @(
    "/c", "`"$Influxd`" & exit"
  ) -WorkingDirectory $InfluxDir -WindowStyle Minimized
  if (-not (Wait-Influx 30)) {
    throw "InfluxDB did not answer http://127.0.0.1:8086/health"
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

Write-Host "==> center host start  $Root"
Ensure-Built (Join-Path $Root "server\collector.exe") (Join-Path $Root "server") ".\cmd\collector"
Ensure-Built (Join-Path $Root "webserver\webserver.exe") (Join-Path $Root "webserver") ".\cmd\webserver"

# 密钥自 P0 整改后统一放仓库根目录 .env（MONITOR_INFLUX_TOKEN）。
# .env 优先于预置环境变量：交互控制台的进程环境可能残留历史值（例如早期 bug
# 曾把 yaml 空引号串写入 $env:），以 .env 为准可免疫会话污染。
$fromDotEnv = Read-DotEnvValue (Join-Path $Root ".env") "MONITOR_INFLUX_TOKEN"
if ($fromDotEnv) {
  if ($env:MONITOR_INFLUX_TOKEN -ne $fromDotEnv) {
    $env:MONITOR_INFLUX_TOKEN = $fromDotEnv
    Write-Host "[OK] MONITOR_INFLUX_TOKEN loaded from .env"
  }
} elseif (-not $env:MONITOR_INFLUX_TOKEN) {
  $fromYaml = Read-YamlToken (Join-Path $Root "server\configs\server.local.yaml")
  if (-not $fromYaml) {
    $fromYaml = Read-YamlToken (Join-Path $Root "webserver\configs\webserver.yaml")
  }
  $placeholder = @("replace-with-an-influxdb-api-token", "<write-token>", "<token>")
  if ($fromYaml -and ($placeholder -notcontains $fromYaml)) {
    $env:MONITOR_INFLUX_TOKEN = $fromYaml
    Write-Host "[OK] MONITOR_INFLUX_TOKEN loaded from local yaml"
  } else {
    throw "MONITOR_INFLUX_TOKEN 未设置：请在仓库根目录 .env 填入（scripts\gen-secrets.ps1 可生成 .env 模板）"
  }
} elseif ($env:MONITOR_INFLUX_TOKEN.Trim('"', "'") -eq '') {
  # 预置环境变量是纯引号垃圾且无 .env 可覆盖：清掉再走 yaml 兜底
  $env:MONITOR_INFLUX_TOKEN = $null
  $fromYaml = Read-YamlToken (Join-Path $Root "server\configs\server.local.yaml")
  if (-not $fromYaml) {
    $fromYaml = Read-YamlToken (Join-Path $Root "webserver\configs\webserver.yaml")
  }
  if ($fromYaml -and ($fromYaml -notmatch '^["'']+$')) {
    $env:MONITOR_INFLUX_TOKEN = $fromYaml
    Write-Host "[OK] MONITOR_INFLUX_TOKEN loaded from local yaml"
  } else {
    throw "MONITOR_INFLUX_TOKEN 未设置：请在仓库根目录 .env 填入（scripts\gen-secrets.ps1 可生成 .env 模板）"
  }
}

Write-Host "-- PostgreSQL"
if (Test-Port 5432) {
  Write-Host "[SKIP] PostgreSQL port 5432 already listening"
} else {
  $pgSvc = Find-ServiceLike @("postgresql*", "postgres*")
  if ($pgSvc) {
    Write-Host "starting service $($pgSvc.Name)"
    try {
      Start-Service -Name $pgSvc.Name -ErrorAction Stop
      Start-Sleep 2
    } catch {
      Write-Host "[NEED] Start-Service denied (not a config bug). Start PostgreSQL from services.msc if :5432 stays down."
    }
  }
  if (-not (Test-Port 5432)) {
    throw "PostgreSQL port 5432 is down. Start service postgresql-x64-* first."
  }
}

Write-Host "-- InfluxDB"
# Manual start is: cd influxdb2_windows_amd64; .\influxd.exe
# That uses %USERPROFILE%\.influxdbv2 (initialized org/token).
# Do NOT pass --bolt-path to the workspace copy: that empty DB rejects the token (unauthorized).
$influxd = Join-Path $Root "influxdb2\influxdb2_windows_amd64\influxd.exe"
$influxDir = Split-Path $influxd
if (Test-InfluxUp -or (Test-Port 8086)) {
  if (Test-InfluxToken $env:MONITOR_INFLUX_TOKEN) {
    Write-Host "InfluxDB on :8086; restarting for a clean instance (profile .influxdbv2)..."
  } else {
    Write-Host "InfluxDB on :8086 but token mismatch; stopping wrong instance..."
  }
  Stop-InfluxRunning
}
Start-InfluxProcess $influxd $influxDir
if (-not (Test-InfluxToken $env:MONITOR_INFLUX_TOKEN)) {
  throw "InfluxDB is up but the token is unauthorized。请核对仓库根目录 .env 的 MONITOR_INFLUX_TOKEN 是否与 InfluxDB（org=hkc bucket=bucket）中的授权一致；首次部署先打开 http://127.0.0.1:8086 完成 setup。"
}
Write-Host "[OK] InfluxDB token accepted (hkc / bucket)"

Write-Host "-- Collector"
if (-not (Test-Port 9500)) {
  $exe = Join-Path $Root "server\collector.exe"
  if (-not (Test-Path $exe)) { throw "missing $exe" }
  Start-Process -FilePath $exe -ArgumentList @(
    "-config", "$Root\server\configs\server.local.yaml"
  ) -WorkingDirectory $Root -WindowStyle Minimized
} else {
  Write-Host "[SKIP] Collector port 9500 already listening"
}

Write-Host "-- webserver"
if (-not (Test-Port 8090)) {
  if (-not $env:WEBSERVER_ADMIN_PASSWORD) { $env:WEBSERVER_ADMIN_PASSWORD = "Monitor123!" }
  $exe = Join-Path $Root "webserver\webserver.exe"
  if (-not (Test-Path $exe)) { throw "missing $exe" }
  Start-Process -FilePath $exe -ArgumentList @(
    "-config", "$Root\webserver\configs\webserver.yaml"
  ) -WorkingDirectory "$Root\webserver" -WindowStyle Minimized
} else {
  Write-Host "[SKIP] webserver port 8090 already listening"
}

Write-Host "-- frontend (pnpm dev)"
$webDir = Join-Path $Root "web"
$webPort = 3000
if (Test-Port $webPort) {
  Write-Host "[SKIP] frontend port $webPort already listening"
  Start-Process "http://127.0.0.1:$webPort/"
} else {
  if (-not (Test-Path -LiteralPath (Join-Path $webDir "node_modules"))) {
    throw "web/node_modules missing. Run: powershell -File .\scripts\setup-windows.ps1"
  }
  Ensure-Pnpm
  Write-Host "starting pnpm run dev in web\ (console window)"
  $cmd = "`$Host.UI.RawUI.WindowTitle = 'Monitor Web (pnpm dev)'; Set-Location -LiteralPath '$webDir'; pnpm run dev"
  Start-Process -FilePath "powershell.exe" -ArgumentList @(
    "-NoProfile", "-ExecutionPolicy", "Bypass", "-NoExit", "-Command", $cmd
  ) -WindowStyle Normal
  if (-not (Wait-Port $webPort 90)) {
    throw "Frontend :$webPort did not come up. Check the Monitor Web console for errors."
  }
  Start-Process "http://127.0.0.1:$webPort/"
}

Write-Host "done. Health: http://127.0.0.1:8086/health  http://127.0.0.1:8090/healthz"
Write-Host "Frontend: http://127.0.0.1:$webPort/"
Write-Host "stop: powershell -File .\scripts\windows\server\stop.ps1"
