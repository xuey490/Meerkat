#Requires -Version 5.1
# Stop center host: Collector + webserver + InfluxDB (:8086). Use -Infra to also stop PostgreSQL.
# Encoding: UTF-8 with BOM (required by Windows PowerShell 5.1).
param(
  [switch]$Infra
)

$ErrorActionPreference = "Continue"
$Root = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot "..\..\.."))

function Stop-Named([string[]]$Names) {
  $procs = Get-Process -Name $Names -ErrorAction SilentlyContinue
  if (-not $procs) {
    Write-Host "[SKIP] none of: $($Names -join ', ')"
    return
  }
  $procs | ForEach-Object {
    Write-Host ("stopping {0} pid={1}" -f $_.ProcessName, $_.Id)
    Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue
  }
}

function Get-PidsOnPort([int]$Port) {
  # Get-NetTCPConnection often throws Access denied. netstat works for the same user.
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

function Stop-Port([int]$Port, [string]$Label) {
  $ids = Get-PidsOnPort $Port
  if ($ids.Count -eq 0) {
    Write-Host "[SKIP] nothing listening on :$Port ($Label)"
    return
  }
  foreach ($id in $ids) {
    $wmi = Get-CimInstance Win32_Process -Filter "ProcessId=$id" -ErrorAction SilentlyContinue
    $parentId = 0
    if ($wmi) { $parentId = [int]$wmi.ParentProcessId }
    $name = (Get-Process -Id $id -ErrorAction SilentlyContinue).ProcessName
    if (-not $name) { $name = $Label }
    Write-Host ("stopping {0} pid={1} on :{2}" -f $name, $id, $Port)
    & taskkill.exe /F /T /PID $id | Out-Null
    if ($parentId -gt 4 -and $parentId -ne $PID) {
      $pp = Get-CimInstance Win32_Process -Filter "ProcessId=$parentId" -ErrorAction SilentlyContinue
      if ($pp -and $pp.Name -match '^(cmd|powershell|pwsh)\.exe$' -and $pp.CommandLine -match 'influxd') {
        Write-Host ("closing console pid={0} (exit)" -f $parentId)
        & taskkill.exe /F /T /PID $parentId | Out-Null
      }
    }
  }
}

function Stop-WebDev {
  Write-Host "-- frontend :3000 (pnpm dev)"
  Stop-Port 3000 "Vite dev"
  $webMarker = [regex]::Escape((Join-Path $Root "web"))
  Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
    $_.Name -match '^(powershell|pwsh|cmd)\.exe$' -and
    $_.ProcessId -ne $PID -and
    $_.CommandLine -and
    $_.CommandLine -match 'pnpm(\.cmd)? run dev' -and
    $_.CommandLine -match $webMarker
  } | ForEach-Object {
    Write-Host ("closing frontend console pid={0}" -f $_.ProcessId)
    & taskkill.exe /F /T /PID $_.ProcessId | Out-Null
  }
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

Write-Host "==> center host stop"
Stop-WebDev
Stop-Named @("collector", "webserver")

$goKids = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue |
  Where-Object {
    $_.Name -eq "go.exe" -and $_.CommandLine -and (
      $_.CommandLine -match "cmd[\\/]collector" -or
      $_.CommandLine -match "cmd[\\/]webserver"
    )
  }
if ($goKids) {
  $goKids | ForEach-Object {
    Write-Host ("stopping go.exe pid={0}" -f $_.ProcessId)
    Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue
  }
}

Write-Host "-- InfluxDB :8086"
Stop-Port 8086 "InfluxDB"
Get-Process -Name influxd -ErrorAction SilentlyContinue | ForEach-Object {
  Write-Host ("stopping leftover influxd pid={0}" -f $_.Id)
  & taskkill.exe /F /T /PID $_.Id | Out-Null
}

if ($Infra) {
  Write-Host "stopping PostgreSQL (-Infra)"
  $pgSvc = Find-ServiceLike @("postgresql*", "postgres*")
  if ($pgSvc -and $pgSvc.Status -eq "Running") {
    Write-Host "stopping service $($pgSvc.Name)"
    Stop-Service -Name $pgSvc.Name -Force -ErrorAction SilentlyContinue
  }
} else {
  Write-Host "[SKIP] PostgreSQL left running (use -Infra to stop it)"
}

Start-Sleep -Seconds 1
Write-Host "remaining center processes:"
Get-Process collector, webserver, influxd, node -ErrorAction SilentlyContinue |
  Select-Object Id, ProcessName |
  Format-Table -AutoSize
