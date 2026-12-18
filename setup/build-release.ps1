#requires -Version 5.1
<#
.SYNOPSIS
    Meerkat Monitor 发布包打包脚本：编译程序、构建前端、收集第三方组件，组装成服务端包与 Agent 包。

.DESCRIPTION
    在源码仓库里以普通权限运行（不需要管理员）：

        powershell -ExecutionPolicy Bypass -File .\setup\build-release.ps1

    产物在 setup\release\ 下（-OS 控制平台，默认全部）：
        monitor-server-<版本>-win-x64.zip   Windows 服务端包（PostgreSQL / InfluxDB / nginx / Telegraf / 控制台前端 / Go 程序；
                                           内嵌 Linux Agent 载荷，monitor.cmd bundle 可直接生成 Linux 分发包）
        monitor-agent-<版本>-win-x64.zip    Windows Agent 包（不含证书，安装时需要 -ServerAddress 与 -CertsDir；
                                           分发给被监控机器时建议改用服务端生成的包：monitor.cmd bundle）
        monitor-server-<版本>-linux-x64.tar.gz   Linux 服务端包（Ubuntu 20.04+；Go 程序 + InfluxDB + 控制台前端；
                                           PostgreSQL / nginx / Telegraf 安装时通过 apt 安装；
                                           内嵌 Windows Agent 包，monitor.sh bundle 可直接生成 Windows 分发包）
        monitor-agent-<版本>-linux-x64.tar.gz    Linux Agent 包（不含证书；分发建议用服务端生成的包：monitor.sh bundle）
        SHA256SUMS.txt

    第三方组件的来源（都有默认值，缺什么再用参数指定）：
        Telegraf      -TelegrafExe     Windows：默认 <仓库>\Telegraf\telegraf.exe；Linux 上安装时经 apt 安装
        InfluxDB      -InfluxdExe      Windows：默认 <仓库>\influxdb2\influxdb2_windows_amd64\influxd.exe
                       -InfluxLinuxTar Linux：默认 setup\third_party\influxdb\influxdb2-*-linux-amd64.tar.gz，
                                       缺失时自动从官方下载（需外网；下载后缓存复用）
        nginx         -NginxZip        Windows：默认 setup\third_party\nginx\nginx-*.zip；Linux 上经 apt 安装
        PostgreSQL    -PostgresHome    Windows：PostgreSQL 安装目录，自动探测；Linux：安装时经 apt 安装

    版本号默认取打包时间（yyyyMMdd.HHmm），可用 -Version 指定（如 1.2.0）。

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>
[CmdletBinding()]
param(
    [string]$Version = "",
    [ValidateSet("All", "Server", "Agent")][string]$Role = "All",
    [ValidateSet("All", "Windows", "Linux")][string]$OS = "All",
    [string]$OutputDir = "",
    [string]$TelegrafExe = "",
    [string]$InfluxdExe = "",
    [string]$NginxZip = "",
    [string]$PostgresHome = "",
    [string]$PostgresZip = "",
    # Linux InfluxDB 的 tar.gz（内含 influxd）；默认缓存到 setup\third_party\influxdb\，缺失时自动下载。
    [string]$InfluxLinuxTar = "",
    # 不把 Windows Agent 包内嵌进 Linux 服务端包（内嵌后 Linux 服务端可直接生成 Windows 分发包，包体增大约 90MB）。
    [switch]$NoEmbedWindowsAgent,
    # 给 Agent 包内置证书与中心地址（目录里需要有 ca.pem、client.pem、client-key.pem），使它开箱即用。
    [string]$AgentCertsDir = "",
    [string]$AgentServerAddress = "",
    [switch]$SkipGoBuild,
    [switch]$SkipWebBuild,
    [switch]$SkipWebInstall,
    [switch]$NoZip
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0
. (Join-Path $PSScriptRoot "lib\common.ps1")
. (Join-Path $PSScriptRoot "lib\package.ps1")

$setupDir = $PSScriptRoot
$repoRoot = Split-Path -Parent $setupDir

function Ensure-BuildDir {
    param([string[]]$Paths)
    foreach ($item in $Paths) { if (-not (Test-Path -LiteralPath $item)) { New-Item -ItemType Directory -Force -Path $item | Out-Null } }
}

# Invoke-BuildCommand 运行构建类外部命令：输出经 Out-Host 实时透传到控制台（不进函数返回管道），
# 返回退出码。
function Invoke-BuildCommand {
    param([Parameter(Mandatory = $true)][string]$FilePath, [string[]]$Arguments = @())
    $previous = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        # 不用 Out-Null（那样看不到实时输出），也不用裸调用（输出会混进返回值，$code 会变成字符串数组）。
        & $FilePath @Arguments | Out-Host
        $code = $LASTEXITCODE
        if ($null -eq $code) { $code = -1 }
    }
    finally { $ErrorActionPreference = $previous }
    return [int]$code
}

function Build-GoBinary {
    param([string]$ModuleDir, [string]$Package, [string]$OutFile, [string]$Ldflags = "-s -w")
    Write-Step "编译 $Package"
    $saved = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
    $env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
    Push-Location $ModuleDir
    try {
        $code = Invoke-BuildCommand "go.exe" @("build", "-trimpath", "-ldflags", $Ldflags, "-o", $OutFile, $Package)
    }
    finally {
        Pop-Location
        foreach ($key in $saved.Keys) {
            if ($null -eq $saved[$key]) { Remove-Item "Env:$key" -ErrorAction SilentlyContinue } else { Set-Item "Env:$key" $saved[$key] }
        }
    }
    if ($code -ne 0 -or -not (Test-Path -LiteralPath $OutFile)) { Fail "编译 $Package 失败（go build 退出码 $code），详见上方输出。" }
    Write-Ok "$([System.IO.Path]::GetFileName($OutFile))  $([int]((Get-Item -LiteralPath $OutFile).Length / 1MB)) MB"
}

