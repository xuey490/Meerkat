# 告警规则 / 告警事件 对齐实施报告

> 整理日期：2026-12-14 ｜ 移植源：`opsmini-main` 告警模块（`internal/service/alertmonitor.go` 711 行 + `alertchecks.go` 294 行 + `model/` + `repository/` + `api/v1/alert*.go` + `pkg/store/store.go` 种子）
> 目标项目：Meerkat 监控平台（`webserver/internal/resourcealert` + `web/src/views/monitor/alert{,-rule}`）
> 性质：**只读扫描 + 方案设计**，未改动任何代码。所有「我方现状」均由本轮逐文件核验。
> 配套文档：`doc/change-module-porting-plan.md`（变更模块，另一条线）

---

> **阅读约定**：本文档保留 2026-12-14 移植前的原始盘点（便于回溯「当时为什么这么定」），
> 凡已完成项均在行内或标题上标注 <span style="color:#15803d">**绿色 ✅ 已实现**</span>。
> 实现明细（文件清单 / 迁移 / 与计划的差异 / 上线前检查）见 **§9 实施结果**。

## 0. 一页结论

| 项 | 结论 |
| --- | --- |
| 差距本质 | **不是规则模型落后，是覆盖面落后**。OpsMini 23 条规则 / 23 个指标；我方 4 个指标。但我们的规则模型（双阈值 + 窗口占比判据 + 三级作用域 + 分级重申 + 冷却 + 进程归因）实际**强于** OpsMini（单条件 + 持续时长 + 无作用域） |
| 对齐策略 | **保留我方模型，补齐覆盖面**。不把结构化规则退化成 OpsMini 的自由文本（`"> 90%"` + `"5 分钟"` 要正则解析，OpsMini 自己都被这个坑咬过：`parseCondition` 解析不出 `"> CPU 核数"` 导致规则永久跳过） |
| 关键发现 1 | **14 条规则可立即实现**（4 条已有 + 10 条只需加配置）：`disk.inode_used_percent`、`swap.used_percent`、`diskio`、`net.err_in`、`netstat`、`processes`、`kernel.context_switches`、`system.uptime` 现有 Telegraf 全都在采，只是我们没写进规则 |
| 关键发现 2 | **CPU 温度不用加插件**：`agents.hardware_temperature_c` 已由 Agent 心跳上报并落库（proto `Heartbeat` 字段 29），`monitor.Service` 已能读 |
| 关键发现 3 | **9 条需新增采集能力**，且全部落在 Agent 侧或中心业务表，**不需要改 Telegraf 配置** |
| 关键发现 4 | **最大真实缺口是通知渠道**：我方告警只有「面板」（WS 推送），**完全没有邮件 / 企业微信 / 钉钉 / 飞书 / Webhook**。OpsMini 每条规则都有「通知方式」列。这块独立于指标，是 4–6 人日的独立工作量 |
| 硬约束冲突 | 部署模板 `telegraf-linux.conf.tmpl` 头部明写「**不启用 exec 等任意脚本插件**」，且 `AGENT.md §2` 写「采集器 Telegraf，**官方插件，禁止自研采集器**」。因此事件型指标**不能**用 `inputs.exec`，必须走 Agent 内置采集器 + 心跳上报（与既有 `processes`/`temperatures` 同构） |
| **硬约束裁决（已落地）** | **已调整，但只放宽 AGENT.md 一侧，模板禁令不动**。新增不变式 **R11**（指标只走 Telegraf / 运维事实可走 Agent，后者不得写 InfluxDB）+ 新增 **§2.1 采集边界判据**（3 条准入门槛 + 4 条禁止反例）+ §17 补 3 条陷阱。详见 §4.3。模板的 exec 禁令**不需要改**——本方案不使用 exec |
| 工作量 | 指标扩展 3–4 人日 ｜ 事件型采集 4–6 ｜ 通知渠道 4–6 ｜ 告警事件字段与前端 3–4 ｜ **合计 14–20 人日** |
| 最大风险 | ①`resourcealert` 目前**只认 Influx 一个数据源**，9 条新指标的数据源在 PG（agents 快照 / 业务表），必须先把取值器抽象出来；②通知渠道是全新模块，涉及凭据存储与重试，不能赶工 |
| **实现状态** | <span style="color:#15803d">**✅ 已实现**</span>（2026-12-14）P1–P5 全部落地：指标 4→23、取值器三源抽象、事件型采集（Agent→心跳→PG）、通知渠道六种、前端展示对齐、菜单种子 007。三端编译/测试/类型检查全通过，Agent 已在 `192.168.1.18` 实测连上中心。文件清单与迁移明细见 **§9** |

> **演示环境实测（2026-12-14，`http://192.168.1.18:8888`）**：已登录并逐接口拉取真实数据，23 条规则与源码种子完全一致。实测同时**发现了 OpsMini 的两个真实缺陷**（`磁盘 IO 使用率 196.2%`、`系统负载 3.9%` 被渲染成百分比），这两个缺陷恰好证明「不应照抄其实现」。详见 §1.8。

---

## 1. OpsMini 告警模块全景

### 1.1 文件与规模

| 文件 | 行数 | 职责 |
| --- | --- | --- |
| `internal/service/alertmonitor.go` | 711 | 检测引擎：60s 评估、持续时长、触发/恢复、通知抑制、保留清理 |
| `internal/service/alertchecks.go` | 294 | 事件型指标（dmesg 计数、/proc 解析、外部源注入） |
| `internal/model/alertrule.go` | 17 | 规则表 |
| `internal/model/alertevent.go` | 38 | 事件表 |
| `internal/repository/alertrule.go` | 40 | 规则 CRUD |
| `internal/repository/alertevent.go` | 87 | 事件 CRUD + `FindActiveByRule` + `LastNotified` |
| `internal/api/v1/alert.go` | 103 | 规则 4 个接口 |
| `internal/api/v1/alertevent.go` | 56 | 事件 3 个接口 |
| `internal/pkg/store/store.go` | — | `seedAlertRules()`：23 条内置规则种子 |
| `internal/pkg/store/alertrules_windows.go` | 31 | `unsupportedAlertMetrics()`：平台能力探测 |

### 1.2 数据模型

```go
// alert_rules
type AlertRule struct {
    ID        uint
    Name      string   // "CPU 过高"
    Metric    string   // "CPU 使用率"      ← 中文名当主键用
    Condition string   // "> 90%"           ← 正则解析出 op + threshold
    Duration  string   // "5 分钟"          ← 自由文本，parseWindow 解析
    Notify    string   // "面板,邮件,企业微信,钉钉,飞书"
    Enabled   bool
}

// alert_events
type AlertEvent struct {
    ID, RuleID uint
    RuleName, Metric, Level, Message string
    Kind      string     // alert / recovery
    RelatedID uint       // recovery 事件回指 alert 事件
    Status    string     // active / resolved
    NotifiedAt *time.Time // 真正推送出去的时间；nil = 被抑制窗口静默
    ResolvedAt *time.Time
}
```

> **注意 `Metric` 用中文名当键**。`metricValue()` 靠 `strings.Contains` 匹配，注释里明确记录了两次踩坑：「磁盘 inode」包含「磁盘」、「CPU 温度」包含「CPU」，顺序错了规则就静默看错数。这是我方**不应照抄**的设计。

### 1.3 引擎六个机制（值得照搬的部分）

| # | 机制 | 实现 | 我方对应 | 实现状态 |
| --- | --- | --- | --- | --- |
| 1 | **持续时长** | 内存 `since map[ruleID]time.Time`；首次越线只记时间不告警，`sustainedSince` 满足才 fire | ✅ 我方用 `ForSeconds` + `BreachRatio`（窗口内超标点占比），比「时间戳差」更抗抖动 | <span style="color:#15803d">**✅ 已实现**</span> |
| 2 | **双重去重** | ①同规则已有 active 事件 → 直接 return（"还坏着，已报过"）②抑制窗口内有 `NotifiedAt` → **仍写事件但不推送**（"报过了，恢复又坏，记下来但别吵"） | 🟡 我方有 ①（`dedup_key` + `closed_at IS NULL` 部分唯一索引）和分级重申，**无 ②**（因为没有通知渠道） | <span style="color:#15803d">**✅ 已实现**</span> |
| 3 | **恢复事件** | 建一条 `kind=recovery` + `RelatedID` 回指，**消息用恢复时的实际值**（注释记录了一个 bug：曾复用告警消息，历史里出现「已恢复：CPU 98.4% > 阈值 90%」——已恢复却仍说超限） | ✅ 我方 `alert_events` 六态时间线更完整 | <span style="color:#15803d">**✅ 已实现**</span> |
| 4 | **指标不可用消解** | `resolveUnavailable()`：规则指标在本平台采不到时，主动关闭 active 事件并写「已关闭：本平台无法采集「X」」。否则「一台没装 Docker 的 Windows 会挂着『Docker 服务不可用』直到天荒地老」 | ❌ **我方没有**。这是必须补的——新增 19 个指标后，跨 Linux/Windows 必然有采不到的组合 | <span style="color:#15803d">**✅ 已实现**</span> |
| 5 | **通知抑制窗口** | `notifyWindow()` 从 settings 懒读；`LastNotified(ruleID, since)` 查最近一次真推出去的事件 | ❌ 无通知渠道，无从谈起 | <span style="color:#15803d">**✅ 已实现**</span> |
| 6 | **保留清理** | 每小时 `DeleteOlderThan(now - retentionDays)` | ✅ 我方 `SetRetention` | <span style="color:#15803d">**✅ 已实现**</span> |

### 1.4 事件型指标的巧妙设计（核心思路，必须照搬）

`alertchecks.go` 的包注释说得很清楚：

