#requires -Version 5.1
<#
.SYNOPSIS
    发布包处理：校验完整性、把包内文件落位到安装目录、防火墙规则。

.DESCRIPTION
    依赖 common.ps1（必须先加载）。发布包（build-release.ps1 产出，解压后）的约定结构：

        <包根>\install.ps1        安装入口
        <包根>\monitor.cmd / monitor.ps1
        <包根>\lib\               公共函数、守护脚本、templates\{server,agent}\*.tmpl、docs\
        <包根>\payload\           程序文件（bin / console / influxdb / nginx / postgresql / agent）
        <包根>\release.json       { role, version, builtAt, files: [{ path, size, sha256 }] }

    release.json 里的 files 覆盖 payload 与 lib 下的全部文件，安装前逐个比对大小与 SHA256，
    避免 U 盘拷贝、网络传输造成的静默损坏把问题带到安装之后。

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>

function Resolve-PackageDir {
    param([string]$PackageDir, [string]$ExpectedRole)
    if (-not $PackageDir) { $PackageDir = (Get-Location).Path }
    if (-not (Test-Path -LiteralPath $PackageDir)) { Fail "发布包目录不存在：$PackageDir" }
    $full = (Resolve-Path -LiteralPath $PackageDir).Path
    $release = Read-ReleaseInfo $full
    if ($release.role -ne $ExpectedRole) { Fail "目录 $full 是「$($release.role)」包，这里需要「$ExpectedRole」包。" }
    return @{ Dir = $full; Release = $release }
}

function Read-ReleaseInfo {
    param([Parameter(Mandatory = $true)][string]$PackageDir)
    $path = Join-Path $PackageDir "release.json"
    if (-not (Test-Path -LiteralPath $path)) {
        Fail @"
在 $PackageDir 里找不到 release.json。

本脚本必须从"解压后的发布包目录"里运行，不能直接在源码仓库的 setup\ 下运行。
生成发布包：在源码仓库根目录执行  powershell -ExecutionPolicy Bypass -File .\setup\build-release.ps1
"@
    }
    $release = Read-JsonObject $path
    if (-not $release.role -or -not $release.version) { Fail "release.json 缺少 role / version 字段：$path" }
    return $release
}

# Assert-PayloadIntegrity 逐个核对 release.json 登记的文件大小与 SHA256。
function Assert-PayloadIntegrity {
    param([Parameter(Mandatory = $true)][string]$PackageDir, [Parameter(Mandatory = $true)]$Release, [switch]$SkipVerify)
    if ($SkipVerify) { Write-WarnM "已跳过发布包完整性校验（-SkipVerify）"; return }
    $files = @($Release.files)
    if ($files.Count -eq 0) { Fail "release.json 没有登记任何文件。" }
    Write-Step "校验发布包完整性（$($files.Count) 个文件）"
    $problems = New-Object System.Collections.Generic.List[string]
    $missing = New-Object System.Collections.Generic.List[string]
    foreach ($entry in $files) {
        $full = Join-Path $PackageDir ([string]$entry.path)
        if (-not (Test-Path -LiteralPath $full)) { $missing.Add([string]$entry.path); continue }
        $item = Get-Item -LiteralPath $full
        if ([long]$entry.size -ne $item.Length) {
            $problems.Add("$($entry.path)：大小不符（期望 $($entry.size)，实际 $($item.Length)）")
            continue
        }
        if ([string]$entry.sha256) {
            $actual = (Get-FileHash -LiteralPath $full -Algorithm SHA256).Hash.ToLowerInvariant()
            if ($actual -ne ([string]$entry.sha256).ToLowerInvariant()) { $problems.Add("$($entry.path)：SHA256 不符") }
        }
    }
    if ($missing.Count -gt 0) {
        Fail "发布包缺少 $($missing.Count) 个文件，包不完整。前几项：`n   " + (($missing | Select-Object -First 8) -join "`n   ")
    }
    if ($problems.Count -gt 0) {
        Fail "发布包有 $($problems.Count) 个文件校验失败（拷贝或解压过程中损坏），请重新拷贝 / 解压：`n   " + (($problems | Select-Object -First 8) -join "`n   ")
    }
    Write-Ok "发布包完整（版本 $($Release.version)）"
}

