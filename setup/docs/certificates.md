# 证书（mTLS）生命周期：生成、监测、重签、迁移与恢复

适用 Windows 与 Linux 两版一键部署，命令除注明外分别在
`monitor.cmd`（Windows，安装目录）与 `./monitor.sh`（Linux，安装目录，root）执行。

## 1. 证书的组成与存放

| 证书 | 内容 | 有效期 | 分发范围 |
| --- | --- | --- | --- |
| CA | 自签根证书 + 私钥 | **5 年** | 只留在服务端（私钥绝不出服务端） |
| server | 服务端证书 + 私钥 | **1 年** | 只留在服务端 |
| client | Agent 客户端证书 + 私钥 | **1 年** | 随 Agent 分发包分发 |

- 存放位置：安装目录 `config/certs/`（Windows 默认 `C:\monitor\config\certs`，Linux `/opt/meerkat/config/certs`）；
- SAN（Subject Alternative Name）来自安装参数 `-ServerAddress` / `--server-address`，
  自动补 `localhost` 与 `127.0.0.1`；Agent 填写的中心地址必须包含在 SAN 里，否则 TLS 校验失败；
- 权限：Windows 目录 ACL 仅 SYSTEM+管理员；Linux `chmod 700` 目录、私钥 `600`。

## 2. 生成与沿用规则

- **首次安装**：`certgen` 一次签出整套（CA + server + client），Agent 分发包在生成时注入三张
  client 侧证书（ca / client / client-key）与中心地址（`bundle.json`）；
- **已有全套证书时**（重装、断点续装、升级）：自动沿用，不覆盖——日志提示
  「证书已存在，沿用（剩余 N 天）」；
- **只缺部分证书时**：服务端重跑安装会补签缺失的证书（已有文件不动）；
- **Agent 侧没有 CA 私钥**，不能自造证书——证书永远来自服务端（分发包或 `--certs-dir/-CertsDir`）。

## 3. 到期监测（无需人工记日子）

| 入口 | 内容 |
| --- | --- |
| `status` | 显示服务端证书到期日与剩余天数，**<30 天红色告警** |
| `doctor` | 逐张检查 ca / server / client：**<30 天 [WARN]、已过期 [FAIL]**（非零退出，可接巡检） |
| Agent `doctor` / `status` | 通过 TLS 握手读取**中心证书**剩余天数并检查 SAN 是否包含本机连接地址 |
| Agent 分发包 | `bundle.json` 记录 `serverCertNotAfter`，Agent `status` 显示「中心证书 X 到期」 |

建议把 `doctor` 挂到每日巡检（FAIL 非零退出触发告警），看到「证书剩余 <30 天」就在维护窗口安排重签。

## 4. 到期 / 地址变更处理：`reissue-certs` 一键重签

```powershell
# Windows 服务端
monitor.cmd reissue-certs -Yes
# 中心地址同时变更时（SAN 重签为新地址列表）：
monitor.cmd reissue-certs -Address 10.0.0.5,mon.example.com -Yes
```

```bash
# Linux 服务端
sudo ./monitor.sh reissue-certs
sudo ./monitor.sh reissue-certs --address 10.0.0.5,mon.example.com
```

执行流程（两端一致）：

1. 备份整套旧证书到 `backup/certs-<时间>/`；
2. 停 Agent（看护者）→ 停 Collector；
3. `certgen` **重新签发整套（含 CA）**——这是一次完整的 CA 轮换；
4. 启动 Collector 与本机 Agent（如有）；
5. **重新生成两平台 Agent 分发包**（新证书已注入）；
6. 任一步失败 → 自动从备份恢复旧证书并拉起 Collector，不会出现"签了一半"的状态。

## 5. 关键影响：CA 轮换后所有 Agent 立即无法上报

旧 client 证书对新 CA 校验不过。Collector 重启后所有 Agent 的上报失败，
**指标不丢**——Agent 本地积压（Telegraf 内存缓冲 + SQLite 队列，默认约 1 GB / 24h），
恢复后自动限速补传。恢复动作（每个 Agent 机器一条命令）：

```powershell
# Windows Agent：用新分发包带证书升级（agent_id / 配置 / 积压数据全部保留）
monitor.cmd upgrade -Package <新bundle.zip> -WithCerts -Yes
```

```bash
# Linux Agent
sudo ./monitor.sh upgrade -Package <新bundle.tar.gz> --with-certs
```

因此请把 **重签与批量更新 Agent 安排在同一个维护窗口** 完成。

## 6. 迁移与换中心场景

| 场景 | 做法 | Agent 侧影响 |
| --- | --- | --- |
| **整机迁移**（地址不变） | 旧机 `backup` → 新机安装 → 用备份的 `config/`（含证书密钥）覆盖 → 恢复数据库与 `data/influxdb` | 零改动（证书与地址都没变） |
| **迁移后地址变了** | 新机执行 `reissue-certs -Address <新地址>`，再用新分发包更新所有 Agent | 需更新证书 |
| **Agent 换到另一台服务端** | 两端 CA 天然不同：`set-server <地址>` 改地址，**并**用新中心生成的分发包带证书升级。实测：只改地址不换证书会 TLS 失败、积压增长；换证书后积压自动补传清零 | 需更新证书 |
| **Agent 误删/损坏证书** | 用服务端最新分发包带证书升级；不要手工造证书 | — |
| **服务端证书/私钥误删** | 从 `backup/certs-<时间>/` 或 `backup/<id>/config/certs/` 拷回；全部丢失且无备份时重跑安装会重签（所有 Agent 需随之更新证书） | 视 CA 是否变化 |

## 7. 推荐的巡检与操作节奏

1. `doctor` 每日巡检（FAIL 非零退出触发告警）；
2. 收到「证书剩余 <30 天」[WARN]：预约维护窗口；
3. 维护窗口：`reissue-certs -Yes`（1~2 分钟中断）→ 立即分发新分发包；
4. 各 Agent：`upgrade -Package <新包> -WithCerts`（Windows）/ `upgrade -Package <新包> --with-certs`（Linux）；
5. `doctor` 复核两端：服务端「所有 Agent 在线」、Agent 侧「中心证书剩余天数」刷新。
