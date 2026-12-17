# 服务端一键部署


> **Linux（Ubuntu）服务端部署**见 [linux.md](linux.md)。本文档以 Windows 为例。

## 前提

- 64 位 Windows 10 / Windows Server 2016 及以上，管理员权限；
- 端口未被占用（见下表）；发布包**解压后**运行（包内 `release.json` 用于完整性校验，直接在 zip 里跑会报错）；
- 机器名、安装路径建议只用英文字母 / 数字 / `.` `_` `-`（路径带空格或中文会被安装器拒绝）。

## 组件与端口

| 组件 | 作用 | 默认监听 | 参数 |
| --- | --- | --- | --- |
| PostgreSQL（可选内置） | 元数据 / 控制台业务库 | 127.0.0.1:5432 | `-PgMode` `-PgPort` |
| InfluxDB | 时序指标库 | 127.0.0.1:8086 | `-InfluxPort` `-InfluxOrg` `-InfluxBucket` `-InfluxRetentionDays` |
| Collector | Agent 接入（mTLS gRPC） | 0.0.0.0:9500 | `-GrpcPort` |
| Collector 管理 API | 内部管理接口（自签 HTTPS） | 127.0.0.1:18080 | `-AdminApiPort` |
| Web API | 登录 / 接口 / SSE | 127.0.0.1:8090 | `-WebPort` |
| nginx 控制台 | 托管前端 + 反代 Web API | 0.0.0.0:8088 | `-ConsolePort` |
| monitor-agent（可选） | 把服务端自己也纳入监控 | 127.0.0.1:9510/9511 | `-WithLocalAgent` |

只有控制台与 gRPC 对外开放（安装时自动建防火墙规则，`-NoFirewall` 可跳过）；
InfluxDB / Web API / 管理 API / PostgreSQL 只监听回环地址。
> 注：仓库 README 端口表里的"管理 API 8080"是旧值，代码默认与一键部署均为 18080。

## 基本用法

```powershell
# 解压 monitor-server-<版本>-win-x64.zip 后，在解压目录以管理员运行：
powershell -ExecutionPolicy Bypass -File .\install.ps1 -ServerAddress 10.0.0.5
# 也可以：右键 install.cmd → 以管理员身份运行

# 无人值守（跳过确认）：
.\install.ps1 -ServerAddress 10.0.0.5 -WithLocalAgent -Yes
```

`-ServerAddress` 是 **Agent 访问中心所用的 IP 或域名**（会写进服务端证书 SAN），可写多个，逗号分隔；
不填则自动取本机首个 IPv4。之后新增地址用 `monitor.cmd reissue-certs -Address <新地址列表>` 重签。

安装完成输出：控制台地址、初始 admin 密码（同时写入 `config\INITIAL-ADMIN-PASSWORD.txt`，
首次登录改完密码后请删除该文件）、Agent 分发包位置。

## PostgreSQL 模式

`-PgMode` 三选一（默认 Auto）：

- **Bundled**：使用发布包内置的 PostgreSQL，初始化一个私有实例（数据在 `<root>\data\postgresql`，
  服务名 `[前缀]MonitorPostgreSQL`，只监听回环）。全新机器的推荐方式。
- **Existing**：复用机器上已有的 PostgreSQL。需要 `-PgAdminUser` / `-PgAdminPassword`（管理员账号，
  用于创建业务库与应用账号）；安装器创建的业务账号（默认 `meerkat`）是库的属主，应用不以超级用户连库。
- **Auto**：目标端口上已有 PostgreSQL 就复用（Existing），否则用内置的（Bundled）。

复用外部实例时注意：pg_dump 版本不能低于服务器版本，机器上需有匹配的客户端工具
（安装器会自动找发布包内置的 → 本机 PostgreSQL 安装目录 → PATH）。