# Copy-Tree 用 robocopy 递归复制（大文件多时比 Copy-Item 快得多）。/MIR 时目标与源完全一致（多余文件会被删除）。
function Copy-Tree {
    param(
        [Parameter(Mandatory = $true)][string]$Source,
        [Parameter(Mandatory = $true)][string]$Destination,
        [switch]$Mirror
    )
    if (-not (Test-Path -LiteralPath $Source)) { Fail "复制源不存在：$Source" }
    New-Item -ItemType Directory -Force -Path $Destination | Out-Null
    $arguments = @($Source, $Destination, "/E", "/NFL", "/NDL", "/NJH", "/NJS", "/NP", "/R:2", "/W:1", "/COPY:DAT", "/DCOPY:DAT")
    if ($Mirror) { $arguments += "/MIR" }
    $code = Invoke-Native "robocopy.exe" $arguments -Quiet -SuccessMaxExitCode 7
    # robocopy 退出码 < 8 都表示成功（1 = 有文件被复制，其余位含义见其文档）。
    if ($code -ge 8) { Fail "复制失败（robocopy 退出码 $code）：$Source -> $Destination" }
}

# Publish-PackageFiles 把包内 payload 与 lib 落位到 <root>\app，并更新管理入口脚本。
# 全程使用 /MIR：升级后 app 目录与新包完全一致，不会残留旧版本文件。
function Publish-PackageFiles {
    param([Parameter(Mandatory = $true)][string]$PackageDir, [Parameter(Mandatory = $true)][string]$Root)
    $app = Join-Path $Root "app"
    Write-Step "部署程序文件到 $app"
    $lib = Join-Path $PackageDir "lib"
    $packageLib = if (Test-Path -LiteralPath (Join-Path $lib "common.ps1")) { $lib } else { Join-Path $PackageDir "..\lib" }
    Copy-Tree (Join-Path $PackageDir "payload") $app -Mirror
    Copy-Tree $packageLib (Join-Path $app "lib") -Mirror
    foreach ($name in @("monitor.ps1", "monitor.cmd")) {
        $source = Join-Path $PackageDir $name
        if (-not (Test-Path -LiteralPath $source)) { $source = Join-Path $packageLib $name }
        Copy-Item -LiteralPath $source -Destination (Join-Path $Root $name) -Force
    }
    Write-Ok "程序文件已就位"
}

