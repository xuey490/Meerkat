# 升级、回滚与证书


> **Linux 版的升级 / 回滚 / 备份**见 [linux.md](linux.md)。本文档以 Windows 为例。

## 升级总览

两个入口，效果一致（服务端 / Agent 都支持）：

```powershell
# A. 在发布包目录运行 install.ps1：目录已安装 → 自动走升级流程
.\install.ps1 -Yes

# B. 在安装目录运行 monitor.cmd（zip 会先解压到临时目录）
monitor.cmd upgrade -Package D:\pkg\monitor-server-<新版本>-win-x64.zip -Yes
```

什么会保留：配置（手工改过的文件绝不覆盖）、证书、密钥、`agent_id`、全部数据、积压队列。
什么会替换：`app\` 程序文件（含管理脚本）、计划任务定义。

## 服务端升级流程（自动执行）

1. **导出数据库**（pg_dump 到 `backup\pre-upgrade-<时间>\database.dump`）；导出失败则整体中止、不做任何改动；
2. 停止全部组件（内置 PostgreSQL 也停——它的程序文件在 `app\` 下要被替换）；
3. 备份当前程序与配置到 `backup\pre-upgrade-<时间>\`；
4. 部署新包、重建计划任务、重新渲染配置；
5. 重新启动并逐组件健康检查；
6. **任一步失败 → 自动回滚**：恢复备份的程序与配置、重启、健康检查（历史记录见 `logs\upgrade-*.log`）；
7. 成功后自动重新生成 Agent 分发包（新版本 + 当前证书），并清理 5 份之外的旧备份。

中断时长约 1~3 分钟；期间 Agent 把指标缓存在本地（Telegraf 内存缓冲 + Agent SQLite 积压队列，
合计约 1 GB），恢复后自动补传。

参数：`-SkipDbBackup` 跳过第 1 步；`-UpgradeThirdParty` 一并升级 InfluxDB / nginx / Telegraf
（默认保留现有版本，仅替换 Meerkat 自研程序；**PostgreSQL 跨主版本永远保留旧版**，跨主版本升级
需按官方 pg_upgrade 流程单独迁移）；`-AdminPassword <新密码>` 顺便重置 admin 密码。

## Agent 升级流程

1. 停 Agent（看护者）→ 停 Telegraf（顺序不能反，否则 Agent 会把 Telegraf 拉起来）；
2. 备份程序与配置到 `backup\pre-upgrade-<时间>\`；
3. 部署新包（含新 Telegraf；`-UpgradeThirdParty` 才会替换 Telegraf 本体，默认保留现有版本）；
4. 重启并校验；**失败自动回滚**并恢复运行。

服务端每次升级 / `monitor.cmd bundle` 都会重新生成与当前服务端版本一致的 Agent 分发包；
把新包拷到各 Agent 机器执行升级即可。

## 手动回滚

```powershell
monitor.cmd rollback              # 列出可用备份；不带参数回滚到最近一次升级之前
monitor.cmd rollback -Yes         # 直接回滚（程序 + 配置）
monitor.cmd rollback -To pre-upgrade-20261212-101000 -RestoreDatabase   # 同时把数据库恢复到备份时刻
```

`-RestoreDatabase` 会用备份时刻的导出**覆盖**当前数据库（升级后新产生的元数据丢失），
默认不带。时序数据（InfluxDB）不在备份范围内，回滚不影响。

## 备份与恢复

```powershell
monitor.cmd backup                      # 备份到 backup\manual-<时间>\
monitor.cmd backup -OutputDir D:\bk     # 备份到指定目录
```

内容：`config\`（配置、证书、**密钥**——请妥善保管）+ `database.dump`（元数据、账号、告警规则）。
不含 InfluxDB 时序数据（体量大；需要时停服后直接复制 `data\influxdb` 目录）。

恢复 = 手动回滚到某次备份，或把备份的 `config\` 拷回新安装（配合 `data\` 一起迁移=整机迁移）。

## 证书：有效期与重签

- 安装时由 `certgen` 签发整套 mTLS 证书：**叶子证书（server / client）有效期 1 年，CA 5 年**；
- `monitor.cmd status` / `doctor` 会显示剩余天数，**剩余 <30 天**时给出告警；
- 到期或中心地址变化时：

```powershell
# 服务端（可先停机维护窗口执行）：
monitor.cmd reissue-certs -Yes
# 中心地址也变了：monitor.cmd reissue-certs -Address 10.0.0.5,mon.example.com -Yes
```

**重要**：重签会连 CA 一起更换，旧证书立即失效——所有 Agent 在 Collector 重启后无法上报，
必须尽快把新 Agent 分发包（`bundle\`，已含新证书）分发下去：

```powershell
# 各 Agent 机器：
monitor.cmd upgrade -Package <新 bundle.zip> -WithCerts -Yes
```

重签前旧证书自动备份到 `backup\certs-<时间>\`；签发失败自动恢复旧证书。

## 忘记 admin 密码

```powershell
# 在任意新版发布包目录执行（对已安装的机器 = 走一次升级流程并重置密码）：
.\install.ps1 -AdminPassword 新密码 -Yes
```

或在控制台「个人中心」修改（需要知道当前密码）。

> 证书的完整生命周期（生成规则、监测、重签、Agent 更新、迁移与恢复）见 **[certificates.md](certificates.md)**。
