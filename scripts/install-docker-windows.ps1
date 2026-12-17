#Requires -RunAsAdministrator
# Install Docker Desktop on Windows 11 LTSC
# Steps: Uninstall old Docker -> Clean up -> Enable WSL2 -> Install Docker Desktop -> Configure service

$ErrorActionPreference = "Stop"

function Step-Info([string]$Msg) { Write-Host "`n[=== $Msg ===]" -ForegroundColor Cyan }
function Step-Ok([string]$Msg)   { Write-Host "  OK: $Msg" -ForegroundColor Green }
function Step-Warn([string]$Msg) { Write-Host "  WARN: $Msg" -ForegroundColor Yellow }

# 1. Stop and uninstall existing Docker
Step-Info "Step 1/5: Stop and uninstall existing Docker"

@("Docker Desktop", "com.docker.backend", "com.docker.service", "dockerd") | ForEach-Object {
    Get-Process -Name $_ -ErrorAction SilentlyContinue | ForEach-Object {
        Step-Warn "Killing process: $($_.ProcessName) (PID $($_.Id))"
        Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue
    }
}

$uninstallPaths = @(
    "$env:ProgramFiles\Docker\Docker\Docker Desktop Installer.exe",
    "${env:ProgramFiles(x86)}\Docker\Docker Desktop Installer.exe",
    "$env:LocalAppData\Docker\Docker Desktop Installer.exe"
)
foreach ($p in $uninstallPaths) {
    if (Test-Path $p) {
        Step-Warn "Running uninstaller: $p"
        & $p "uninstall" "--quiet" 2>&1 | Out-Null
        break
    }
}
Get-Command winget -ErrorAction SilentlyContinue | Out-Null
if ($?) {
    winget uninstall --id Docker.DockerDesktop --silent --accept-source-agreements 2>$null | Out-Null
}
Start-Sleep -Seconds 5
Step-Ok "Uninstall command executed"

# 2. Clean up residues
Step-Info "Step 2/5: Clean up residues"

@("$env:ProgramFiles\Docker", "$env:LocalAppData\Docker", "$env:AppData\Docker", "$env:ProgramData\Docker", "$env:UserProfile\.docker") | ForEach-Object {
    if (Test-Path $_) {
        Step-Warn "Removing: $_"
        Remove-Item -Path $_ -Recurse -Force -ErrorAction SilentlyContinue
    }
}

$svc = Get-Service -Name "docker" -ErrorAction SilentlyContinue
if ($svc) {
    Step-Warn "Removing docker service"
    sc.exe delete docker 2>&1 | Out-Null
}

$mp = [Environment]::GetEnvironmentVariable("PATH", "Machine")
$mp = ($mp -split ";" | Where-Object { $_ -notlike "*Docker*Docker*resources*bin*" }) -join ";"
[Environment]::SetEnvironmentVariable("PATH", $mp, "Machine")

Step-Ok "Cleanup done"

# 3. Enable WSL2 and VirtualMachinePlatform
Step-Info "Step 3/5: Enable WSL2 features"

dism.exe /online /enable-feature /featurename:Microsoft-Windows-Subsystem-Linux /all /norestart 2>&1 | Out-Null
dism.exe /online /enable-feature /featurename:VirtualMachinePlatform /all /norestart 2>&1 | Out-Null

Step-Ok "WSL2 features enabled (restart required to take full effect)"

# 4. Install WSL2 Linux kernel update
Step-Info "Step 4/5: Install WSL2 Linux kernel"

$wslMsi = "$env:TEMP\wsl_update_x64.msi"
try {
    Invoke-WebRequest -Uri "https://wslstorestorage.blob.core.windows.net/wslblob/wsl_update_x64.msi" -OutFile $wslMsi -UseBasicParsing -TimeoutSec 120
    Start-Process msiexec.exe -ArgumentList "/i", $wslMsi, "/quiet", "/norestart" -Wait
    Step-Ok "WSL2 kernel installed"
} catch {
    Step-Warn "WSL2 kernel install skipped (may already exist): $_"
}
wsl --set-default-version 2 2>$null | Out-Null

# 5. Download and install Docker Desktop
Step-Info "Step 5/5: Download and install Docker Desktop"

$installer = "$env:TEMP\DockerDesktopInstaller.exe"
try {
    Step-Warn "Downloading Docker Desktop (~500MB, please wait)..."
    Invoke-WebRequest -Uri "https://desktop.docker.com/win/main/amd64/Docker%20Desktop%20Installer.exe" -OutFile $installer -UseBasicParsing -TimeoutSec 600
    Step-Ok "Download complete"
} catch {
    Write-Error "Failed to download Docker Desktop: $_"
    exit 1
}

Step-Warn "Installing Docker Desktop silently..."
& $installer "install" "--quiet" "--accept-license" "--always-start-service" "--backend=wsl-2" 2>&1 | Out-Null
Step-Ok "Docker Desktop installed"

# 6. Configure docker users group
Step-Info "Extra: Configure docker-users group"

$grp = Get-LocalGroup -Name "docker-users" -ErrorAction SilentlyContinue
if (-not $grp) {
    New-LocalGroup -Name "docker-users" -Description "Docker Users" -ErrorAction SilentlyContinue | Out-Null
    Step-Ok "Created docker-users group"
}

$cu = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
Add-LocalGroupMember -Group "docker-users" -Member $cu -ErrorAction SilentlyContinue
Step-Ok "Added current user to docker-users group"

# Done
Step-Info "Installation Complete"
Write-Host "`nIMPORTANT: Please restart your computer now." -ForegroundColor Yellow
Write-Host "After reboot, run 'docker version' to verify." -ForegroundColor Yellow
Write-Host "Restart command: Restart-Computer`n" -ForegroundColor Cyan
