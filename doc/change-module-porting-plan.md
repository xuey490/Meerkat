# 变更模块（态势感知 · 变更感知）移植实施报告

> 整理日期：2026-12-14 ｜ 移植源：`opsmini-main/internal/change`（26 文件 / 4511 行）+ `internal/api/v1/change.go`（589 行）+ `web/index.html` changes 页
> 目标项目：Meerkat 监控平台（`client/` + `server/` + `webserver/` + `web/`）
> 本轮性质：**只读扫描 + 方案设计**，未改动任何代码。所有「我方现状」结论均由本轮逐文件核验得出。

---

## 0. 一页结论

| 项 | 结论 |
| --- | --- |
| 移植范围 | OpsMini 变更模块**全量**：6 个采集源、哈希链存储、快照回滚、规则化复核、关联反查、时间轴、前后窗口对比、忽略规则、采集设置热重建、前端独立页面 |
| 我方现状 | 已有「采集 → 传输 → 落队列表 → 规则复核 → 事件中心」的**信号链**，但**完全没有变更事实层**：`change_*` 表 0 张，`webserver/internal/change` 包不存在，前端无变更页 |
| 核心取舍 | **新建独立 `webserver/internal/change` 包 + 7 张 `change_*` 表**，不塞进 `eventcenter`。变更走「事实中心」，事件中心走「信号中心」，两者单向引用（change → 事件中心只读引用，事件中心 → change 反查） |
| 关键架构差异 | OpsMini 是**单机**（`change_events` 无 `agent_id`）；我方是**多 Agent 中心化**。因此所有表必须加 `agent_id`，且**哈希链必须按 agent 分链**（`prev_hash` 指向同一 agent 的上一行）——这是本次移植最大的结构性改造点 |
| 协议变更 | **零 proto 变更**。`PerceptionSignal` 现有 10 个字段已够用，`actor` / `fields` 继续走 `evidence_json`，服务端解析落独立列。避免触发 R7 与客户端/服务端版本错配 |
| 工作量 | 18–26 人日（P1 5–7 / P2 4–5 / P3 5–7 / P4 4–7） |
| 最大风险 | ①窗口对比的数据源要从「本地 `metric_points` 表」改成「Influx Flux 查询」，需做字段映射与性能验证；②Agent 侧 6 源精细化涉及 Linux 专有实现，Windows 上只能静态核对（与既有移植台账的验证限制一致） |

---

## 1. OpsMini 变更模块全景

### 1.1 设计哲学（三条不变量，必须先理解再动手）

| # | 不变量 | 代码位置 | 我方必须同步的约束 |
| --- | --- | --- | --- |
| 1 | **变更是事实，不是判断**。变更事件**永不可触发动作** | `internal/trigger/engine.go`：`if inc.Family == model.FamilyChange { req.Mode = ModeShadow; req.MaxWrites = 0; req.AutoTools = nil; req.DeniedTools += changeDeniedTools; MaxSteps ≤ 8 }` | `eventcenter/engine.go` 必须补同样的硬降级，且**不可被配置绕过** |
| 2 | **内容不可信**。所有文件正文**先脱敏、后 diff**，且正文默认**不进 Agent 提示词** | `sanitize.go` → `diff.go`；`correlate.go: Brief()` 只给元数据 | `perception` 侧脱敏逻辑已具备，需把「正文不入提示词」写进 `eventcenter` 的 prompt 组装 |
| 3 | **审计留痕**。每次回滚/忽略/设置变更都写操作日志 | `change.go`：`h.Audit(c, "change.restore", path, …)` | 落我方 `sa_system_oper_log` |

### 1.2 数据流

```
6 个采集源 ──┐
 (file/pkg/  │   ① MakeDiff（先脱敏）      ② Sanitize
  service/   ├─► Object + Actor + Diff ──► Event ──► Store.Append ──► change_events
  account/   │                                          │              change_diffs
  firewall/  │                                          ├─► Snapshots.Save（可回滚的才存）
  cron)      │                                          └─► chainHash 串链
             │
             └─► watcher.enqueue → persistSync（返回最终 id）→ 扇出 changeOnEvent
                                                                      │
                                     Reviewer.Review（ScoreChange）───┤
                                                                      ▼
                                            verdict=suspicious → 升 high → Bus.Publish
                                                                      │
                                              changeSignal() 转 info 级 Signal（FamilyChange）
                                                                      ▼
                                                          事件中心（聚合 → 策略 → shadow）
```

### 1.3 26 个文件分层

| 层 | 文件 | 职责 |
| --- | --- | --- |
| 模型 | `model.go` | `Object`/`Actor`/`Diff`/`Event`；`Fingerprint()`=`change.<kind>:<key>`、`DedupKey()`=fingerprint+10min 桶、`ID()`=`chg_`+sha256 前 8 字节、`chainHash`、`Summary()` |
| 配置 | `config.go` | `Config{File,Package,Service,Account,Firewall,Cron,Snapshot,Retention,Quota,ActorResolver}`；默认 watch `/etc`、`/usr/local/etc`，5m 扫描，单文件 ≤2MB，保留 180/30 天，配额 200MB |
| 编排 | `watch.go` | `Watcher` 起 6 个 source + 持久化/扇出循环；`enqueue` 满队列丢弃不阻塞；`persistSync` 返回最终 id（文件源靠它归档快照）；`Status()` 报各源存活 |
| 存储 | `store.go` | `Append`（**刻意不做时间桶合并**，合并会断链）、`appendDiffLocked`（配额满仍写元数据）、`List/Get/ListBetween`、`VerifyChain`、`Purge`（写 anchor）、`EnsureChainAnchor`、`Offset/SaveOffset`、`ReviewsFor`、`IncidentForChange`、`LatestByObject`、`ReviewFor`、`IgnorePatterns/AddIgnore/RemoveIgnore/ListIgnore` |
| 快照 | `snapshot.go` | `Save/Load/Prune/Restore/List`，按日期分目录 `<id>.snap`；`Restore` 前先 `Save("pre-restore-<ts>")` 二次保护；`IsBlocked` 二次校验硬黑名单 |
| 差异 | `diff.go` | `MakeDiff`（LCS；`maxDiffLines=1500`、`maxDiffBytes=64KB`，超限退化为 `coarseCounts` 只给增删行数） |
| 脱敏 | `sanitize.go` | `hardBlockedPaths`（shadow/gshadow/私钥/proc/sys/dev/自身数据目录，**代码级不可通过配置删除**）、`hardBlockedExts`、`secretPatterns`（PEM、`key=value`、`scheme://user:pass@`、AKIA、`sk-`、`-p`）、`injectionPatterns`（提示注入中和）、`extractFields`（**只取 key 名不取值**） |
| 采集源 ×6 | `source_file.go` | fsnotify 实时 + 5m 周期双通道；200ms 防抖；`maxWatchedDirs=300`；baseline 只建索引不产事件；新文件展示脱敏正文；需脱敏的文件**不做快照** |
| | `source_pkg.go` | dpkg/dnf 日志 tail（30s）+ 包清单快照（30m）；`logStartOffset` 首次从末尾、轮转从 0 |
| | `source_service.go` | `systemctl list-units` 60s 轮询 + `lowNoiseUnit` 过滤 |
| | `source_account.go` | passwd/group/sudoers/sudoers.d + shadow/gshadow（只记变化不记内容）；`accountLabels` 标 `sudo`/`nopasswd` |
| | `source_firewall.go` | iptables-save / nft / ufw / firewalld 快照；`stripCounters`、`stripToolComments` |
| | `source_cron.go` | `/etc/crontab`、`/etc/cron.d`、`/var/spool/cron*` + `systemctl list-timers`（`timerIdentity` 只取单元名）；`cronLabels`（curl/wget/`/dev/tcp/` → `suspicious_command`） |
| 复核 | `review.go` | 权重表 + 阈值 + `sensitivePaths`/`mediumPaths`/`noisyPaths`；`ScoreChange` 输出 normal/unclear/suspicious + 可解释理由；`Reviewer.Review` upsert `change_reviews` |
| 关联 | `correlate.go` | `Related`（30m 窗口、`minScore=0.3`、最多 8 条）；`score` 分层 1.0/0.9/0.8/0.7/0.6/0.4；`Brief()` 只给元数据 |
| 攻击链 | `chain.go` | `persistencePaths` + `ChainStage(kind, objectKey, verdict)`，**只可能返回 `persistence`** 且要求 verdict=suspicious |
| 时间轴 | `timeline.go` | `Timeline(from,to,bucket,maxEvents)`，每桶 `ByKind`/`Suspicious`/`Samples(3)` |
| 窗口 | `window.go` | `CompareWindows`：CPU/内存/load1/net_recv/net_sent 前后窗口均值对比；`MinWindowSamples=3`；判定 degraded/stable/insufficient |
| 工具 | `glob.go` / `helpers.go` | `matchGlob` 支持 `**`；`inodeOf`、`shortHash`、`runCmd`（绝对路径 + 超时）、`cleanLines` |

