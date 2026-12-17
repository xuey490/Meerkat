# guacd 部署脚本（Windows 开发机 / WSL2）
#
# 用途：在 WSL2 发行版内安装并配置 guacd，使其能被 Windows 侧的进程通过 127.0.0.1:4822 访问。
#
# 实现方式：本脚本是同目录 deploy-guacd.sh 的薄包装——安装逻辑全部在 .sh 里，由 WSL 以 root 执行
# 同一份脚本。为什么不把 shell 命令内联在这里：
#   1. 内联要同时应付两层转义规则：PowerShell 用反引号 ` 转义，sh 用反斜杠 \。
#      实际踩过：写成 `\$f` 时 PowerShell 把 \ 当字面量、把 $f 当自己的变量展开成空串，
#      于是 `if [ -f \$f ]` 变成 `if [ -f \ ]`，sh 报 syntax error near unexpected token `else'。
#   2. 两平台共享同一份逻辑，避免 .ps1 与 .sh 各自演化后行为不一致
#      （.sh 还多做了 docker-ce 源修复、guacd 用户目录授权等）。
#
# 幂等：可重复执行。
#
# 三个关键点（少任何一个都会连不通，且现象都不直观）：
#   1. guacd 默认只监听 127.0.0.1，而 WSL2 的 localhost 转发【不转发回环监听】——必须改成 0.0.0.0。
#   2. WSL 发行版在没有进程时会被自动关闭——必须用 systemd 启用服务，才能常驻。
#   3. 录像目录放在 /mnt/c 下，guacd（WSL 视角）与 webserver（Windows 视角）看到的是同一份文件，
#      不需要任何额外的文件共享机制。
#
# 用法：
#   pwsh -File scripts/guacd/deploy-guacd.ps1
#   pwsh -File scripts/guacd/deploy-guacd.ps1 -Distro Ubuntu-24.04 -RecordDir C:\monitor\guac-recordings

[CmdletBinding()]
param(
    # Distro WSL 发行版名称（wsl -l 里的 NAME）。
    [string]$Distro = 'Ubuntu-24.04',
    # RecordDir Windows 侧的录像根目录。
    [string]$RecordDir = 'C:\monitor\guac-recordings',
    # AptMirror 国内 apt 镜像域名（官方源在国内通常很慢）。
    [string]$AptMirror = 'mirrors.aliyun.com',
    # Port guacd 监听端口。
    [int]$Port = 4822
)

$ErrorActionPreference = 'Stop'

# ConvertTo-WslPath 把 Windows 路径换算成 WSL 视角的路径：C:\a\b -> /mnt/c/a/b。
#
# 参数 Parameters:
#   - WindowsPath (string): Windows 绝对路径。
#
# 返回 Returns:
#   - path (string): WSL 下的等价路径。
function ConvertTo-WslPath {
    param([Parameter(Mandatory)][string]$WindowsPath)
    $full = [System.IO.Path]::GetFullPath($WindowsPath)
    return '/mnt/' + $full.Substring(0, 1).ToLower() + $full.Substring(2).Replace('\', '/')
}

# Invoke-WslRoot 在指定 WSL 发行版里以 root 执行一条 sh 命令，失败即抛错。
#
# 参数 Parameters:
#   - Command (string): 交给 sh -c 执行的命令。
function Invoke-WslRoot {
    param([Parameter(Mandatory)][string]$Command)
    & wsl -d $Distro -u root sh -c $Command
    if ($LASTEXITCODE -ne 0) {
        throw "WSL 命令执行失败（exit $LASTEXITCODE）：$Command"
    }
}

Write-Host '[1/5] 确认 WSL 发行版可用...' -ForegroundColor Cyan
$distros = & wsl -l -q
if ($distros -notcontains $Distro) {
    throw "未找到 WSL 发行版 $Distro；可用发行版：$($distros -join ', ')"
}
Write-Host "       OK: $Distro"

Write-Host "[2/5] 准备录像目录 $RecordDir ..." -ForegroundColor Cyan
New-Item -ItemType Directory -Force -Path (Join-Path $RecordDir 'sessions') | Out-Null
Write-Host "       OK: $RecordDir\sessions"

Write-Host '[3/5] 在 WSL 内安装并配置 guacd（执行 deploy-guacd.sh）...' -ForegroundColor Cyan
$shWindows = Join-Path $PSScriptRoot 'deploy-guacd.sh'
if (-not (Test-Path -LiteralPath $shWindows)) {
    throw "找不到 $shWindows（本脚本依赖同目录的 .sh 完成实际部署）"
}
$shInWsl = ConvertTo-WslPath $shWindows
$recordDirInWsl = ConvertTo-WslPath $RecordDir

# 变量以 export 前缀传给 .sh，不拼进命令串，避免二次转义；路径加单引号防空格被 sh 拆成多参数。
Invoke-WslRoot "export PORT=$Port RECORD_DIR='$recordDirInWsl' APT_MIRROR='$AptMirror'; bash '$shInWsl'"

Write-Host '[4/5] 连通性自检（Windows -> WSL2）...' -ForegroundColor Cyan
$connected = $false
for ($attempt = 1; $attempt -le 5; $attempt++) {
    try {
        $client = New-Object Net.Sockets.TcpClient
        $client.Connect('127.0.0.1', $Port)
        $client.Close()
        $connected = $true
        break
    } catch {
        Start-Sleep -Seconds 2
    }
}
if (-not $connected) {
    throw "无法从 Windows 连接 127.0.0.1:$Port。排查：wsl -d $Distro -u root -- ss -lntp | grep $Port"
}
Write-Host "       OK: 127.0.0.1:$Port 可连接"

Write-Host ''
Write-Host 'guacd 部署完成。' -ForegroundColor Green
Write-Host "  WSL 内监听     : 0.0.0.0:$Port"
Write-Host "  guacd 录像路径 : $recordDirInWsl/sessions"
Write-Host "  本地录像路径   : $RecordDir\sessions"
Write-Host ''
Write-Host 'webserver 侧配置（configs/webserver.yaml）：' -ForegroundColor Yellow
Write-Host '  guac:'
Write-Host '    enabled: true'
Write-Host "    address: `"127.0.0.1:$Port`""
Write-Host "    recording_dir_in_guacd: `"$recordDirInWsl/sessions`""
Write-Host "    local_recording_dir: `"$RecordDir\sessions`""
