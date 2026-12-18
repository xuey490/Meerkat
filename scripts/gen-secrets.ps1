# Generate the repo-root .env (single source for all secrets).
# Usage: powershell -ExecutionPolicy Bypass -File scripts\gen-secrets.ps1 [-Force]
# Keeps ASCII-only output on purpose: Windows PowerShell 5.1 misparses BOM-less UTF-8 scripts.
param([switch]$Force)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$envFile = Join-Path $root ".env"

function New-Hex([int]$Bytes) {
    $b = New-Object byte[] $Bytes
    [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
    ($b | ForEach-Object { $_.ToString("x2") }) -join ""
}

function New-Password([int]$Len) {
    # Alphanumeric without easily confused characters, length >= 12 by policy.
    $chars = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789".ToCharArray()
    $b = New-Object byte[] $Len
    [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
    (-join ($b | ForEach-Object { $chars[$_ % $chars.Length] }))
}

if ((Test-Path $envFile) -and -not $Force) {
    Write-Host ".env already exists, skipped (re-generate with: gen-secrets.ps1 -Force)"
    exit 0
}

$jwt = New-Hex 32
$credKey = New-Hex 32
$pgPassword = New-Password 20
$adminToken = New-Hex 24

@(
    "# This file holds ALL secrets. Excluded via .gitignore; never commit, never ship.",
    "# Re-generate: powershell -File scripts/gen-secrets.ps1 -Force  (or: bash scripts/gen-secrets.sh -f)",
    "# Priority when loading: real environment variables > this file > yaml config.",
    "",
    "# ---- PostgreSQL (shared by webserver + collector) ----",
    "# After changing it here, rotate the DB role password too: scripts/rotate-pg-password.sql",
    "MONITOR_POSTGRES_PASSWORD=$pgPassword",
    "",
    "# ---- InfluxDB ----",
    "# Initialize InfluxDB first (http://<center>:8086, org=hkc, bucket=bucket),",
    "# then paste its write token below and restart collector + webserver.",
    "MONITOR_INFLUX_TOKEN=",
    "",
    "# ---- webserver JWT signing secret ----",
    "WEBSERVER_JWT_SECRET=$jwt",
    "",
    "# ---- webserver credential-encryption master key (AES-GCM key source for SSH/RDP/notify/AI creds) ----",
    "# MUST differ from WEBSERVER_JWT_SECRET. Rotating it invalidates stored credentials (re-enter them).",
    "WEBSERVER_SECRET_KEY=$credKey",
    "",
    "# ---- Collector admin API token (shared by collector + webserver) ----",
    "MONITOR_COLLECTOR_ADMIN_TOKEN=$adminToken"
) | Set-Content -Path $envFile -Encoding ASCII

Write-Host "Generated $envFile"
Write-Host "TODO: 1) fill MONITOR_INFLUX_TOKEN after InfluxDB init; 2) run scripts/rotate-pg-password.sql to sync the DB password"