### 1.4 复核权重表（`ScoreChange`，可直接照搬）

| 信号 | 权重 | 说明 |
| --- | --- | --- |
| `wSensitivePath` | +0.45 | 命中 `sensitivePaths`（/etc/passwd、/etc/sudoers、ssh 配置、cron…） |
| `wNoActor` | +0.25 | 无操作者线索（无 sudo 日志、无登录会话） |
| `wNearbyEvent` | +0.35 | 30m 内存在安全类事件 |
| `wOffHours` | +0.15 | 非工作时段 |
| `wNewObject` | +0.20 | 首次出现的对象（`LatestByObject` 为空） |
| `wPersistenceLabel` | +0.30 | labels 含 `persistence` / `suspicious_command` |
| `wPackage` | **−0.35** | 包管理变更（正常运维） |
| `wFirstByActor` | **−0.20** | 该 actor 首次操作但对象在 `mediumPaths`（降噪） |

阈值：`thresholdSuspicious=0.55`、`thresholdUnclear=0.30`。

---

## 2. 我方现状盘点（逐项核验结果）

### 2.1 已具备

| 环节 | 落点 | 状态 |
| --- | --- | --- |
| Agent 侧采集 | `client/internal/perception/`（16 文件）：`perception.go`（368 行，包注释已声明对标 OpsMini `change + sentinel`）、`worker.go`、`collect_files.go`、`diff.go`、`sanitize.go`、`sources_linux.go`、`sources_windows.go`、`actor_linux.go`、`authwatch_linux.go`、`netwatch_linux.go`、`content.go` | ✅ 有，但粗粒度 |
| 协议 | `server/api/proto/collector/v1/collector.proto`：`AgentMessage.perception=6`、`PerceptionBatch{agent_id,boot_id,signals}`、`PerceptionSignal` 10 字段 | ✅ 已定 |
| 服务端落地 | `server/internal/state/perception.go` → `ec_signal_queue`；`server/internal/collector/perception.go` 校验（`maxPerceptionEvidence=8KB`） | ✅ |
| 中心拉干 | `webserver/internal/eventcenter/queue.go`：`PerceptionQueueRow` + `startQueueDrain`（5s / 批 500）+ `drainQueue`（**先 `applyChangeReview` 再 Publish**） | ✅ |
| 规则复核 | `webserver/internal/eventcenter/review.go`：权重表、阈值、`sensitivePaths`/`mediumPaths`/`noisyPaths`、`ScoreChange`、`collectReviewContext`、`applyChangeReview`（结果并进 evidence JSON） | ✅ 已移植 |
| 事件中心 | `eventcenter/{bus,aggregate,engine,campaign,query,retention,review,executor,service,model}.go`；10 张 `ec_*` 表；`SignalKindChange`/`FamilyChange`/`IncidentUnverified`/`ModeShadow/Assist/Auto` | ✅ |
| SSH 处置 | `eventcenter/executor.go`：`QuarantineFile`/`RestoreQuarantine`/`DeleteQuarantineCopy`/`BlockIP`/`UnblockIP`/`FreezeProcess`/`ResumeProcess`（路径/pattern 均做 `strings.ContainsAny(…";\n\|&$\`")` 校验） | ✅ |
| 指标查询 | `webserver/internal/monitor/query.go`：`MetricQuery{Measurement,AgentID,Start,End,Fields,Aggregate,Window,Limit}`；`allowedMeasurements` 含 `cpu/mem/swap/disk/diskio/net/system/processes/…`；`Aggregate="rate"` 支持计数器转速率 | ✅ 窗口对比可直接用 |
| 前端骨架 | `web/src/views/monitor/event-center/index.vue`（106 行，主机下拉 + `EventCenterPanel`）、`web/src/api/eventcenter/{index.ts,types.ts}`（`BASE_URL="/api/v1/eventcenter"`） | ✅ 可参照 |
| 菜单种子 | `webserver/internal/app/sql/00{1..6}_*.sql`；事件中心 = 菜单 111 + 1111/1112 | ✅ 变更模块顺延 112 |

### 2.2 完全缺失（核验命令与结果）

```
$ ls webserver/internal/            → 无 change 目录
$ ls webserver/api/v1/              → 无 change.go
$ ls web/src/views/monitor/         → 无 change 目录
$ grep -rn "change_events\|change_diffs\|change_ignore\|change_reviews\|change_chain" \
    webserver/ --include=*.go --include=*.sql
  → 0 命中
```

---

## 3. 缺口矩阵

| # | 能力 | OpsMini 落点 | 我方现状 | 缺口 | 优先级 |
| --- | --- | --- | --- | --- | --- |
| G1 | 变更事实表 | `model/change.go` 6 张表 | 无 | 新建 7 张（多 1 张 `change_snapshots` 索引表） | P1 |
| G2 | 哈希链防篡改 | `chainHash` / `PrevHash` / `ChainHash` / `change_chain_meta.anchor` / `VerifyChain` | 无 | 全量新建，**且需按 agent 分链** | P1 |
| G3 | 快照与回滚 | `snapshot.go` 全量 + `restore` 要求 `confirm="RESTORE"` | 无 | 全量新建（文件系统存 `.snap` + 索引表） | P1 |
| G4 | 变更列表/详情接口 | `change.go` `List`/`Detail` | 无 | 新建，且要支持跨 agent 过滤 | P1 |
| G5 | 变更前端页 | `web/index.html` `page==='changes'` | 无 | 新建独立页面 | P1 |
| G6 | 规则化复核落库 | `change_reviews` + `Reviewer.Review` | 有 `review.go`，但结果只并进 `ec_signals.evidence_json`，**无独立表、不可按 verdict 过滤** | 抽出独立 `change_reviews`，事件中心改为引用 | P2 |
| G7 | 变更↔事件↔攻击链反查 | `IncidentForChange` / `LatestByObject` / `ChainStage` / `camp.ChangeStage` | `campaign.go` 未接 `ChangeStage` | 补关联查询 + campaign 注入 | P2 |
| G8 | 变更时间轴 | `timeline.go` + ECharts | 无 | 新建（后端聚合 + 前端图） | P2 |
| G9 | 前后窗口对比 | `window.go` 读本地 `metric_points` | 无 | 新建，**改走 `monitor.Service.Metrics`（Influx）** | P3 |
| G10 | 忽略规则管理 | `change_ignore` + `matchGlob` 的 `**` 语义 + 增删查 | 有 `sanitize.IsBlocked`（代码级硬黑名单，不可编辑） | 新建用户可编辑 glob 层（与硬黑名单**取并集**，硬黑名单不可被覆盖） | P3 |
| G11 | 采集设置热重建 | `change_sources`/`change_watch_dirs`/`change_exclude_globs`/`change_realtime` + `Reload()` 重建 watcher | perception 配置只在启动时读 `agent.yaml` | 新建中心下发通道（走 `ServerMessage.config_version`） | P4 |
| G12 | Agent 侧 6 源精细化 | 6 个 source 文件 | `sources_linux.go` 是哈希级 + 内容级 diff 的粗粒度实现；`evidence_json` 只有 `body`/`added`/`removed`/`actor` | 补齐 `fields`（包名/单元名/账户名）、`labels`、offset/inode 追踪、fsnotify 实时通道 | P4 |
| G13 | 审计留痕 | `h.Audit(c, "change.restore", …)` | 有 `sa_system_oper_log` 但变更路径未写 | 接上 | P3 |
| G14 | 变更永不触发写 | `trigger/engine.go` 硬降级 | `eventcenter/engine.go` 未确认有此硬降级 | **必须补，属安全红线** | P1 |

---

## 4. 移植方案

### 4.1 模块划分与落点

```
webserver/
├── internal/change/              【新增】对标 opsmini-main/internal/change
│   ├── model.go                  Event/Object/Actor/Diff/Fingerprint/DedupKey/ID/chainHash
│   ├── config.go                 采集配置 + 默认值（watch 目录、排除 glob、保留期、配额）
│   ├── store.go                  Append/List/Get/ListBetween/VerifyChain/Purge/EnsureChainAnchor
│   │                             /ReviewsFor/IncidentForChange/LatestByObject/ReviewFor
│   │                             /IgnorePatterns/AddIgnore/RemoveIgnore/ListIgnore
│   ├── snapshot.go               Save/Load/Prune/Restore/List + pre-restore 二次保护
│   ├── diff.go                   MakeDiff（LCS，1500 行 / 64KB 上限，超限退化 coarseCounts）
│   ├── sanitize.go               IsBlocked/SanitizeLine/SanitizeText/extractFields
│   ├── glob.go                   matchGlob（支持 **）
│   ├── review.go                 ScoreChange + Reviewer.Review
│   ├── correlate.go              Related + Brief
│   ├── chain.go                  persistencePaths + ChainStage
│   ├── timeline.go               Timeline(from,to,bucket,maxEvents)
│   ├── window.go                 CompareWindows（改走 monitor.Service）
│   ├── ingest.go                 【我方新增】消费 ec_signal_queue 的 change 类信号 → 转 Event
│   └── service.go                Service 聚合 + Reload + Status（采集健康度）
├── api/v1/change.go              【新增】12 个接口
└── internal/app/sql/007_change_menu_seed.sql  【新增】菜单 + 权限种子
```