> 一切都盯着一个采样值（"CPU 92% > 90%"）。但一整类真实故障没有这样的值：OOM killer 触发了、容器以 code 1 退出、昨晚的备份失败了、文件系统变只读了。这些以前无法告警，于是内置规则集只覆盖了运维实际被叫醒的一半场景。
>
> 这里用的模型是「**窗口内发生了多少次**」。这一个数字直接套进现有阈值引擎，不改一行；而且**恢复是免费的**——窗口滑过最后一次发生后，值自己回落到 0，告警自动恢复。
>
> 采不到时返回 `ok=false`，调用方必须当成「未知」而不触发——**因为文件缺失而告警，比没有规则更糟**。

这段设计哲学是本模块最值得移植的部分：**把「事件」降维成「计数」，就能复用整条阈值链路**。

### 1.5 23 条内置规则（`seedAlertRules`）

| # | 规则名 | 指标 | 条件 | 持续 | 通知方式 | 实现状态 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | CPU 过高 | CPU 使用率 | > 90% | 5 分钟 | 面板,邮件,企微,钉钉,飞书 | <span style="color:#15803d">**✅ 已实现**</span> |
| 2 | 内存不足 | 内存使用率 | > 85% | 5 分钟 | 面板,邮件 | <span style="color:#15803d">**✅ 已实现**</span> |
| 3 | 磁盘即将写满 | 磁盘使用率 | > 90% | 1 分钟 | 面板,邮件,企微,钉钉,飞书 | <span style="color:#15803d">**✅ 已实现**</span> |
| 4 | 磁盘 inode 即将耗尽 | 磁盘 inode 使用率 | > 90% | 5 分钟 | 面板,邮件 | <span style="color:#15803d">**✅ 已实现**</span> |
| 5 | 系统负载过高 | 系统负载(5分钟) | > CPU 核数 | 5 分钟 | 面板,邮件 | <span style="color:#15803d">**✅ 已实现**</span> |
| 6 | Swap 使用率过高 | Swap 使用率 | > 80% | 5 分钟 | 面板,邮件 | <span style="color:#15803d">**✅ 已实现**</span> |
| 7 | 磁盘 IO 繁忙 | 磁盘 IO 使用率 | > 90% | 5 分钟 | 面板 | <span style="color:#15803d">**✅ 已实现**</span> |
| 8 | 网络接收错误 | 网卡接收错误 | > 0 | 5 分钟 | 面板 | <span style="color:#15803d">**✅ 已实现**</span> |
| 9 | TCP 连接数过高 | TCP 当前连接数 | > 1000 | 5 分钟 | 面板 | <span style="color:#15803d">**✅ 已实现**</span> |
| 10 | CPU 温度过高 | CPU 温度 | > 80°C | 5 分钟 | 面板,邮件 | <span style="color:#15803d">**✅ 已实现**</span> |
| 11 | 运行中进程数过多 | 运行中进程数 | > 500 | 5 分钟 | 面板 | <span style="color:#15803d">**✅ 已实现**</span> |
| 12 | 上下文切换过高 | 上下文切换频率 | > 100000 | 5 分钟 | 面板 | <span style="color:#15803d">**✅ 已实现**</span> |
| 13 | 僵尸进程堆积 | 僵尸进程数 | > 5 | 5 分钟 | 面板,邮件 | <span style="color:#15803d">**✅ 已实现**</span> |
| 14 | 系统刚刚重启 | 系统运行时长 | < 300 | **0 分钟** | 面板,邮件,企微 | <span style="color:#15803d">**✅ 已实现**</span> |
| 15 | 系统时钟偏移过大 | NTP 时间偏移 | > 5 | 5 分钟 | 面板,邮件 | <span style="color:#15803d">**✅ 已实现**</span> |
| 16 | 文件系统变为只读 | 只读文件系统数 | > 0 | 1 分钟 | 面板,邮件,企微 | <span style="color:#15803d">**✅ 已实现**</span> |
| 17 | 文件系统错误 | 文件系统错误数 | > 0 | 1 分钟 | 面板,邮件,企微,钉钉,飞书 | <span style="color:#15803d">**✅ 已实现**</span> |
| 18 | OOM Killer 触发 | OOM 事件数 | > 0 | 1 分钟 | 面板,邮件,企微 | <span style="color:#15803d">**✅ 已实现**</span> |
| 19 | 硬件或内核错误 | 硬件错误数 | > 0 | 1 分钟 | 面板,邮件 | <span style="color:#15803d">**✅ 已实现**</span> |
| 20 | Docker 服务不可用 | Docker 服务不可用 | > 0 | 5 分钟 | 面板,邮件,企微 | <span style="color:#15803d">**✅ 已实现**</span> |
| 21 | 容器异常退出 | 容器异常退出数 | > 0 | 1 分钟 | 面板 | <span style="color:#15803d">**✅ 已实现**</span> |
| 22 | 计划任务执行失败 | 计划任务失败数 | > 0 | 5 分钟 | 面板,邮件 | <span style="color:#15803d">**✅ 已实现**</span> |
| 23 | 备份任务失败 | 备份失败数 | > 0 | 5 分钟 | 面板,邮件,企微 | <span style="color:#15803d">**✅ 已实现**</span> |

### 1.6 平台能力探测（必须照搬的机制）

`alertrules_windows.go` 的 `unsupportedAlertMetrics()`：种子时**跳过**本平台采不到的指标，并且对老库里已存在的规则**停用 + 关掉挂着的 active 事件**。

Windows 上被排除的 8 条：磁盘 inode、CPU 温度、僵尸进程、只读文件系统、文件系统错误、OOM 事件、硬件错误、上下文切换频率。

> 我方是 **Linux + Windows 混合纳管**，这个机制不是可选优化，是必需品——否则 Windows 主机上 8 条规则永远「未知」或恒 0 误报。

### 1.7 API 与前端

| 接口 | 说明 |
| --- | --- |
| `GET /alert-rules` | 规则列表 |
| `POST /alert-rules` | 新建 |
| `PUT /alert-rules/:id` | 编辑 |
| `DELETE /alert-rules/:id` | 删除 |
| `GET /alert-events?limit=200` | 事件列表，返回 `{active: N, events: [...]}` |
| `GET /alert-events/active` | 仅未恢复 |
| `DELETE /alert-events/:id` | 删除 |

前端两个页面（截图 2/3）：规则表 7 列（规则名/指标/条件/持续时长/通知方式/状态开关/编辑删除）；事件表 7 列（时间/规则名称/指标/级别/告警内容/状态/AI 诊断+删除），顶部「全部(N) / 告警中(N)」两个 chip。

### 1.8 演示环境实测（`http://192.168.1.18:8888`，2026-12-14）

登录方式：`POST /api/v1/auth/login` → JWT，`Authorization: Bearer`。实测结论：

**① 23 条规则与源码种子 100% 一致**（`GET /api/v1/alert-rules` 返回 23 条，逐条核对无差异）。说明种子即全部，没有隐藏规则。

**② 事件消息格式实测**（`GET /api/v1/alert-events?limit=30`，`active=1`）：

```
2026-12-14T07:59:55 | recovery | critical | resolved | 已恢复：磁盘 IO 使用率 89.9%（阈值 90.0%）
2026-12-14T07:50:55 | recovery | warning  | resolved | 已恢复：系统负载(5分钟) 3.9%（阈值 4.0%）
2026-12-14T07:44:55 | alert    | critical | resolved | 磁盘 IO 使用率 196.2% > 阈值 90.0%
2026-12-14T07:44:55 | alert    | warning  | resolved | 系统负载(5分钟) 9.6% >= 阈值 4.0%
2026-12-14T07:42:55 | recovery | critical | resolved | 已恢复：系统运行时长 333 秒（阈值 300 秒）
2026-12-14T07:39:22 | alert    | critical | resolved | 系统运行时长 120 秒 < 阈值 300 秒
2026-12-13T22:38:56 | alert    | critical | active   | 磁盘 inode 使用率 100.0% > 阈值 90.0%
```

**③ 实测发现两个真实缺陷（证明不应照抄）**：

| 缺陷 | 证据 | 根因（源码） | 我方规避方式 |
| --- | --- | --- | --- |
| **磁盘 IO 使用率 > 100%** | `196.2% > 阈值 90.0%` | `procCount("ioutil")` 把 `/proc/diskstats` 全部设备的 `io_ticks`（字段 12）**直接求和**再除以 uptime。分区（如 `sda1`）与整盘（`sda`）被重复计入，多盘机器必然 >100% | 用 Telegraf `diskio.io_time` **按 device 分组**，取单设备 `rate` 后 `min(100, ·)`；绝不跨设备求和 |
| **负载被渲染成百分比** | `系统负载(5分钟) 3.9%（阈值 4.0%）`、`9.6% >= 阈值 4.0%` | `formatMetricValue()` 无 `负载` 分支，落到 `default: "%"`；`eventMetricUnit()` 也不含负载 | `MetricSpec.Unit` 显式声明（负载为「倍」），格式化走 spec 而非 `strings.Contains` 猜 |

> 另外 `系统负载(5分钟) 9.6%` 与阈值 `4.0` 比较——阈值来自 `relativeThreshold()` 的 `runtime.NumCPU()`（本机 4 核），逻辑正确，但单位显示错误会让人误判「9.6% 怎么会告警」。

**④ 通知能力实测**：`GET /api/v1/settings` 只返回 **4 个键**（`agent.instance_id`、`change_pkg_snapshot`、`mcp_server_allow_high_risk`、`mcp_server_token`），**没有 smtp / webhook 配置**。说明该演示环境所有 IM/邮件通知实际未生效，只有「面板」在写 `notifications` 表。