# New-ReleaseManifest 生成 release.json 用的文件清单（相对路径、大小、SHA256）。
# $RelativeRoots 里可以是目录（递归收录其下所有文件），也可以是单个文件。
function New-ReleaseManifest {
    param([Parameter(Mandatory = $true)][string]$BaseDir, [string[]]$RelativeRoots = @("payload"))
    $entries = New-Object System.Collections.Generic.List[object]
    foreach ($relativeRoot in $RelativeRoots) {
        $fullRoot = Join-Path $BaseDir $relativeRoot
        if (-not (Test-Path -LiteralPath $fullRoot)) { continue }
        $items = if (Test-Path -LiteralPath $fullRoot -PathType Leaf) { @(Get-Item -LiteralPath $fullRoot) } else { @(Get-ChildItem -LiteralPath $fullRoot -Recurse -File | Sort-Object FullName) }
        foreach ($item in $items) {
            # 清单路径统一用正斜杠：Linux 侧校验按 / 拼接，Windows 的 Join-Path 也兼容
            $relative = $item.FullName.Substring($BaseDir.Length).TrimStart("\").Replace("\", "/")
            $entries.Add([ordered]@{ path = $relative; size = $item.Length; sha256 = (Get-FileHash -LiteralPath $item.FullName -Algorithm SHA256).Hash.ToLowerInvariant() })
        }
    }
    return $entries.ToArray()
}

# New-ZipFromDirectory 把一个目录打成 zip：压缩包里以该目录自身的名字作为顶层目录
# （例如把 X\staging\monitor-agent-1.0-win-x64 打包 → monitor-agent-1.0-win-x64\install.ps1 ...）。
# 逐个文件写条目而不用 ZipFile.CreateFromDirectory：.NET Framework 4.x 的那个方法会用反斜杠做路径分隔符，
# 第三方解压工具（unzip 等）会把目录结构摊平；这里统一写成标准的正斜杠。
function New-ZipFromDirectory {
    param([Parameter(Mandatory = $true)][string]$SourceDirectory, [Parameter(Mandatory = $true)][string]$ZipPath)
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    if (Test-Path -LiteralPath $ZipPath) { Remove-Item -LiteralPath $ZipPath -Force }
    $parent = Split-Path -Parent $ZipPath
    New-Item -ItemType Directory -Force -Path $parent | Out-Null
    $sourceFull = (Resolve-Path -LiteralPath $SourceDirectory).Path.TrimEnd("\")
    $topName = Split-Path -Leaf $sourceFull
    $fileStream = [System.IO.File]::Open($ZipPath, [System.IO.FileMode]::CreateNew)
    try {
        $archive = New-Object System.IO.Compression.ZipArchive -ArgumentList @($fileStream, [System.IO.Compression.ZipArchiveMode]::Create, $false)
        try {
            foreach ($file in (Get-ChildItem -LiteralPath $sourceFull -Recurse -File)) {
                $relative = $file.FullName.Substring($sourceFull.Length).TrimStart("\").Replace("\", "/")
                $entry = $archive.CreateEntry("$topName/$relative", [System.IO.Compression.CompressionLevel]::Optimal)
                # zip 格式的时间戳只支持 1980~2107 年，范围外的不写（保持默认值）。
                if ($file.LastWriteTime.Year -ge 1980 -and $file.LastWriteTime.Year -le 2107) { $entry.LastWriteTime = $file.LastWriteTime }
                $inputStream = [System.IO.File]::OpenRead($file.FullName)
                $entryStream = $entry.Open()
                try { $inputStream.CopyTo($entryStream) }
                finally { $entryStream.Dispose(); $inputStream.Dispose() }
            }
        }
        finally { $archive.Dispose() }
    }
    finally { $fileStream.Dispose() }
    return $ZipPath
}

function Get-MonitorFirewallRuleNames {
    param($State)
    $prefix = [string]$State.namePrefix
    return [ordered]@{
        Console = "$prefix Meerkat Monitor - 控制台 (TCP $($State.consolePort))"
        Agent   = "$prefix Meerkat Monitor - Agent 接入 gRPC (TCP $($State.grpcPort))"
    }
}

# Set-MonitorFirewallRules 为控制台端口与 gRPC 端口建立入站放行规则（按显示名幂等）。
# InfluxDB / Web API / PostgreSQL / 管理 API 只监听回环，不开放。
function Set-MonitorFirewallRules {
    param($State, [switch]$Remove)
    if (-not (Get-Command Get-NetFirewallRule -ErrorAction SilentlyContinue)) {
        Write-WarnM "本机没有 NetSecurity 模块，无法自动配置防火墙，请手动放行 TCP $($State.consolePort) 与 $($State.grpcPort)。"
        return
    }
    $rules = Get-MonitorFirewallRuleNames $State
    foreach ($key in $rules.Keys) {
        $name = $rules[$key]
        if ($Remove) {
            Get-NetFirewallRule -DisplayName $name -ErrorAction SilentlyContinue | Remove-NetFirewallRule -ErrorAction SilentlyContinue
            continue
        }
        $existing = Get-NetFirewallRule -DisplayName $name -ErrorAction SilentlyContinue
        if ($existing) { continue }
        $port = if ($key -eq "Console") { [int]$State.consolePort } else { [int]$State.grpcPort }
        $null = New-NetFirewallRule -DisplayName $name -Direction Inbound -Protocol TCP -LocalPort $port -Action Allow -Profile Any `
            -Description "Meerkat Monitor 一键部署自动创建。$key 端口，卸载时自动删除。"
        Write-Ok "防火墙已放行 TCP $port（$name）"
    }
}