**为什么新建包而不塞进 `eventcenter`**：

| 维度 | `change`（事实中心） | `eventcenter`（信号中心） |
| --- | --- | --- |
| 写入模式 | append-only，**永不更新**（改一行就断链） | 可 upsert、可聚合、可状态流转 |
| 幂等语义 | 靠 `ID()`（内容哈希）+ `DedupKey`（10min 桶），**刻意不合并** | 靠 `fingerprint` + 去重窗口合并计数 |
| 保留策略 | `Retention` + `Quota` + `Purge` 写 `anchor` 保链完整性 | `SetRetention` 直接删 |
| 生命周期 | 无状态（事实不会「关闭」） | open/ack/closed |
| 能否触发动作 | **绝对禁止** | 允许（shadow/assist/auto） |

把 append-only 的事实塞进可聚合的信号表，哈希链必然被去重逻辑破坏——这是硬冲突，不是风格问题。

### 4.2 数据模型（DDL 草案）

> **所有表必须加 `agent_id`**（OpsMini 单机无此列）。`change_events` 的哈希链**按 `agent_id` 分链**：`prev_hash` 指向**同一 agent** 的上一行 `chain_hash`。

```sql
-- 变更事实（append-only，永不 UPDATE 业务列）
CREATE TABLE change_events (
    id            TEXT        NOT NULL,              -- 'chg_' + sha256(...) 前 8 字节
    agent_id      TEXT        NOT NULL,              -- 【我方新增】多 Agent 分链
    kind          TEXT        NOT NULL,              -- file/package/service/account/firewall/cron
    object_key    TEXT        NOT NULL,              -- 路径 / 包名 / unit / 账户 / 规则集
    object_label  TEXT        NOT NULL DEFAULT '',
    actor_user    TEXT        NOT NULL DEFAULT '',
    actor_uid     TEXT        NOT NULL DEFAULT '',
    actor_from    TEXT        NOT NULL DEFAULT '',   -- ssh / console / cron / unknown
    source        TEXT        NOT NULL DEFAULT '',   -- filewatch/pkglog/systemd/...
    confidence    TEXT        NOT NULL DEFAULT '',   -- high/medium/low
    message       TEXT        NOT NULL DEFAULT '',
    count         INTEGER     NOT NULL DEFAULT 1,
    labels        TEXT        NOT NULL DEFAULT '',   -- 逗号分隔：persistence,sudo,nopasswd,...
    fields        TEXT        NOT NULL DEFAULT '',   -- JSON：extractFields 只取 key 名
    observed_at   TIMESTAMPTZ NOT NULL,
    first_seen    TIMESTAMPTZ NOT NULL,
    last_seen     TIMESTAMPTZ NOT NULL,
    prev_hash     TEXT        NOT NULL DEFAULT '',   -- 同 agent 上一行 chain_hash
    chain_hash    TEXT        NOT NULL DEFAULT '',   -- chainHash(prev_hash, ev)
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, id)
);
CREATE INDEX idx_chg_ev_time   ON change_events (agent_id, observed_at DESC);
CREATE INDEX idx_chg_ev_kind   ON change_events (agent_id, kind, observed_at DESC);
CREATE INDEX idx_chg_ev_object ON change_events (agent_id, object_key, observed_at DESC);

-- 差异正文（先脱敏后 diff）
CREATE TABLE change_diffs (
    change_id     TEXT        NOT NULL,
    agent_id      TEXT        NOT NULL,
    added         TEXT        NOT NULL DEFAULT '',
    removed       TEXT        NOT NULL DEFAULT '',
    added_count   INTEGER     NOT NULL DEFAULT 0,
    removed_count INTEGER     NOT NULL DEFAULT 0,
    truncated     BOOLEAN     NOT NULL DEFAULT FALSE, -- 超 1500 行/64KB 时 true
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, change_id)
);

-- 采集偏移（包日志 tail 用，inode 变化即视为轮转）
CREATE TABLE change_offsets (
    agent_id   TEXT        NOT NULL,
    source     TEXT        NOT NULL,
    path       TEXT        NOT NULL,
    offset     BIGINT      NOT NULL DEFAULT 0,
    inode      BIGINT      NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, source, path)
);

-- 哈希链锚点（Purge 保留策略删除后，记录断点，使 VerifyChain 可续）
CREATE TABLE change_chain_meta (
    agent_id   TEXT        PRIMARY KEY,
    anchor     TEXT        NOT NULL DEFAULT '',
    anchor_at  TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 规则复核结果
CREATE TABLE change_reviews (
    agent_id    TEXT        NOT NULL,
    change_id   TEXT        NOT NULL,
    verdict     TEXT        NOT NULL,          -- normal / unclear / suspicious
    score       REAL        NOT NULL DEFAULT 0,
    reasons     TEXT        NOT NULL DEFAULT '', -- JSON 数组，可解释理由
    reviewed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, change_id)
);

-- 用户可编辑忽略规则（与代码级硬黑名单取并集，硬黑名单不可覆盖）
CREATE TABLE change_ignore (
    id         BIGSERIAL   PRIMARY KEY,
    agent_id   TEXT        NOT NULL DEFAULT '',  -- 空 = 全局
    pattern    TEXT        NOT NULL,             -- 支持 ** 的 glob
    note       TEXT        NOT NULL DEFAULT '',
    created_by TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 快照索引（实体文件落 <data>/change/snapshots/<date>/<id>.snap）
CREATE TABLE change_snapshots (
    agent_id   TEXT        NOT NULL,
    change_id  TEXT        NOT NULL,
    object_key TEXT        NOT NULL,
    path       TEXT        NOT NULL,
    size       BIGINT      NOT NULL DEFAULT 0,
    sha256     TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, change_id)
);
```

### 4.3 接口清单（`webserver/api/v1/change.go`）

前缀 `/api/v1/change`，权限 `monitor:change:{view,act,config}`：

| # | 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- | --- |
| 1 | GET | `/changes` | view | 列表：`agentId`/`kind`/`verdict`/`from`/`to`/`keyword`/`page`/`pageSize`，返回附 `review` |
| 2 | GET | `/changes/:id` | view | 详情：事件 + diff + review + snapshot 可用性 + 关联 incident |
| 3 | GET | `/changes/:id/related` | view | 30m 关联变更（`Related`，最多 8 条，只给 `Brief` 元数据） |
| 4 | GET | `/changes/stats` | view | 按 kind/verdict 计数 + **采集健康度**（各源存活、最近事件时间） |
| 5 | GET | `/changes/timeline` | view | `from`/`to`/`bucket`，返回每桶 `ByKind`/`Suspicious`/`Samples(3)` |
| 6 | GET | `/changes/:id/window` | view | 前后窗口对比（`degraded/stable/insufficient`） |
| 7 | POST | `/changes/:id/restore` | **act** | 回滚，**要求 body `confirm="RESTORE"`**，仅 `kind ∈ {config, account}`，写审计 |
| 8 | GET | `/changes/verify` | view | 哈希链校验，返回首个断点（若有） |
| 9 | GET | `/changes/ignore` | view | 忽略规则列表 |
| 10 | POST | `/changes/ignore` | config | 新增（校验 glob 语法 + 拒绝硬黑名单路径） |
| 11 | DELETE | `/changes/ignore/:id` | config | 删除 |
| 12 | GET/PUT | `/changes/settings` | config | 采集设置（watch 目录 / 排除 glob / 实时开关 / 保留期 / 配额），保存后 `Reload()` |

响应壳沿用 `{code:"00000", msg, data}`，分页 `{list, total}`。

### 4.4 协议变更：**零变更**（推荐方案）

| 方案 | 内容 | 评价 |
| --- | --- | --- |
| **A（推荐）** | 复用现有 `PerceptionSignal`，`actor` / `fields` / `labels` 继续放 `evidence_json`，服务端 `ingest.go` 解析后落独立列 | ✅ 不触发 R7；客户端/服务端可独立发版；`evidence_json` 已有 8KB 上限，够用 |
| B | proto 加 `actor_json` / `fields_json` | ❌ 需 client + server + collector 三方同步发版，收益仅是省一次 JSON 解析 |

