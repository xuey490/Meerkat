#Requires -Version 5.1
# Generate mTLS certs for Monitor (Collector + Agent). No OpenSSL required by default.
# Encoding: UTF-8 with BOM (required by Windows PowerShell 5.1).
param(
  [string]$OutDir = "",
  [switch]$UseOpenSSL
)

$ErrorActionPreference = "Stop"
$Root = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot "..\.."))
if (-not (Test-Path -LiteralPath (Join-Path $Root "client\cmd\certgen"))) {
  throw "package root not found (script=$PSScriptRoot)"
}
if (-not $OutDir) {
  $OutDir = Join-Path $Root "client\certs"
}
$OutDir = [System.IO.Path]::GetFullPath($OutDir)
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

function Ensure-Go {
  if (Get-Command go -ErrorAction SilentlyContinue) { return }
  $env:Path = [Environment]::GetEnvironmentVariable("Path", "Machine") + ";" + [Environment]::GetEnvironmentVariable("Path", "User")
  if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw "go not found. Install Go 1.27+ or use -UseOpenSSL with OpenSSL on PATH."
  }
}

function Find-OpenSSL {
  if (Get-Command openssl -ErrorAction SilentlyContinue) {
    return (Get-Command openssl).Source
  }
  $candidates = @(
    "${env:ProgramFiles}\Git\usr\bin\openssl.exe",
    "${env:ProgramFiles(x86)}\Git\usr\bin\openssl.exe",
    "${env:ProgramFiles}\OpenSSL-Win64\bin\openssl.exe"
  )
  foreach ($path in $candidates) {
    if (Test-Path -LiteralPath $path) { return $path }
  }
  return $null
}

function Get-LocalIPv4Addresses {
  # 收集本机所有「已启用、非回环」网卡上的 IPv4 地址，用于写入服务端证书 SAN，
  # 保证跨机 Agent（如 192.168.1.18 -> 192.168.1.14）能通过主机名（IP SAN）校验。
  # 排除回环与 169.254.*（APIPA 自动配置地址）；WSL/Hyper-V 等虚拟网卡的地址也会带上，无害。
  $ips = @()
  foreach ($nic in [System.Net.NetworkInformation.NetworkInterface]::GetAllNetworkInterfaces()) {
    if ($nic.OperationalStatus -ne [System.Net.NetworkInformation.OperationalStatus]::Up) { continue }
    if ($nic.NetworkInterfaceType -eq [System.Net.NetworkInformation.NetworkInterfaceType]::Loopback) { continue }
    foreach ($ua in $nic.GetIPProperties().UnicastAddresses) {
      if ($ua.Address.AddressFamily -ne [System.Net.Sockets.AddressFamily]::InterNetwork) { continue }
      $ip = $ua.Address.ToString()
      if ($ip -like "169.254.*") { continue }
      $ips += $ip
    }
  }
  return @($ips | Select-Object -Unique)
}

function Invoke-CertGenGo {
  Write-Host "[INFO] Using built-in Go certgen (no OpenSSL)..." -ForegroundColor Cyan
  Ensure-Go
  $localIps = Get-LocalIPv4Addresses
  $sanIp = (@("127.0.0.1", "::1") + $localIps) -join ","
  Write-Host "[INFO] Server cert IP SANs: $sanIp" -ForegroundColor Cyan
  $prev = Get-Location
  Set-Location -LiteralPath (Join-Path $Root "client")
  $env:CGO_ENABLED = "0"
  go run .\cmd\certgen -out $OutDir -ip $sanIp
  if ($LASTEXITCODE -ne 0) { throw "certgen failed" }
  Set-Location $prev
  Write-Host "[OK] Wrote Monitor-style PEM files to $OutDir" -ForegroundColor Green
  Write-Host "  ca.pem, ca-key.pem, server.pem, server-key.pem, client.pem, client-key.pem"
  Write-Host "  server configs: client/certs/ca.pem + server.pem + server-key.pem"
  Write-Host "  agent configs:  client/certs/ca.pem + client.pem + client-key.pem"
}

function Invoke-CertGenOpenSSL {
  $openssl = Find-OpenSSL
  if (-not $openssl) {
    throw @"
OpenSSL not found. Either:
  1) Run without -UseOpenSSL (default uses Go certgen), or
  2) Install Git for Windows / OpenSSL and add openssl to PATH.
