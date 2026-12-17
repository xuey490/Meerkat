#Requires -Version 5.1
# Deprecated wrapper. Agent and center stops are split.
Write-Host "Use separate stop scripts:"
Write-Host "  center:  powershell -File .\scripts\windows\server\stop.ps1"
Write-Host "  agent:   powershell -File .\scripts\windows\agent\stop.ps1"
Write-Host "  infra:   powershell -File .\scripts\windows\server\stop.ps1 -Infra"
exit 1