`PerceptionSignal` 现有字段映射：`kind`→`change_events.kind`、`fingerprint`→`object_key`（去掉 `change.<kind>:` 前缀）、`subject`→`object_label`、`severity`→`confidence`、`message`→`message`、`tags`→`labels`、`observed_at_unix_nano`→`observed_at`。

### 4.5 Agent 侧改造（`client/internal/perception`）

| 项 | 现状 | 目标 | 备注 |
| --- | --- | --- | --- |
| 采集源 | `sources_linux.go` 粗粒度 | 拆成 6 源，语义对齐 OpsMini | 文件 / 包 / 服务 / 账户 / 防火墙 / cron |
| 文件源 | 周期哈希 + 内容 diff | 加 fsnotify 实时通道（200ms 防抖）+ 5m 周期兜底 | 需引入 `github.com/fsnotify/fsnotify`（**纯 Go，符合 R9 无 CGO**） |
| 包源 | 无 offset 追踪 | dpkg/dnf 日志 tail + `change_offsets` 持久化 offset/inode | inode 变化视为轮转，从 0 重读 |
| `fields` | 无 | `extractFields` 只取 key 名（如 `package=openssh-server`、`unit=sshd`、`account=alice`） | **只取 key 名不取值**，避免带出密钥 |
| `labels` | 无 | `accountLabels`（sudo/nopasswd）、`cronLabels`（suspicious_command） | |
| 快照 | 无 | 文件源 `Save` 快照，**需脱敏的文件不存** | |
| 设置 | 启动读 `agent.yaml` | 接受 `ServerMessage.config_version` 下发后热重建 | 走既有 config 通道，不新增协议 |

### 4.6 Collector 侧

`server/internal/collector/perception.go` **无需改动**——继续写 `ec_signal_queue`。变更事实层完全在 webserver 侧消费（`change/ingest.go`）。这样 Collector 保持薄，符合「PG 存元数据 / Influx 存时序」的分工（R8）。

### 4.7 前端

```
web/src/
├── api/change/
│   ├── index.ts       # BASE_URL = "/api/v1/change"，照 eventcenter 的 request<unknown,T>({url,method,params}) 写法
│   └── types.ts       # ChangeEvent / ChangeReview / ChangeStats / TimelineBucket / WindowCompare / IgnoreRule / ChangeSettings
└── views/monitor/change/
    ├── index.vue      # 主机下拉 + 变更面板（照 event-center/index.vue 的 106 行骨架）
    └── components/
        ├── ChangeStats.vue      # 采集健康度卡 + kind/verdict 计数
        ├── ChangeTimeline.vue   # ECharts 堆叠柱（按 kind）+ 可疑点标记
        ├── ChangeList.vue       # kind/verdict chip 过滤 + 分页表格
        ├── ChangeDetail.vue     # review-box / chain-box / window-box / diff-view / 回滚按钮
        └── IgnoreRules.vue      # glob 规则增删
```

关键交互（照截图）：
- **变更列表**：`kind` chip（文件/包/服务/账户/防火墙/定时任务）+ `verdict` chip（正常/存疑/可疑）
- **变更详情**：复核理由（可解释）、链校验状态（✅ 完整 / ⚠️ 断点）、窗口对比（degraded 时红字标注指标名）、diff 双栏、**回滚按钮需二次输入 `RESTORE`**
- **忽略规则**：表格 + 新增弹窗，硬黑名单路径在弹窗内**置灰不可选**

### 4.8 菜单与权限种子（`007_change_menu_seed.sql`）

```
112  变更管理   MonitorChange        monitor:change:view    monitor/change/index   el-icon-DocumentCopy
1121 变更回滚   MonitorChangeAct     monitor:change:act
1122 变更采集配置 MonitorChangeConfig monitor:change:config
```

---

## 5. 红线核对（AGENT.md R1–R10）

| 红线 | 本方案是否触碰 | 说明 |
| --- | --- | --- |
| R1 指标不经 Telegraf 直写 Influx | ❌ 不触碰 | 变更只读 Influx（窗口对比），不写 |
| R2 必须 mTLS | ❌ 不触碰 | 复用既有 gRPC 通道 |
| R3 Telegraf 输出恒为 `127.0.0.1:9510` | ❌ 不触碰 | |
| R4 9510/9511 仅回环 | ❌ 不触碰 | |
| R5 心跳与指标分离 | ❌ 不触碰 | 变更走 `perception` 字段，不与心跳混 |
| R6 断网积压 + 限速补传 | ⚠️ 需注意 | 变更队列需纳入既有 SQLite spool；**单批 ≤200 条、evidence ≤8KB** 的上限沿用 |
| R7 proto 唯一源 | ✅ 遵守 | **零 proto 变更**（方案 A） |
| R8 PG 存元数据 / Influx 存时序 | ✅ 遵守 | `change_*` 全在 PG；窗口对比读 Influx 不落 PG |
| R9 `CGO_ENABLED=0` 无 CGO | ⚠️ 需注意 | `fsnotify` 为纯 Go，合规；**不可引入 inotify 的 C 绑定** |
| R10 不用 Docker | ❌ 不触碰 | |

---

## 6. 安全设计（不可协商项）

| # | 规则 | 实现点 |
| --- | --- | --- |
| S1 | **变更永不触发写动作** | `eventcenter/engine.go` 补 `if inc.Family == FamilyChange { mode=shadow; MaxWrites=0; AutoTools=nil; 禁用写工具; MaxSteps≤8 }`，**硬编码在代码里，不可被 `ec_policies` 配置覆盖** |
| S2 | **变更正文默认不进 Agent 提示词** | prompt 组装只取 `Brief()`（kind/object/actor/verdict/reasons），正文需显式工具调用 `change_diff` 获取 |
| S3 | **先脱敏后 diff** | `sanitize.go` 在 `diff.go` 之前调用，顺序写死 |
| S4 | **硬黑名单代码级不可删** | `hardBlockedPaths`（shadow/gshadow/私钥/proc/sys/dev/自身数据目录）+ `hardBlockedExts` 在代码里，`change_ignore` 只能**追加**，不能覆盖；`AddIgnore` 时校验并拒绝 |
| S5 | **敏感文件不读内容、不做快照** | `source_file` 在 `IsBlocked` 命中时只记元数据（mtime/size/inode），跳过 diff 与 snapshot |
| S6 | **回滚二次确认 + 二次快照** | `Restore` 要求 `confirm="RESTORE"`；执行前先 `Save("pre-restore-<ts>")`；仅 `kind ∈ {config, account}` |
| S7 | **路径注入防护** | 复用 `executor.go` 的 `strings.ContainsAny(…";\n\|&$\`")` 校验；快照路径必须落在 `data/change/snapshots` 下（`filepath.Clean` + `HasPrefix`） |
| S8 | **审计留痕** | 回滚/忽略增删/设置变更 → `sa_system_oper_log`，含操作人、agentId、changeId、before/after |
| S9 | **哈希链不可绕过** | `Append` 是唯一写入口；`change_events` 业务列**禁止 UPDATE**（除 `count`/`last_seen` 这类非链内字段，且需评估） |

> **S9 需要落地时的具体判断**：OpsMini 的 `chainHash(prev, ev)` 覆盖哪些字段必须逐字段确认。若 `count`/`last_seen` 参与哈希，则它们也不可更新——这正是 OpsMini「不做时间桶合并」的原因。移植时必须**原样保留哈希输入集合**，否则我方 `VerifyChain` 会与 OpsMini 语义不一致。

---

## 7. 分期计划与工作量

| 期 | 内容 | 交付物 | 估时 |
| --- | --- | --- | --- |
| **P1** 事实层 | `model.go` / `config.go` / `store.go`（含哈希链、按 agent 分链）/ `snapshot.go` / `diff.go` / `sanitize.go` / `glob.go` / `ingest.go` / `service.go`；7 张表；`api/v1/change.go` 的 1/2/7/8/9 号接口；`engine.go` 的 S1 硬降级；菜单种子 007；前端列表 + 详情（含回滚） | 变更可看、可查、可校验链、可回滚 | 5–7 人日 |
| **P2** 判断层 | `review.go`（独立 `change_reviews` 表）/ `correlate.go` / `chain.go` / `timeline.go`；接口 3/4/5；`campaign.go` 接 `ChangeStage` | 变更可复核、可关联、可看时间轴 | 4–5 人日 |
| **P3** 观测层 | `window.go`（改走 `monitor.Service.Metrics` + Flux 字段映射）；接口 6/10/11/12；前端 stats/timeline/window/ignore 组件；审计留痕接入 | 变更前后影响可量化；忽略规则可维护 | 5–7 人日 |
| **P4** 采集层 | Agent 侧 6 源精细化（fsnotify 实时、pkg offset/inode、`fields`、`labels`、快照）；设置热重建走 `config_version` 下发 | 采集语义对齐 OpsMini | 4–7 人日 |
| | | **合计** | **18–26 人日** |

