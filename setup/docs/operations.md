# 日常运维

一切操作在安装目录以管理员身份运行 `monitor.cmd`（双击亦可，会自动请求管理员权限）。
`monitor.cmd help` / `monitor.cmd` 不带参数打印完整命令表。


> **Linux 版命令**见 [linux.md](linux.md)。本文档以 Windows 为例。

## 命令速查

| 命令 | 说明 |
| --- | --- |
| `status` | 组件状态表（State / PID / 启动时间 / 端口 / 健康）、版本、证书到期、中心地址 |
| `start [组件\|all]` | 按依赖顺序启动；`all` 不含 PostgreSQL（它由服务管理，一般不需要动） |
| `stop [组件\|all]` | 优雅停止（先发 Ctrl+Break，超时强杀）；`all` 不含 PostgreSQL |
| `restart [组件\|all]` | 先停后启；`restart postgresql` 单独重启数据库 |
| `logs <组件> [-Tail 200] [-Follow]` | 看滚动日志（组件：postgresql influxdb collector webserver console agent；telegraf 日志在事件查看器） |
| `doctor` | 全面体检（见下） |
| `open` | 浏览器打开控制台（服务端） |
| `upgrade -Package <zip>` / `rollback` / `backup` | 见 upgrade.md |
| `bundle` | 重新生成 Agent 分发包（服务端） |
| `reissue-certs [-Address 列表]` | 重签证书（服务端） |
| `set-server <地址>` | Agent 改中心地址（自动检查证书 SAN 并告警） |
| `uninstall [-Purge]` | 卸载（默认保留配置与数据） |

## doctor 体检项

`monitor.cmd doctor` 逐项输出 `[ OK ] / [WARN] / [FAIL]`，每条异常附「处理」提示；存在 FAIL 时
以非零码退出，适合接进定时巡检（如计划任务每天跑一次、FAIL 时邮件告警）。检查内容：

- **公共**：安装状态、磁盘剩余空间（<20G WARN / <5G FAIL）、目录占用、组件状态、
  最近日志里的 panic 与 error 行数、证书有效期；
- **服务端**：内部端口（InfluxDB / Web API / 管理 API / PostgreSQL）是否只监听回环、
  对外端口监听与防火墙规则、PostgreSQL 连接与业务表、InfluxDB 健康与 bucket、
  控制台页面与 `/prod-api/healthz` 反代链路、用对外地址的可达性、密钥文件完整性、
  Agent 上报情况（在线 / Telegraf 状态 / 版本 / 最近心跳）；
- **Agent**：到中心的 TCP 与证书 SAN 校验、中心证书有效期、Telegraf 运行与最近指标时间、
  积压队列水位（≥80% WARN）与丢弃计数。

证书到期监测与 `reissue-certs` 重签的完整流程见 **[certificates.md](certificates.md)**。

## 日志

- 受管组件：`logs\<组件>\<组件>-yyyyMMdd.log`（滚动，默认单文件 20~100MB、保留 14 天）；
- PostgreSQL：`logs\postgresql\postgresql-*.log`（按天轮转）；
- Telegraf：Windows 事件查看器 → Windows 日志 → 应用程序；
- 安装 / 升级过程：`logs\install-*.log` / `logs\upgrade-*.log`（PowerShell 转录）。

## 密钥与密码

- `config\secrets\`：`admin.json`（数据库账号密码、InfluxDB Token）、`env-collector.json` /
  `env-webserver.json`（组件启动时注入的环境变量）。仅 SYSTEM 与管理员可读；**请纳入备份**；
- 初始 admin 密码：随机生成，打印一次并写入 `config\INITIAL-ADMIN-PASSWORD.txt`——首次登录改完
  密码后**删除该文件**；忘记时用 `install.ps1 -AdminPassword 新密码` 重置；
- `WEBSERVER_ADMIN_PASSWORD` 环境变量非空时，webserver **每次启动**都会把 admin 密码重置为它。
  一键部署只在首次启动前注入一次、启动成功后立即移除；doctor 若发现残留会报 FAIL。

## 开机自启与进程守护

- 计划任务文件夹 `\Meerkat Monitor\`（或 `\前缀 Meerkat Monitor\`），SYSTEM 身份，开机延迟
  15~45 秒按依赖顺序启动；
- 守护脚本 `supervise.ps1`：崩溃自动重启（退避 5s→120s）、滚动日志、优雅停止；
- PostgreSQL / Telegraf 是 Windows 服务（`sc query` 可查）；服务都被设为自动启动。

## 数据目录与磁盘

- 时序数据在 `data\influxdb`（doctor 显示占用）；保留策略安装时由 `-InfluxRetentionDays` 设定
  （0=永久），装完可在 InfluxDB UI / API 调整；
- Agent 积压队列在 `data\agent`（SQLite，默认上限 1GB、24h，中心恢复后限速补传）；
- 升级备份保留最近 5 份（每份含完整程序文件，注意磁盘水位）。

## 迁移到新机器

1. 旧机器：`monitor.cmd backup -OutputDir D:\bk`；停服后复制 `data\influxdb`（如需时序数据）；
2. 新机器：全新安装（相同端口参数），停服；
3. 用备份里的 `config\` 覆盖新机器 `config\`（证书、密钥、配置随之迁移），`pg_restore` 恢复
   database.dump，`data\influxdb` 放回原位；
4. `monitor.cmd start` + `doctor` 验证；Agent 无需任何改动（地址 / 证书都没变）。