"@
  }
  Write-Host "[INFO] Using OpenSSL: $openssl" -ForegroundColor Cyan
  Write-Host "[INFO] Output directory: $OutDir" -ForegroundColor Cyan

  $CA_DAYS = 3650
  $SERVER_DAYS = 3650
  $CLIENT_DAYS = 1825
  # 服务端 SAN 自动带上本机全部 IPv4（与 Go certgen 路径保持一致）
  $localIps = Get-LocalIPv4Addresses
  $SERVER_DOMAIN = if ($localIps.Count -gt 0) { $localIps[0] } else { "127.0.0.1" }
  $CLIENT_NAMES = @("client-win-go-01", "client-linux-go-01")
  $SUBJ_BASE = "/C=CN/ST=Guangdong/L=Guangzhou/O=Monitor/OU=IT"

  Push-Location -LiteralPath $OutDir
  try {
    Write-Host "[STEP 1] Root CA..." -ForegroundColor Green
    & $openssl genrsa -out ca-key.pem 2048
    & $openssl req -x509 -new -nodes -key ca-key.pem -sha256 -days $CA_DAYS -out ca.pem -subj "$SUBJ_BASE/CN=Monitor Root CA"

    Write-Host "[STEP 2] Server cert ($SERVER_DOMAIN)..." -ForegroundColor Green
    & $openssl genrsa -out server-key.pem 2048
    & $openssl req -new -key server-key.pem -out server.csr -subj "$SUBJ_BASE/OU=Server/CN=$SERVER_DOMAIN"
    $altNames = @("DNS.1 = localhost", "DNS.2 = monitor.company.example")
    $n = 1
    foreach ($ip in (@("127.0.0.1") + $localIps)) { $altNames += "IP.$n = $ip"; $n++ }
    $serverExt = @"
authorityKeyIdentifier=keyid,issuer
basicConstraints=CA:FALSE
keyUsage = digitalSignature, keyEncipherment
extendedKeyUsage = serverAuth
subjectAltName = @alt_names

[alt_names]
$($altNames -join "`n")
"@
    Set-Content -LiteralPath server_ext.cnf -Value $serverExt -Encoding ascii
    & $openssl x509 -req -in server.csr -CA ca.pem -CAkey ca-key.pem -CAcreateserial -out server.pem -days $SERVER_DAYS -sha256 -extfile server_ext.cnf

    $i = 0
    foreach ($CLIENT_NAME in $CLIENT_NAMES) {
      $i++
      Write-Host "[STEP 3.$i] Client cert: $CLIENT_NAME..." -ForegroundColor Green
      & $openssl genrsa -out "$CLIENT_NAME-key.pem" 2048
      & $openssl req -new -key "$CLIENT_NAME-key.pem" -out "$CLIENT_NAME.csr" -subj "$SUBJ_BASE/OU=Client/CN=$CLIENT_NAME"
      $clientExt = @"
authorityKeyIdentifier=keyid,issuer
basicConstraints=CA:FALSE
keyUsage = digitalSignature, keyEncipherment
extendedKeyUsage = clientAuth
"@
      Set-Content -LiteralPath client_ext.cnf -Value $clientExt -Encoding ascii
      & $openssl x509 -req -in "$CLIENT_NAME.csr" -CA ca.pem -CAkey ca-key.pem -CAcreateserial -out "$CLIENT_NAME.pem" -days $CLIENT_DAYS -sha256 -extfile client_ext.cnf
      Remove-Item -LiteralPath "$CLIENT_NAME.csr" -Force -ErrorAction SilentlyContinue
    }

    Remove-Item -LiteralPath server.csr, server_ext.cnf, client_ext.cnf -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath ca.srl -Force -ErrorAction SilentlyContinue
    Write-Host "[OK] OpenSSL certs in $OutDir" -ForegroundColor Green
    Write-Host "  For this repo's default agent, copy client-win-go-01.pem -> client.pem and client-win-go-01-key.pem -> client-key.pem"
  } finally {
    Pop-Location
  }
}

if ($UseOpenSSL) {
  Invoke-CertGenOpenSSL
} else {
  Invoke-CertGenGo
}
