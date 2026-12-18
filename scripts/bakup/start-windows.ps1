#Requires -Version 5.1
# Deprecated wrapper. Agent and center starts are split.
Write-Host "Use separate start scripts:"
Write-Host "  center:  powershell -File .\scripts\windows\server\start.ps1"
Write-Host "  agent:   powershell -File .\scripts\windows\agent\start.ps1"
exit 1
