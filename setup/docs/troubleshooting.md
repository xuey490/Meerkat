# 故障排查

先跑 `monitor.cmd doctor`（Agent 与服务端都有），多数问题会直接给出「处理」提示。
再按下面常见场景定位。所有命令都在安装目录以管理员身份运行。


> **Linux 特有问题**见 [linux.md](linux.md)。本文档以 Windows 为例。

## 安装阶段

**「发布包缺少 / 校验失败」**
拷贝或解压损坏。重新拷贝 / 解压（不要在 zip 里直接运行，先完整解压）。

**「initdb 失败（退出码 -1073741515）」或 PostgreSQL 组件起不来**
内置 PostgreSQL 程序文件损坏（缺 DLL）。用完整发布包重装：`app\` 会被新包整体替换。

**「端口已被其它程序占用」**
`netstat -ano | findstr :端口` 找到占用进程，停掉它，或换端口参数重装（`-ConsolePort` /
`-GrpcPort` / `-WebPort` / `-InfluxPort` / `-AdminApiPort` / `-PgPort`）。

**「-PgMode Existing 需要 -PgAdminPassword」**
复用已有 PostgreSQL 时必须提供管理员账号密码；也可以删除 `<root>\config\installed.json`
后改用内置模式。

**安装中途失败**
修复后直接重跑 `install.ps1`，流程可续（密钥、证书、已初始化的数据库都沿用）。
想彻底重来：停掉相关服务与计划任务后删除 `<root>\config\installed.json`，再删数据目录。

## 组件起不来

**看日志**：`monitor.cmd logs <组件>`；PostgreSQL 也看 `logs\postgresql\`；
Telegraf 在「事件查看器 → 应用程序」。

**console（nginx）反复重启**
多为目标端口被占或配置被手工改坏（`config\server\nginx.conf`）。
手工改过的配置升级时不会被覆盖，新版模板会存成 `*.new`——对照合并后重启。

**influxdb / collector / webserver 起不来**
先确认依赖：PostgreSQL（bundled 模式服务 `[前缀]MonitorPostgreSQL` 要 Running）、证书文件
（`config\certs\`）齐全；再看组件日志里的报错（数据库连不上 / 端口被占 / 证书缺失）。

**组件日志里大量 "the database system is starting up"**
重启数据库后 Collector 短暂连不上，会自动恢复；持续出现才需要处理。

## Agent 侧

**安装时「无法连接中心 Collector」**
依次确认：服务端已启动（服务端 `monitor.cmd status`）；中间防火墙 / 安全组放行了 gRPC 端口
（默认 9500）；`-ServerAddress` 是 Agent 能路由到的地址。

**安装时「证书的 SAN 不包含 <地址>」警告**
Agent 用的地址不在服务端证书里。服务端执行
`monitor.cmd reissue-certs -Address <该地址>` 重签，再给所有 Agent 更新证书（新 bundle + `-WithCerts`）。

**Agent 离线 / 积压队列增长**
`monitor.cmd doctor`：
- 第 3 节「与中心的连接」FAIL → 网络 / 防火墙 / 地址问题；
- 中心证书剩余天数不足 → 服务端重签并更新 Agent；
- 证书过期或 CA 换过而本机没更新 → 用新 bundle `upgrade -WithCerts`；
- 证书过期 / 重签 / 迁移的完整处理办法见 [certificates.md](certificates.md)；
- 都正常但还离线 → `monitor.cmd logs agent` 看 gRPC 报错，`monitor.cmd restart agent`。

**Telegraf 状态异常**
`monitor.cmd start telegraf`；看护由 Agent 负责（每 5 秒检查，掉了自动 `sc start`）。
注意：**想让 Telegraf 保持停止，先 `monitor.cmd stop agent`**，否则会被自动拉起。
Telegraf 自身报错在事件查看器里。

**指标在控制台看不到（但 Agent 在线）**
`doctor` 的「Telegraf 在持续上报指标」是否 OK；中心侧 `doctor`「Agent 上报情况」里该机器
`last_metric_at` 是否在更新。都不更新时看 `logs collector` 与 `logs influxdb`。

## 服务端控制台

**页面打不开**
`monitor.cmd status console` → 不在跑则 `logs console`；本机通但其它机器不通 → 检查防火墙
（`doctor` 第 3 节有防火墙规则检查）与中间网络。

**登录 / 保存操作被 403 拒绝**
控制台经 nginx 反代，请求头由 `config\server\nginx.conf` 固定注入；如果绕过 nginx 直连
webserver 端口（仅回环）做写操作会被 XSRF 校验拒绝——正常使用浏览器访问控制台端口即可。

**登录后立刻掉线 / 所有人都被登出**
`config\secrets\env-webserver.json` 里的 `WEBSERVER_JWT_SECRET` 被改变（重新生成会踢掉全部
会话）；确认该文件没被误删，从备份恢复。

**admin 密码每次重启都被重置**
`env-webserver.json` 里残留 `WEBSERVER_ADMIN_PASSWORD`。管理员身份编辑该文件删掉这一行，
`monitor.cmd restart webserver`（doctor 会直接报出这一问题）。

**想重置 admin 密码**
新版发布包目录执行 `install.ps1 -AdminPassword 新密码 -Yes`。

## 升级 / 回滚

**升级在健康检查失败后自动回滚了**
看 `logs\upgrade-*.log` 里失败组件的启动日志；修复后重新升级。数据未受影响（升级前有导出）。

**升级提示「数据库导出失败」**
pg_dump 与服务器版本不匹配（复用外部 PostgreSQL 时常见）。安装匹配版本的 PostgreSQL 客户端
工具，或确认不需要备份后 `-SkipDbBackup`（不推荐）。

**升级后部分配置项没生效**
该配置被手工改过，升级没有覆盖；新模板在旁边存成 `*.new`，对照合并后 `monitor.cmd restart`。
`doctor` 会提醒未合并的 `*.new` 文件。

**升级后第三方组件版本没变**
设计如此（默认保留现有 InfluxDB / nginx / Telegraf / PostgreSQL 主版本）。需要一并升级加
`-UpgradeThirdParty`；PostgreSQL 跨主版本任何时候都不会自动升。

**卸载后 monitor.cmd 过几秒自己消失了**
设计如此：入口脚本正被当前命令窗口读取，卸载完成后由后台进程延迟删除。

## 其它

**`monitor.cmd` 报"需要管理员权限"**
右键「以管理员身份运行」；双击 monitor.cmd 会自动弹 UAC。

**同一台机器装第二套**
`install.ps1 -InstallRoot C:\monitor-test -NamePrefix Test- -ConsolePort ... -GrpcPort ...`
（端口全部错开）。服务 / 任务 / 防火墙规则名都会带前缀，互不干扰。

**中文乱码**
`.ps1` 必须 UTF-8 with BOM、模板 `.tmpl` 必须无 BOM（打包脚本会校验）。用记事本 / VS Code
另存为对应编码后重新打包。

## Linux（Ubuntu）特有

**「bash: install.sh: 没有那个文件或目录」**
发布包是双层目录（解压出 `monitor-server-<版本>-linux-x64/`），进入这一层再运行。

**「缺少 python3 / curl / openssl」**
`install.sh` 会自动用 apt 补装；完全离线的机器请提前装好这三个包。

**Telegraf 起不来（接管失败）**
安装脚本会备份原配置为 `/etc/telegraf/telegraf.conf.pre-meerkat` 并替换为一键部署渲染的配置；
若仍失败看 `journalctl -u telegraf`。卸载时自动还原原配置。

**「端口 x 已被其它程序占用」里显示的是 nginx / postgresql**
Linux 版控制台用发行版 nginx、数据库复用发行版 PostgreSQL，端口冲突时换端口参数
（`--console-port` / `--pg-port` 等）即可；停掉机器上原有的同名服务也可以。

**卸载后 nginx / postgresql 不见了？**
不会卸载发行版软件包；服务保持运行（站点配置已删除、业务库在 `-Purge` 时删除）。