**P3 窗口对比的字段映射（关键细节）**

| OpsMini `metric_points` | 我方 Influx | Flux 构造 |
| --- | --- | --- |
| `cpu` | `Measurement="cpu"`, `Fields=["usage_idle"]` | 使用率 = `100 - usage_idle` |
| `mem` | `Measurement="mem"`, `Fields=["available_percent"]` | 使用率 = `100 - available_percent` |
| `load1` | `Measurement="system"`, `Fields=["load1"]` | 直接取值 |
| `net_recv` | `Measurement="net"`, `Fields=["bytes_recv"]`, `Aggregate="rate"` | 计数器转速率 |
| `net_sent` | `Measurement="net"`, `Fields=["bytes_sent"]`, `Aggregate="rate"` | 计数器转速率 |

`MinWindowSamples=3` 保留；样本不足返回 `insufficient` 而非 `stable`（不可把「没数据」说成「没问题」）。

---

## 8. 风险与取舍

| # | 风险 | 影响 | 应对 |
| --- | --- | --- | --- |
| R-1 | 哈希链按 agent 分链 vs OpsMini 单链，语义不同 | `VerifyChain` 结果无法与 OpsMini 直接对比 | 明确「分链是正确设计」；单 agent 场景下退化等价；文档写清 |
| R-2 | `Purge` 后断链 | 校验报断点 | 照搬 `change_chain_meta.anchor` 机制；`VerifyChain` 遇 anchor 视为合法续点 |
| R-3 | Linux 专有源在 Windows 上无法编译验证 | 交付质量不确定 | 与既有台账一致：`//go:build linux` 只做源码核对，上线 Linux 前单独验证；Windows 侧保持 `sources_windows.go` 的降级实现 |
| R-4 | fsnotify 引入新依赖 | 违反 R9 风险 | fsnotify 纯 Go 无 CGO，已确认合规；`go.mod` 变更需在报告中登记 |
| R-5 | 变更量大的主机（如批量配置下发）冲击 PG | 写入放大 | 配额 `Quota=200MB` + `Retention`；`enqueue` 满队列丢弃不阻塞（照搬）；单批 ≤200 条 |
| R-6 | 前端 11451 行单文件页面（OpsMini 用 Vue3 CDN）与我方 Vite + TS 工程体系不匹配 | 不能直接拷 | 只能「按截图重写」，不能复制代码；这是前端工作量的主要来源 |
| R-7 | 窗口对比 Influx 查询延迟 | 详情页打开变慢 | 结果缓存 60s；查询超时 5s 降级为 `insufficient` |

**刻意不做**（与 OpsMini 保持一致或我方判断）：
- 不做变更事件的「关闭/已读」状态 —— 事实无生命周期
- 不做变更触发的自动处置 —— S1 硬约束
- 不做变更正文全文检索 —— 正文可能含敏感内容，且 64KB 上限已足够；只检索 `object_key`/`message`/`labels`

---

## 9. 文档同步清单

| 文档 | 需要更新 |
| --- | --- |
| `README.md` | §11 端口与接口表补 `/api/v1/change/*`；功能清单补「变更管理」 |
| `AGENT.md` | §3 仓库地图补 `webserver/internal/change`；§14 补 S1–S9 安全约束 |
| `webserver/README.md` | 新增「变更模块」章节（表结构、接口、哈希链、回滚流程） |
| `doc/aiops-opsmini-porting.md` | 新增「变更感知」行，状态从 ⚪ 起算；§0.2 表加第 5 项 |
| `client/README.md` | perception 6 源说明、`fields`/`labels` 约定、快照目录 |
| `server/README_ZH.md` | 说明 Collector 侧无需改动（变更消费在 webserver） |

---

## 10. 待确认的决策点

| # | 决策 | 选项 | 建议 |
| --- | --- | --- | --- |
| D1 | 模块归属 | A. 新建 `webserver/internal/change` 包（独立事实层）<br>B. 扩 `eventcenter` | **A**。哈希链与聚合去重是硬冲突 |
| D2 | 协议 | A. 零变更，走 `evidence_json`<br>B. proto 加字段 | **A**。避免三方同步发版 |
| D3 | 快照存储 | A. 中心侧文件系统 `<data>/change/snapshots`<br>B. 对象存储 | **A** 起步。快照是单机文件，跨机回滚本身不成立（回滚必须由该 agent 执行），中心只存副本 |
| D4 | 回滚执行路径 | A. 走既有 SSH 通道（`executor.go`）<br>B. 走 gRPC command 下发 | **B 更优**（agent 本地执行、天然有权限、无需 SSH 凭据），但需 proto 已有 `ServerMessage.command` 支持文件写回 —— 需实现时确认。**若 command 不支持写文件，则退回 A** |
| D5 | 交付节奏 | A. 一期一期确认<br>B. 一次性做完 P1–P4 | **A**。P1 完成即可看到可用界面，便于校准 |

---

## 11. 实施结果（P1–P4 已全部落地）

> 落地范围：webserver（事实层 + API + 迁移）/ client（6 源精细化）/ web（变更页 + 详情 + 忽略规则）。
> 静态验证：`gofmt -l`（改动文件为空）、`go vet`、`go build`（三端 + Windows 交叉）、`go test ./internal/change/`（9 个用例全过）、`vue-tsc --noEmit`、`eslint`（改动文件 0 error）。
> Linux/amd64 产物已重新交叉编译并校验为 ELF x86-64。

### 11.1 文件清单

| 模块 | 文件 | 说明 |
| --- | --- | --- |
| 事实层 | `webserver/internal/change/model.go` | `Event`/`Object`/`Actor`/`Diff`、`Fingerprint`/`DedupKey`/`ID`、`ChainHash`（哈希输入集合与 OpsMini 逐字段一致）、类型/判定常量 |
| | `webserver/internal/change/glob.go` | `MatchGlob`（支持 `**`，跨平台分隔符归一化）、`ValidateGlob` |
| | `webserver/internal/change/sanitize.go` | `IsBlocked`（代码级硬黑名单）、`IsHardBlocked`、`SanitizeLine`/`SanitizeText`、`ExtractFields`（只取名不取值） |
| | `webserver/internal/change/diff.go` | `MakeDiff`（LCS，1500 行 / 64KB 上限，超限退化粗计数） |
| | `webserver/internal/change/config.go` | `Settings` + 默认值 + `ValidateSettings`、`LoadSettings`/`SaveSettings` |
| | `webserver/internal/change/store.go` | 8 张表模型 + `Migrate`、`Append`（按 agent 分链、幂等）、`VerifyChain`、`Purge`（写锚点）、`EnsureChainAnchor`、列表/详情/统计/健康度/忽略规则/快照索引 |
| | `webserver/internal/change/snapshot.go` | `Save`/`Load`/`Prune`/`Restore`（pre-restore 二次保护 + 目录穿越防护 + sha256 校验） |
| | `webserver/internal/change/review.go` | `ScoreChange`（权重表与 OpsMini 一致）、`Reviewer.Review`、`IncidentCounter` 接口 |
| | `webserver/internal/change/correlate.go` | `Related`（30m 窗口、分层得分、最多 8 条）、`Brief` |
| | `webserver/internal/change/chain.go`（合并在 correlate.go） | `ChainStage`（只返回 persistence） |
| | `webserver/internal/change/timeline.go` | `Timeline`（按桶聚合 + `ByKind` + `Suspicious` + 3 个样本） |
| | `webserver/internal/change/window.go` | `CompareWindows`（纯函数）+ `MetricSource` 接口 |
| | `webserver/internal/change/ingest.go` | `SignalInput` → `Event` 转换（兼容 camelCase 与 snake_case 两种证据命名） |
| | `webserver/internal/change/service.go` | `Service` 编排：`Ingest`/`Detail`/`Window`/`Restore`/`Health`/后台维护 |
| | `webserver/internal/change/change_test.go` | 9 组单测：glob `**` 语义、硬黑名单、脱敏、diff、字段提取、复核权重、哈希链字段覆盖、攻击链阶段、中文名 |
| API | `webserver/api/v1/change.go` | 14 个接口（列表/详情/关联/窗口/回滚/统计/时间轴/链校验/健康度/忽略规则 CRUD/设置读写） |
| 适配 | `webserver/internal/app/change_wire.go` | `changeMetricSource`（Influx 字段映射）、`changeIncidentCounter`（查 ec_incidents）、`newChangeSink`、`changeDataRoot` |
| 装配 | `webserver/internal/app/app.go` | 创建 change 服务、`SetChangeSink` 订阅、路由注入、`Close` 停止 |
| 订阅 | `webserver/internal/eventcenter/service.go` / `queue.go` | `ChangeSink` 回调 + `SetChangeSink`，drainQueue 在 Publish 前把变更信号交给事实层 |
| 安全 | `webserver/internal/eventcenter/engine.go` | S1 补强：`changeDeniedTools` 显式拒绝写类工具（与 mode 无关的第二道闸门） |
| 迁移 | `webserver/internal/app/sql/008_change_menu_seed.sql` | 菜单 112 + 按钮 1121/1122 + slug 回填 + 角色授权 |
| Agent | `client/internal/perception/perception.go` | `ChangeKind*` 常量、`diff` 加 `changeKind` 参数、证据补 `changeKind`/`objectKey`/`objectType`/`fields`/`labels`、`labelsOf`/`fieldOf`/`objectTypeOfKind` |
| | `client/internal/perception/sources_linux.go` | `namedSource` 加 `kind`、`builtinSources` 扩到 6 源（firewall/services/packages/accounts/cron/pkglog）、账号源补 `sudo`/`nopassword` 标签（解析 /etc/group 与 sudoers） |
| | `client/internal/perception/sources_extra_linux.go` | `runCronSource`（crontab/cron.d/spool/timers + `suspicious_command` 标签）、`runPkgLogSource`（dpkg/dnf 日志 tail + offset/inode 持久化） |
| | `client/internal/perception/collect_files.go` | 文件源证据补 `changeKind`/`fields`（`changedConfigFields`/`configFields`） |
| | `client/internal/perception/sources_windows.go` | 补 `kind` |
| 前端 | `web/src/api/change/types.ts`、`index.ts` | 全套类型 + 15 个 API 方法 |
| | `web/src/views/monitor/change/index.vue` | 采集状态卡（6 源存活 + 用量）+ ECharts 堆叠时间轴 + 类型/判定 chip 过滤 + 分页表格 |
| | `web/src/views/monitor/change/components/ChangeDetailDrawer.vue` | 复核理由、链哈希、diff 着色、窗口对比、关联变更、回滚（需输入 RESTORE） |
| | `web/src/views/monitor/change/components/ChangeIgnorePanel.vue` | 忽略规则 CRUD + 采集设置 |

