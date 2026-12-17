#requires -Version 5.1
<#
.SYNOPSIS
    Meerkat Monitor 服务端一键安装 / 升级入口。

.DESCRIPTION
    在"解压后的发布包目录"里、以管理员身份运行（也可以直接双击 install.cmd）：

        powershell -ExecutionPolicy Bypass -File .\install.ps1 -ServerAddress 192.168.1.10

    行为取决于安装目录（默认 C:\monitor）的状态：
      - 全新机器          ：安装全部组件，完成后生成 Agent 分发包（bundle\monitor-agent-<版本>-win-x64.zip）；
      - 已安装且正常      ：等价于升级（用本包的程序文件覆盖，配置 / 证书 / 数据保留，自动备份，失败自动回滚）；
      - 上次没装完        ：按已保存的参数接着装；
      - 卸载过但保留了数据：在保留的配置与数据上重新安装。

    安装完成后日常管理用安装目录下的 monitor.cmd（status / start / stop / restart / logs / doctor / upgrade ...）。

    常用参数（完整列表见 setup\docs\deploy-server.md）：
      -ServerAddress 中心地址（Agent 访问本机所用的 IP 或域名，可多个；不填则自动取本机首个 IPv4）
      -WithLocalAgent 顺带把服务端自己也作为被监控主机
      -PgMode Auto|Bundled|Existing   Auto：5432 上已有 PostgreSQL 就复用，否则用包里内置的
      -Yes 跳过确认提示（无人值守）

.NOTES
    编码：UTF-8 with BOM（Windows PowerShell 5.1 要求）。
#>
[CmdletBinding()]
param(
    [string]$InstallRoot = "C:\monitor",

    # Agent 与浏览器访问本机所用的地址；会写进服务端证书的 SAN。可写多个：-ServerAddress 10.0.0.5,mon.example.com
    [string[]]$ServerAddress,
    [ValidateRange(1, 65535)][int]$ConsolePort = 8088,
    [ValidateRange(1, 65535)][int]$GrpcPort = 9500,
    [ValidateRange(1, 65535)][int]$WebPort = 8090,
    [ValidateRange(1, 65535)][int]$InfluxPort = 8086,
    [ValidateRange(1, 65535)][int]$AdminApiPort = 18080,

    [ValidateSet("Auto", "Bundled", "Existing")][string]$PgMode = "Auto",
    [string]$PgHost = "127.0.0.1",
    [ValidateRange(1, 65535)][int]$PgPort = 5432,
    [string]$PgDatabase = "meerkat",
    [string]$PgUser = "meerkat",
    [ValidateSet("disable", "require", "verify-ca", "verify-full")][string]$PgSslMode = "disable",
    # -PgMode Existing 时必填：现有 PostgreSQL 的管理员账号与密码（用来建库、建应用账号）。
    [string]$PgAdminUser,
    [string]$PgAdminPassword,

    [string]$InfluxOrg = "hkc",
    [string]$InfluxBucket = "bucket",
    # InfluxDB 数据保留天数，0 = 永久保留。
    [ValidateRange(0, 36500)][int]$InfluxRetentionDays = 0,

    # 控制台初始管理员 admin 的密码；不填则随机生成并打印、同时写入 config\INITIAL-ADMIN-PASSWORD.txt。
    # 在已安装的机器上传入它 = 重置 admin 密码。
    [string]$AdminPassword,
    [string]$RedisAddr,
    [string]$RedisPassword,
    # guacd 网关地址（远程桌面功能依赖，guacd 只有 Linux 版；不填则关闭远程桌面）。
    [string]$GuacdAddress,
    [ValidatePattern('^[A-Za-z0-9_+\-/]{1,64}$')][string]$TimeZone = "Asia/Shanghai",

    # 把服务端自己也作为被监控主机安装 Agent。
    [switch]$WithLocalAgent,
    [string]$Environment,
    [string]$Site,
    [string]$Role,
    [string]$ReportIp,
    [ValidateRange(0, 65535)][int]$MetricsPort = 0,
    [ValidateRange(0, 65535)][int]$HealthPort = 0,
    [string]$MysqlDsn,
    [string]$AgentId,

    # 不自动创建防火墙放行规则（控制台端口与 gRPC 端口）。
    [switch]$NoFirewall,
    # 服务名 / 计划任务文件夹 / 防火墙规则名的前缀。同一台机器上装第二套（测试）时用来区分，留空即可。
    [string]$NamePrefix,

    [switch]$Yes,
    [switch]$SkipVerify,
    [switch]$UpgradeThirdParty,
    [switch]$SkipDbBackup
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version 2.0

# install.ps1 位于发布包根目录，公共函数在 lib\ 下。
$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
try {
    foreach ($name in @("common", "package", "stack", "doctor", "setup-agent", "setup-server")) {
        . (Join-Path $scriptDir "lib\$name.ps1")
    }
}
catch {
    Write-Host ""
    Write-Host "[FAIL] 无法加载安装脚本库（$($_.Exception.Message)）。请把发布包完整解压后，从解压目录里运行本脚本。" -ForegroundColor Red
    exit 1
}

try {
    Assert-Platform
    $options = [ordered]@{
        PackageDir = $scriptDir
        InstallRoot = $InstallRoot
        # 用 -File 方式调用时 PowerShell 不会把 "a,b" 解析成数组，这里统一按逗号 / 分号 / 空格拆开。
        ServerAddress = @($ServerAddress | ForEach-Object { $_ -split '[,;\s]+' } | Where-Object { $_ })
        ConsolePort = $ConsolePort
        GrpcPort = $GrpcPort
        WebPort = $WebPort
        InfluxPort = $InfluxPort
        AdminApiPort = $AdminApiPort
        PgMode = $PgMode
        PgHost = $PgHost
        PgPort = $PgPort
        PgDatabase = $PgDatabase
        PgUser = $PgUser
        PgSslMode = $PgSslMode
        PgAdminUser = $PgAdminUser
        PgAdminPassword = $PgAdminPassword
        InfluxOrg = $InfluxOrg
        InfluxBucket = $InfluxBucket
        InfluxRetentionDays = $InfluxRetentionDays
        AdminPassword = $AdminPassword
        RedisAddr = $RedisAddr
        RedisPassword = $RedisPassword
        GuacdAddress = $GuacdAddress
        WithLocalAgent = [bool]$WithLocalAgent
        Environment = $Environment
        Site = $Site
        Role = $Role
        ReportIp = $ReportIp
        MetricsPort = $MetricsPort
        HealthPort = $HealthPort
        MysqlDsn = $MysqlDsn
        AgentId = $AgentId
        TimeZone = $TimeZone
        NoFirewall = [bool]$NoFirewall
        NamePrefix = $NamePrefix
        Yes = [bool]$Yes
        SkipVerify = [bool]$SkipVerify
        UpgradeThirdParty = [bool]$UpgradeThirdParty
        SkipDbBackup = [bool]$SkipDbBackup
    }
    Install-Server $options
    exit 0
}
catch {
    Write-Host ""
    Write-Bad $_.Exception.Message
    Write-Host ""
    Write-Host "解决问题后重新运行本脚本即可（安装步骤可以重复执行，已生成的密钥、证书与数据都会沿用）。" -ForegroundColor Gray
    Write-Host "详细过程见安装目录下 logs\install-*.log；参数说明见包内 docs\deploy-server.md。" -ForegroundColor Gray
    exit 1
}
