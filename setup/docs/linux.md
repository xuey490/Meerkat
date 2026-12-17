# Linux（Ubuntu）一键部署

与 Windows 版同一套思路：**发布包 + 一键安装 + monitor 管理命令 + 升级自动备份/失败自动回滚**。
进程托管换成 systemd；PostgreSQL / nginx / Telegraf 用发行版包（apt），InfluxDB 与全部自研
程序随包分发；无需 Docker。

## 支持的四种部署组合

| # | 服务端 | Agent | 状态 | 分发方式 |
| --- | --- | --- | --- | --- |
| 1 | Windows | Windows | ✅ 已验证 | 服务端 `monitor.cmd bundle` 生成 zip |
| 2 | Windows | Linux | ✅ 已验证 | 服务端 `monitor.cmd bundle -OS linux` 生成 tar.gz（或升级时自动生成，见 `bundle\`） |
| 3 | Linux | Linux | ✅ 已验证 | 服务端 `./monitor.sh bundle` 生成 tar.gz |
| 4 | Linux | Windows | ✅ 已验证 | 服务端 `./monitor.sh bundle -OS windows` 生成 zip（要求服务端包内嵌了 Windows Agent 载荷，默认内嵌） |

服务端安装完成后，`bundle\`（Linux：`bundle/`）下会同时生成两平台的 Agent 分发包，里面已带
证书与中心地址，被监控机器**零参数**安装。

跨中心切换注意：两台服务端各自的 CA 不同。Agent 从服务端 A 换到服务端 B，除了
`set-server` 改地址，**必须**用 B 生成的分发包升级一次（`--with-certs` / Windows 侧
`-WithCerts`）更新证书，否则 TLS 校验失败、Agent 无法上报（实测验证过该流程）。

## 前提（服务端与 Agent 相同）

- Ubuntu 20.04 / 22.04 / 24.04（x86_64），root 权限；
- 能访问外网（apt 与 influxdata 仓库；离线环境见下文「离线安装」）；
- 服务端额外需要：PostgreSQL 与 nginx（安装脚本会用 apt 自动安装，也可 `--pg-mode existing`
  复用机器上已有的 PostgreSQL）；
- bash、python3、curl、tar、openssl（脚本会自检并自动补装 python3/curl/openssl）。

## 打包（Windows 开发机上）

```powershell
powershell -ExecutionPolicy Bypass -File .\setup\build-release.ps1
# 产物（默认 -OS All）：
#   setup\release\monitor-server-<版本>-win-x64.zip
#   setup\release\monitor-server-<版本>-linux-x64.tar.gz
#   setup\release\monitor-agent-<版本>-win-x64.zip
#   setup\release\monitor-agent-<版本>-linux-x64.tar.gz
```

- `-OS Windows|Linux|All` 控制平台；`-Role Server|Agent|All` 控制端角色；
- Linux 服务端包自动内嵌 Windows Agent 包（`-NoEmbedWindowsAgent` 可关闭），Linux 版
  `monitor.sh bundle -OS windows` 据此生成 Windows 分发包；
- Windows 服务端包自动内嵌 Linux Agent 载荷，Windows 版 `monitor.cmd bundle -OS linux`
  据此生成 Linux 分发包；
- Linux 版 InfluxDB 二进制默认从官方下载并缓存到 `setup\third_party\influxdb\`
  （或用 `-InfluxLinuxTar` 指定已下载的 tar.gz）。

## 服务端安装（Ubuntu）

```bash
tar xzf monitor-server-<版本>-linux-x64.tar.gz
cd monitor-server-<版本>-linux-x64
sudo bash install.sh --server-address <本机IP或域名>
```

常用参数（完整列表见 `install.sh` 头部注释）：

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `--install-root` | `/opt/meerkat` | 安装目录 |
| `--server-address` | 自动取首个内网 IPv4 | Agent 访问中心所用地址，写入证书 SAN，可逗号分隔多个 |
| `--console-port` 等 | 8088 / 9500 / 8090 / 8086 / 18080 / 5432 | 各组件端口 |
| `--pg-mode` | auto | auto=5432 已有 PostgreSQL 就复用，否则 apt 安装；existing=必须复用 |
| `--pg-admin-password` | - | 复用外部 PostgreSQL 时管理员口令 |
| `--admin-password` | 随机生成 | 控制台初始 admin 密码（同时写入 `config/INITIAL-ADMIN-PASSWORD.txt`） |
| `--with-local-agent` | 关 | 把服务端自己也纳入监控 |
| `--influx-retention-days` | 0（永久） | 时序数据保留天数 |
| `--no-firewall` | 关 | 不改动 ufw（ufw 启用时默认放行控制台与 gRPC 端口） |
| `--yes` | 关 | 跳过确认 |

完成后输出控制台地址、初始 admin 密码，并生成 `bundle/` 下两平台 Agent 分发包。

### 组件与托管方式（Linux）

| 组件 | 托管 | 监听 |
| --- | --- | --- |
| PostgreSQL | 发行版服务（apt 安装或复用已有） | 127.0.0.1:5432 |
| nginx（控制台站点） | 发行版服务（apt 安装或复用已有），站点配置写入 `/etc/nginx/conf.d/<前缀>meerkat-monitor.conf` | 0.0.0.0:8088 |
| InfluxDB | 自有 systemd 单元（包内二进制） | 127.0.0.1:8086 |
| Collector / Web API | 自有 systemd 单元 | 127.0.0.1（gRPC 对外 9500） |
| monitor-agent（可选） | 自有 systemd 单元 | 127.0.0.1:9510/9511 |
| Telegraf（可选） | 发行版服务（apt 或官方源；已有配置起不来时自动接管，原配置备份为 `telegraf.conf.pre-meerkat`） | 本机 |

单元名带 `meerkat-` 前缀（`--name-prefix` 可加自定义前缀），崩溃自动重启（Restart=on-failure）、
SIGINT 优雅退出、日志写入 `/var/log/meerkat/<单元>.log` 并按天轮转（logrotate，保留 14 天）。

卸载不影响发行版的 postgresql / nginx / telegraf 软件包与其余站点；卸载时若接管过 telegraf
配置会自动还原。

## Agent 安装（Ubuntu）

```bash
tar xzf monitor-agent-<版本>-linux-x64.tar.gz
cd monitor-agent-<版本>-linux-x64
sudo bash install.sh            # 中心地址与证书已在包里，零参数
# 可选参数：--server-address <IP>  --environment prod --site bj --role app
#           --postgres-address "postgres://user:pass@127.0.0.1:5432/db?sslmode=disable"
#           --mysql-dsn / --redis-url / --redis-password
```

安装内容：`/opt/meerkat-agent`（程序与配置）+ systemd 单元 `meerkat-agent` + Telegraf 接管。
1~2 分钟后控制台出现这台机器。

## 日常管理（monitor.sh）

与 Windows 版 `monitor.cmd` 同一套动词，在安装目录以 root 运行：

```
./monitor.sh status | start | stop | restart | logs <组件> [-Tail N] [-Follow] | doctor
./monitor.sh upgrade -Package <新包> [--skip-db-backup] [--upgrade-third-party] [--admin-password 新密码]
./monitor.sh rollback [--to 备份ID] [--restore-database]
./monitor.sh backup [--out 目录]
./monitor.sh bundle [-OS linux|windows|all]
./monitor.sh reissue-certs [-Address a,b]
./monitor.sh set-server <地址>          # 仅 Agent
./monitor.sh uninstall [--purge]
```

- `start/stop/restart all` 默认不包含 postgresql（发行版服务自管）；单独 `restart postgresql` 可以；
- `logs telegraf` / `logs postgresql` 实际转到 `journalctl`；
- `doctor` 检查项与 Windows 版一致（磁盘 / 组件 / 端口暴露面 / PG / InfluxDB / 控制台反代 /
  证书 / 密钥 / Agent 上报），存在 FAIL 项时以非零码退出，可接巡检。

## 升级 / 回滚 / 备份 / 卸载

- `upgrade`：导出数据库 → 停自有单元（postgresql / nginx 是发行版服务，程序不在安装目录，
  不停）→ 备份 `app/ config/` 到 `backup/pre-upgrade-<时间>/` → 替换 → 重启 → 健康检查，
  失败自动回滚；InfluxDB 二进制默认保留旧版本（`--upgrade-third-party` 才随包升级）；
- `rollback`：从升级前备份恢复程序与配置（`--restore-database` 连数据库一起恢复）；
- `backup`：`config/` + `database.dump`（时序数据需停服后复制 `data/influxdb`）；
- `uninstall`：停自有单元、删单元文件、卸 nginx 站点、还原 telegraf 配置、删 ufw 规则；
  发行版 postgresql / nginx / telegraf 的**业务数据库、站点配置以外的数据、软件包本身**都保留；
  `-Purge` 连同安装目录与业务库 / 角色一起删除；
- 卸载 / 重装 / 升级都可重复执行；普通卸载后重装会沿用证书、密钥、数据。
- 证书过期处理（`reissue-certs`、Agent `--with-certs` 更新、迁移）见 **[certificates.md](certificates.md)**。

## 离线安装

目标机不能访问外网时：

1. 在有网机器上把 apt 包下载好并拷贝安装（`apt-get download postgresql nginx telegraf` 及依赖），
   或直接使用离线源；
2. Telegraf 也可以用官方二进制直装（脚本内置回退逻辑，需要 `dl.influxdata.com` 可达）；
3. Linux 发布包本身已自包含自研程序、InfluxDB 与控制台前端，不需要额外下载。

## 与 Windows 版的差异速查

| 事项 | Windows | Linux |
| --- | --- | --- |
| 进程托管 | 计划任务 + supervise.ps1 守护 | systemd 单元 |
| PostgreSQL | 包内自带（Bundled）或复用 | apt 安装或复用（无 Bundled 二进制） |
| nginx | 包内自带，独立进程 | apt 安装，站点配置进 conf.d |
| InfluxDB | 包内自带 | 包内自带（同一套单元化方式） |
| Telegraf | 包内自带，注册为 Windows 服务 | apt / 官方源安装，发行版服务 |
| 安装根 | `C:\monitor` / `C:\monitor-agent` | `/opt/meerkat` / `/opt/meerkat-agent` |
| 日志 | `logs\<组件>\` 滚动文件（telegraf 在事件查看器） | `/var/log/meerkat/`（telegraf/postgresql 在 journald） |
| 初始 admin 密码 | 安装输出 + `config\INITIAL-ADMIN-PASSWORD.txt` | 同左（`config/INITIAL-ADMIN-PASSWORD.txt`） |
| 管理命令 | `monitor.cmd` | `./monitor.sh` |
