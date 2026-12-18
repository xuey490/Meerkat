#requires -Version 5.1
<#
.SYNOPSIS
    Meerkat Monitor Agent 一键安装 / 升级入口。

.DESCRIPTION
    把服务端生成的 Agent 包（monitor-agent-<版本>-win-x64.zip）拷到被监控机器，解压，
    以管理员身份在解压目录里运行（也可以直接双击 install.cmd）：

        powershell -ExecutionPolicy Bypass -File .\install.ps1 -ServerAddress 192.168.1.10

    -ServerAddress 可以省略：服务端生成的 Agent 包里带着中心地址（bundle.json）。
    证书同样在包里（certs\），不需要单独拷贝。

    行为取决于安装目录（默认 C:\monitor-agent）的状态：
      - 全新机器          ：安装 monitor-agent 与 Telegraf 服务并启动；
      - 已安装且正常      ：等价于升级（保留配置、证书、agent_id、积压数据，失败自动回滚）；
      - 上次没装完        ：按已保存的参数接着装；
      - 卸载过但保留了配置：在保留的配置与数据上重新安装。

    安装完成后日常管理用安装目录下的 monitor.cmd（status / restart / logs agent / doctor / upgrade ...）。

    常用参数（完整列表见 docs\deploy-agent.md）：
      -ServerAddress  中心 Collector 的地址（IP 或域名，不带端口）
      -Environment / -Site / -Role   标签，在控制台里用于分组筛选
      -PostgresAddress / -MysqlDsn / -RedisUrl   顺带采集本机数据库指标（可选）
      -Yes 跳过确认提示（无人值守）

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>
[CmdletBinding()]
param(
    [string]$InstallRoot = "C:\monitor-agent",

    # 中心 Collector 的地址；不填则用 Agent 包里带的（服务端生成包时写入）。
    [string]$ServerAddress,
    [ValidateRange(0, 65535)][int]$GrpcPort = 0,

    # 证书目录（需要 ca.pem、client.pem、client-key.pem）；不填则用包里的 certs\。
    [string]$CertsDir,
    # 固定 agent_id；不填则首次安装时自动生成，之后保持不变。
    [string]$AgentId,

    [string]$Environment,
    [string]$Site,
    [string]$Role,
    # 手动指定上报 IP（云服务器有公网 IP 时使用）；不填则自动探测。
    [string]$ReportIp,
    [ValidateRange(0, 65535)][int]$MetricsPort = 0,
    [ValidateRange(0, 65535)][int]$HealthPort = 0,

    [string]$PostgresAddress,
    [string]$MysqlDsn,
    [string]$RedisUrl,
    [string]$RedisPassword,

    # 服务名 / 计划任务文件夹的前缀。同一台机器上装第二套（测试）时用来区分，留空即可。
    [string]$NamePrefix,

    [switch]$Yes,
    [switch]$SkipVerify
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0

# install.ps1 位于发布包根目录，公共函数在 lib\ 下。
$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
try {
    foreach ($name in @("common", "package", "stack", "doctor", "setup-agent")) {
        . (Join-Path $scriptDir "lib\$name.ps1")
    }
}
catch {
    Write-Host ""
    Write-Host "[FAIL] 无法加载安装脚本库（$($_.Exception.Message)）。请把 Agent 包完整解压后，从解压目录里运行本脚本。" -ForegroundColor Red
    exit 1
}

try {
    Assert-Platform
    $options = [ordered]@{
        PackageDir = $scriptDir
        InstallRoot = $InstallRoot
        ServerAddress = $ServerAddress
        GrpcPort = $GrpcPort
        CertsDir = $CertsDir
        AgentId = $AgentId
        Environment = $Environment
        Site = $Site
        Role = $Role
        ReportIp = $ReportIp
        MetricsPort = $MetricsPort
        HealthPort = $HealthPort
        PostgresAddress = $PostgresAddress
        MysqlDsn = $MysqlDsn
        RedisUrl = $RedisUrl
        RedisPassword = $RedisPassword
        NamePrefix = $NamePrefix
        Yes = [bool]$Yes
        SkipVerify = [bool]$SkipVerify
        # 以下三项只在升级流程里用到（monitor.cmd upgrade），全新安装时为空即可。
        UpgradeThirdParty = $false
        WithCerts = $false
    }
    Install-Agent $options
    exit 0
}
catch {
    Write-Host ""
    Write-Bad $_.Exception.Message
    Write-Host ""
    Write-Host "解决问题后重新运行本脚本即可（安装步骤可以重复执行，已生成的配置、证书与数据都会沿用）。" -ForegroundColor Gray
    Write-Host "详细过程见安装目录下 logs\install-*.log；参数说明见包内 docs\deploy-agent.md。" -ForegroundColor Gray
    exit 1
}