### 11.2 数据库迁移（全部幂等）

| 表 | 说明 |
| --- | --- |
| `change_events` | 变更事实（append-only，复合主键 `(agent_id, id)`，按 agent 分链） |
| `change_diffs` | 已脱敏差异正文（配额用尽仍写元数据） |
| `change_offsets` | 日志采集游标（offset + inode） |
| `change_chain_meta` | 每 agent 的链锚点（Purge 后保持可校验） |
| `change_reviews` | 规则复核结果（独立表，可按 verdict 过滤） |
| `change_ignore` | 用户忽略规则（与硬黑名单取并集） |
| `change_snapshots` | 快照索引（实体文件落 `<data>/change/snapshots/<date>/`） |
| `change_settings` | 采集设置（每 agent 一行 JSON） |
| `sa_system_menu` / `sa_system_role_menu` | 菜单 112、按钮 1121/1122、角色 1/2/3 授权 |

### 11.3 与报告的差异（实施中的修正）

| # | 报告原计划 | 实际做法 | 原因 |
| --- | --- | --- | --- |
| 1 | 7 张表 | **8 张**（加 `change_settings`） | 采集设置是结构化整体（目录清单/排除模式/保留期/配额），拆进 `sa_system_config` 的 key/value 要拆十几行，校验与回滚都更难；独立表还支持「按 agent 配置」 |
| 2 | 路由前缀 `/api/v1/change` | `/api/v1/monitor/change` | 与既有监控模块同命名空间，权限标识统一 `monitor:change:*` |
| 3 | 详情路径 `/changes/:id` | `/monitor/change/events/:id?agentId=…` | 事件 ID 只在 agent 内唯一（复合主键），必须同时给 agentId；路径里把静态段与参数段分层避免 Gin 匹配歧义 |
| 4 | P4 引入 fsnotify 实时通道 | **已引入**（v1.9.0，纯 Go 无 CGO） | 初版为省依赖未引入，导致「改完 /etc/hosts 当场刷新看不到」；补 fsnotify 后实测 4 秒入库（200ms 防抖 + 全量扫描） |
| 5 | S1 硬降级 | 已有 `Mode=shadow/MaxWrites=0/AutoTools=nil`，**再补 `changeDeniedTools` 显式拒绝写工具** | 只靠 mode 不够：执行器是外部组件，一旦它没正确解读 mode，「改一个配置文件」就成了一条远程触发写操作的路径 |
| 6 | 变更信号由 `ingest.go` 自读 `ec_signal_queue` | **改为 `ChangeSink` 回调** | `drainQueue` 读完即删，两个消费者读同一张队列表会互相抢数据（先读到的删掉，后读到的看不到）。回调保证一条信号只读一次再分发 |

### 11.4 上线前必须人工确认

1. **Agent 需以 root 运行**：crontab、sudoers、dpkg 日志都要读权限；非 root 时这些源会整体缺失（不报 0，报缺失）。
2. **`/etc/sudoers` 可读**：部分加固系统设了 440 + 特殊属主，需确认 agent 进程能读，否则 `sudo`/`nopassword` 标签缺失。
3. **快照目录**：`<data>/change/snapshots` 需与附件目录同级且有足够空间（默认保留 30 天）。
4. **升级顺序**：先升 webserver（建表 + 菜单），再升 Agent（补 fields/labels）。旧 Agent 上报的证据缺 `changeKind`，中心侧会按 fingerprint 前缀回退推导，不会报错。

### 11.5 采集配置对齐（OpsMini 全量）

> 2026-12-14 第二轮：把「6 源独立开关 / 独立周期 / 默认排除 6 条 / 中心设置下发」四项与 OpsMini 对齐。

| # | 对齐项 | OpsMini 做法 | 我方实现 |
| --- | --- | --- | --- |
| 1 | 6 源独立开关 | `Config.File/Package/Service/Account/Firewall/Cron` 各自 `Enabled`，设置页 6 个 switch | `perception.Options.Sources map[string]bool`（key=config/package/service/account/firewall/cron，缺省全开）；`sourceEnabled()` 在每个调度循环里判断；中心 `change.Settings.Sources` 同构；前端设置面板 6 个 el-switch |
| 2 | 独立周期 | file 5m+fsnotify、service 60s、account 30s、cron 60s、firewall 5m、pkg 日志 30s+快照 30m | `Options` 增 `ServiceInterval/AccountInterval/CronInterval/FirewallInterval/PackageInterval/PkgLogInterval`；`worker.go` 的单一 ticker 拆为 `runFileLoop` + 每源一个 `runSnapshotLoop`（独立 goroutine + timer） |
| 3 | 默认排除噪音 6 条 | `FileConfig.IgnoreGlobs` 默认 `/etc/mtab`、`/etc/ld.so.cache`、`/etc/adjtime`、`/etc/resolv.conf`、`/etc/hosts.allow`、`/etc/hosts.deny` | Agent 侧 `defaultExcludeGlobs`（`exclude.go` 的 `isExcluded`，支持 `**`）+ 中心 `change.defaultExcludeGlobs`；**注意符号链接分支也要判排除**（`/etc/mtab`、`/etc/resolv.conf` 是 symlink，实测曾绕过） |
| 4 | 中心设置下发 Agent | 单机设置本地保存后 `Reload()` 重建 watcher | **新增 proto `ChangeSettings`（`ServerMessage` 字段 7）** + Collector `RequestChangeSettings` + HTTP `POST /api/v1/agents/{id}/change-settings` + webserver `changeSettingsPusher`（保存后异步推送所有在线 Agent）+ Agent `applyChangeSettings` 热更新（`atomic.Pointer[Options]`，不重建 goroutine） |

**新增/改动文件**：

