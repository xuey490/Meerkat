<#
.SYNOPSIS
Enables Remote Desktop on port 3389 for an existing local Windows user.

.EXAMPLE
Run from an elevated PowerShell:
  powershell -ExecutionPolicy Bypass -File .\scripts\windows\enable-rdp-user.ps1 -Username pctest

The script is idempotent. It does not create users or change passwords.
#>

[CmdletBinding()]
param(
    [Parameter(Mandatory, Position = 0)]
    [ValidateNotNullOrEmpty()]
    [string]$Username
)

$ErrorActionPreference = 'Stop'
$rdpPort = 3389
$terminalServerKey = 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server'
$rdpTcpKey = Join-Path $terminalServerKey 'WinStations\RDP-Tcp'

function Assert-Administrator {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = [Security.Principal.WindowsPrincipal]::new($identity)
    if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw 'Run PowerShell as Administrator and execute this script again.'
    }
}

function Resolve-LocalUser {
    param([Parameter(Mandatory)][string]$Name)

    $value = $Name.Trim()
    if ($value.StartsWith('.\')) {
        $value = $value.Substring(2)
    }
    if ($value.Contains('\')) {
        $parts = $value.Split('\', 2)
        if ($parts[0] -ne $env:COMPUTERNAME) {
            throw "Only local users are supported. Computer: $env:COMPUTERNAME; received: $Name"
        }
        $value = $parts[1]
    }

    $user = Get-LocalUser -Name $value -ErrorAction Stop
    if (-not $user.Enabled) {
        throw "Local user $value is disabled. Run: Enable-LocalUser -Name '$value'"
    }
    return $user
}

function Enable-RdpFirewall {
    # Display names are localized. Stable custom rule names work on every locale.
    $specs = @(
        @{ Name = 'Monitor-RDP-3389-TCP'; Protocol = 'TCP' },
        @{ Name = 'Monitor-RDP-3389-UDP'; Protocol = 'UDP' }
    )
    foreach ($spec in $specs) {
        $rule = Get-NetFirewallRule -Name $spec.Name -ErrorAction SilentlyContinue
        if ($null -eq $rule) {
            New-NetFirewallRule `
                -Name $spec.Name `
                -DisplayName "Monitor RDP 3389 $($spec.Protocol)" `
                -Direction Inbound `
                -Action Allow `
                -Enabled True `
                -Profile Any `
                -Protocol $spec.Protocol `
                -LocalPort $rdpPort | Out-Null
        }
        else {
            $rule | Set-NetFirewallRule -Enabled True -Profile Any -Direction Inbound -Action Allow
            $rule | Set-NetFirewallPortFilter -Protocol $spec.Protocol -LocalPort $rdpPort
        }
    }

    # Also enable built-in Remote Desktop rules. Rule Name is locale-independent.
    Get-NetFirewallRule -Name 'RemoteDesktop-*' -ErrorAction SilentlyContinue |
        Where-Object { $_.Direction -eq 'Inbound' -and $_.Action -eq 'Allow' } |
        Enable-NetFirewallRule
}

Assert-Administrator

if ($env:SESSIONNAME -like 'RDP-*') {
    throw 'Run this script from the local console. Restarting TermService would disconnect this RDP session.'
}

$user = Resolve-LocalUser -Name $Username
Write-Host "[1/5] Valid user: $env:COMPUTERNAME\$($user.Name)" -ForegroundColor Cyan

# S-1-5-32-555 is the built-in Remote Desktop Users group on every locale.
$rdpGroup = Get-LocalGroup -SID 'S-1-5-32-555'
$isMember = Get-LocalGroupMember -Group $rdpGroup -ErrorAction SilentlyContinue |
    Where-Object { $_.SID -eq $user.SID }
if (-not $isMember) {
    Add-LocalGroupMember -Group $rdpGroup -Member $user
}
Write-Host '[2/5] Added to Remote Desktop Users' -ForegroundColor Cyan

Set-ItemProperty $terminalServerKey -Name fDenyTSConnections -Type DWord -Value 0
Set-ItemProperty $rdpTcpKey -Name PortNumber -Type DWord -Value $rdpPort
Set-ItemProperty $rdpTcpKey -Name SecurityLayer -Type DWord -Value 1
Set-ItemProperty $rdpTcpKey -Name UserAuthentication -Type DWord -Value 1
Write-Host '[3/5] Enabled Remote Desktop and NLA on port 3389' -ForegroundColor Cyan

Enable-RdpFirewall
Write-Host '[4/5] Allowed inbound TCP/UDP 3389 through Windows Firewall' -ForegroundColor Cyan

Set-Service TermService -StartupType Manual
if ((Get-Service TermService).Status -eq 'Running') {
    Restart-Service TermService -Force
}
else {
    Start-Service TermService
}

$listening = $false
for ($i = 0; $i -lt 15; $i++) {
    if (Get-NetTCPConnection -LocalPort $rdpPort -State Listen -ErrorAction SilentlyContinue) {
        $listening = $true
        break
    }
    Start-Sleep -Seconds 1
}
if (-not $listening) {
    throw 'Settings were applied, but port 3389 is not listening. Check TermService and the Windows event log.'
}

$rdpSettings = Get-ItemProperty $rdpTcpKey
$denyConnections = (Get-ItemProperty $terminalServerKey).fDenyTSConnections
$memberVerified = Get-LocalGroupMember -Group $rdpGroup -ErrorAction SilentlyContinue |
    Where-Object { $_.SID -eq $user.SID }
if ($denyConnections -ne 0 -or $rdpSettings.UserAuthentication -ne 1 -or -not $memberVerified) {
    throw 'Post-configuration check failed. A Group Policy may be overriding the RDP settings.'
}

if (-not $user.PasswordRequired -or $null -eq $user.PasswordLastSet) {
    Write-Warning 'The user may not have a valid password. Windows normally blocks blank-password RDP logons.'
}

$addresses = Get-NetIPAddress -AddressFamily IPv4 |
    Where-Object { $_.AddressState -eq 'Preferred' -and $_.IPAddress -notlike '127.*' } |
    Select-Object -ExpandProperty IPAddress

Write-Host '[5/5] Complete. Port 3389 is listening.' -ForegroundColor Green
Write-Host "Username: $env:COMPUTERNAME\$($user.Name)"
Write-Host "Addresses: $($addresses -join ', ')"