## 常用参数

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-InstallRoot` | `C:\monitor` | 安装目录 |
| `-AdminPassword` | 随机生成 | 初始 admin 密码（≥6 位）；已安装的机器上传入它 = 重置 admin 密码 |
| `-WithLocalAgent` | 关 | 顺带把服务端自己纳入监控（含 PostgreSQL / Redis 数据库采集） |
| `-TimeZone` | Asia/Shanghai | PostgreSQL 与 Web API 使用的时区 |
| `-RedisAddr` / `-RedisPassword` | 空 | 配置后启用 Redis 缓存与登录锁定；不配则用进程内缓存（单机足够） |
| `-GuacdAddress` | 空 | 远程桌面网关地址。**VNC 默认走 native 模式（webserver 内置 RFB 直连，无需 guacd）**；guacd 仅在需要浏览器内 RDP 或 `guac.vnc_mode=guacd` 时部署（只有 Linux 版）。Windows 中心机不配 guacd 也能连 VNC 目标机 |
| `-Environment` / `-Site` / `-Role` | production/local/server | 本机 Agent 的标签 |
| `-NamePrefix` | 空 | 服务 / 任务 / 规则名前缀，多实例并装时区分 |
| `-Yes` | 关 | 跳过所有确认提示 |
| `-SkipVerify` | 关 | 跳过发布包 SHA256 校验（不推荐） |

完整参数表见 `install.ps1` 头部注释（`Get-Help .\install.ps1` 亦有摘要）。

## 托管方式

- **计划任务**（`\[前缀]Meerkat Monitor\` 文件夹，SYSTEM 身份，开机延迟启动）拉起
  `app\lib\supervise.ps1` 守护 InfluxDB / Collector / Web API / nginx / monitor-agent：
  崩溃自动重启、日志滚动到 `logs\<组件>\`、停止走优雅退出；
- **PostgreSQL** 是原生服务（`[前缀]MonitorPostgreSQL`，NetworkService 身份，只监听回环）；
- **Telegraf**（装了本机 Agent 时）是原生服务（`[前缀]monitor-telegraf`），由 Agent 看护，
  掉了会被自动拉起——想手动停它请先 `monitor.cmd stop agent`。

`data\`、`config\`、`logs\`、`backup\` 的 ACL 收紧为仅 SYSTEM 与管理员（PostgreSQL 数据目录
额外放行 NetworkService）。`app\` 保持默认权限：PostgreSQL 的 `initdb` 会以"受限令牌"重启自己，
需要读取程序文件。

> 证书（SAN、有效期 1 年、重签）的完整说明见 [certificates.md](certificates.md)。

## 验证安装

```powershell
monitor.cmd status      # 五个组件全部 running
monitor.cmd doctor      # 体检：磁盘、端口暴露面、数据库、时序库、控制台反代、证书、密钥
monitor.cmd open        # 浏览器打开控制台，用初始密码登录
```

失败重试：安装过程可重复执行，修复问题后直接重跑 `install.ps1`（已生成的密钥、证书、数据沿用，
流程从断点继续）。

## 卸载与重装

在安装目录以管理员身份运行（双击 `monitor.cmd` 会自动请求管理员权限）：

```powershell
cd C:\monitor
.\monitor.cmd uninstall          # 保留配置与数据
.\monitor.cmd uninstall -Purge   # 连配置与数据一起删除（不可恢复）
.\monitor.cmd uninstall -Purge -Yes   # 脚本 / 自动化场景：跳过全部确认
```

| | 普通卸载 | `-Purge` |
| --- | --- | --- |
| 移除 | 全部计划任务（InfluxDB / Collector / Web API / 控制台 / 本机 Agent）、Telegraf 服务（装了本机 Agent 时）、内置 PostgreSQL 服务注册、防火墙放行规则、`app\`、monitor.* 脚本 | 上面全部 + 整个安装目录 |
| 保留 | `config\`（配置、证书、密钥）、`data\`（PostgreSQL 数据、InfluxDB 时序数据）、`logs\`、`backup\` | 无 |

注意：

- `-Purge` 会删除 PostgreSQL 数据目录与 InfluxDB 时序数据，**无法恢复**；服务端要求二次确认
  （交互输入 `yes`）；
- 卸载流程会自己按依赖顺序停止全部组件（无需先手动 stop）；
- 卸载完成后 `monitor.ps1 / monitor.cmd` 会在几秒内由后台进程自动消失——它们正被当前命令窗口
  读取，不能同步删除，属正常现象；
- 只想临时停服用 `monitor.cmd stop`，不要卸载。

**卸载后重装**：普通卸载把安装状态标记为"已卸载"，之后在同一目录重新运行发布包里的
`install.ps1` 会在保留的数据上快速装回——证书、密钥、数据库与时序数据全部沿用，不重新初始化。
`-Purge` 之后则是全新安装（需要重新生成证书，各 Agent 需重新接入）。