function Build-WebConsole {
    param([string]$OutDir)
    Write-Step "构建前端（pnpm run build）"
    $webDir = Join-Path $repoRoot "web"
    if (-not (Get-Command "pnpm.cmd" -ErrorAction SilentlyContinue)) {
        Fail "找不到 pnpm。请先安装 Node.js 与 pnpm（npm install -g pnpm）；或者用 -SkipWebBuild 沿用已有的 web\dist 重新打包。"
    }
    Push-Location $webDir
    try {
        if ($SkipWebInstall) { Write-Note "跳过 pnpm install（-SkipWebInstall）" }
        else {
            $code = Invoke-BuildCommand "pnpm.cmd" @("install", "--frozen-lockfile")
            if ($code -ne 0) { Fail "pnpm install 失败（退出码 $code）。" }
        }
        $code = Invoke-BuildCommand "pnpm.cmd" @("run", "build")
        if ($code -ne 0) { Fail "前端构建失败（退出码 $code）。" }
    }
    finally { Pop-Location }
    $dist = Join-Path $webDir "dist"
    if (-not (Test-Path -LiteralPath (Join-Path $dist "index.html"))) { Fail "前端构建结束后没有生成 web\dist\index.html。" }
    Copy-Tree $dist $OutDir
    # dist.zip 是前端目录里手工打的旧包，不属于构建产物。
    Remove-Item -LiteralPath (Join-Path $OutDir "dist.zip") -Force -ErrorAction SilentlyContinue
    Write-Ok "控制台前端 $(@(Get-ChildItem -LiteralPath $OutDir -Recurse -File).Count) 个文件"
}

function Expand-ZipToDir {
    param([string]$ZipPath, [string]$Target)
    Ensure-BuildDir @($Target)
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [System.IO.Compression.ZipFile]::ExtractToDirectory($ZipPath, $Target)
}

# Find-DirContaining 在 $Root 下（最多三层）找直接包含 $RelativeFile 的目录（官方 zip 的顶层目录名带版本号，不能写死）。
function Find-DirContaining {
    param([string]$Root, [string]$RelativeFile)
    if (Test-Path -LiteralPath (Join-Path $Root $RelativeFile)) { return $Root }
    foreach ($level in @(Get-ChildItem -LiteralPath $Root -Directory -ErrorAction SilentlyContinue)) {
        if (Test-Path -LiteralPath (Join-Path $level.FullName $RelativeFile)) { return $level.FullName }
        foreach ($deep in @(Get-ChildItem -LiteralPath $level.FullName -Directory -ErrorAction SilentlyContinue)) {
            if (Test-Path -LiteralPath (Join-Path $deep.FullName $RelativeFile)) { return $deep.FullName }
        }
    }
    return $null
}

# Copy-TreeFiltered 递归复制并按文件名通配符排除某些文件。
function Copy-TreeFiltered {
    param([string]$Source, [string]$Destination, [string[]]$ExcludeFiles = @())
    Ensure-BuildDir @($Destination)
    $arguments = @($Source, $Destination, "/E", "/NFL", "/NDL", "/NJH", "/NJS", "/NP", "/R:2", "/W:1", "/COPY:DAT", "/DCOPY:DAT")
    if ($ExcludeFiles.Count -gt 0) { $arguments += "/XF"; $arguments += $ExcludeFiles }
    $code = Invoke-Native "robocopy.exe" $arguments -Quiet -SuccessMaxExitCode 7
    if ($code -ge 8) { Fail "复制失败（robocopy 退出码 $code）：$Source -> $Destination" }
}

function Get-BuildFileVersion {
    param([string]$Exe, [string[]]$Arguments, [string]$Pattern)
    if (-not (Test-Path -LiteralPath $Exe)) { return "" }
    $match = [regex]::Match((Invoke-NativeWithTimeout $Exe $Arguments 20).Output, $Pattern)
    if ($match.Success) { return $match.Groups[1].Value }
    return ""
}

function Copy-BuildFile {
    param([string]$Source, [string]$Destination)
    if (-not (Test-Path -LiteralPath $Source)) { Fail "缺少文件：$Source" }
    Ensure-BuildDir @((Split-Path -Parent $Destination))
    Copy-Item -LiteralPath $Source -Destination $Destination -Force
}