**⑤ 通知实现（源码 `internal/service/notify.go`，213 行）的实际形态**：

```go
const (
    NotifyChannelPanel    = "面板"     // 写 notifications 表（站内铃铛）
    NotifyChannelEmail    = "邮件"     // smtp.SendMail，settings 取 smtp_host/port/to/user/pass/from
    NotifyChannelWeCom    = "企业微信"  // settings["wecom_webhook"]
    NotifyChannelDingTalk = "钉钉"     // settings["dingtalk_webhook"]
    NotifyChannelFeishu   = "飞书"     // settings["feishu_webhook"]
)
```

| 观察 | 影响 |
| --- | --- |
| 渠道是**全局 settings 键**，不是按渠道建表 | 每种 IM 全平台只能配 **1 个** webhook，无法按业务/机房分流 |
| **无重试**、**无发送日志**、失败只 `log.Printf` | 通知失败静默丢失，排障无据 |
| **无签名校验**（钉钉加签 / 飞书签名均未实现） | 钉钉开启「加签」后直接发送失败 |
| 邮件纯文本、无 TLS 显式配置 | 依赖 `smtp.SendMail` 的自动 STARTTLS，465 端口隐式 TLS 不可用 |
| `channels == ""` 时**什么都不发**（连面板也不写） | 规则漏配通知方式 = 告警彻底静默 |

> 我方应做得比它好：`alert_channels` 表（多渠道可配、可启停）+ 重试 + `alert_notifications` 发送日志 + 钉钉/飞书签名 + 邮件 TLS 可配。但**最小可用版本可以先用全局 settings 键**（1–2 人日），后续再升级成表。

**⑥ 原生指标口径实测**（`GET /api/v1/system/monitor`，即 `metricValue()` 的数据底座）：

```
cpu_percent 4.17 / mem_percent 60.91 / load1 0.37 / load5 0.47 / load15 0.48
disk_percent 43.92 / process_count 487 / zombie_count 0 / port_count 52
tcp_port_count 36 / udp_port_count 16 / user_count 57 / login_user_count 5
```

- `process_count = 487`（**全部进程**，不是 running）→ 规则 11「运行中进程数过多」实际口径是 `processes.total`，与 Telegraf 的 `processes.total` 对齐即可，**不要用 `processes.running`**。
- `port_count` 是**监听端口数**，与规则 9 的「TCP 当前连接数」不是一回事 → 规则 9 必须用 `netstat.tcp_established`，不能用端口数。

**⑦ 监控图表只画 5 条曲线**（`GET /api/v1/dashboard/metrics`，20s 采样）：

```
{cpu, mem, load1, net_recv, net_sent}
```

说明 OpsMini 的**图表能力远弱于其告警规则**——23 条规则里 18 条在图表上根本没有对应曲线。我方图表基于 Influx，指标扩到 23 个后天然可以画全，这是我们的优势，不必对齐它的「只有 5 条」。

---

## 2. 我方现状（移植前基线）

### 2.1 已具备（`webserver/internal/resourcealert`，12 文件）

| 能力 | 实现 |
| --- | --- |
| 指标 | **4 个**：`cpu_usage`、`mem_usage`、`load_per_core`、`disk_usage`　→ <span style="color:#15803d">**✅ 已补齐**</span>（现为 **23 个**） |
| 规则层级 | **global / role / agent 三级继承**（`ResolveEffective`，单机 > 角色 > 全局） |
| 规则字段 | `WarningThreshold` + `CriticalThreshold` **双阈值**、`ForSeconds`、`BreachRatio`、`RemindIntervalSeconds` / `RemindIntervalCriticalSeconds` **分级重申**、`CooldownSeconds`、`ParamsJSON`（忽略 fs / 指定挂载点 / 归因 TopN） |
| 判定 | 查 Influx 窗口 → `Judge()` → 窗口内超标点占比 ≥ `BreachRatio` |
| 告警表 | `alerts`：`dedup_key` + `closed_at IS NULL` **部分唯一索引**（同一告警同时只允许一条活动）；`closed_at` / `close_reason`（acknowledged / recovered） |
| 事件表 | `alert_events`：**六态** `fired / upgraded / downgraded / repeated / recovered / acknowledged` |
| 归因 | 进程 TopN（`procstat` 或 `agents.processes_json` 兜底）+ 关联指标 `correlatedFor` |
| 前端 | 告警中心（活动/历史双 tab + 详情抽屉 + AI 分析 + 批量清理）、告警规则页（全局/角色双 tab） |
| 数据源 | **只有 Influx**（`metricQueries` map，4 条 Flux 取数规则）　→ <span style="color:#15803d">**✅ 已补齐**</span>（现为 Influx / Agent / 中心业务 **三源**，12 条 Flux 规则） |

### 2.2 规则模型对比

| 维度 | OpsMini | 我方 | 谁更强 |
| --- | --- | --- | --- |
| 指标键 | 中文名 + `strings.Contains` 匹配 | `metric_key` 枚举 | **我方** |
| 阈值 | 单个数字（`"> 90%"`） | 双阈值（warning / critical） | **我方** |
| 级别判定 | 由阈值猜：`threshold >= 90 → critical` | 显式双阈值 | **我方** |
| 持续时长 | 内存 `since` map（重启即丢） | `ForSeconds` + `BreachRatio` 双参数 | **我方** |
| 作用域 | 无（单机全局） | global / role / agent 三级 | **我方** |
| 通知 | 5 渠道 + 抑制窗口 | **只有面板** | **OpsMini**　→ <span style="color:#15803d">**✅ 已补齐**</span>（六渠道 + 抑制窗口） |
| 告警内容 | `message` 人读文本（"已恢复：磁盘 IO 使用率 89.9%（阈值 90.0%）"） | ❌ 无 `message` 列 | **OpsMini**　→ <span style="color:#15803d">**✅ 已补齐**</span>（`alerts.message`） |
| 规则名 | `rule_name` 冗余在事件行上 | ❌ 列表只显示 `dedup_key` | **OpsMini**　→ <span style="color:#15803d">**✅ 已补齐**</span>（`alerts.rule_name`） |
| 指标不可用 | `resolveUnavailable()` 主动关闭 | ❌ 无 | **OpsMini**　→ <span style="color:#15803d">**✅ 已补齐**</span>（`resolveUnavailable` + `resolveUnsupported`） |
| 平台能力探测 | `unsupportedAlertMetrics()` | ❌ 无 | **OpsMini**　→ <span style="color:#15803d">**✅ 已补齐**</span>（`MetricSpec.Platforms` + `SupportsOS`） |
| 指标覆盖 | 23 | 4 | **OpsMini**　→ <span style="color:#15803d">**✅ 已补齐**</span>（23 / 23） |
| 事件时间线 | alert + recovery 两条 | 六态完整时间线 | **我方** |
| 归因 | 无 | 进程 TopN + 关联 | **我方** |

> **结论**：8 项我方更强、6 项 OpsMini 更强。OpsMini 的 6 项优势全部是「**覆盖面和可用性**」，不是模型优越性。所以对齐 = 补覆盖面 + 补通知 + 补展示字段，**不动模型**。
>
> <span style="color:#15803d">**实施结果：上述 6 项 OpsMini 优势已全部补齐，同时 8 项我方优势一项未丢。**</span>

---

## 3. 23 条规则覆盖矩阵（核心交付）