| 模块 | 文件 | 说明 |
| --- | --- | --- |
| 协议 | `server/api/proto/collector/v1/collector.proto` | `ChangeSettings` 消息 + `ServerMessage.change_settings = 7`（只增字段，向后兼容） |
| 协议 | `server/api/proto/collector/v1/*.pb.go`、`client/collector/v1/*.pb.go` | 两端重新生成 |
| Collector | `server/internal/collector/change_settings.go` | `RequestChangeSettings`（投递 ServerMessage，5s 超时） |
| Collector | `server/internal/api/http.go` | `POST /api/v1/agents/{id}/change-settings` |
| Agent | `client/internal/perception/worker.go` | `Options` 扩字段、`atomic.Pointer` 配置、每源独立调度循环、`UpdateOptions` 热更新 |
| Agent | `client/internal/perception/exclude.go` | `matchGlob`（`**`）+ `isExcluded`（默认噪音 + 用户追加） |
| Agent | `client/internal/perception/watch_linux.go` | `Realtime` 开关生效、`WatchDirs` 来自下发 |
| Agent | `client/internal/transport/grpc.go` | `inbound` 结构统一分发 scan / changeSettings；`applyChangeSettings` |
| 中心 | `webserver/internal/change/config.go` | `Settings.Sources`、`defaultExcludeGlobs`、`defaultSourceSwitches` |
| 中心 | `webserver/internal/app/change_wire.go` | `changeSettingsPusher`（查 `agents.last_heartbeat_at` 近 5 分钟在线主机 → POST） |
| 中心 | `webserver/api/v1/change.go`、`internal/app/app.go` | `SaveSettings` 保存后异步下发 |
| 前端 | `web/src/api/change/types.ts`、`ChangeIgnorePanel.vue` | `sources` 字段 + 6 个开关 |

**实测验证（.18，2026-12-14 22:49–22:51）**：
- `worker started (file=5m0s service=1m0s account=30s firewall=5m0s pkg=5m0s pkglog=30s)` —— 独立周期生效；
- 下发 `disabled_sources:["firewall"]` → 日志 `applied change settings ... firewall:false ... exclude=7`；
- 下发默认设置（revision=2）→ `firewall:true exclude=6`；
- `files.json` 快照 3243 条，`/etc/mtab`、`/etc/resolv.conf` 等 6 项均不在快照中（默认排除生效）；
- `changeSettingsPusher.Push` 单测：`pushed=2 failed=0`（`.18` + 本机 Windows Agent）。

### 11.6 「分析」与「详情」对齐（2026-12-14 23:10）

**问题**：列表里「分析」原来只是一个 tooltip（悬停显示复核理由），点击无动作；而「详情」打开变更详情抽屉 —— 用户感觉两者内容一样。OpsMini 的两个入口职责不同：

| 入口 | OpsMini 打开什么 | 内容 |
| --- | --- | --- |
| **分析** | 事件中心的**事件详情** | 判定（判断正确 / 误报 / 我来接管 / 忽略 / 已处置）、处置动作、关联信号列表、动作链、AI 分析、相关变更 |
| **详情** | **变更详情** | 类型 / 时间、复核理由、影响对比（前后窗口）、diff 正文、忽略此类变更、回滚到变更前 |

**对齐实现**：

| 层 | 改动 |
| --- | --- |
| 关联查询 | `change.IncidentLookup` 接口 + `app.changeIncidentFinder`：按 `ec_signals (agent_id, subject, family='change')` 取每个对象最近一条带 `incident_id` 的信号（`DISTINCT ON (subject) ORDER BY observed_at DESC`）。不用 ID 直接关联的原因：`change_events.id` 是内容哈希（chg_xxx），`ec_signals.id` 是 Agent 随机 ID，两者无共同值；`object_key == subject` 才是稳定连接点 |
| 后端 | `change.Service.Detail` 填充 `IncidentID`；新增 `Service.IncidentIDs(events)` 批量反查；API 列表项与详情返回 `incidentId` |
| 前端 | 列表「分析」按钮改为 `@click` 打开 `IncidentDetailDialog`（事件详情，含判定/处置/关联信号/动作链）；无关联事件时禁用并提示；`ChangeDetailDrawer` 复核理由卡头也加「分析」入口 |

**验证**：`changeIncidentFinder.IncidentIDs` 对最近 5 条变更 5/5 命中（`iptables → e5db6d0a…`、`/etc/cups/subscriptions.conf → a730b9ff…` 等）。

**当前仍与 OpsMini 不同的点**（非阻塞）：
- OpsMini 的「分析」弹窗内还有「相关变更（最近 30 分钟）」区块；我们的「相关变更」在变更详情抽屉里，事件详情弹窗内暂未嵌入（可按 incident.subject 反查 change API 补上）。
- OpsMini 变更详情底部有「忽略此类变更」快捷按钮（带预填对象路径）；我们的「忽略规则」入口在列表页顶部，详情内暂未加预填入口。

### 11.7 定时任务采集与攻击链关联对齐（2026-12-14 23:15）

**问题 1：定时任务一直是空白（0 条）**
- 根因：我们之前把 `systemctl list-timers` 的存在性记成 `timer:<unit>=present`（为去噪把 NEXT/LEFT 动态时间排除掉了），
  结果 timer 执行后快照永远不变 → 变更列表恒为 0 条。
- OpsMini 做法：cron 源里把 timers 压缩成 `timerIdentity`（**只保留从 `.timer` 开始的字段**：`xxx.timer xxx.service`，
  去掉 NEXT/LEFT/LAST/PASSED），**保留输出顺序**整体作为一个条目 `systemd-timers` 参与 diff；
  timer 执行后按 NEXT 重新排序，顺序变化即产生变更（+N −M 有文本 diff）。
- 我方修复：
  1. 把 systemd timers 从 `services` 源（kind=service）移到 `cron` 源（kind=cron），对齐 OpsMini 的类型归属；
  2. 新增 `timerIdentity()`（`sources_extra_linux.go`），快照 key 固定为 `systemd-timers`；
  3. 通用 `diff()` 的 `changed` 分支补 `MakeDiff`（added/removed/body/truncated），services/accounts/firewall/cron 都能看到具体改了哪行。

**问题 2：事件中心与变更的关联**
- 已有：变更信号 → `ec_signals`（subject == object_key, family='change'）→ `ec_incidents`；
  列表/详情返回 `incidentId`，点「分析」打开 `IncidentDetailDialog`。
- 缺失：**攻击链（campaign）** 未接 change —— `stageOfFamily` 没有 `change`，变更永远不会被并入攻击链。
- 对齐 OpsMini（`sentinel/campaign.go` 的 `attachChange`）：
  - `Campaigner` 加 `ChangeStage func(Incident) (string, bool)` 钩子（app 层注入：查 `LatestByObject` + `ReviewFor` → `change.ChainStage`）；
  - `Attach` 遇到 `FamilyChange` 走单独的 `attachChange`：**只并入已有攻击链、永不新建**；
    三个条件缺一不可：① 复核 suspicious 且对象是持久化机制（ChainStage 返回 persistence）；② 链上已含 execution 或 c2；③ 窗口 1 小时（通用 2 小时）；
  - `changeAffinity` 打分：基础 0.4 + 15 分钟内 +0.2 / 1 小时内 +0.1 + 共享指标（同对象 / 同 token / 同路径根）+0.2，阈值 0.45（最高 0.8）。
  - API 列表/详情返回 `campaignId`；前端判定列显示「已并入攻击链」标签（详情抽屉同步）。

**验证**：
- `.18` 重启后 `cron` 快照 12 条、含 `systemd-timers`（`anacron.timer anacron.service` 等），23:14:17 入库 `cron 新增：systemd-timers`；
- `changeAffinity` 单测：10 分钟内 0.60 / 同对象 0.80 / 2 小时前 0.40（不达阈值）/ 共享路径根 0.80，全部通过；
- 库内现有 2 条 `c2` 攻击链（`18:36`、`19:46`，已超 1 小时窗口），暂无可并入的新变更——逻辑就绪，等下一次「可疑持久化变更 + 活跃攻击链」出现即自动并入。

### 11.8 服务采集对齐（2026-12-14 23:18）

**问题**：我们服务变更只有 8 条（cups / cups-browsed / meerkat-agent / telegraf），OpsMini 有 anacron / NetworkManager-dispatcher / packagekit / telegraf / meerkat-agent 等 15+ 条。

**三个根因**：

| # | 根因 | 证据 | 修复 |
| --- | --- | --- | --- |
| 1 | `systemctl show` 多单元输出的段内顺序是 `Type` → `Id` → `ActiveEnterTimestampMonotonic`，旧解析按「遇到 Id 才认领后续字段」单趟扫描，**Type 与 ts 全被丢弃** | `anacron.service = inactive.dead`（无 `@ts`） | 新增 `parseShowProps`：按空行分段，段内先收集键值再用该段 Id 归属 |
| 2 | `systemctl list-units --all` 只列「已加载进内存」的单元，`NetworkManager-dispatcher` / `packagekit` 等未 loaded 的服务**不在其中** | `list-units | grep -c` = 0，`list-unit-files` 有 | 用 `list-unit-files --type=service` 补充（跳过 `disabled`） |
| 3 | 模板单元（`apport-forward@.service`）混入批量 `show` 参数，`systemctl` 整条报错「neither a valid invocation ID nor unit name」，**一次失败全部退化**为纯状态对比 | 手动 216 unit show 报错 | 跳过 `@.service` 结尾的模板单元 |

