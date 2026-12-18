# Meerkat Monitor 一键部署（Windows）

本目录提供 Meerkat Monitor 在 Windows 上的**完整部署方案**：打包脚本、服务端 / Agent 一键安装、
升级与回滚、日常运维命令（`monitor.cmd`）与文档。全部验证过真机全流程：全新安装 → Agent 接入
上报 → 升级 → 回滚 → 证书重签 → 卸载。

## 快速开始

### 1. 打包（在开发机 / CI 上，普通权限）

```powershell
powershell -ExecutionPolicy Bypass -File .\setup\build-release.ps1
# 产物（-OS All 默认全平台）：
#   setup\release\monitor-server-<版本>-win-x64.zip      Windows 服务端
#   setup\release\monitor-server-<版本>-linux-x64.tar.gz Linux 服务端（Ubuntu 20.04+）
#   setup\release\monitor-agent-<版本>-win-x64.zip / -linux-x64.tar.gz
#   SHA256SUMS.txt
```

第三方组件取自仓库既有位置（Telegraf\telegraf.exe、influxdb2\...\influxd.exe、
setup\third_party\nginx\nginx-*.zip），PostgreSQL 自动探测本机安装（或用
`-PostgresHome` / `-PostgresZip` 指定）。参数见 `build-release.ps1` 头部注释。

### 2. 中心机（Windows Server / Win10+，管理员）

把 `monitor-server-*.zip` 解压到任意目录，在解压目录里：

```powershell
powershell -ExecutionPolicy Bypass -File .\install.ps1 -ServerAddress <本机IP或域名>
# 或直接双击 install.cmd
```

安装完成后打印控制台地址与初始 admin 密码，并在 `bundle\` 下生成 Agent 分发包。

> **默认控制台账号密码**：账号固定为 `admin`，密码**没有默认值**——首次安装随机生成（12 位），
> 只在安装完成的输出里打印一次，同时写入 `config\INITIAL-ADMIN-PASSWORD.txt`（仅 SYSTEM 与
> 管理员可读）。首次登录改完密码后请删除该文件；忘记密码时，在任意新版发布包目录对已安装的
> 机器执行 `.\install.ps1 -AdminPassword 新密码 -Yes` 即可重置（走一次升级流程）。
> 安装时也可用 `-AdminPassword` 直接指定。

### 3. 被监控机器（Windows / Linux）

Linux（Ubuntu）部署与四种「服务端×Agent」交叉组合见 **[docs/linux.md](docs/linux.md)**；
服务端安装完成后 `bundle\` 下会同时生成两平台的 Agent 分发包，被监控机器零参数安装。

### 3a. 被监控机器（Windows，管理员）

把 `bundle\monitor-agent-*.zip` 拷过去解压，中心地址已内置，直接：

```powershell
powershell -ExecutionPolicy Bypass -File .\install.ps1
```

> **踩坑：`build-release.ps1` 打出的原始 Agent 包不带证书**，直接安装会报
> 「certs 里缺少 Agent 证书（需要 ca.pem、client.pem、client-key.pem）」。
> 带证书、开箱即用的是上面这种**服务端生成的分发包**（`monitor.cmd bundle` 随时重新生成，
> 版本与中心一致、证书匹配、中心地址内置，安装时零参数）。确实要用原始包时，把服务端的
> 三份证书（`config\certs\` 下的 `ca.pem`、`client.pem`、`client-key.pem`）拷到被监控机器，
> 用 `.\install.ps1 -ServerAddress <中心IP> -CertsDir <证书目录>` 安装；证书必须出自中心
> Collector 实际信任的同一套 CA（中心若是用仓库老的开发脚本装的，证书在仓库 `client\certs\`）。

### 4. 日常管理

在安装目录（服务端默认 `C:\monitor`，Agent 默认 `C:\monitor-agent`）以管理员运行 `monitor.cmd`：

```
monitor.cmd status | start | stop | restart | logs <组件> | doctor | open
monitor.cmd upgrade -Package <新包.zip>        # 升级（自动备份，失败自动回滚）
monitor.cmd rollback                           # 回滚到升级前
monitor.cmd backup / bundle / reissue-certs / set-server / uninstall
```

详细文档在 `docs\`：

| 文档 | 内容 |
| --- | --- |
| [docs/deploy-server.md](docs/deploy-server.md) | 服务端部署：参数、组件、端口、目录、内置与外接 PostgreSQL |
| [docs/deploy-agent.md](docs/deploy-agent.md) | Agent 部署：标签、数据库采集、多网卡上报 IP |
| [docs/upgrade.md](docs/upgrade.md) | 升级 / 回滚 / 备份 / 证书重签的完整流程与注意事项 |
| [docs/operations.md](docs/operations.md) | 日常运维：monitor.cmd 全命令、日志、密码管理、开机自启 |
| [docs/troubleshooting.md](docs/troubleshooting.md) | 故障排查：安装失败、组件起不来、Agent 离线等 |
| [docs/linux.md](docs/linux.md) | Linux（Ubuntu）部署：四种「服务端×Agent」组合、systemd 托管、apt 依赖、离线安装 |
| [docs/certificates.md](docs/certificates.md) | 证书生命周期：生成、到期监测、重签、Agent 更新、迁移与恢复 |

## 目录结构

```
setup\
  build-release.ps1          打包脚本（编译 Go、构建前端、收集第三方组件、生成发布包）
  lib\                       安装器与管理命令的公共函数库（随包发布）
    common.ps1                 基础函数（文件/编码/随机值/计划任务/服务/ACL…）
    package.ps1                发布包校验、落位、防火墙规则
    stack.ps1                  组件启停、状态、健康检查
    supervise.ps1 + Supervisor.cs   进程守护（滚动日志、优雅停止、崩溃自拉起）
    setup-server.ps1           服务端安装 / 升级 / 回滚 / 备份 / 卸载 / Agent 分发包
    setup-agent.ps1            Agent 安装 / 升级 / 卸载
    doctor.ps1                 monitor.cmd doctor 体检
    monitor.ps1 / monitor.cmd  管理入口（安装后位于安装目录）
    install.cmd                安装入口的双击启动器
  server\install.ps1         服务端安装入口（进服务端包）
  agent\install.ps1          Agent 安装入口（进 Agent 包）
  server\templates\          collector.yaml / webserver.yaml / nginx.conf 模板
  agent\templates\           agent.yaml / telegraf.conf 模板
  third_party\nginx\         放置官方 nginx Windows zip（打包时收集）
  docs\                      部署 / 升级 / 运维 / 排障文档（随包发布）
  release\                   打包产物（.gitignore）
