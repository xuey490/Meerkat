# Agent 一键部署


> **Linux（Ubuntu）Agent 部署**见 [linux.md](linux.md)。本文档以 Windows 为例。

## 前提

- 64 位 Windows 10 / Windows Server 2016 及以上，管理员权限；
- 能通过网络访问中心 Collector 的 gRPC 端口（默认 TCP 9500）；
- 使用**服务端生成的分发包**（服务端安装后在 `bundle\` 下，或服务端执行 `monitor.cmd bundle` 重新生成）：
  包里已带 mTLS 客户端证书与默认中心地址，开箱即用。

> `build-release.ps1` 产出的原始 Agent 包不含证书，适合已经拿到证书的场合
> （`-ServerAddress` + `-CertsDir` 指定）。日常分发一律用服务端生成的包。

## 基本用法

```powershell
# 解压 monitor-agent-<版本>-win-x64.zip 后，在解压目录以管理员运行：
powershell -ExecutionPolicy Bypass -File .\install.ps1
# 中心地址已内置（服务端生成包时写入）。要改地址：
powershell -ExecutionPolicy Bypass -File .\install.ps1 -ServerAddress 10.0.0.5
```

安装内容：`monitor-agent.exe`（计划任务 + 守护）与 Telegraf（原生 Windows 服务，配置写死在
`config\agent\telegraf.conf`）。两者都只监听回环地址，不对外开口。

安装完成输出 agent_id（机器在监控平台里的唯一身份，升级保持不变）；1~2 分钟后控制台
「服务器列表」出现这台机器。

## 常用参数

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-ServerAddress` | 包内默认 | 中心 Collector 的 IP 或域名（不带协议、不带端口） |
| `-Environment` / `-Site` / `-Role` | production/local/windows | 标签，控制台里用于分组筛选；只允许字母数字与 `.` `_` `-` |
| `-ReportIp` | 自动探测 | 手动指定上报 IP（机器有多个网卡、或想上报公网 IP 时用） |
| `-PostgresAddress` | 不启用 | 顺带采集本机 PostgreSQL：`postgres://user:pass@127.0.0.1:5432/db?sslmode=disable` |
| `-MysqlDsn` | 不启用 | 顺带采集本机 MySQL：`user:pass@tcp(127.0.0.1:3306)/?tls=false` |
| `-RedisUrl` / `-RedisPassword` | 不启用 | 顺带采集本机 Redis：`tcp://127.0.0.1:6379` |
| `-MetricsPort` / `-HealthPort` | 9510 / 9511 | Agent 本机回环端口（Telegraf→Agent、健康检查） |
| `-NamePrefix` | 空 | 服务 / 任务名前缀，多实例并装时区分 |
| `-Yes` | 关 | 跳过确认提示 |

数据库连接串会写进 `config\agent\telegraf.conf`（仅 SYSTEM 与管理员可读）。之后想增改采集项，
直接编辑该文件里 `[[inputs.*]]` 段，然后 `monitor.cmd restart telegraf`。

## 验证

```powershell
monitor.cmd status      # agent 与 telegraf 都是 running
monitor.cmd doctor      # 到中心的 TCP / 证书 SAN / Telegraf 采集 / 积压队列
monitor.cmd logs agent  # Agent 日志（Telegraf 日志在 事件查看器→应用程序）
```

中心侧确认：`monitor.cmd doctor` 的「Agent 上报情况」或控制台服务器列表里出现本机。

> 证书过期 / 换中心时的更新方式见 [certificates.md](certificates.md)。

## 卸载与重装

在安装目录以管理员身份运行：

```powershell
cd C:\monitor-agent
.\monitor.cmd uninstall          # 保留配置与数据
.\monitor.cmd uninstall -Purge   # 连配置与数据一起删除（不可恢复）
.\monitor.cmd uninstall -Purge -Yes   # 脚本 / 自动化场景：跳过全部确认
```

| | 普通卸载 | `-Purge` |
| --- | --- | --- |
| 移除 | Agent 计划任务、Telegraf 服务、`app\`、monitor.* 脚本 | 上面全部 + 整个安装目录 |
| 保留 | `config\`（证书、agent_id）、`data\`（待补传的积压数据）、`logs\` | 无 |

注意：

- 卸载流程会先停 Agent 再停 Telegraf（顺序不能反，否则 Agent 的看护会把 Telegraf 重新拉起），
  无需先手动 stop；
- 卸载完成后 `monitor.ps1 / monitor.cmd` 会在几秒内由后台进程自动消失（它们正被当前命令窗口
  读取），属正常现象。

**卸载后重装**：普通卸载之后，直接在原目录重新运行分发包里的 `install.ps1`——沿用原来的证书、
agent_id 与积压数据，控制台里仍是同一台机器。`-Purge` 之后则是全新身份（新的 agent_id）。