| # | 规则 | 数据源 | 移植前盘点 | 落地方式 | 实现状态 |
| --- | --- | --- | --- | --- | --- |
| 1 | CPU 过高 | `cpu.usage_idle` (Influx) | ✅ **已有** | 现成 | <span style="color:#15803d">**✅ 已实现**</span> |
| 2 | 内存不足 | `mem.available_percent` (Influx) | ✅ **已有** | 现成 | <span style="color:#15803d">**✅ 已实现**</span> |
| 3 | 磁盘即将写满 | `disk.used_percent` (Influx) | ✅ **已有** | 现成 | <span style="color:#15803d">**✅ 已实现**</span> |
| 4 | 磁盘 inode 即将耗尽 | `disk.inode_used_percent` (Influx) | ✅ **零配置** | Telegraf `disk` 插件默认输出，加 1 条 `metricQueries` | <span style="color:#15803d">**✅ 已实现**</span> |
| 5 | 系统负载过高 | `system.load5` + `system.n_cpus` (Influx) | ✅ **零配置** | 我方现用 load1，建议改 load5 对齐 | <span style="color:#15803d">**✅ 已实现**</span> |
| 6 | Swap 使用率过高 | `swap.used_percent` (Influx) | ✅ **零配置** | `inputs.swap` 已在采 | <span style="color:#15803d">**✅ 已实现**</span> |
| 7 | 磁盘 IO 繁忙 | `diskio.io_time` / `weighted_io_time` rate (Influx) | ✅ **零配置** | `inputs.diskio` 已在采；用 `Aggregate="rate"` | <span style="color:#15803d">**✅ 已实现**</span> |
| 8 | 网络接收错误 | `net.err_in` rate (Influx) | ✅ **零配置** | `inputs.net` 已在采 | <span style="color:#15803d">**✅ 已实现**</span> |
| 9 | TCP 连接数过高 | `netstat.tcp_established` (Influx) | ✅ **零配置** | `inputs.netstat` 已在采 | <span style="color:#15803d">**✅ 已实现**</span> |
| 10 | CPU 温度过高 | `agents.hardware_temperature_c` (**PG**) | ✅ **已采集** | proto `Heartbeat` 字段 29 已上报并落库，只需读 PG | <span style="color:#15803d">**✅ 已实现**</span> |
| 11 | 运行中进程数过多 | `processes.total` (Influx) 或 `agents.process_count` (PG) | ✅ **零配置** | 两处都有 | <span style="color:#15803d">**✅ 已实现**</span> |
| 12 | 上下文切换过高 | `kernel.context_switches` rate (Influx) | ✅ **零配置** | `inputs.kernel` 已在采 | <span style="color:#15803d">**✅ 已实现**</span> |
| 13 | 僵尸进程堆积 | `processes.zombie` (Influx) | ✅ **零配置** | `inputs.processes` 已在采 | <span style="color:#15803d">**✅ 已实现**</span> |
| 14 | 系统刚刚重启 | `system.uptime` (Influx) 或 `agents.system_uptime_seconds` (PG) | ✅ **零配置** | 注意是 `<` 比较，且 `ForSeconds=0` | <span style="color:#15803d">**✅ 已实现**</span> |
| 15 | 系统时钟偏移过大 | 无 | ⚠️ **需新增** | Agent 采集（`timedatectl` / `chronyc`），Windows 用 `w32tm` | <span style="color:#15803d">**✅ 已实现**</span> |
| 16 | 文件系统变为只读 | 无 | ⚠️ **需新增** | Agent 解析 `/proc/mounts`（事件型） | <span style="color:#15803d">**✅ 已实现**</span> |
| 17 | 文件系统错误 | 无 | ⚠️ **需新增** | Agent 扫 dmesg（事件型） | <span style="color:#15803d">**✅ 已实现**</span> |
| 18 | OOM Killer 触发 | 无 | ⚠️ **需新增** | Agent 扫 dmesg（事件型） | <span style="color:#15803d">**✅ 已实现**</span> |
| 19 | 硬件或内核错误 | 无 | ⚠️ **需新增** | Agent 扫 dmesg（事件型） | <span style="color:#15803d">**✅ 已实现**</span> |
| 20 | Docker 服务不可用 | `docker_container_states` 间接推断 | ⚠️ **部分** | 需补「守护进程存活」判定 | <span style="color:#15803d">**✅ 已实现**</span> |
| 21 | 容器异常退出 | `docker_container_states.state`（**无 exit_code**） | ⚠️ **部分** | 需补 `exit_code` 列 | <span style="color:#15803d">**✅ 已实现**</span> |
| 22 | 计划任务执行失败 | **中心侧** `job` 表失败记录 | ⚠️ **需新增** | 不需 Agent，查我方自己的 job 模块 | <span style="color:#15803d">**✅ 已实现**</span> |
| 23 | 备份任务失败 | **中心侧** 备份记录 | ⚠️ **需新增** | 不需 Agent，查 `pgdump` / 备份记录 | <span style="color:#15803d">**✅ 已实现**</span> |

**统计（移植前）**：✅ 14 条（4 已有 + 10 零配置）｜⚠️ 9 条需新增采集能力

**统计（当前）**：<span style="color:#15803d">**23 / 23 条全部已实现**</span>——其中 17 条走 Telegraf→Influx、6 条走 Agent 心跳→PG（温度 / uptime / 只读挂载 / FS 错误 / OOM / 硬件错误）、2 条走中心业务表（计划任务 / 备份）。**0 条使用 `inputs.exec`**，部署模板的 exec 禁令未被触碰。

> 关键判断：**14/23 是纯配置工作**。Telegraf 早就在采这些指标，我们只是没写进规则表。这批做完，覆盖率从 4/23 直接到 14/23，且**零架构改动**。

---

## 4. 对齐方案

### 4.1 三条原则

| # | 原则 | 说明 |
| --- | --- | --- |
| P1 | **模型不退化** | 保留双阈值 / 占比判据 / 三级作用域 / 分级重申。不引入 OpsMini 的「自由文本条件 + 正则解析」 |
| P2 | **呈现对齐** | 前端按截图 2/3 的列结构重排：规则表 `规则名 / 指标 / 条件 / 持续时长 / 通知方式 / 状态 / 操作`；事件表 `时间 / 规则名称 / 指标 / 级别 / 告警内容 / 状态 / 操作`。「条件」列由双阈值渲染成 `> 90%`，「持续时长」由 `ForSeconds` 渲染成 `5 分钟`——**展示层对齐，存储层不变** |
| P3 | **数据源抽象** | `resourcealert` 目前硬绑 Influx。必须先抽象出「指标取值器」，才能容纳 PG 快照（温度/uptime）与中心业务表（job/备份） |

### 4.2 指标扩展（14 条可立即做）　<span style="color:#15803d">**✅ 已实现**</span>　<span style="color:#15803d">（实际落地 23 条）</span>

改三个地方，都是加法：

```go
// ① rule.go：metricSpecs 从 4 条扩到 23 条，新增 Source 字段
type MetricSpec struct {
    Key      string  `json:"key"`
    Name     string  `json:"name"`
    Unit     string  `json:"unit"`       // % / 倍 / °C / 个 / 次/秒 / 秒
    PerMount bool    `json:"perMount"`
    Source   string  `json:"source"`     // influx / agent_snapshot / business
    Explain  string  `json:"explain"`
    Platforms []string `json:"platforms"` // ["linux","windows"]，供能力探测
}

// ② query.go：metricQueries 加 9 条（Influx 类）
MetricDiskInode:  {measurement: "disk",   field: "inode_used_percent", keepTags: []string{"path","fstype"}, groupTag: "path"},
MetricSwapUsage:  {measurement: "swap",   field: "used_percent"},
MetricDiskIOUtil: {measurement: "diskio", field: "io_time"},        // 评估层按 rate 换算
MetricNetErrIn:   {measurement: "net",    field: "err_in"},
MetricTCPConn:    {measurement: "netstat", field: "tcp_established"},
MetricProcTotal:  {measurement: "processes", field: "total"},
MetricCtxtRate:   {measurement: "kernel", field: "context_switches"}, // 评估层按 rate 换算
MetricZombie:     {measurement: "processes", field: "zombie"},
MetricUptime:     {measurement: "system", field: "uptime"},
MetricLoadPerCore: {measurement: "system", field: "load5"},          // 由 load1 改 load5

// ③ evaluate.go：ConvertValue 加换算分支
//    100-idle（已有）/ 100-available（已有）/ load÷cores（已有）/ rate 类原样 / 其余原样
```

**阈值对齐建议**（照 OpsMini，但保留我方双阈值）：

| 指标 | OpsMini 单阈值 | 我方建议 warning / critical |
| --- | --- | --- |
| 磁盘 inode 使用率 | > 90% | 85 / 92 |
| Swap 使用率 | > 80% | 70 / 85 |
| 磁盘 IO 使用率 | > 90% | 85 / 95 |
| 网卡接收错误 | > 0 | 1 / 10 |
| TCP 当前连接数 | > 1000 | 1000 / 5000 |
| CPU 温度 | > 80°C | 80 / 90 |
| 运行中进程数 | > 500 | 500 / 1000 |
| 上下文切换频率 | > 100000 | 100000 / 300000 |
| 僵尸进程数 | > 5 | 5 / 20 |
| 系统负载(5分钟) | > 1.0×核数 | 1.0× / 2.0×（我方现值 1.2/2.0，建议警告降到 1.0 对齐） |
| 系统运行时长 | < 300s | `< 300`，`ForSeconds=0`，`BreachRatio=1.0` |

### 4.3 事件型指标采集（9 条，Agent 侧 + 中心侧）　<span style="color:#15803d">**✅ 已实现**</span>

#### 4.3.1 硬约束裁决（已落地，2026-12-14）

**原冲突**：两条规范从不同角度封死了这条路——

| 规范 | 原文 | 封死的是 |
| --- | --- | --- |
| `setup/linux/templates/telegraf-linux.conf.tmpl` 头部 | 「3. 不启用 exec 等任意脚本插件」 | `inputs.exec` 方案 |
| `AGENT.md §2` 采集器行 | 「官方插件，禁止自研采集器」 | Agent 内置采集器方案 |

**裁决结论：只放宽 AGENT.md 一侧，模板禁令保持不动。** 理由：

1. **模板那条根本不用改**——本方案不使用 `exec`，禁令与方案不冲突。改它反而放松了安全基线。
2. **AGENT.md 那条确实过宽**——它把「指标采集器」和「主机运维事实采集」混为一谈。前者必须统一到 Telegraf（否则同一指标两套口径），后者 Telegraf 天生做不了（离散事件计数、一次扫描得出的派生值），而我们**已有先例**：`systeminfo`（主机快照）、`perception`（变更感知）、`heartbeat` 里的 `processes` / `temperatures`。这些都在跑，规范却没给它们名分。
3. **放宽必须有边界**，否则下一次就会有人「因为想要 1s 精度，让 Agent 自己采 CPU」。所以本次不是删掉禁令，而是**把它精确化为一条可执行的判据**。

**已改的三处**（`AGENT.md`）：

| 位置 | 改动 |
| --- | --- |
| §1.1 新增 **R11** | 「**指标**的唯一采集入口是 Telegraf（只用官方插件）；Agent 允许内置**运维事实**采集器，但其产出**不得写入 InfluxDB 的指标 measurement**，只能落 PG 元数据表。边界见 §2.1」 |
| §2 采集器行 | 「官方插件，禁止自研采集器」→「**指标**的唯一采集器，只用官方插件，禁止自研**指标**采集器；Agent 可内置**运维事实**采集器，边界见 §2.1」 |
| 新增 **§2.1 指标 vs 运维事实：采集边界** | 6 行判据对照表 + **3 条准入门槛** + **4 条禁止反例**；§17 陷阱清单补 3 条 |
| §17 常见陷阱 | 补「因为 Telegraf 采不到就让 Agent 自己采指标」「用 `inputs.exec` 让 Agent 吐行协议」「采不到填 0 了事」 |