```

安装后的目录（默认 `C:\monitor` / `C:\monitor-agent`）：

```
<root>\
  monitor.cmd / monitor.ps1   管理入口
  app\                        程序文件（升级整体替换；bin / nginx / influxdb / postgresql / agent / console / lib）
  config\                     配置与密钥（安装器只覆盖"未被手工修改"的文件；手工改过的保留并生成 *.new 供对照）
    installed.json              安装状态（升级 / 卸载流程靠它判断）
    server\ / agent\            渲染出的配置
    certs\                      mTLS 证书（ca / server / client）
    secrets\                    密钥（数据库密码、InfluxDB Token、JWT 密钥；仅 SYSTEM 与管理员可读）
  data\                       数据（postgresql\ influxdb\ agent 积压队列\ …）
  logs\                       日志（按组件分目录滚动，monitor.cmd logs <组件> 查看）
  backup\                     升级前自动备份（程序 + 配置 + 数据库导出，保留最近 5 份）
  bundle\                     Agent 分发包（服务端专属）
```

## 设计要点（为什么这样做）

- **Go 程序是控制台应用**，不能直接 `sc create`（报 1053）。所有受管进程由计划任务以 SYSTEM 身份
  开机拉起 `supervise.ps1` 守护：崩溃自动重启（退避 5s→120s）、stdout/stderr 写滚动日志、
  优雅停止（Ctrl+Break）、守护进程自己消失也不会留下孤儿（Job Object kill-on-close）。
- **PostgreSQL / Telegraf 用原生 Windows 服务**（它们自带服务能力，Telegraf 由 Agent 看护自动拉起）。
- **控制台走 nginx 反代**：前端生产包用 `/prod-api` 同源前缀，API、SSE 与 SSH/RDP WebSocket 都是
  同源请求，webserver 只监听 `127.0.0.1`，由 nginx 对外暴露并回传真实来源 IP。
- **配置全部渲染为绝对路径**（正斜杠），与进程工作目录无关；密钥不写进配置文件，由守护进程从
  `config\secrets` 注入环境变量。
- **升级默认保留第三方组件版本**（InfluxDB / nginx / Telegraf / PostgreSQL），显式 `-UpgradeThirdParty`
  才一并替换；PostgreSQL 跨主版本永远保留旧版（需要专门迁移数据目录）。
- **不使用 Docker**（仓库 AGENT.md 约定），全部为 Windows 本机进程 / 服务。

## 重复安装与多实例

安装步骤可重复执行（失败修复后直接重跑，密钥、证书、数据都沿用）；对已 `ok` 的目录再跑
`install.ps1` 等价于升级。同一台机器想并排装第二套（测试）用 `-InstallRoot` + `-NamePrefix`
区分服务 / 任务 / 防火墙规则名。

## 编码约定（改脚本前必读）

- `.ps1` 一律 **UTF-8 with BOM**（Windows PowerShell 5.1 无 BOM 会把中文读成乱码）；
- 模板 `.tmpl` 一律 **UTF-8 无 BOM**（Go / nginx / Telegraf 按无 BOM 读取）；
- 打包脚本会校验编码，不符直接拒绝打包。
