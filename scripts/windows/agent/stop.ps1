#Requires -Version 5.1
# Stop agent host only: telegraf + monitor-agent.
# Encoding: UTF-8 with BOM (required by Windows PowerShell 5.1).
$ErrorActionPreference = "Continue"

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

# start.ps1 launches powershell -NoExit running `start.ps1 -TelegrafOnly`. That
# window holds a named mutex. Killing only telegraf.exe leaves the console (and
# mutex) behind, so the next start dies with "Telegraf is already running".
function Stop-TelegrafConsoles {
  $hits = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
    $_.Name -match '^(powershell|pwsh)\.exe$' -and
    $_.ProcessId -ne $PID -and
    $_.CommandLine -and
    ($_.CommandLine -match '-TelegrafOnly' -or
     $_.CommandLine -match 'Telegraf\\run\.txt' -or
     $_.CommandLine -match "WindowTitle = 'Monitor Telegraf'")
  }
  if (-not $hits) { return }
  $hits | ForEach-Object {
    Write-Host ("closing Telegraf console pid={0}" -f $_.ProcessId)
    & taskkill.exe /F /T /PID $_.ProcessId | Out-Null
  }
}

Write-Host "==> agent host stop"
Stop-TelegrafConsoles
Stop-Named @("telegraf", "monitor-agent")
Start-Sleep -Seconds 1
if (Get-Process telegraf, monitor-agent -ErrorAction SilentlyContinue) {
  Get-Process telegraf, monitor-agent | Format-Table Id, ProcessName -AutoSize
} else {
  Write-Host "agent processes are down."
}