**§2.1 的三条准入门槛（新增采集器必须全满足）**：

1. **不可替代 Telegraf** —— Telegraf 有官方插件能采的，一律用插件。判据是「该数据在 Telegraf 插件清单里有没有现成 input」。
2. **不写 InfluxDB** —— 产出只落 PG 元数据表。否则同一指标两套口径，曲线与告警会互相打脸。
3. **采不到要报「未知」，不许报 0** —— 把「采不到」当「值为 0」会制造静默漏报，比没有规则更糟。

**判据速查表**：

| 判据 | 指标 | 运维事实 |
| --- | --- | --- |
| 本质 | 连续时序，要看趋势曲线 | 离散事件 / 状态快照，只关心「当前多少、最近几次」 |
| 采集者 | **只能 Telegraf**（官方插件） | Agent 内置采集器 |
| 落库 | **InfluxDB** measurement | **PostgreSQL** 元数据表 |
| 上报路径 | Telegraf → `:9510` → mTLS gRPC → Collector → Outbox → InfluxDB | Agent 心跳 / 专用消息 → Collector → PG |
| 已有先例 | `cpu`/`mem`/`disk`/`net`/`processes`/`kernel`/`swap`/`system`/`netstat`/`diskio` | `systeminfo`、`perception`、`heartbeat.processes`、`heartbeat.temperatures` |

**用这套判据回检本次 23 条规则**：

| 分类 | 条数 | 归属 | 合规性 |
| --- | --- | --- | --- |
| Telegraf 已采或可加官方插件 | 17 | 指标 → InfluxDB | ✅ 天然合规 |
| 离散事件计数（OOM / fs_error / hw_error / readonly_fs） | 4 | 运维事实 → PG | ✅ 走 §2.1 准入 |
| 主机状态派生值（NTP 偏移） | 1 | 运维事实 → PG | ✅ 走 §2.1 准入 |
| 中心侧业务事实（计划任务失败 / 备份失败） | 2 | 运维事实 → PG（**不经 Agent**） | ✅ 连 Agent 都不用 |
| ~~`inputs.exec` 方案~~ | 0 | — | ✅ 已排除 |

> 结论：**这套放宽是收敛的，不是开口子**。23 条规则里 17 条仍严格走 Telegraf，只有 5 条走 Agent，且都有明确的「Telegraf 做不到」理由。

#### 4.3.2 具体实现

| 类别 | 指标 | Agent 侧实现 | 上报路径 |
| --- | --- | --- | --- |
| 内核事件 | OOM 事件数、文件系统错误数、硬件错误数 | 扫 `dmesg`，按内核时间戳（`[秒.微秒]` = uptime 相对量）统计「最近 1h 内匹配行数」，**无状态**，重启不受影响 | 心跳 → `agents.event_metrics_json` |
| 挂载状态 | 只读文件系统数 | 解析 `/proc/mounts`，只数 `realFilesystems` 白名单内的 `ro` 挂载，排除 `/dev/loop*`、`/snap*`、`/run/credentials*` | 同上 |
| 时钟 | NTP 时间偏移 | Linux：`timedatectl timesync-status --property=Offset --value`，退化到 `chronyc tracking`；Windows：`w32tm /stripchart` | 同上 |
| 容器 | Docker 服务不可用、容器异常退出数 | 扩 `docker_container_states` 加 `exit_code` 列；守护进程存活按「docker.sock 可达」判定 | 心跳已有容器上报，扩字段即可 |
| 业务 | 计划任务失败数 | **不需 Agent**：查中心 `job` 模块最近失败记录数 | `resourcealert` 直接查 PG |
| 业务 | 备份失败数 | **不需 Agent**：查中心备份/pgdump 记录 | 同上 |

**上报协议**：`Heartbeat` 加 1 个字段

```proto
message Heartbeat {
  // ... 现有 1-31
  // event_metrics_json 主机侧事件计数（滚动 1h 窗口），形如
  // {"oom_count":0,"fs_error_count":0,"hw_error_count":0,
  //  "readonly_fs_count":0,"ntp_offset_seconds":0.012}
  // 采集不到时键缺席（而不是填 0）——缺席与「0 次」必须可区分。
  string event_metrics_json = 32;
}
```

- **向后兼容**：新字段编号 32，旧客户端不填 → 空字符串 → 服务端视为「全部未知」→ 对应规则走 `resolveUnavailable`，不会误报。
- **不违反 R5**：事件计数是 60s 缓存的小 JSON（< 512 字节），不是指标流；指标卡住不影响心跳。
- **不违反 R1**：这些不是 Influx 指标，是主机侧运维事实；且仍经 Agent → Collector 上报。

**窗口语义**：Agent 每次报「最近 1h 内发生次数」，与 OpsMini 的 `dmesgCount(hour)` 一致。告警侧 `ForSeconds=60`、`BreachRatio=1.0` → 「最近一个采样点 > 0 就触发」；恢复靠窗口滑过最后一次事件自然回落 0，**与 OpsMini 行为完全一致**。

### 4.4 取值器抽象（核心改造）　<span style="color:#15803d">**✅ 已实现**</span>

现状：`evaluateOnce()` 只会 `queryWindow()` 查 Influx。需要按 `MetricSpec.Source` 分派：

```go
// webserver/internal/resourcealert/source.go（新增）
type ValueSource interface {
    // Name 数据源标识。
    Name() string
    // Fetch 返回某指标在各主机（磁盘为各挂载点）窗口内的采样序列。
    Fetch(ctx context.Context, spec MetricSpec, agentIDs []string, window time.Duration, step time.Duration) ([]MetricWindow, error)
}

// influxSource  现有 queryWindow 逻辑，包成 ValueSource
// agentSource   读 agents 表快照列（hardware_temperature_c / system_uptime_seconds / event_metrics_json）
// businessSource 读中心业务表（job 失败数 / 备份失败数）
```

**注意 `agentSource` 的特殊性**：它只有**当前值**，没有时间序列。因此：

- 合成序列：取最近 `window/step` 次心跳里的历史值？—— `agents` 表只存最新一行，没有历史。
- **方案**：`agentSource` 返回单点序列（`Points` 长度 1），`Judge()` 对单点序列的 `BreachRatio` 判定退化为「该点是否越线」。**这要求 `Judge()` 支持 `len(Points)==1` 且不被 `MinWindowSamples` 之类的下限拦住**——需要专门核对现有实现。
- 若要保留判定期语义，可新增 `agent_metric_history` 表（`agent_id, metric_key, value, at`）由 collector 在写心跳时追加。**建议 P2 先做单点，P4 视需要再补历史表**。

### 4.5 表结构变更　<span style="color:#15803d">**✅ 已实现**</span>

```sql
-- ① alerts 补两个展示列（对齐截图 1 的「规则名称」「告警内容」）
alter table alerts add column if not exists rule_name text not null default '';
alter table alerts add column if not exists message   text not null default '';

-- ② alerts 补通知留痕（对齐 OpsMini 的 NotifiedAt 抑制语义）
alter table alerts add column if not exists notified_at timestamptz;

-- ③ agents 补事件计数快照
alter table agents add column if not exists event_metrics_json jsonb;

-- ④ docker_container_states 补退出码（「容器异常退出」判定必需）
alter table docker_container_states add column if not exists exit_code integer not null default 0;

-- ⑤ 新增：通知渠道
create table if not exists alert_channels (
    id          bigserial primary key,
    name        text not null,
    type        text not null,          -- email / wecom / dingtalk / feishu / webhook
    config_json jsonb not null default '{}',
    enabled     boolean not null default true,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now()
);

-- ⑥ 规则绑渠道（多对多；也可简化为 alert_rules.notify 逗号串，与 OpsMini 一致）
create table if not exists alert_rule_channels (
    rule_id    bigint not null,
    channel_id bigint not null,
    primary key (rule_id, channel_id)
);

-- ⑦ 新增：通知发送日志（重试与排障必需）
create table if not exists alert_notifications (
    id         bigserial primary key,
    alert_id   bigint not null,
    channel_id bigint not null,
    status     text not null,           -- pending / sent / failed
    attempts   int  not null default 0,
    last_error text not null default '',
    sent_at    timestamptz,
    created_at timestamptz not null default now()
);
```

### 4.6 通知渠道（最大真实缺口）　<span style="color:#15803d">**✅ 已实现**</span>　<span style="color:#15803d">（六种渠道全做，含加签）</span>

**核验结果**：`webserver/configs/webserver.yaml` 无 smtp/mail/webhook 配置；`webserver/internal` 全库 grep `企业微信|钉钉|飞书|webhook` **0 命中**。我方告警的「通知」目前只有 `eventhub` 的 WS 推送（= 面板）。

OpsMini 的 `Notifier.Send(NotifyMessage{Channels, Level, PanelTitle, PanelBody, MailSubject, MailBody, WebhookText})` 按渠道串分派，我方需要等价实现：

```
webserver/internal/notify/            【新增】
├── notifier.go       Send(ctx, NotifyMessage) → 按渠道分派 + 失败重试 + 落 alert_notifications
├── email.go          SMTP（net/smtp 或 gomail），支持 TLS / STARTTLS
├── wecom.go          企业微信群机器人 webhook（markdown 消息）
├── dingtalk.go       钉钉群机器人 webhook（加签校验）
├── feishu.go         飞书群机器人 webhook（签名校验）
└── webhook.go        通用 POST JSON
```