**附带对齐**：
- `lowNoiseUnit` 去掉 `crond.service`（OpsMini 只过滤 `cron.service`）；
- 通用 `diff()` 按类型补默认操作者归因 `defaultActorFor`：service→`system/systemd`、firewall→`system/firewall`、cron→`system/cron`、package→`package_manager`，与 OpsMini 一致（之前全是「未知」，还会误加复核的「无法确认操作者 +0.25」权重，导致服务重启被判可疑 0.55）。

**验证（.18，23:18）**：
- `services.json` 200 条（原 131）；`anacron.service = inactive.dead@53700220082`（ts 生效）；带 `@` 111 条；模板单元残留 0；
- `NetworkManager-dispatcher.service` / `packagekit.service` 已进快照；
- 首次补全产生 101 条「服务新增」（`rc.service`、`spice-vdagentd` 等）—— 这是一次性的快照补全基线，不是误报。

### 11.9 六种变更源全量对齐审计（2026-12-14 23:22）

逐文件对比 `opsmini-main/internal/change/source_*.go` 与 `client/internal/perception/` 的六个采集源：

| 源 | 对齐状态 | 本轮修复内容 |
| --- | --- | --- |
| **配置**（file） | ✅ 一致 | fsnotify 实时（200ms 防抖）+ 5m 周期、脱敏后 diff、默认排除 6 条、2MB 上限。差异：我们 watchDirs 多 `/var/spool/cron/crontabs`、`/root/.ssh/authorized_keys`（覆盖 OpsMini 靠 file 源覆盖不到的位置） |
| **服务**（service） | ✅ 一致（上轮已对齐） | 60s；list-units + list-unit-files 补全；`parseShowProps` 修 ts 丢失；模板单元跳过；actor=`system/systemd` |
| **定时任务**（cron） | ✅ 本轮对齐 | ① cron 文件**存脱敏全文**（原为 hash）→ 可产出 diff 正文；② `derivedLabels` 推断 `suspicious_command` / `every_minute` 标签（对齐 OpsMini `cronLabels`）；③ systemd-timers 用 `timerIdentity`（上轮已做） |
| **防火墙**（firewall） | ⚠️→✅ 本轮重写 | ① `cleanLines` 去 `[n:n]` 计数器与 `#` 注释（iptables-save 的 `# Generated ... on <time>` 每轮都变 → 之前每 5 分钟一次假变更）；② 按优先级尝试 iptables-save / nft / ufw / firewalld 取第一个可用；③ 存清理后的**规则文本**（原为 hash）→ 可产出 diff；④ key=tool（`iptables`/`nftables`/`ufw`/`firewalld`） |
| **账号**（account） | ⚠️→✅ 本轮重写 | ① 采集 `/etc/passwd`、`/etc/group`、`/etc/sudoers`、`/etc/sudoers.d/*` 的**脱敏全文**（原仅 passwd 摘要 `uid:gid:shell`）；② `/etc/shadow`、`/etc/gshadow` 只记 `size:mtime` 元数据（**不读内容**，符合硬黑名单，OpsMini 是读内容后存占位符）；③ `derivedLabels` 推断 `sudo` / `nopasswd` / `group:sudo` 等标签；④ 移除账号源里的 `authorized_keys`（文件源已覆盖，避免重复信号） |
| **软件包**（package） | ⚠️→✅ 本轮对齐 | ① `parsePkgLogLine` 支持 dpkg 的 `from → to` 与 dnf 的大写 `Upgraded/Installed/Erased`（原只认小写 dpkg）；② pkglog 快照 key 去掉 `pkg:` 前缀（对齐 OpsMini 纯包名）；③ packages 清单快照改为 **silent**（只更新基线不产信号）+ 周期 30m（对齐 OpsMini `snapshotPackages`） |

**通用 diff 增强**：
- `added` 分支补 `MakeDiff("", new)` —— 新增服务/账号/定时任务/包都能看到正文（之前只给「新增了 X」）；
- `mergedLabels` / `derivedLabels` 按类型与内容推断语义标签（账号 sudo/nopasswd/group:xxx、cron suspicious_command/every_minute）。

**验证（.18，23:22 部署后快照）**：
- `firewall.json` 1 条：`iptables = *nat...`（清理后的规则文本）
- `accounts.json` 6 条：`account:/etc/passwd`、`account:/etc/group`、`account:/etc/sudoers`、`account:/etc/sudoers.d/README`、`meta:/etc/shadow`、`meta:/etc/gshadow`
- `cron.json` 12 条：cron 文件为脱敏全文
- 格式迁移产生一次性信号（旧 `user:xxx` 摘要 → `account:/etc/passwd` 全文；cron hash → 全文），属正常迁移噪音

### 11.10 Windows 平台六源补齐（2026-12-14 23:49）

**修复前现状**：Windows 只有 `services`（Get-Service 状态）与 `packages`（注册表卸载键）两个源，其余四类为占位/缺失：

| 源 | Linux | Windows（修复前） |
| --- | --- | --- |
| 配置 file | ✅ collect_files.go | ❌ `collectFiles` 返回 nil 占位 |
| 软件包 package | ✅ pkglog + packages 快照 | ✅ 简化版（key 带 `pkg:` 前缀） |
| 服务 service | ✅ | ✅ 简化版（只有状态，无 ts 抓重启） |
| 账号 account | ✅ | ❌ |
| 防火墙 firewall | ✅ | ❌ |
| 定时任务 cron | ✅ | ❌ |
| 实时通道 | ✅ fsnotify | ❌ 空实现 |

**本轮补齐（Windows 六源一一对应）**：

| 源 | 实现 | 快照内容 |
| --- | --- | --- |
| 文件 | `collect_files_windows.go`：监视 `%SystemRoot%\System32\drivers\etc`、`%ProgramData%\ssh`、`%ProgramFiles%\OpenSSH`；哈希进快照 + 脱敏正文进 contentStore + MakeDiff | 7 条（hosts、services、sshd_config…） |
| 账号 | `Get-LocalUser`（Name=Enabled）+ `Get-LocalGroupMember Administrators`（Name=member） | 9 条 |
| 防火墙 | `Get-NetFirewallProfile`（各 profile 开关）+ `Get-NetFirewallRule`（Enabled=True，DisplayName=Direction\|Action） | 324 条 |
| 定时任务 | `Get-ScheduledTask`（非 Disabled）：`task:<Path><Name>=State\|动作命令` | 220 条 |
| 服务 | `Get-CimInstance Win32_Service` → `Name=State@ProcessId`（PID 变即重启，等价 Linux 的 `ActiveEnterTimestampMonotonic`） | 312 条 |
| 软件包 | 注册表卸载键 → `DisplayName=Version`（去 `pkg:` 前缀） | 101 条（中文正常，UTF-8 prelude 已生效） |
| 实时通道 | `watch_windows.go`：fsnotify 监听 2 个目录，200ms 防抖 | `filewatch started (2 dirs)` |

**顺带修复**：通用 diff 的 summary 信号补 `changeKind` 证据 —— 之前不带，中心侧按 fingerprint 前缀推断失败回退成 `config`，一条「系统服务本轮共 312 处变更」被归进配置类，按类型筛选会漏掉。

**验证（本机 Windows agent，23:48–23:49）**：
- 日志：`worker started (file=5m service=1m account=30s firewall=5m pkg=30m pkglog=30s)`、
  `source files baseline recorded (7 items)`、`accounts (9)`、`firewall (324)`、`cron (220)`、`filewatch started (2 dirs)`
- 库内 `loca-windows`：service 79、package 61、config 1（其余为基线，不产信号）
- Linux 侧同步重新编译部署（.18）

**已知限制（Windows 暂无）**：登录日志解析（走 EventLog，`authWatchSupported=false`）、网络外联检测（netwatch 为空实现）。

---

## 附录：OpsMini 变更模块文件清单（4511 行，含 6 个测试文件）

```
anchor_test.go      chain.go        chain_test.go    config.go
correlate.go        diff.go         glob.go          glob_test.go
helpers.go          model.go        pkg_offset_test.go
review.go           review_test.go  sanitize.go      snapshot.go
source_account.go   source_cron.go  source_file.go   source_firewall.go
source_pkg.go       source_service.go
store.go            timeline.go     timeline_test.go watch.go
window.go           window_test.go
```

移植时**建议保留测试文件**（`anchor_test.go` / `chain_test.go` / `glob_test.go` / `pkg_offset_test.go` / `review_test.go` / `timeline_test.go` / `window_test.go`），它们固化了哈希链、glob `**` 语义、包 offset、权重表、时间轴分桶、窗口判定的边界行为——这些正是移植最容易走样的地方。