# Assert-ScriptEncodings 保证进包的脚本是被 Windows PowerShell 5.1 / bash / Go / nginx 正确读取的编码：
# .ps1 必须带 UTF-8 BOM（否则里面的中文提示乱码）；.tmpl 必须不带 BOM；.sh 必须不带 BOM 且是 LF 行尾
# （bash 对 BOM 与 CRLF 都敏感，CRLF 会导致 source 失败）。
function Assert-ScriptEncodings {
    param([string[]]$Directories)
    $noBom = New-Object System.Collections.Generic.List[string]
    $withBom = New-Object System.Collections.Generic.List[string]
    $crlf = New-Object System.Collections.Generic.List[string]
    foreach ($directory in $Directories) {
        foreach ($file in @(Get-ChildItem -LiteralPath $directory -Recurse -File -ErrorAction SilentlyContinue | Where-Object { $_.Extension -in ".ps1", ".tmpl", ".sh" })) {
            $bytes = [System.IO.File]::ReadAllBytes($file.FullName)
            $hasBom = ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF)
            if ($file.Extension -eq ".ps1" -and -not $hasBom) { $noBom.Add($file.FullName) }
            if ($file.Extension -in ".tmpl", ".sh" -and $hasBom) { $withBom.Add($file.FullName) }
            if ($file.Extension -eq ".sh" -and ($bytes -contains 0x0D)) { $crlf.Add($file.FullName) }
        }
    }
    if ($noBom.Count -gt 0) {
        Fail "以下脚本缺少 UTF-8 BOM（Windows PowerShell 5.1 下里面的中文会乱码），请另存为「UTF-8 with BOM」后重试：`n   " + (($noBom | ForEach-Object { $_.Substring($repoRoot.Length).TrimStart("\") }) -join "`n   ")
    }
    if ($withBom.Count -gt 0) {
        Fail "以下模板文件带有 BOM（生成的配置开头会多出不可见字符），请另存为「UTF-8（无 BOM）」后重试：`n   " + (($withBom | ForEach-Object { $_.Substring($repoRoot.Length).TrimStart("\") }) -join "`n   ")
    }
    if ($crlf.Count -gt 0) {
        Fail "以下 Linux 脚本是 CRLF 行尾（bash 无法执行），请转换为 LF 后重试：`n   " + (($crlf | ForEach-Object { $_.Substring($repoRoot.Length).TrimStart("\") }) -join "`n   ")
    }
}

function New-ReleasePackage {
    param(
        [ValidateSet("server", "agent")][string]$PackageRole,
        [string]$StagingRoot, [string]$BinDir, [string]$NginxDir, [string]$PgDir, [string]$Influxd, [string]$Telegraf
    )
    $name = "monitor-$PackageRole-$Version-win-x64"
    $packageDir = Join-Path $StagingRoot $name
    $payload = Join-Path $packageDir "payload"
    $lib = Join-Path $packageDir "lib"
    Write-Step "组装 $name"
    Ensure-BuildDir @($packageDir, $payload, $lib)

    # ---- 管理脚本与公共函数
    Copy-Tree "$setupDir\lib" $lib
    foreach ($file in @("monitor.ps1", "monitor.cmd", "install.cmd")) {
        Move-Item -LiteralPath (Join-Path $lib $file) -Destination (Join-Path $packageDir $file) -Force
    }
    # 配置模板：安装时按模板渲染 collector.yaml / webserver.yaml / nginx.conf / agent.yaml / telegraf.conf。
    Copy-Tree "$setupDir\agent\templates" "$lib\templates\agent"
    if ($PackageRole -eq "agent") {
        # Agent 包用不到服务端的安装逻辑。
        Remove-Item -LiteralPath (Join-Path $lib "setup-server.ps1") -Force
    }
    else {
        Copy-Tree "$setupDir\server\templates" "$lib\templates\server"
        # 服务端包里带着 Agent 的安装入口：服务端执行 monitor.cmd bundle 生成 Agent 分发包时要复制它。
        Ensure-BuildDir @("$lib\agent")
        Copy-BuildFile "$setupDir\agent\install.ps1" "$lib\agent\install.ps1"
        Copy-BuildFile "$setupDir\lib\install.cmd" "$lib\agent\install.cmd"
    }
    if (Test-Path -LiteralPath "$setupDir\docs") { Copy-Tree "$setupDir\docs" "$lib\docs" }
    Copy-BuildFile "$setupDir\$PackageRole\install.ps1" "$packageDir\install.ps1"

    # ---- 程序文件
    $versions = [ordered]@{}
    Copy-BuildFile "$BinDir\monitor-agent.exe" "$payload\agent\monitor-agent.exe"
    Copy-BuildFile $Telegraf "$payload\agent\telegraf.exe"
    $versions["monitor-agent"] = "本次编译（版本 $Version）"
    $versions["telegraf"] = Get-BuildFileVersion $Telegraf @("--version") "Telegraf\s+v?([0-9][0-9A-Za-z.\-]*)"
    if ($PackageRole -eq "server") {
        Copy-BuildFile "$BinDir\collector.exe" "$payload\bin\collector.exe"
        Copy-BuildFile "$BinDir\webserver.exe" "$payload\bin\webserver.exe"
        Copy-BuildFile "$BinDir\certgen.exe" "$payload\bin\certgen.exe"
        Copy-BuildFile $Influxd "$payload\influxdb\influxd.exe"
        Copy-Tree $NginxDir "$payload\nginx"
        $versions["collector / webserver / certgen"] = "本次编译（版本 $Version）"
        $versions["influxdb"] = Get-BuildFileVersion $Influxd @("version") "v([0-9][0-9A-Za-z.\-]*)"
        $versions["nginx"] = Get-BuildFileVersion "$payload\nginx\nginx.exe" @("-v") "nginx/([0-9][0-9A-Za-z.\-]*)"
        if ($PgDir) {
            # bin 里的 stackbuilder.exe 与它依赖的 wx*.dll 是图形化的可选组件安装器，服务器上用不到。
            foreach ($part in @("bin", "lib", "share")) { Copy-TreeFiltered (Join-Path $PgDir $part) "$payload\postgresql\$part" @("stackbuilder.exe", "wx*.dll") }
            $versions["postgresql"] = Get-BuildFileVersion "$payload\postgresql\bin\postgres.exe" @("--version") "\)\s*([0-9.]+)"
        }
        else { $versions["postgresql"] = "未打包（安装时需 -PgMode Existing）" }
    }

    # ---- Agent 包可选的证书与中心地址
    $extraRoots = @()
    if ($PackageRole -eq "agent" -and $AgentCertsDir) {
        foreach ($file in @("ca.pem", "client.pem", "client-key.pem")) { Copy-BuildFile (Join-Path $AgentCertsDir $file) "$packageDir\certs\$file" }
        $extraRoots += "certs"
        if (-not $AgentServerAddress) { Fail "指定了 -AgentCertsDir 时请同时用 -AgentServerAddress 指定中心地址。" }
        $certInfo = Get-CertificateInfo (Join-Path $AgentCertsDir "client.pem")
        Save-JsonObject (Join-Path $packageDir "bundle.json") ([ordered]@{
                serverAddress = $AgentServerAddress; grpcPort = 9500; serverVersion = $Version
                serverAddresses = @($AgentServerAddress); serverCertNotAfter = $certInfo.NotAfter.ToString("yyyy-MM-dd")
                issuedAt = (Get-Date -Format "o")
            })
        $extraRoots += "bundle.json"
    }

    # ---- release.json 必须在所有文件落位之后生成：安装时逐个核对里面登记的大小与 SHA256。
    Assert-ScriptEncodings @($packageDir)
    $roots = @("payload", "lib", "install.ps1", "install.cmd", "monitor.ps1", "monitor.cmd") + $extraRoots
    $files = @(New-ReleaseManifest $packageDir $roots)
    Save-JsonObject (Join-Path $packageDir "release.json") ([ordered]@{ role = $PackageRole; version = $Version; builtAt = (Get-Date -Format "o"); files = $files })

    $sizeMb = [int](((Get-ChildItem -LiteralPath $packageDir -Recurse -File | Measure-Object -Property Length -Sum).Sum) / 1MB)
    Write-Ok "$name 组装完成：$($files.Count) 个文件，解压后 $sizeMb MB"
    foreach ($key in $versions.Keys) { Write-Note ("  {0,-34} {1}" -f $key, $versions[$key]) }

    $result = [ordered]@{ Name = $name; Dir = $packageDir; Zip = "" }
    if (-not $NoZip) {
        Write-Step "压缩 $name.zip"
        $result.Zip = New-ZipFromDirectory $packageDir (Join-Path $OutputDir "$name.zip")
        Write-Ok "$($result.Zip)  $([int]((Get-Item -LiteralPath $result.Zip).Length / 1MB)) MB"
    }
    else {
        # 不压缩时把组装好的目录挪到产物目录（临时目录在脚本结束时会被清掉）。
        $finalDir = Join-Path $OutputDir $name
        Remove-TreeRobust $finalDir
        Move-Item -LiteralPath $packageDir -Destination $finalDir
        $result.Dir = $finalDir
        Write-Ok "已输出目录：$finalDir"
    }
    return $result
}

# Resolve-ExistingExe 供 -SkipGoBuild 使用：打包目录 bin\ 里没有（没编译或只要 Agent 包时没编服务端程序），
# 就把仓库里已有的 exe 复制过去，后面的组装统一从 bin\ 取文件。
function Resolve-ExistingExe {
    param([string]$Name, [string]$RepoRelative)
    $built = Join-Path $workDir "bin\$Name"
    if (Test-Path -LiteralPath $built) { return }
    $inRepo = Join-Path $repoRoot $RepoRelative
    if (Test-Path -LiteralPath $inRepo) {
        Copy-Item -LiteralPath $inRepo -Destination $built -Force
        Write-Note "使用仓库里已有的 $RepoRelative（可能不是最新代码）"
        return
    }
    Fail "找不到 $Name：去掉 -SkipGoBuild 重新打包，或先手动编译。"
}

# Build-GoBinaryLinux / Resolve-ExistingExeLinux —— Linux amd64 交叉编译（-OS Linux / All 时使用）。
function Build-GoBinaryLinux {
    param([string]$ModuleDir, [string]$Package, [string]$OutFile, [string]$Ldflags = "-s -w")
    Write-Step "编译 $Package（linux/amd64）"
    $saved = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
    $env:GOOS = "linux"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
    Push-Location $ModuleDir
    try {
        $code = Invoke-BuildCommand "go.exe" @("build", "-trimpath", "-ldflags", $Ldflags, "-o", $OutFile, $Package)
    }
    finally {
        Pop-Location
        foreach ($key in $saved.Keys) {
            if ($null -eq $saved[$key]) { Remove-Item "Env:$key" -ErrorAction SilentlyContinue } else { Set-Item "Env:$key" $saved[$key] }
        }
    }
    if ($code -ne 0 -or -not (Test-Path -LiteralPath $OutFile)) { Fail "编译 $Package（linux）失败（go build 退出码 $code），详见上方输出。" }
    Write-Ok "$([System.IO.Path]::GetFileName($OutFile))  $([int]((Get-Item -LiteralPath $OutFile).Length / 1MB)) MB"
}

function Resolve-ExistingExeLinux {
    param([string]$Name, [string]$WindowsRepoRelative)
    $built = Join-Path $workDir "bin-linux\$Name"
    if (Test-Path -LiteralPath $built) { return }
    Fail "找不到 Linux 二进制 $Name：去掉 -SkipGoBuild 重新打包（需要支持 GOOS=linux 交叉编译的构建环境）。"
}

# Invoke-MakeTar 调用 setup\linux\make_tar.py 打 tar.gz（显式设置 Linux 可执行位）。
function Invoke-MakeTar {
    param([string]$SourceDirectory, [string]$OutTar, [string]$TopName)
    Ensure-BuildDir @((Split-Path -Parent $OutTar))
    if (Test-Path -LiteralPath $OutTar) { Remove-Item -LiteralPath $OutTar -Force }
    $null = Invoke-Native "python.exe" @((Join-Path $setupDir "linux\make_tar.py"), $SourceDirectory, $OutTar, $TopName) -CaptureOutput
    if (-not (Test-Path -LiteralPath $OutTar)) { Fail "tar.gz 生成失败：$OutTar" }
    return $OutTar
}

# New-LinuxAgentPackageDir 组装 Linux Agent 包目录（不含证书；服务端 bundle 时注入）。
# 返回包目录；同时产出 tar.gz（写入 -OutTar 时）。
function New-LinuxAgentPackageDir {
    param([string]$StagingRoot, [string]$LinuxAgentExe)
    $name = "monitor-agent-$Version-linux-x64"
    $dir = Join-Path $StagingRoot $name
    Ensure-BuildDir @("$dir\lib\templates\agent", "$dir\payload\agent", "$dir\docs")
    Copy-BuildFile "$setupDir\linux\monitor.sh" "$dir\monitor.sh"
    Copy-BuildFile "$setupDir\linux\agent\install.sh" "$dir\install.sh"
    foreach ($f in @("common.sh", "stack.sh", "setup-agent.sh", "doctor.sh")) { Copy-BuildFile "$setupDir\linux\lib\$f" "$dir\lib\$f" }
    Copy-BuildFile "$setupDir\agent\templates\agent.yaml.tmpl" "$dir\lib\templates\agent\agent.yaml.tmpl"
    Copy-BuildFile "$setupDir\linux\templates\telegraf-linux.conf.tmpl" "$dir\lib\templates\telegraf-linux.conf.tmpl"
    if (Test-Path -LiteralPath "$setupDir\docs") { Copy-Tree "$setupDir\docs" "$dir\docs" }
    Copy-BuildFile $LinuxAgentExe "$dir\payload\agent\monitor-agent"
    Assert-ScriptEncodings @($dir)
    $files = @(New-ReleaseManifest $dir @("payload", "lib", "docs", "install.sh", "monitor.sh"))
    Save-JsonObject (Join-Path $dir "release.json") ([ordered]@{ role = "agent"; version = $Version; builtAt = (Get-Date -Format "o"); files = $files })
    return $dir
}

# New-LinuxServerPackage 组装 Linux 服务端包并打出 tar.gz。
function New-LinuxServerPackage {
    param([string]$StagingRoot, [string]$LinuxBinDir, [string]$InfluxdLinux, [string]$ConsoleDir, [string]$WindowsAgentZip, [string]$LinuxAgentDir)
    $name = "monitor-server-$Version-linux-x64"
    $dir = Join-Path $StagingRoot $name
    Ensure-BuildDir @("$dir\payload\bin", "$dir\payload\agent", "$dir\payload\influxdb", "$dir\payload\console", "$dir\lib\templates\server", "$dir\lib\templates\agent", "$dir\lib\agent", "$dir\docs")
    Write-Step "组装 $name"
    foreach ($f in @("collector", "webserver", "certgen")) { Copy-BuildFile (Join-Path $LinuxBinDir $f) "$dir\payload\bin\$f" }
    Copy-BuildFile (Join-Path $LinuxBinDir "monitor-agent") "$dir\payload\agent\monitor-agent"
    Copy-BuildFile $InfluxdLinux "$dir\payload\influxdb\influxd"
    Copy-Tree $ConsoleDir "$dir\payload\console"
    Copy-BuildFile "$setupDir\linux\server\install.sh" "$dir\install.sh"
    Copy-BuildFile "$setupDir\linux\monitor.sh" "$dir\monitor.sh"
    foreach ($f in @("common.sh", "stack.sh", "setup-server.sh", "setup-agent.sh", "doctor.sh")) { Copy-BuildFile "$setupDir\linux\lib\$f" "$dir\lib\$f" }
    Copy-BuildFile "$setupDir\server\templates\collector.yaml.tmpl" "$dir\lib\templates\server\collector.yaml.tmpl"
    Copy-BuildFile "$setupDir\server\templates\webserver.yaml.tmpl" "$dir\lib\templates\server\webserver.yaml.tmpl"
    Copy-BuildFile "$setupDir\linux\templates\nginx-linux.conf.tmpl" "$dir\lib\templates\nginx-linux.conf.tmpl"
    Copy-BuildFile "$setupDir\linux\templates\telegraf-linux.conf.tmpl" "$dir\lib\templates\telegraf-linux.conf.tmpl"
    Copy-BuildFile "$setupDir\agent\templates\agent.yaml.tmpl" "$dir\lib\templates\agent\agent.yaml.tmpl"
    Copy-BuildFile "$setupDir\linux\agent\install.sh" "$dir\lib\agent\install.sh"
    if (Test-Path -LiteralPath "$setupDir\docs") { Copy-Tree "$setupDir\docs" "$dir\docs" }
    # 内嵌 Windows Agent 包：Linux 服务端即可直接生成 Windows 分发包（组合：服务端 Linux + Agent Windows）
    if ($WindowsAgentZip -and -not $NoEmbedWindowsAgent) {
        Ensure-BuildDir @("$dir\payload\agent-windows")
        Copy-Item -LiteralPath $WindowsAgentZip -Destination (Join-Path "$dir\payload\agent-windows" (Split-Path -Leaf $WindowsAgentZip)) -Force
    }
    # 内嵌 Linux Agent 包目录：让 Linux 服务端无需重新拼装即可生成 Linux 分发包
    if ($LinuxAgentDir) { Copy-Tree $LinuxAgentDir "$dir\payload\agent-linux" }
    Assert-ScriptEncodings @($dir)
    $roots = @("payload", "lib", "docs", "install.sh", "monitor.sh")
    $files = @(New-ReleaseManifest $dir $roots)
    Save-JsonObject (Join-Path $dir "release.json") ([ordered]@{ role = "server"; version = $Version; builtAt = (Get-Date -Format "o"); files = $files })
    $sizeMb = [int](((Get-ChildItem -LiteralPath $dir -Recurse -File | Measure-Object -Property Length -Sum).Sum) / 1MB)
    Write-Ok "$name 组装完成：$($files.Count) 个文件，解压后 $sizeMb MB"
    $tarOut = Join-Path $OutputDir "$name.tar.gz"
    $null = Invoke-MakeTar $dir $tarOut $name
    Write-Ok "$tarOut  $([int]((Get-Item -LiteralPath $tarOut).Length / 1MB)) MB"
    return @{ Name = $name; Tar = $tarOut }
}

# Get-InfluxLinuxTar 准备 Linux 版 influxd：优先 -InfluxLinuxTar / third_party 缓存，缺失时官方下载一次并缓存。
function Get-InfluxLinuxTar {
    param([string]$WorkRoot)
    $cacheDir = Join-Path $setupDir "third_party\influxdb"
    if (-not $InfluxLinuxTar) {
        $found = @(Get-ChildItem -Path $cacheDir -Filter "influxdb2*linux_amd64*.tar.gz" -File -ErrorAction SilentlyContinue | Sort-Object Name -Descending)
        if ($found.Count -gt 0) { $InfluxLinuxTar = $found[0].FullName }
    }
    if (-not $InfluxLinuxTar) {
        Write-Step "下载 Linux 版 InfluxDB（influxdb2 2.7.11，缓存到 third_party\influxdb\）"
        Ensure-BuildDir @($cacheDir)
        $url = "https://download.influxdata.com/influxdb/releases/influxdb2-2.7.11_linux_amd64.tar.gz"
        $InfluxLinuxTar = Join-Path $cacheDir "influxdb2-2.7.11_linux_amd64.tar.gz"
        $code = Invoke-Native "curl.exe" @("-fsSL", "-o", "$InfluxLinuxTar.part", $url) -CaptureOutput
        if ($code -ne 0 -or -not (Test-Path -LiteralPath "$InfluxLinuxTar.part")) {
            Fail "Linux 版 InfluxDB 下载失败。请手动下载 $url 放到 setup\third_party\influxdb\ 下（或用 -InfluxLinuxTar 指定路径）后重试。"
        }
        Move-Item -LiteralPath "$InfluxLinuxTar.part" -Destination $InfluxLinuxTar -Force
    }
    $extract = Join-Path $WorkRoot "influxdb-linux"
    Ensure-BuildDir @($extract)
    $winTar = Join-Path $env:SystemRoot "System32\tar.exe"
    $null = Invoke-Native $winTar @("-xzf", $InfluxLinuxTar, "-C", $extract) -CaptureOutput
    # 官方 Linux 包是 FHS 布局（usr/bin/influxd）；也兼容二进制在顶层的包
    $dir = Find-DirContaining $extract "usr\bin\influxd"
    if (-not $dir) { $dir = Find-DirContaining $extract "influxd" }
    if (-not $dir) { Fail "$InfluxLinuxTar 里找不到 influxd。" }
    $bin = Join-Path $dir "usr\bin\influxd"
    if (-not (Test-Path -LiteralPath $bin)) { $bin = Join-Path $dir "influxd" }
    Write-Ok "InfluxDB（Linux）：$bin（$([int]((Get-Item -LiteralPath $bin).Length / 1MB)) MB，版本以 Linux 侧实际运行为准）"
    return $bin
}

try {
    if (-not $Version) { $Version = Get-Date -Format "yyyyMMdd.HHmm" }
    if ($Version -notmatch '^[A-Za-z0-9._-]{1,40}$') { Fail "-Version 只能包含字母、数字、. _ -，长度 1~40：$Version" }
    if (-not $OutputDir) { $OutputDir = Join-Path $setupDir "release" }
    $OutputDir = [System.IO.Path]::GetFullPath($OutputDir)
    Ensure-BuildDir @($OutputDir)
    # 清掉上次打包异常退出留下的临时目录。
    foreach ($stale in @(Get-ChildItem -LiteralPath $OutputDir -Directory -Filter "_work-*" -ErrorAction SilentlyContinue)) { Remove-TreeRobust $stale.FullName }
    $workDir = Join-Path $OutputDir ("_work-" + $PID)
    $binDir = Join-Path $workDir "bin"
    Ensure-BuildDir @($binDir)
    Assert-ScriptEncodings @("$setupDir\lib", "$setupDir\server", "$setupDir\agent", "$setupDir\linux", $setupDir)

    $needServer = ($Role -ne "Agent")
    $needAgent = ($Role -ne "Server")
    $needWindows = ($OS -ne "Linux")
    $needLinux = ($OS -ne "Windows")
    if ($needLinux -and -not $needWindows -and $needServer) {
        # 只打 Linux 时跳过 Windows 专有组件的准备
    }
    Write-Host ""
    Write-Host "================ Meerkat Monitor 打包  版本 $Version  （$OS / $Role） ================" -ForegroundColor Cyan
    Write-Host "仓库：$repoRoot"
    Write-Host "产物：$OutputDir"
    Write-Host ""

    # ---- 1. 编译 Go 程序（Windows 与 Linux 交叉编译）
    $linuxBinDir = Join-Path $workDir "bin-linux"
    Ensure-BuildDir @($linuxBinDir)
    if ($SkipGoBuild) { Write-WarnM "跳过编译（-SkipGoBuild）：使用已有的 exe，可能不是最新代码。" }
    else {
        if (-not (Get-Command "go.exe" -ErrorAction SilentlyContinue)) { Fail "找不到 go 命令：请先安装 Go 并加入 PATH，或加 -SkipGoBuild 使用已编译好的 exe。" }
        if ($needWindows) {
            # P2-6：Agent 构建行注入版本号（ldflags → internal/config.BuildVersion →
            # agent_version 默认值 → Register 上报）；其余构建行保持默认 -s -w 不变。
            # 注入点不放 cmd/monitor-agent（package main 的常量初始化包级变量会被
            # 编译器折叠，-X 静默失效），见 internal/config BuildVersion 注释。
            Build-GoBinary (Join-Path $repoRoot "client") "./cmd/monitor-agent" "$binDir\monitor-agent.exe" "-s -w -X monitor-client/internal/config.BuildVersion=$Version"
            if ($needServer) {
                Build-GoBinary (Join-Path $repoRoot "server") "./cmd/collector" "$binDir\collector.exe"
                # P2-6：webserver 构建行注入版本号（-X main.version，默认 dev）。
                Build-GoBinary (Join-Path $repoRoot "webserver") "./cmd/webserver" "$binDir\webserver.exe" "-s -w -X main.version=$Version"
                Build-GoBinary (Join-Path $repoRoot "client") "./cmd/certgen" "$binDir\certgen.exe"
            }
        }
        if ($needLinux) {
            Build-GoBinaryLinux (Join-Path $repoRoot "client") "./cmd/monitor-agent" "$linuxBinDir\monitor-agent" "-s -w -X monitor-client/internal/config.BuildVersion=$Version"
            if ($needServer) {
                Build-GoBinaryLinux (Join-Path $repoRoot "server") "./cmd/collector" "$linuxBinDir\collector"
                # P2-6：webserver 构建行注入版本号（-X main.version，默认 dev）。
                Build-GoBinaryLinux (Join-Path $repoRoot "webserver") "./cmd/webserver" "$linuxBinDir\webserver" "-s -w -X main.version=$Version"
                Build-GoBinaryLinux (Join-Path $repoRoot "client") "./cmd/certgen" "$linuxBinDir\certgen"
            }
        }
    }
    if ($needWindows) {
        $null = Resolve-ExistingExe "monitor-agent.exe" "client\monitor-agent.exe"
        if ($needServer) {
            $null = Resolve-ExistingExe "collector.exe" "server\collector.exe"
            $null = Resolve-ExistingExe "webserver.exe" "webserver\webserver.exe"
            $null = Resolve-ExistingExe "certgen.exe" "client\certgen.exe"
        }
    }
    if ($needLinux) {
        $null = Resolve-ExistingExeLinux "monitor-agent" "client\monitor-agent.exe"
        if ($needServer) {
            $null = Resolve-ExistingExeLinux "collector" "server\collector.exe"
            $null = Resolve-ExistingExeLinux "webserver" "webserver\webserver.exe"
            $null = Resolve-ExistingExeLinux "certgen" "client\certgen.exe"
        }
    }

    # ---- 2. 第三方组件（Windows 专有）
    if ($needWindows) {
        if (-not $TelegrafExe) {
            $candidate = Join-Path $repoRoot "Telegraf\telegraf.exe"
            if (Test-Path -LiteralPath $candidate) { $TelegrafExe = $candidate }
        }
        if (-not $TelegrafExe) { Fail "找不到 telegraf.exe：用 -TelegrafExe 指定它的路径。官方下载：https://dl.influxdata.com/telegraf/releases/telegraf-<版本>_windows_amd64.zip" }
        $Influxd = $InfluxdExe; $NginxDir = $null; $PgDir = $null
        if ($needServer) {
            if (-not $Influxd) {
                $candidate = Join-Path $repoRoot "influxdb2\influxdb2_windows_amd64\influxd.exe"
                if (Test-Path -LiteralPath $candidate) { $Influxd = $candidate }
            }
            if (-not $Influxd) { Fail "找不到 influxd.exe：用 -InfluxdExe 指定它的路径。官方下载：https://portal.influxdata.com/downloads/" }

            Write-Step "准备 nginx"
            if (-not $NginxZip) {
                $found = @(Get-ChildItem -Path (Join-Path $setupDir "third_party\nginx") -Filter "nginx-*.zip" -File -ErrorAction SilentlyContinue | Sort-Object Name -Descending)
                if ($found.Count -gt 0) { $NginxZip = $found[0].FullName }
            }
            if (-not $NginxZip) { Fail "找不到 nginx 的 Windows 包：把官方 zip（https://nginx.org/en/download.html 的 Stable version）放到 setup\third_party\nginx\ 下，或用 -NginxZip 指定路径。" }
            $nginxExtract = Join-Path $workDir "nginx"
            Expand-ZipToDir $NginxZip $nginxExtract
            $NginxDir = Find-DirContaining $nginxExtract "nginx.exe"
            if (-not $NginxDir) { Fail "$NginxZip 里找不到 nginx.exe。" }
            Write-Ok "nginx：$NginxDir"

            Write-Step "准备 PostgreSQL"
            # 优先级：-PostgresHome > 正在运行的 PostgreSQL 服务的安装目录 > 常见安装目录；取第一个带 initdb 的。
            $pgCandidates = New-Object System.Collections.Generic.List[string]
            if ($PostgresHome) { $pgCandidates.Add($PostgresHome) }
            foreach ($service in @(Get-CimInstance Win32_Service -ErrorAction SilentlyContinue | Where-Object { $_.Name -match "^postgres" -and $_.PathName })) {
                $match = [regex]::Match($service.PathName, '^"?([A-Za-z]:\\[^"]*?\\bin)\\', "IgnoreCase")
                if ($match.Success) { $pgCandidates.Add($match.Groups[1].Value.Substring(0, $match.Groups[1].Value.Length - 4)) }
            }
            foreach ($pattern in @("C:\Program Files\PostgreSQL\*", "C:\Program Files (x86)\PostgreSQL\*")) {
                foreach ($dir in @(Get-ChildItem -Path $pattern -Directory -ErrorAction SilentlyContinue)) { $pgCandidates.Add($dir.FullName) }
            }
            foreach ($candidate in $pgCandidates) {
                if ($candidate -and (Test-Path -LiteralPath (Join-Path $candidate "bin\initdb.exe"))) { $PgDir = $candidate; break }
            }
            if (-not $PgDir -and $PostgresZip) {
                $pgExtract = Join-Path $workDir "postgresql"
                Expand-ZipToDir $PostgresZip $pgExtract
                $PgDir = Find-DirContaining $pgExtract "bin\initdb.exe"
                if (-not $PgDir) { Fail "$PostgresZip 里找不到 bin\initdb.exe。" }
            }
            $pgVersion = ""
            if ($PgDir) {
                $pgVersion = Get-BuildFileVersion (Join-Path $PgDir "bin\postgres.exe") @("--version") '\)\s*([0-9.]+)'
                Write-Ok "PostgreSQL：$PgDir（$pgVersion）"
            }
            else { Write-WarnM "没有找到 PostgreSQL：服务端包将不含数据库，安装时必须用 -PgMode Existing 复用已有的 PostgreSQL（或用 -PostgresHome / -PostgresZip 重新打包）。" }
        }
    }

    # ---- 3. 前端
    $consoleDir = Join-Path $workDir "console"
    if ($needServer) {
        if ($SkipWebBuild) {
            Write-WarnM "沿用已有的 web\dist（-SkipWebBuild）：它可能不是最新代码，正式发布前请去掉该参数重新打包。"
            Copy-Tree (Join-Path $repoRoot "web\dist") $consoleDir
            Remove-Item -LiteralPath (Join-Path $consoleDir "dist.zip") -Force -ErrorAction SilentlyContinue
        }
        else { Build-WebConsole $consoleDir }
    }

    # ---- 4. 组装（顺序：Linux Agent 目录 → Windows Agent → Windows 服务端 → Linux 服务端，
    #             因为 Windows 服务端要内嵌 Linux Agent 载荷、Linux 服务端要内嵌 Windows Agent 包）
    $packages = New-Object System.Collections.Generic.List[object]
    $linuxAgentDir = $null
    $windowsAgentZipPath = $null
    if ($needLinux -and $needAgent) {
        $staging = Join-Path $workDir "agent-linux"
        Ensure-BuildDir @($staging)
        $linuxAgentDir = New-LinuxAgentPackageDir $staging (Join-Path $linuxBinDir "monitor-agent")
    }
    if ($needWindows -and $needAgent) {
        $agentStaging = Join-Path $workDir "agent"
        Ensure-BuildDir @($agentStaging)
        $agentResult = New-ReleasePackage "agent" $agentStaging $binDir $null $null $null $TelegrafExe
        $packages.Add($agentResult)
        $windowsAgentZipPath = $agentResult["Zip"]
    }
    if ($needWindows -and $needServer) {
        $serverStaging = Join-Path $workDir "server"
        Ensure-BuildDir @($serverStaging)
        # 前端先放进包里的 payload\console，其余文件由 New-ReleasePackage 补到同一个 payload 下。
        Copy-Tree $consoleDir "$serverStaging\monitor-server-$Version-win-x64\payload\console"
        # 内嵌 Linux Agent 包目录：monitor.cmd bundle -OS Linux 直接生成分发包（组合：服务端 Windows + Agent Linux）
        if ($linuxAgentDir) { Copy-Tree $linuxAgentDir "$serverStaging\monitor-server-$Version-win-x64\payload\agent-linux" }
        $packages.Add((New-ReleasePackage "server" $serverStaging $binDir $NginxDir $PgDir $Influxd $TelegrafExe))
    }
    if ($needLinux -and $needServer) {
        $influxLinuxBin = Get-InfluxLinuxTar (Join-Path $workDir "influxdl")
        $linuxStaging = Join-Path $workDir "server-linux"
        Ensure-BuildDir @($linuxStaging)
        $linuxResult = New-LinuxServerPackage $linuxStaging $linuxBinDir $influxLinuxBin $consoleDir $windowsAgentZipPath $linuxAgentDir
        $packages.Add(([ordered]@{ Name = $linuxResult.Name; Zip = $linuxResult.Tar }))
    }

    # ---- 5. 校验和（合并历史：更新本次构建的包条目，保留历史包的既有校验和）
    $sumsFile = Join-Path $OutputDir "SHA256SUMS.txt"
    $sums = New-Object System.Collections.Generic.List[string]
    $builtNames = @{}
    foreach ($item in $packages) {
        if ($item["Zip"]) {
            $name = [System.IO.Path]::GetFileName($item["Zip"])
            $sums.Add(("{0}  {1}" -f (Get-FileSha256 $item["Zip"]), $name))
            $builtNames[$name.ToLowerInvariant()] = $true
        }
    }
    if (Test-Path -LiteralPath $sumsFile) {
        foreach ($line in Get-Content -LiteralPath $sumsFile) {
            if (-not $line.Trim()) { continue }
            $existingName = ($line -split "  ", 2)[1]
            if ($existingName -and -not $builtNames.ContainsKey($existingName.ToLowerInvariant())) {
                $sums.Add($line)
            }
        }
    }
    if ($sums.Count -gt 0) { Write-TextFile $sumsFile (($sums -join "`r`n") + "`r`n") }

    Write-Host ""
    Write-Host "================ 打包完成 ================" -ForegroundColor Green
    foreach ($item in $packages) {
        if ($item["Zip"]) { Write-Host "  $([System.IO.Path]::GetFileName($item['Zip']))  $([int]((Get-Item -LiteralPath $item['Zip']).Length / 1MB)) MB" }
        else { Write-Host "  $($item['Name'])（仅目录，未压缩）" }
    }
    Write-Host ""
    Write-Host "  Windows 服务端：zip 拷到中心机器，解压后以管理员身份运行 install.ps1（或双击 install.cmd）。" -ForegroundColor Cyan
    Write-Host "          powershell -ExecutionPolicy Bypass -File .\install.ps1 -ServerAddress <本机IP或域名>"
    Write-Host "  Linux   服务端：tar.gz 拷到 Ubuntu 机器，tar xzf 后 sudo bash install.sh --server-address <本机IP>。" -ForegroundColor Cyan
    Write-Host "  Agent   ：优先用服务端生成的分发包（服务端装完后自动生成两平台分发包，随时可重新 bundle）。" -ForegroundColor Cyan
    Write-Host "  升级    ：拷贝新包，在安装目录执行  monitor.cmd / monitor.sh upgrade -Package <新包>"
    Write-Host ""
    exit 0
}
catch {
    Write-Host ""
    Write-Bad $_.Exception.Message
    exit 1
}
finally {
    if ($workDir -and (Test-Path -LiteralPath $workDir)) { Remove-TreeRobust $workDir }
}