**关键设计点**：
1. **凭据加密存储**：`alert_channels.config_json` 里的 token / 密码不能明文。复用 `webserver/internal/ai` 已有的请求头加密方案。
2. **抑制窗口**：`fire()` 后写 `alerts.notified_at`；`LastNotified(ruleID, now-window)` 命中则不推送但**仍写事件**（照搬 OpsMini 机制 2）。
3. **重试**：`alert_notifications` 记录每次尝试，指数退避最多 3 次；失败不阻塞评估循环（异步 worker）。
4. **面板通知**：`eventhub` 推送保留，作为 `type=panel` 的隐式渠道，不需用户配置。

### 4.7 告警事件字段与前端对齐　<span style="color:#15803d">**✅ 已实现**</span>

| 截图 1 列 | 我方现状 | 改动 |
| --- | --- | --- |
| 时间 | ✅ `firstFiredAt` / `updatedAt` | 保留 |
| 规则名称 | ❌ 显示 `dedupKey` | 加 `alerts.rule_name`，评估时从 `EffectiveRule.Name` 冗余写入 |
| 指标 | ✅ `metricKey` → `metricLabel()` | 指标扩到 23 个后 label 表同步扩 |
| 级别 | ✅ `level`（warning / critical） | 保留 |
| 告警内容 | ❌ **无此字段** | 加 `alerts.message`，生成格式：`磁盘 IO 使用率 89.9%（阈值 90.0%）`；恢复时 `已恢复：磁盘 IO 使用率 89.9%（阈值 90.0%）` |
| 状态 | 🟡 活动/历史 tab，无行内状态列 | 加行内状态 chip：`告警中` / `已恢复` / `已关闭（指标不可用）` |
| 操作 | ✅ 详情 + AI 分析 | 补「删除」（已有批量清理，需单行入口） |
| 顶部 chip | 🟡 活动/历史 tab | 对齐为 `全部(N) / 告警中(N)` chip，同时保留 tab |

规则页（截图 2/3）新增两列：

| 列 | 来源 |
| --- | --- |
| 条件 | 由 `WarningThreshold` / `CriticalThreshold` 渲染：`> 90%`（单阈值展示时取 critical，或展示 `85% / 95%`） |
| 持续时长 | 由 `ForSeconds` 渲染：`300 → 5 分钟`、`0 → 0 分钟`、`1800 → 30 分钟` |
| 通知方式 | 新增，多选渠道（渠道为空时显示「仅面板」） |

### 4.8 平台能力探测（照搬 `unsupportedAlertMetrics`）　<span style="color:#15803d">**✅ 已实现**</span>

```go
// webserver/internal/resourcealert/platform.go（新增）
// 按 MetricSpec.Platforms 与 Agent 的 OS 判定；不匹配时：
//   1) 种子阶段跳过该规则；
//   2) 老库里已存在的规则：停用 + 关闭 active 事件 + 写「已关闭：本平台无法采集「X」」
```

Windows 需排除的（照 OpsMini + 我方实际）：磁盘 inode、僵尸进程、上下文切换频率、只读文件系统数、文件系统错误数、OOM 事件数、硬件错误数、磁盘 IO 使用率（`diskio` 在 Windows 走 `win_perf_counters`，需确认）、NTP 偏移（改用 `w32tm`，可支持）。

---

## 5. 红线核对

| 红线 | 是否触碰 | 说明 |
| --- | --- | --- |
| R1 指标不经 Telegraf 直写 Influx | ✅ 遵守 | 14 条走 Telegraf → Influx；9 条走 Agent 心跳 → PG。**都不写 Influx** |
| R2 mTLS | ❌ 不触碰 | 复用既有通道 |
| R3 Telegraf 输出恒为本机 | ✅ 遵守 | **不改 Telegraf 配置**（正因如此才排除 `inputs.exec`） |
| R4 9510/9511 仅回环 | ❌ 不触碰 | |
| R5 心跳与指标分离 | ⚠️ 需评估 | `event_metrics_json` 是 60s 缓存的小 JSON（< 512B），不构成指标流；但需确认心跳序列化失败不影响指标路径 |
| R6 断网积压 | ❌ 不触碰 | 心跳不入 spool |
| R7 proto 唯一源 | ⚠️ **需变更** | `Heartbeat` 加字段 32（向后兼容）。需走 R7 流程：只改 `collector.proto` → 重新生成两端 pb |
| R8 PG 元数据 / Influx 时序 | ✅ 遵守 | 事件计数是「当前滚动值」不是时序，进 PG 合理；若将来要画趋势曲线，应改走 Influx（需再议） |
| R9 无 CGO | ✅ 遵守 | 通知渠道全用标准库 + `net/http`；SMTP 用 `net/smtp` 或纯 Go 库 |
| R10 不用 Docker | ❌ 不触碰 | |
| **R11（本次新增）** 指标只走 Telegraf / 运维事实可走 Agent 且不写 InfluxDB | ✅ 遵守 | 本次正是为这条红线立法：17 条走 Telegraf，5 条走 Agent（落 PG），**0 条写 InfluxDB** |

**规范冲突已裁决（2026-12-14，已落地代码库）**：

- ✅ **改的是 `AGENT.md`**：新增 **R11**、新增 **§2.1 采集边界判据**（6 行判据表 + 3 条准入门槛 + 4 条禁止反例），修订 §2 采集器行、§17 陷阱清单补 3 条
- ✅ **不改的是 Telegraf 模板**：`exec` 禁令保持不动——本方案不使用 `exec`，禁令与方案不冲突，改它反而放松安全基线
- ✅ **放宽是收敛的**：23 条规则里 17 条仍严格走 Telegraf，仅 5 条走 Agent，每条都有「Telegraf 做不到」的具体理由（离散事件计数 / 一次扫描的派生值）

详见 §4.3.1。

---

## 6. 分期与工作量

| 期 | 内容 | 交付 | 估时 | 状态 |
| --- | --- | --- | --- | --- |
| **P1** 覆盖面（纯配置） | `metricSpecs` 4 → 14；`metricQueries` 加 9 条；`ConvertValue` 换算分支；`MetricSpec` 加 `Source`/`Platforms`；指标 label 表扩 | 规则页出现 14 个指标，可配阈值，能正常告警 | 3–4 人日 | <span style="color:#15803d">**✅ 已实现**</span><br><span style="color:#15803d">实际做到 23 个指标</span> |
| **P2** 取值器抽象 | `ValueSource` 接口 + `influxSource` / `agentSource` / `businessSource`；`agents.event_metrics_json`；温度/uptime 走 `agentSource`；job/备份走 `businessSource` | 4 条 PG 源指标可用（温度、uptime、计划任务、备份） | 3–4 人日 | <span style="color:#15803d">**✅ 已实现**</span> |
| **P3** 事件型采集 | Agent `internal/eventcount`（dmesg 计数 / mounts 只读 / ntp 偏移）；proto `Heartbeat` 加字段 32；`docker_container_states.exit_code`；`unsupportedAlertMetrics` 平台探测 + `resolveUnavailable` | 9 条全部可用，Windows 上自动排除不适用项 | 4–6 人日 | <span style="color:#15803d">**✅ 已实现**</span><br><span style="color:#15803d">`exit_code` 列改为不加（见 §9.3）</span> |
| **P4** 通知渠道 | `internal/notify`（email / wecom / dingtalk / feishu / webhook）+ `alert_channels` / `alert_rule_channels` / `alert_notifications` + 抑制窗口 + 前端渠道配置页 | 告警能发邮件与 IM | 4–6 人日 | <span style="color:#15803d">**✅ 已实现**</span><br><span style="color:#15803d">钉钉/飞书加签也做了</span> |
| **P5** 展示对齐 | `alerts.rule_name` / `message` / `notified_at`；前端规则表加「条件/持续时长/通知方式」；事件表加「规则名称/告警内容/状态」+ 顶部 chip | 界面与截图 1/2/3 一致 | 3–4 人日 | <span style="color:#15803d">**✅ 已实现**</span><br><span style="color:#15803d">规则编辑器改为分类折叠分组</span> |
| | | **合计** | **17–24 人日** | <span style="color:#15803d">**✅ 已完成**</span> |

> P1 单独做完就有明显价值（覆盖率 4→14），建议先做 P1 让你看效果再决定后续节奏。

---

## 7. 风险与取舍
| # | 风险 | 应对 |
| --- | --- | --- |
| R-1 | `agentSource` 只有当前值，无时间序列，`ForSeconds`/`BreachRatio` 语义退化 | P2 先做单点判定（等价「瞬时值」）；需要判定期时再补 `agent_metric_history` 表。**必须在代码注释里写清这个退化**，否则后人以为判定期生效了 |
| R-2 | `Judge()` 对单点序列的边界行为未核验 | P2 第一步先写测试固化「单点序列 + BreachRatio」的期望行为，再改 |
| R-3 | dmesg 读取需要权限（部分发行版 `kernel.dmesg_restrict=1`） | 采不到时**返回「未知」而非 0**（照搬 OpsMini）；文档写明需要 `CAP_SYSLOG` 或 `dmesg_restrict=0` |
| R-4 | NTP 偏移 Windows 用 `w32tm`，输出格式与 Linux 差异大 | 单独实现 `eventcount_windows.go`；解析失败返回未知 |
| R-5 | 23 个指标让规则页变长、配置负担重 | 规则页加「分类」分组（系统 / 磁盘 / 网络 / 容器 / 事件）；默认只启用 8 条高频规则 |
| R-6 | 通知渠道凭据泄露 | `config_json` 加密存储 + 前端回显脱敏（只显示后 4 位）+ 审计留痕 |
| R-7 | 通知风暴（一次故障触发 23 条规则） | 抑制窗口 + 全局速率限制（每渠道每分钟最多 N 条）+ 同主机同类合并 |
| R-8 | Windows 上 8 条规则恒 0 误报 | `unsupportedAlertMetrics` 是**必需项**，不是优化项 |
| R-9 | **照抄 OpsMini 的 `ioutil` 算法会得到 >100% 的荒谬值** | 实测 `磁盘 IO 使用率 196.2%`。根因是 `/proc/diskstats` 全部设备 `io_ticks` 直接求和，分区与整盘重复计入。我方按 device 分组取 max 后 `min(100,·)` |
| R-10 | **照抄 `formatMetricValue` 会把负载渲染成百分比** | 实测 `系统负载(5分钟) 3.9%（阈值 4.0%）`。根因是 `default: "%"` 兜底。我方用 `MetricSpec.Unit` 显式声明单位，格式化走 spec |

**刻意不做**：
- 不引入 OpsMini 的自由文本条件（`"> 90%"`）+ 正则解析 —— 那是它的技术债，不是特性（`parseCondition` 解析不出 `"> CPU 核数"` 导致该规则永久跳过，源码注释自己记了这笔账）
- 不做「阈值由 90 猜级别」—— 我方双阈值更明确
- 不做 OpsMini 的 `metricValue` 中文名 `Contains` 匹配 —— 我方用枚举键（源码注释记录两次踩坑：「磁盘 inode」含「磁盘」、「CPU 温度」含「CPU」）
- 不做 OpsMini 的跨设备 IO 求和 —— 会 >100%（实测 196.2%）
- 不做 OpsMini 的「只有 5 条图表曲线」—— 我方 Influx 天然可画全 23 个指标

---

## 8. 待确认决策点

| # | 决策 | 选项 | 建议 | 落地状态 |
| --- | --- | --- | --- | --- |
| D1 | 规则模型 | A. 保留我方结构化双阈值<br>B. 改成 OpsMini 自由文本 | **A**。B 会让 `parseCondition` 那类 bug 复现 | <span style="color:#15803d">**✅ 已实现**</span>（结构化双阈值 + `Operator` 列） |
| D2 | 事件型指标上报 | A. `Heartbeat` 加字段 32（proto 变更）<br>B. 走 `PerceptionSignal` `kind=metric`（零 proto 变更） | **A**。与 `processes`/`temperatures` 同构，语义清晰；B 会让 collector 分流逻辑变复杂 | <span style="color:#15803d">**✅ 已实现**</span>（`event_metrics_json = 32`） |
| D3 | 系统负载口径 | A. 改 load5 对齐 OpsMini<br>B. 保留 load1 | **A**。load5 更抗抖动，且与 OpsMini 截图一致 | <span style="color:#15803d">**✅ 已实现**</span>（`metricQueries` 已取 `load5`） |
| D4 | 通知渠道范围 | A. 全做（邮件 + 企微 + 钉钉 + 飞书 + webhook）<br>B. 先做邮件 + 企微 | **B** 起步，P4 后半段再补钉钉/飞书。IM 签名校验各不相同，是纯工作量 | <span style="color:#15803d">**✅ 已实现**</span><br><span style="color:#15803d">按用户裁决取 **A**：六种全做</span> |
| ~~D5~~ | ~~AGENT.md 豁免~~ | — | ✅ **已裁决并落地**：新增 R11 + §2.1，只放宽 AGENT.md 一侧，Telegraf 模板禁令不动。详见 §4.3.1 | <span style="color:#15803d">**✅ 已实现**</span>（R11 + §2.1 已写入） |
| D6 | 交付节奏 | A. 先做 P1（3–4 人日）看效果<br>B. P1–P5 一次做完 | **A** | <span style="color:#15803d">**✅ 已实现**</span><br><span style="color:#15803d">按用户裁决取 **B**：一次做完</span> |
| **D7（新增）** | 通知配置形态 | A. 全局 settings 键（照 OpsMini，1–2 人日）<br>B. `alert_channels` 表 + 多 webhook + 重试 + 发送日志（4–6 人日） | **B**。OpsMini 实测只有全局单 webhook、无重试、无发送日志、无签名——这四项在真实运维里都会咬人。若赶工期可 A 先上，但 A 到 B 是重构而非增量 | <span style="color:#15803d">**✅ 已实现**</span>（三表 + 发送日志 + 加签） |
| **D8（新增）** | 磁盘 IO 使用率口径 | A. 照 OpsMini 跨设备求和（会 >100%）<br>B. 按 device 取 max 后 min(100,·) | **B**。A 是实测到的真实缺陷（196.2%），照抄必复现 | <span style="color:#15803d">**✅ 已实现**</span>（按 `name` 分组，`derivative` 后 ÷10） |

---

## 9. 实施结果（P1–P5 已全部落地）

> 落地范围：三端代码（webserver / server / client）+ 前端 + 数据库迁移 + 菜单路由种子。
> 静态验证全部通过：`gofmt -l`（改动文件为空）、`go vet ./...`、`go build ./...`（三端）、
> `go test ./...`、`pnpm type-check`、`eslint`（改动文件 0 error 0 warning）。
> 服务启停按纪律交由人工执行。

### 9.1 文件清单（新增 / 重写）

| 模块 | 文件 | 说明 |
| --- | --- | --- |
| 指标与规则 | `webserver/internal/resourcealert/rule.go` | 23 个指标常量、`Source`/`Operator`/`Category`/`MaxValue`/`Platforms`/`Defaults`、`NormalizeOperator`/`ValidOperator`、`DecorateRules`、`FormatThreshold`/`FormatDuration`/`FormatValue` |
| 取数 | `webserver/internal/resourcealert/query.go` | `metricQueries` 扩到 12 条（load5 / inode / swap / diskio / net_err / tcp / proc / ctxt / zombie），`derivative` 支持累计计数器转速率 |
| 取值器 | `webserver/internal/resourcealert/source.go` | `ValueSource` 接口 + `influxSource`/`agentSource`/`businessSource`，虚拟主机 `center` |
| 判定 | `webserver/internal/resourcealert/evaluate.go` | `Breach(value, threshold, operator)` 支持 `<`/`<=`；`ConvertValue` 加 `disk_io_util`（`raw/10` 封顶 100） |
| 引擎 | `webserver/internal/resourcealert/service.go` | 六机制全部落地：持续时长、双重去重、恢复事件、指标不可用消解、通知抑制窗口、保留清理；`notify()` 按 fired/upgraded/recovered 分标题 |
| 通知接口 | `webserver/internal/resourcealert/notify.go` | `Notifier` 接口 + `NotifyMessage`/`NotifyResult`（`Delivered` 不含面板渠道） |
| 通知渠道 | `webserver/internal/notify/store.go` | `alert_channels` / `alert_rule_channels` / `alert_notifications` 三表 + 内置面板渠道 |
| 通知发送 | `webserver/internal/notify/notifier.go` | 邮件（465 隐式 TLS / 其余 STARTTLS）、企微/钉钉/飞书群机器人（含加签）、通用 Webhook；`postJSON` 解析 `errcode` |
| 通知元数据 | `webserver/internal/notify/meta.go` | 渠道类型与表单字段定义（前端不写死字段） |
| 通知校验 | `webserver/internal/notify/validate.go` | `PrepareConfig`：掩码合并 → 必填/格式校验 → 加密 |
| 通知 API | `webserver/api/v1/notify.go` | 渠道 CRUD、测试发送、发送记录、规则渠道绑定，共 9 条路由 |
| 规则 API | `webserver/api/v1/alert_rule.go` | 请求体加 `operator`/`notifyWindowSeconds`；校验改为按 `spec.MaxValue` 判定上限；列表附带 `metricName`/`condition`/`duration`/`channelIds` |
| 落库 | `server/internal/state/store.go` | `agents.event_metrics_json`（空串写 NULL）、`UpdateHeartbeatDetails` 加参 |
| 协议 | `server/api/proto/collector/v1/collector.proto` | `Heartbeat.event_metrics_json = 32`（已重新生成并同步到 `client/collector/v1/`） |
| 采集 | `client/internal/eventcount/` | `eventcount.go`（窗口计数 + 单调时间水位线）、`kernel.go`（dmesg 解析）、`mounts.go`（只读挂载）、`docker.go`（守护进程 + 崩溃容器）、`ntp.go`（chrony / ntpq / w32tm） |
| 心跳 | `client/internal/systeminfo/systeminfo.go`、`client/internal/transport/grpc.go` | `Snapshot.EventMetrics` + 心跳字段填充 |
| 前端类型 | `web/src/api/monitor/types.ts`、`index.ts` | 指标/规则/渠道/发送记录全套类型 + 9 个渠道 API 方法 |
| 前端页面 | `web/src/views/monitor/components/AlertRuleEditor.vue` | 按分类折叠分组、比较方向可选、阈值上限取 `maxValue`、兜底值取 `defaults`、通知抑制字段 |
| 前端页面 | `web/src/views/monitor/alert/index.vue` | 「规则名称」「告警内容」「推送状态」列 + 顶部级别 chip + 按单位格式化数值 |
| 前端页面 | `web/src/views/monitor/alert-channel/index.vue` | 渠道配置页（字段由后端下发）、测试发送、发送记录抽屉 |
| 迁移 | `webserver/internal/app/sql/007_alert_channel_menu_seed.sql` | 菜单 111 + 按钮 1111/1112 + slug 回填 + 角色授权 |
| 迁移 | `webserver/internal/resourcealert/store.go` | `ensureAgentEventMetricsColumn`（幂等 `ADD COLUMN IF NOT EXISTS`，防升级顺序错位导致评估全线报错） |

### 9.2 数据库迁移（全部幂等）

| 表 | 变更 | 触发点 |
| --- | --- | --- |
| `alert_rules` | `operator` / `notify_window_seconds` / `rule_name` 回填 | `resourcealert.Migrate()` |
| `alerts` | `rule_name` / `message` / `notified_at` | 同上 |
| `alert_channels` | 新建（含内置面板渠道一行） | `notify.Store.Migrate()` |
| `alert_rule_channels` | 新建 | 同上 |
| `alert_notifications` | 新建 | 同上 |
| `agents` | `event_metrics_json jsonb` | Collector `AutoMigrate` + webserver 兜底 `ADD COLUMN IF NOT EXISTS` |
| `sa_system_menu` / `sa_system_role_menu` | 菜单 111、按钮 1111/1112、角色 1/2/3 授权 | `007_alert_channel_menu_seed.sql` |

### 9.3 与报告的差异（实施中的修正）

| # | 报告原计划 | 实际做法 | 原因 |
| --- | --- | --- | --- |
| 1 | P3 给 `docker_container_states` 加 `exit_code` | **不加** | 该表目前只被「删除主机」与列表读取使用，没有写入方；容器崩溃已由 `container_crash` 事件指标覆盖，多存一列是死 schema |
| 2 | P1 指标 4 → 14 | 4 → **23** | 用户要求完整照搬 OpsMini 的规则集 |
| 3 | P5 前端规则表加「条件/持续时长/通知方式」 | 编辑器改为**按分类折叠 + 比较方向可选 + 通知抑制字段** | 23 个指标平铺一屏无法定位；`MaxValue=0` 类指标（ctxt_rate 30 万）必须有正确上限 |
| 4 | 报告 §6 建议「先做 P1 看效果」（D6 选 A） | 按用户裁决 **P1–P5 一次做完**（D6 选 B） | 用户明确要求 |
| 5 | D4 建议「先做邮件 + 企微」 | **全做**（邮件/企微/钉钉/飞书/Webhook + 加签） | 用户要求「照搬他们的通知渠道」 |
| 6 | 平台探测分散在各采集器 | 统一由 `MetricSpec.Platforms` + `SupportsOS` 判定，`resolveUnsupported` 主动关闭在挂告警 | 与 `agentSource` 缺失（返回 `ok=false`）形成两层防线：平台不支持 → 关单并留痕；支持但采不到 → 状态置 unknown 不补 0 |

### 9.4 上线前必须人工确认的三件事

1. **dmesg 权限**：`kernel.dmesg_restrict=1` 时 Agent 读不到内核日志，`oom_count`/`fs_error_count`/`hw_error_count` 会**整体缺失**（不上报 0）。需确认 Agent 以 root 运行，或把 `dmesg_restrict` 置 0。
2. **升级顺序**：先升 Collector 再升 webserver（反过来也能启动，webserver 会自己补 `agents.event_metrics_json` 列，但首轮评估前那一瞬间会缺列）。
3. **通知凭据加密密钥**：复用 `remote.secret_key`（未配置时回退 `jwt.secret`）。换密钥会导致已存渠道密码无法解密，表现为「测试发送提示认证失败」，需要重新录入渠道密码。

---

## 附录 A：OpsMini 告警模块文件清单

```
internal/service/alertmonitor.go      711 行  检测引擎
internal/service/alertchecks.go       294 行  事件型指标
internal/service/alert.go              37 行  服务包装
internal/model/alertrule.go            17 行  规则表
internal/model/alertevent.go           38 行  事件表
internal/repository/alertrule.go       40 行  规则仓储
internal/repository/alertevent.go      87 行  事件仓储
internal/api/v1/alert.go              103 行  规则 4 接口
internal/api/v1/alertevent.go          56 行  事件 3 接口
internal/pkg/store/store.go            —     seedAlertRules() 23 条种子
internal/pkg/store/alertrules_unix.go    7 行  Unix 能力探测（空集）
internal/pkg/store/alertrules_windows.go 31 行 Windows 能力探测（排除 8 条）
internal/sentinel/metric.go            30 行  onFire → 事件总线桥接
```

## 附录 B：我方 `resourcealert` 文件清单

```
webserver/internal/resourcealert/
├── rule.go          指标定义 + 默认规则 + 三级生效解析 + dedup_key
├── store.go         表模型 + 迁移 + 部分唯一索引 + UpsertAlert + 确认/删除
├── query.go         metricQueries（Influx 取数映射）+ QuerySpec + MetricWindow
├── evaluate.go      Judge() + analyze() + ConvertValue()
├── service.go       评估循环 + 状态机 + 持久化 + 启动恢复
├── state.go         内存状态机（since / cooldown / repeat）
├── attribution.go   进程归因 TopN
├── report.go        报告结构
├── writer.go        日志/告警写入
└── *_test.go        4 个测试文件
```

## 附录 C：关键核验命令与结果

```bash
# 我方告警表
$ grep -rn "TableName() string" webserver/internal/model/*.go | grep -i alert
  → 0 命中（告警表模型在 resourcealert/store.go，不在 model 包）

# 通知渠道
$ grep -rn "企业微信|钉钉|飞书|webhook" webserver/internal --include=*.go
  → 0 命中
$ grep -n "smtp|SMTP|mail" webserver/configs/webserver.yaml
  → 0 命中
  ⇒ 结论：我方无任何外部通知渠道

# Telegraf 已启用插件（Linux）
$ grep "^\[\[inputs\." setup/linux/templates/telegraf-linux.conf.tmpl
  internal, cpu, disk, diskio, kernel, mem, processes, swap, system, net, netstat,
  http_response, ping
  ⇒ 覆盖矩阵中 13 条规则所需指标全部已在采集

# exec 插件是否允许
$ sed -n '1,10p' setup/linux/templates/telegraf-linux.conf.tmpl
  "3. 不启用 exec 等任意脚本插件。"
  ⇒ inputs.exec 方案不可用

# 温度是否已落库
$ grep -n "hardware_temperature" server/internal/state/store.go webserver/internal/monitor/monitor.go
  server:  HardwareTemperatureC float64 `gorm:"column:hardware_temperature_c"`
  server:  "hardware_temperature_c": hardwareTemperatureC,
  web:     HardwareTemperatureC float64 `gorm:"column:hardware_temperature_c"`
  ⇒ CPU 温度不需新增插件

# 告警列表是否有人读文本
$ grep -n "message|RuleName" webserver/internal/monitor/monitor.go | head
  → Alert 结构无 Message / RuleName 字段
  ⇒ 需补 alerts.rule_name / alerts.message
```

## 附录 D：演示环境实测命令与结果（`192.168.1.18:8888`）

```bash
# 登录（JWT）
$ curl -X POST http://192.168.1.18:8888/api/v1/auth/login \
    -H "Content-Type: application/json" \
    -d '{"username":"opsmini","password":"..."}'
  → {"code":0,"data":{"mfa_required":false,"access_token":"eyJ..."}}

# ① 规则：23 条，与 seedAlertRules 完全一致
$ curl -H "Authorization: Bearer $TOKEN" http://192.168.1.18:8888/api/v1/alert-rules
  → 规则总数: 23

# ② 事件：7 条（1 条 active），消息格式实测
$ curl -H "Authorization: Bearer $TOKEN" "http://192.168.1.18:8888/api/v1/alert-events?limit=30"
  → active: 1
    2026-12-14T07:59:55 | recovery | critical | resolved | 已恢复：磁盘 IO 使用率 89.9%（阈值 90.0%）
    2026-12-14T07:50:55 | recovery | warning  | resolved | 已恢复：系统负载(5分钟) 3.9%（阈值 4.0%）
    2026-12-14T07:44:55 | alert    | critical | resolved | 磁盘 IO 使用率 196.2% > 阈值 90.0%
    2026-12-14T07:44:55 | alert    | warning  | resolved | 系统负载(5分钟) 9.6% >= 阈值 4.0%
    2026-12-14T07:42:55 | recovery | critical | resolved | 已恢复：系统运行时长 333 秒（阈值 300 秒）
    2026-12-14T07:39:22 | alert    | critical | resolved | 系统运行时长 120 秒 < 阈值 300 秒
    2026-12-13T22:38:56 | alert    | critical | active   | 磁盘 inode 使用率 100.0% > 阈值 90.0%

# ③ 设置：只有 4 个键，无 smtp / webhook
$ curl -H "Authorization: Bearer $TOKEN" http://192.168.1.18:8888/api/v1/settings
  → agent.instance_id / change_pkg_snapshot / mcp_server_allow_high_risk / mcp_server_token
  ⇒ 该演示环境所有 IM/邮件通知实际未生效

# ④ 原生指标底座（metricValue 的数据源）
$ curl -H "Authorization: Bearer $TOKEN" http://192.168.1.18:8888/api/v1/system/monitor
  → cpu_percent 4.17 / mem_percent 60.91 / load1 0.37 / load5 0.47 / load15 0.48
    disk_percent 43.92 / process_count 487 / zombie_count 0
    port_count 52 / tcp_port_count 36 / udp_port_count 16 / uptime 46710

# ⑤ 监控图表只有 5 条曲线，20s 采样
$ curl -H "Authorization: Bearer $TOKEN" http://192.168.1.18:8888/api/v1/dashboard/metrics
  → {points:[{time,cpu,mem,load1,net_recv,net_sent}], range:...}

# ⑥ 接口探测：以下路径 404，说明没有独立的通知/告警配置 API
$ for p in notify alert-settings system/summary monitor/summary metrics; do ...; done
  → 全部 40401 not found
  ⇒ 通知配置只能走 PUT /settings（全局键值对）
```

**未做 SSH 登录**：需求已由 HTTP API 全部满足（规则、事件、设置、指标、图表），SSH 上去只能看到二进制进程与 SQLite 文件，信息量低于 API。若后续需要核实 `metric_points` 表结构或 SQLite schema，再登服务器。.
