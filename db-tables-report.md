# 数据库表巡检报告

- 生成时间：2026-10-12 22:14:15
- 数据源：localhost:5432/postgres (user=postgres)
- 工作区：`C:\Users\Administrator\Desktop\monitor`（扫描源文件 581 个）
- 表数量：50 张，数据总行数：2940

## 一、结论速览

- 空表：**8** 张
- 代码零引用：**6** 张
- 清理候选（空表 **且** 零引用）：**0** 张

### 清理候选（空表 + 零引用，可直接删）

没有「空表 + 零引用」的表，无需清理。

### 只被声明、没有读写路径（疑似清理候选：功能规划过但没接上）

（无）

### 空表但确有读写引用（在用但暂无数据，不要删）

- `agent_ip_histories`：0 行，引用 2 次（server(2)）
- `audit_records`：0 行，引用 4 次（server(4)）
- `config_documents`：0 行，引用 4 次（server(4)）
- `docker_container_states`：0 行，引用 10 次（server(5)、webserver(5)）
- `maintenance_windows`：0 行，引用 15 次（webserver(9)、server(6)）
- `sa_system_notice_read`：0 行，引用 9 次（webserver(9)）
- `sa_system_role_dept`：0 行，引用 14 次（database(8)、webserver(6)）
- `service_probe_states`：0 行，引用 10 次（server(5)、webserver(5)）

### 有数据但代码零引用（先确认无人再写，再决定）

- `t_history_record`：30 行，引用 0 次（—）
- `t_memory_detail`：55 行，引用 0 次（—）
- `t_system_document`：5 行，引用 0 次（—）
- `t_system_model`：8 行，引用 0 次（—）
- `t_system_setting`：2 行，引用 0 次（—）
- `t_system_user`：6 行，引用 0 次（—）


> 扫描已跳过目录：Meerkat（含隐藏目录）。这些目录里的表名出现不计入引用数。

> 引用统计的口径：既统计表名字面量（GORM 的 `TableName()`、原生 SQL、脚本），
> 也统计由表名推导出的 GORM 默认模型名（如 `outbox_events` ↔ `OutboxEvent`）——
> Collector 侧的模型没写 `TableName()`，只看字面量会把正在高频读写的表误判成零引用。

## 二、全部表清单

| 表名 | 行数 | 列 | 索引 | 代码引用 | 主要引用方 | 结论 |
| --- | ---: | ---: | ---: | ---: | --- | --- |
| `agent_ip_histories` | 0 | 5 | 3 | 2 | server(2) | 在用(空) |
| `agents` | 2 | 45 | 10 | 189 | webserver(104)、web(43)、server(31)、project-idea-v3.md(10)、client(1) | 正常 |
| `alert_events` | 263 | 10 | 5 | 22 | webserver(20)、web(2) | 正常 |
| `alert_rules` | 4 | 20 | 6 | 86 | webserver(64)、web(15)、server(6)、project-idea-v3.md(1) | 正常 |
| `alerts` | 13 | 21 | 9 | 133 | webserver(109)、server(12)、web(10)、project-idea-v3.md(2) | 正常 |
| `audit_records` | 0 | 7 | 5 | 4 | server(4) | 在用(空) |
| `config_documents` | 0 | 7 | 4 | 4 | server(4) | 在用(空) |
| `dangerous_commands` | 10 | 8 | 1 | 40 | webserver(25)、web(15) | 正常 |
| `docker_container_states` | 0 | 7 | 5 | 10 | server(5)、webserver(5) | 在用(空) |
| `maintenance_windows` | 0 | 8 | 5 | 15 | webserver(9)、server(6) | 在用(空) |
| `metric_receipts` | 77 | 4 | 2 | 15 | server(8)、webserver(5)、web(2) | 正常 |
| `outbox_events` | 444 | 7 | 5 | 9 | server(9) | 正常 |
| `rdp_sessions` | 192 | 15 | 1 | 27 | webserver(27) | 正常 |
| `remote_endpoints` | 4 | 15 | 2 | 30 | webserver(27)、web(3) | 正常 |
| `sa_job` | 5 | 15 | 1 | 14 | database(8)、webserver(6) | 正常 |
| `sa_job_log` | 65 | 8 | 1 | 30 | database(24)、webserver(6) | 正常 |
| `sa_system_attachment` | 2 | 18 | 3 | 24 | database(15)、webserver(9) | 正常 |
| `sa_system_category` | 5 | 12 | 2 | 21 | database(11)、webserver(10) | 正常 |
| `sa_system_config` | 10 | 14 | 2 | 85 | database(68)、webserver(17) | 正常 |
| `sa_system_config_group` | 3 | 9 | 1 | 16 | database(8)、webserver(8) | 正常 |
| `sa_system_dept` | 5 | 15 | 3 | 39 | database(25)、webserver(14) | 正常 |
| `sa_system_dict_data` | 14 | 15 | 2 | 48 | database(33)、webserver(15) | 正常 |
| `sa_system_dict_type` | 6 | 10 | 2 | 26 | database(13)、webserver(13) | 正常 |
| `sa_system_login_log` | 242 | 15 | 2 | 53 | database(40)、webserver(12)、web(1) | 正常 |
| `sa_system_menu` | 104 | 29 | 3 | 256 | database(134)、webserver(122) | 正常 |
| `sa_system_meta` | 1 | 4 | 1 | 22 | webserver(22) | 正常 |
| `sa_system_notice` | 2 | 18 | 1 | 15 | webserver(11)、database(4) | 正常 |
| `sa_system_notice_read` | 0 | 5 | 2 | 9 | webserver(9) | 在用(空) |
| `sa_system_oper_log` | 866 | 23 | 3 | 245 | database(229)、webserver(16) | 正常 |
| `sa_system_post` | 5 | 12 | 2 | 21 | database(11)、webserver(10) | 正常 |
| `sa_system_refresh_token` | 196 | 12 | 5 | 22 | webserver(22) | 正常 |
| `sa_system_role` | 3 | 15 | 3 | 32 | webserver(19)、database(13) | 正常 |
| `sa_system_role_dept` | 0 | 3 | 2 | 14 | database(8)、webserver(6) | 在用(空) |
| `sa_system_role_menu` | 133 | 3 | 3 | 90 | database(74)、webserver(16) | 正常 |
| `sa_system_tenant` | 1 | 19 | 1 | 13 | database(8)、webserver(5) | 正常 |
| `sa_system_user` | 7 | 21 | 4 | 49 | webserver(25)、database(24) | 正常 |
| `sa_system_user_dept` | 1 | 9 | 2 | 22 | database(14)、webserver(8) | 正常 |
| `sa_system_user_menu` | 8 | 14 | 2 | 22 | webserver(14)、database(7)、web(1) | 正常 |
| `sa_system_user_post` | 2 | 10 | 2 | 24 | database(14)、webserver(10) | 正常 |
| `sa_system_user_role` | 4 | 10 | 3 | 36 | database(24)、webserver(12) | 正常 |
| `sa_system_user_tenant` | 1 | 12 | 2 | 28 | database(20)、webserver(8) | 正常 |
| `service_probe_states` | 0 | 9 | 5 | 10 | server(5)、webserver(5) | 在用(空) |
| `ssh_commands` | 21 | 5 | 2 | 17 | webserver(12)、web(5) | 正常 |
| `ssh_sessions` | 113 | 12 | 1 | 30 | webserver(20)、web(10) | 正常 |
| `t_history_record` | 30 | 5 | 1 | 0 | — | 有数据/无引用 |
| `t_memory_detail` | 55 | 5 | 1 | 0 | — | 有数据/无引用 |
| `t_system_document` | 5 | 7 | 1 | 0 | — | 有数据/无引用 |
| `t_system_model` | 8 | 7 | 1 | 0 | — | 有数据/无引用 |
| `t_system_setting` | 2 | 4 | 1 | 0 | — | 有数据/无引用 |
| `t_system_user` | 6 | 9 | 1 | 0 | — | 有数据/无引用 |

## 三、逐表明细

### `agent_ip_histories`

- 行数：空表 
- 代码引用：2 次（server(2)）
- 结论：在用但当前无数据：代码有读写引用，不能删

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('agent_ip_histories_id_seq'::regclass) |
| `agent_id` | character varying | YES |  |
| `ip_address` | character varying | YES |  |
| `first_seen` | timestamp with time zone | YES |  |
| `last_seen` | timestamp with time zone | YES |  |

索引：

- [主键] `agent_ip_histories_pkey`：`CREATE UNIQUE INDEX agent_ip_histories_pkey ON public.agent_ip_histories USING btree (id)`
- [普通] `idx_agent_ip_histories_agent_id`：`CREATE INDEX idx_agent_ip_histories_agent_id ON public.agent_ip_histories USING btree (agent_id)`
- [普通] `idx_agent_ip_histories_ip_address`：`CREATE INDEX idx_agent_ip_histories_ip_address ON public.agent_ip_histories USING btree (ip_address)`

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `server/internal/state/store.go:88` — type AgentIPHistory struct {
- [struct] `server/internal/state/store.go:267` — &Agent{}, &AgentIPHistory{}, &ServiceProbeState{}, &DockerContainerState{},

### `agents`

- 行数：2 行 
- 代码引用：189 次（webserver(104)、web(43)、server(31)、project-idea-v3.md(10)、client(1)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | character varying | NO |  |
| `hostname` | character varying | YES |  |
| `last_heartbeat_at` | timestamp with time zone | YES |  |
| `last_metric_at` | timestamp with time zone | YES |  |
| `last_sequence` | bigint | YES |  |
| `created_at` | timestamp with time zone | YES |  |
| `updated_at` | timestamp with time zone | YES |  |
| `current_ip` | character varying | YES |  |
| `os` | character varying | YES |  |
| `architecture` | character varying | YES |  |
| `environment` | character varying | YES |  |
| `site` | character varying | YES |  |
| `role` | character varying | YES |  |
| `labels_json` | jsonb | YES |  |
| `agent_version` | character varying | YES |  |
| `telegraf_version` | character varying | YES |  |
| `config_version` | character varying | YES |  |
| `boot_id` | character varying | YES |  |
| `online_state` | character varying | YES |  |
| `telegraf_state` | character varying | YES |  |
| `last_telegraf_metric` | timestamp with time zone | YES |  |
| `queue_bytes` | bigint | YES |  |
| `dropped_batches` | bigint | YES |  |
| `telegraf_running` | boolean | YES |  |
| `telegraf_pid` | bigint | YES |  |
| `agent_started_at` | timestamp with time zone | YES |  |
| `agent_memory_bytes` | bigint | YES |  |
| `agent_goroutines` | bigint | YES |  |
| `queue_capacity_bytes` | bigint | YES |  |
| `queue_usage_percent` | numeric | YES |  |
| `queue_alert_level` | text | YES |  |
| `os_version` | text | YES |  |
| `system_time` | timestamp with time zone | YES |  |
| `memory_total_bytes` | bigint | YES |  |
| `memory_used_bytes` | bigint | YES |  |
| `process_count` | bigint | YES |  |
| `listening_port_count` | bigint | YES |  |
| `load1` | numeric | YES |  |
| `system_uptime_seconds` | bigint | YES |  |
| `cpu_model` | character varying | YES |  |
| `physical_cpu_cores` | bigint | YES |  |
| `logical_cpu_cores` | bigint | YES |  |
| `hardware_temperature_c` | numeric | YES |  |
| `processes_json` | jsonb | YES |  |
| `temperatures_json` | jsonb | YES |  |

索引：

- [主键] `agents_pkey`：`CREATE UNIQUE INDEX agents_pkey ON public.agents USING btree (id)`
- [普通] `idx_agents_boot_id`：`CREATE INDEX idx_agents_boot_id ON public.agents USING btree (boot_id)`
- [普通] `idx_agents_environment`：`CREATE INDEX idx_agents_environment ON public.agents USING btree (environment)`
- [普通] `idx_agents_last_heartbeat_at`：`CREATE INDEX idx_agents_last_heartbeat_at ON public.agents USING btree (last_heartbeat_at)`
- [普通] `idx_agents_last_metric_at`：`CREATE INDEX idx_agents_last_metric_at ON public.agents USING btree (last_metric_at)`
- [普通] `idx_agents_last_telegraf_metric`：`CREATE INDEX idx_agents_last_telegraf_metric ON public.agents USING btree (last_telegraf_metric)`
- [普通] `idx_agents_online_state`：`CREATE INDEX idx_agents_online_state ON public.agents USING btree (online_state)`
- [普通] `idx_agents_role`：`CREATE INDEX idx_agents_role ON public.agents USING btree (role)`
- [普通] `idx_agents_site`：`CREATE INDEX idx_agents_site ON public.agents USING btree (site)`
- [普通] `idx_agents_telegraf_state`：`CREATE INDEX idx_agents_telegraf_state ON public.agents USING btree (telegraf_state)`

样本行：

| id | hostname | last_heartbeat_at | last_metric_at | last_sequence | created_at | updated_at | current_ip | os | architecture | environment | site | role | labels_json | agent_version | telegraf_version | config_version | boot_id | online_state | telegraf_state | last_telegraf_metric | queue_bytes | dropped_batches | telegraf_running | telegraf_pid | agent_started_at | agent_memory_bytes | agent_goroutines | queue_capacity_bytes | queue_usage_percent | queue_alert_level | os_version | system_time | memory_total_bytes | memory_used_bytes | process_count | listening_port_count | load1 | system_uptime_seconds | cpu_model | physical_cpu_cores | logical_cpu_cores | hardware_temperature_c | processes_json | temperatures_json |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| loca-ubuntu16 | vm3-virtual-machine | 2026-10-11 22:45:34 | 2026-10-11 22:45:28 | 0 | 2026-10-07 18:25:33 | 2026-10-12 20:57:27 | 192.168.1.18 | linux | amd64 | dev | local | ubuntu | <57 字节> | dev | Telegraf 1.40.1 (git: HEAD@26b8f447) | local-2 | d6913e12f47bb2bdffea8de7d2166040 | offline | healthy | 2026-10-11 22:45:29 | 0 | 0 | true | 5103 | 2026-10-11 18:03:41 | 3792960 | 17 | 1073741824 | 0 | normal | Linux 5.15.0-139-generic | 2026-10-11 22:45:11 | 8285822976 | 2524082176 | 417 | 17 | 0.1 | 17298 | Intel(R) Core(TM) i5-8400 CPU @ 2.80GHz | 2 | 2 | 0 | <24705 字节> | <2 字节> |
| loca-windows | DESKTOP-PQ5PGJI | 2026-10-12 22:14:10 | 2026-10-12 22:14:08 | 0 | 2026-10-07 20:26:12 | 2026-10-12 22:14:10 | 192.168.1.14 | windows | amd64 | test | local | windows | <59 字节> | dev | Telegraf 1.40.1 (git: HEAD@26b8f447) | local-1 | ec3bfa61209b49f90cb6a357707f5af3 | online | healthy | 2026-10-12 22:14:08 | 0 | 0 | true | 26388 | 2026-10-12 20:57:00 | 2311752 | 17 | 1073741824 | 0 | normal | Windows 10.0.26100 | 2026-10-12 22:14:05 | 34299617280 | 25513467904 | 287 | 59 | 0 | 0 | Intel(R) Core(TM) i5-8400 CPU @ 2.80GHz | 6 | 6 | 0 | <18716 字节> | <2 字节> |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `client/configs/agent.yaml:4` — # restart or redeploy on the same host keeps the same agent_id (and the same row in postgres agents).
- `project-idea-v3.md:977` — agents
- `project-idea-v3.md:994` — agents
- `project-idea-v3.md:1179` — GET /api/agents
- `project-idea-v3.md:1180` — GET /api/agents/:id
- `project-idea-v3.md:1181` — GET /api/agents/:id/status
- `project-idea-v3.md:1182` — GET /api/agents/:id/services
- `project-idea-v3.md:1183` — GET /api/agents/:id/config

### `alert_events`

- 行数：263 行 
- 代码引用：22 次（webserver(20)、web(2)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('alert_events_id_seq'::regclass) |
| `alert_id` | bigint | YES |  |
| `agent_id` | character varying | YES |  |
| `metric_key` | character varying | YES |  |
| `event` | character varying | YES |  |
| `from_state` | character varying | YES |  |
| `to_state` | character varying | YES |  |
| `value` | numeric | YES |  |
| `message` | text | YES |  |
| `created_at` | timestamp with time zone | YES |  |

索引：

- [主键] `alert_events_pkey`：`CREATE UNIQUE INDEX alert_events_pkey ON public.alert_events USING btree (id)`
- [普通] `idx_alert_events_agent_id`：`CREATE INDEX idx_alert_events_agent_id ON public.alert_events USING btree (agent_id)`
- [普通] `idx_alert_events_alert_id`：`CREATE INDEX idx_alert_events_alert_id ON public.alert_events USING btree (alert_id)`
- [普通] `idx_alert_events_created_at`：`CREATE INDEX idx_alert_events_created_at ON public.alert_events USING btree (created_at)`
- [普通] `idx_alert_events_metric_key`：`CREATE INDEX idx_alert_events_metric_key ON public.alert_events USING btree (metric_key)`

样本行：

| id | alert_id | agent_id | metric_key | event | from_state | to_state | value | message | created_at |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 8 | loca-windows | disk_usage | fired | ok | warning | 88.34453286657265 | [2026-10-09 00:14:23] WARNING 磁盘利用率 \C: · DESKTOP-PQ5PGJI (192.168.1.15 / loca-windows)（触发告警）   指标: 磁盘利用率 88.3%（命中阈值 85.… | 2026-10-09 00:14:23 |
| 2 | 9 | loca-windows | disk_usage | fired | ok | warning | 89.37158109564777 | [2026-10-09 00:14:23] WARNING 磁盘利用率 \E: · DESKTOP-PQ5PGJI (192.168.1.15 / loca-windows)（触发告警）   指标: 磁盘利用率 89.4%（命中阈值 85.… | 2026-10-09 00:14:23 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `web/src/api/monitor/types.ts:199` — export interface AlertEvent {
- [struct] `web/src/api/monitor/types.ts:213` — events: AlertEvent[];
- `webserver/README.md:740` — \| `alert_events` 表 \| **每次跃迁、每次重申各一行**，在「详情 → 状态流转」按时间线展示 \|
- `webserver/README.md:754` — * 数据库：写入 `alerts` 表（沿用 `dedup_key` 去重，同一告警持续期间只有一行）与 `alert_events`
- `webserver/internal/app/sql/003_system_seed.sql:159` — '删除 alert_events 中超过该天数的事件；0 表示不清理', 1, 1, localtimestamp, localtimestamp),
- `webserver/internal/job/service.go:428` — // ConfigKeyAlertEventsRetentionDays 告警事件（alert_events）保留天数。
- `webserver/internal/job/service.go:446` — //   - alert_retention_events_days（M）：删除 alert_events 中 M 天前的事件；
- `webserver/internal/job/service.go:475` — result := svc.db.WithContext(ctx).Exec("DELETE FROM alert_events WHERE created_at < ?", cutoff)

### `alert_rules`

- 行数：4 行 
- 代码引用：86 次（webserver(64)、web(15)、server(6)、project-idea-v3.md(1)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('alert_rules_id_seq'::regclass) |
| `name` | character varying | YES |  |
| `metric` | character varying | YES |  |
| `warning_threshold` | numeric | YES |  |
| `critical_threshold` | numeric | YES |  |
| `trigger_cycles` | bigint | YES |  |
| `recovery_cycles` | bigint | YES |  |
| `enabled` | boolean | YES |  |
| `selector_json` | jsonb | YES |  |
| `created_at` | timestamp with time zone | YES |  |
| `updated_at` | timestamp with time zone | YES |  |
| `metric_key` | character varying | YES |  |
| `scope` | character varying | YES |  |
| `target` | character varying | YES |  |
| `for_seconds` | bigint | YES |  |
| `breach_ratio` | numeric | YES |  |
| `remind_interval_seconds` | bigint | YES |  |
| `cooldown_seconds` | bigint | YES |  |
| `params_json` | text | YES |  |
| `remind_interval_critical_seconds` | bigint | YES | 0 |

索引：

- [主键] `alert_rules_pkey`：`CREATE UNIQUE INDEX alert_rules_pkey ON public.alert_rules USING btree (id)`
- [普通] `idx_alert_rules_enabled`：`CREATE INDEX idx_alert_rules_enabled ON public.alert_rules USING btree (enabled)`
- [普通] `idx_alert_rules_metric`：`CREATE INDEX idx_alert_rules_metric ON public.alert_rules USING btree (metric)`
- [普通] `idx_alert_rules_metric_key`：`CREATE INDEX idx_alert_rules_metric_key ON public.alert_rules USING btree (metric_key)`
- [普通] `idx_alert_rules_scope`：`CREATE INDEX idx_alert_rules_scope ON public.alert_rules USING btree (scope)`
- [普通] `idx_alert_rules_target`：`CREATE INDEX idx_alert_rules_target ON public.alert_rules USING btree (target)`

样本行：

| id | name | metric | warning_threshold | critical_threshold | trigger_cycles | recovery_cycles | enabled | selector_json | created_at | updated_at | metric_key | scope | target | for_seconds | breach_ratio | remind_interval_seconds | cooldown_seconds | params_json | remind_interval_critical_seconds |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 71 |  | cpu_usage | 85 | 95 | 0 | 0 | true | <2 字节> | 2026-10-11 11:25:51 | 2026-10-11 11:25:51 | cpu_usage | global |  | 300 | 0.9 | 1800 | 600 |  | 600 |
| 72 |  | mem_usage | 15 | 95 | 0 | 0 | true | <2 字节> | 2026-10-11 11:25:51 | 2026-10-11 11:25:51 | mem_usage | global |  | 300 | 0.9 | 1800 | 600 |  | 600 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `project-idea-v3.md:982` — alert_rules
- [struct] `server/internal/api/http.go:195` — var rule state.AlertRule
- [struct] `server/internal/state/store.go:118` — type AlertRule struct {
- [struct] `server/internal/state/store.go:268` — &AlertRule{}, &Alert{}, &MaintenanceWindow{}, &AuditRecord{},
- [struct] `server/internal/state/store.go:477` — func (s *Store) CreateAlertRule(rule *AlertRule) error {
- [struct] `server/internal/state/store.go:481` — func (s *Store) ListAlertRules() ([]AlertRule, error) {
- [struct] `server/internal/state/store.go:482` — var rules []AlertRule
- [struct] `web/src/api/monitor/index.ts:7` — AlertRule,

### `alerts`

- 行数：13 行 
- 代码引用：133 次（webserver(109)、server(12)、web(10)、project-idea-v3.md(2)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('alerts_id_seq'::regclass) |
| `rule_id` | bigint | YES |  |
| `agent_id` | character varying | YES |  |
| `target_id` | character varying | YES |  |
| `dedup_key` | character varying | YES |  |
| `state` | character varying | YES |  |
| `current_value` | numeric | YES |  |
| `first_fired_at` | timestamp with time zone | YES |  |
| `recovered_at` | timestamp with time zone | YES |  |
| `acknowledged` | boolean | YES |  |
| `silenced_until` | timestamp with time zone | YES |  |
| `created_at` | timestamp with time zone | YES |  |
| `updated_at` | timestamp with time zone | YES |  |
| `metric_key` | character varying | YES |  |
| `level` | character varying | YES |  |
| `details_json` | text | YES |  |
| `last_seen_at` | timestamp with time zone | YES |  |
| `repeat_count` | bigint | YES | 0 |
| `last_repeated_at` | timestamp with time zone | YES |  |
| `closed_at` | timestamp with time zone | YES |  |
| `close_reason` | character varying | YES |  |

索引：

- [主键] `alerts_pkey`：`CREATE UNIQUE INDEX alerts_pkey ON public.alerts USING btree (id)`
- [普通] `idx_alerts_agent_id`：`CREATE INDEX idx_alerts_agent_id ON public.alerts USING btree (agent_id)`
- [普通] `idx_alerts_closed_at`：`CREATE INDEX idx_alerts_closed_at ON public.alerts USING btree (closed_at)`
- [普通] `idx_alerts_dedup_key`：`CREATE INDEX idx_alerts_dedup_key ON public.alerts USING btree (dedup_key)`
- [普通] `idx_alerts_metric_key`：`CREATE INDEX idx_alerts_metric_key ON public.alerts USING btree (metric_key)`
- [普通] `idx_alerts_rule_id`：`CREATE INDEX idx_alerts_rule_id ON public.alerts USING btree (rule_id)`
- [普通] `idx_alerts_state`：`CREATE INDEX idx_alerts_state ON public.alerts USING btree (state)`
- [普通] `idx_alerts_target_id`：`CREATE INDEX idx_alerts_target_id ON public.alerts USING btree (target_id)`
- [唯一] `uk_alerts_active`：`CREATE UNIQUE INDEX uk_alerts_active ON public.alerts USING btree (dedup_key) WHERE (closed_at IS NULL)`

样本行：

| id | rule_id | agent_id | target_id | dedup_key | state | current_value | first_fired_at | recovered_at | acknowledged | silenced_until | created_at | updated_at | metric_key | level | details_json | last_seen_at | repeat_count | last_repeated_at | closed_at | close_reason |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 36 | 74 | loca-windows | \E: | disk_usage:agent:loca-windows:\E: | warning | 89.3899353356565 | 2026-10-12 21:41:04 | NULL | false | NULL | 2026-10-12 21:41:04 | 2026-10-12 22:11:30 | disk_usage | warning | {"ts":"2026-10-12T22:11:30.4170347+08:00","event":"repeated","level":"warning","agent":{"id":"loca-windows","hostname":"… | 2026-10-12 22:11:30 | 1 | 2026-10-12 22:11:30 | NULL |  |
| 30 | 74 | loca-windows | \C: | disk_usage:agent:loca-windows:\C: | warning | 89.7276466243374 | 2026-10-11 11:41:05 | NULL | true | NULL | 2026-10-11 11:41:05 | 2026-10-12 22:08:49 | disk_usage | warning | {"ts":"2026-10-12T21:59:04.7291972+08:00","event":"repeated","level":"warning","agent":{"id":"loca-windows","hostname":"… | 2026-10-12 21:59:04 | 22 | 2026-10-12 21:59:04 | 2026-10-12 22:08:49 | acknowledged |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `project-idea-v3.md:1190` — GET /api/alerts
- `project-idea-v3.md:1191` — POST /api/alerts/rules
- `server/README_ZH.md:124` — GET  https://localhost:18080/api/v1/alerts
- `server/internal/api/http.go:28` — mux.HandleFunc("/api/v1/alerts", s.alerts)
- `server/internal/api/http.go:28` — mux.HandleFunc("/api/v1/alerts", s.alerts)
- `server/internal/api/http.go:168` — func (s *Server) alerts(w http.ResponseWriter, r *http.Request) {
- `server/internal/api/http.go:173` — alerts, err := s.store.ListAlerts()
- `server/internal/api/http.go:178` — writeJSON(w, http.StatusOK, alerts)

### `audit_records`

- 行数：空表 
- 代码引用：4 次（server(4)）
- 结论：在用但当前无数据：代码有读写引用，不能删

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('audit_records_id_seq'::regclass) |
| `actor` | character varying | YES |  |
| `action` | character varying | YES |  |
| `resource` | character varying | YES |  |
| `resource_id` | character varying | YES |  |
| `details_json` | jsonb | YES |  |
| `created_at` | timestamp with time zone | YES |  |

索引：

- [主键] `audit_records_pkey`：`CREATE UNIQUE INDEX audit_records_pkey ON public.audit_records USING btree (id)`
- [普通] `idx_audit_records_action`：`CREATE INDEX idx_audit_records_action ON public.audit_records USING btree (action)`
- [普通] `idx_audit_records_actor`：`CREATE INDEX idx_audit_records_actor ON public.audit_records USING btree (actor)`
- [普通] `idx_audit_records_created_at`：`CREATE INDEX idx_audit_records_created_at ON public.audit_records USING btree (created_at)`
- [普通] `idx_audit_records_resource`：`CREATE INDEX idx_audit_records_resource ON public.audit_records USING btree (resource)`

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `server/internal/api/http.go:238` — var record state.AuditRecord
- [struct] `server/internal/state/store.go:159` — type AuditRecord struct {
- [struct] `server/internal/state/store.go:268` — &AlertRule{}, &Alert{}, &MaintenanceWindow{}, &AuditRecord{},
- [struct] `server/internal/state/store.go:505` — func (s *Store) AddAudit(record *AuditRecord) error {

### `config_documents`

- 行数：空表 
- 代码引用：4 次（server(4)）
- 结论：在用但当前无数据：代码有读写引用，不能删

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('config_documents_id_seq'::regclass) |
| `agent_id` | character varying | YES |  |
| `version` | character varying | YES |  |
| `document_json` | jsonb | YES |  |
| `signature` | text | YES |  |
| `active` | boolean | YES |  |
| `created_at` | timestamp with time zone | YES |  |

索引：

- [主键] `config_documents_pkey`：`CREATE UNIQUE INDEX config_documents_pkey ON public.config_documents USING btree (id)`
- [普通] `idx_config_documents_active`：`CREATE INDEX idx_config_documents_active ON public.config_documents USING btree (active)`
- [普通] `idx_config_documents_agent_id`：`CREATE INDEX idx_config_documents_agent_id ON public.config_documents USING btree (agent_id)`
- [普通] `idx_config_documents_version`：`CREATE INDEX idx_config_documents_version ON public.config_documents USING btree (version)`

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `server/internal/state/store.go:169` — type ConfigDocument struct {
- [struct] `server/internal/state/store.go:269` — &ConfigDocument{}, &OutboxEvent{}, &MetricReceipt{},
- [struct] `server/internal/state/store.go:471` — func (s *Store) ActiveConfig(agentID string) (ConfigDocument, error) {
- [struct] `server/internal/state/store.go:472` — var document ConfigDocument

### `dangerous_commands`

- 行数：10 行 
- 代码引用：40 次（webserver(25)、web(15)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('dangerous_commands_id_seq'::regclass) |
| `name` | character varying | NO |  |
| `pattern` | text | NO |  |
| `match_type` | character varying | NO |  |
| `enabled` | boolean | YES | true |
| `description` | character varying | YES |  |
| `created_at` | timestamp with time zone | YES |  |
| `updated_at` | timestamp with time zone | YES |  |

索引：

- [主键] `dangerous_commands_pkey`：`CREATE UNIQUE INDEX dangerous_commands_pkey ON public.dangerous_commands USING btree (id)`

样本行：

| id | name | pattern | match_type | enabled | description | created_at | updated_at |
| --- | --- | --- | --- | --- | --- | --- | --- | |
| 15 | 写入磁盘设备 | >\s*/dev/[sh]d[a-z]?\d* | regex | true | 禁止向磁盘设备写入数据 | 2026-10-07 18:26:20 | 2026-10-07 18:26:20 |
| 16 | Fork炸弹 | \w*\s*$$\s*\{[^}]*\\|[^}]*&[^}]*\} | regex | true | 禁止执行 fork 炸弹 | 2026-10-07 18:26:20 | 2026-10-07 18:26:20 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `web/src/api/monitor/index.ts:9` — DangerousCommand,
- [struct] `web/src/api/monitor/index.ts:505` — return request<unknown, PageResult<DangerousCommand>>({
- [struct] `web/src/api/monitor/index.ts:514` — return request<unknown, DangerousCommand>({
- [struct] `web/src/api/monitor/index.ts:521` — createDangerousCommand(data: Omit<DangerousCommand, "id" \| "createdAt" \| "updatedAt">) {
- [struct] `web/src/api/monitor/index.ts:522` — return request<unknown, DangerousCommand>({
- [struct] `web/src/api/monitor/index.ts:532` — data: Omit<DangerousCommand, "id" \| "createdAt" \| "updatedAt">
- [struct] `web/src/api/monitor/types.ts:766` — export interface DangerousCommand {
- [struct] `web/src/views/monitor/dangerous-command/index.vue:38` — @change="(val) => toggleStatus(row as DangerousCommand, Boolean(val))"

### `docker_container_states`

- 行数：空表 
- 代码引用：10 次（server(5)、webserver(5)）
- 结论：在用但当前无数据：代码有读写引用，不能删

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('docker_container_states_id_seq'::regclass) |
| `agent_id` | character varying | YES |  |
| `container_id` | character varying | YES |  |
| `name` | character varying | YES |  |
| `image` | character varying | YES |  |
| `state` | character varying | YES |  |
| `last_seen_at` | timestamp with time zone | YES |  |

索引：

- [主键] `docker_container_states_pkey`：`CREATE UNIQUE INDEX docker_container_states_pkey ON public.docker_container_states USING btree (id)`
- [普通] `idx_docker_container_states_agent_id`：`CREATE INDEX idx_docker_container_states_agent_id ON public.docker_container_states USING btree (agent_id)`
- [普通] `idx_docker_container_states_container_id`：`CREATE INDEX idx_docker_container_states_container_id ON public.docker_container_states USING btree (container_id)`
- [普通] `idx_docker_container_states_last_seen_at`：`CREATE INDEX idx_docker_container_states_last_seen_at ON public.docker_container_states USING btree (last_seen_at)`
- [普通] `idx_docker_container_states_state`：`CREATE INDEX idx_docker_container_states_state ON public.docker_container_states USING btree (state)`

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `server/internal/state/store.go:108` — type DockerContainerState struct {
- [struct] `server/internal/state/store.go:267` — &Agent{}, &AgentIPHistory{}, &ServiceProbeState{}, &DockerContainerState{},
- [struct] `server/internal/state/store.go:459` — if err := tx.Where("agent_id = ?", agentID).Delete(&DockerContainerState{}).Error; err != nil {
- [struct] `server/internal/state/store.go:500` — func (s *Store) ListContainers(agentID string) ([]DockerContainerState, error) {
- [struct] `server/internal/state/store.go:501` — var containers []DockerContainerState
- `webserver/README.md:17` — \| PostgreSQL \| `127.0.0.1:5432`（`postgres` 库） \| 权限与治理数据：`sa_system_user/role/dept/menu/post/dict_*/config*/notice*/login_log/oper_log/user_*/role_*` 等；监控数据：`…
- `webserver/docs/architecture.md:24` — \| PostgreSQL（监控表） \| `agents`/`alerts`/`service_probe_states`/`docker_container_states`/`maintenance_windows` \| 否（Collector 写入，本服务只查） \|
- `webserver/internal/monitor/monitor.go:178` — // Container 对应 docker_container_states 表。

### `maintenance_windows`

- 行数：空表 
- 代码引用：15 次（webserver(9)、server(6)）
- 结论：在用但当前无数据：代码有读写引用，不能删

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('maintenance_windows_id_seq'::regclass) |
| `agent_id` | character varying | YES |  |
| `target_id` | character varying | YES |  |
| `starts_at` | timestamp with time zone | YES |  |
| `ends_at` | timestamp with time zone | YES |  |
| `reason` | text | YES |  |
| `created_by` | character varying | YES |  |
| `created_at` | timestamp with time zone | YES |  |

索引：

- [普通] `idx_maintenance_windows_agent_id`：`CREATE INDEX idx_maintenance_windows_agent_id ON public.maintenance_windows USING btree (agent_id)`
- [普通] `idx_maintenance_windows_ends_at`：`CREATE INDEX idx_maintenance_windows_ends_at ON public.maintenance_windows USING btree (ends_at)`
- [普通] `idx_maintenance_windows_starts_at`：`CREATE INDEX idx_maintenance_windows_starts_at ON public.maintenance_windows USING btree (starts_at)`
- [普通] `idx_maintenance_windows_target_id`：`CREATE INDEX idx_maintenance_windows_target_id ON public.maintenance_windows USING btree (target_id)`
- [主键] `maintenance_windows_pkey`：`CREATE UNIQUE INDEX maintenance_windows_pkey ON public.maintenance_windows USING btree (id)`

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `server/internal/api/http.go:221` — var window state.MaintenanceWindow
- [struct] `server/internal/state/store.go:148` — type MaintenanceWindow struct {
- [struct] `server/internal/state/store.go:268` — &AlertRule{}, &Alert{}, &MaintenanceWindow{}, &AuditRecord{},
- [struct] `server/internal/state/store.go:486` — func (s *Store) CreateMaintenance(window *MaintenanceWindow) error {
- [struct] `server/internal/state/store.go:490` — func (s *Store) ListMaintenance(now time.Time) ([]MaintenanceWindow, error) {
- [struct] `server/internal/state/store.go:491` — var windows []MaintenanceWindow
- `webserver/README.md:731` — \| 维护窗口静默 \| — \| 复用 `maintenance_windows`，窗口内不写日志不推送 \|
- `webserver/docs/architecture.md:24` — \| PostgreSQL（监控表） \| `agents`/`alerts`/`service_probe_states`/`docker_container_states`/`maintenance_windows` \| 否（Collector 写入，本服务只查） \|

### `metric_receipts`

- 行数：77 行 
- 代码引用：15 次（server(8)、webserver(5)、web(2)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('metric_receipts_id_seq'::regclass) |
| `agent_id` | character varying | YES |  |
| `sequence` | bigint | YES |  |
| `created_at` | timestamp with time zone | YES |  |

索引：

- [唯一] `idx_metric_receipt`：`CREATE UNIQUE INDEX idx_metric_receipt ON public.metric_receipts USING btree (agent_id, sequence)`
- [主键] `metric_receipts_pkey`：`CREATE UNIQUE INDEX metric_receipts_pkey ON public.metric_receipts USING btree (id)`

样本行：

| id | agent_id | sequence | created_at |
| --- | --- | --- | --- | |
| 25818 | loca-windows | 1791809822876867346 | 2026-10-12 22:00:41 |
| 25820 | loca-windows | 1791809822876867348 | 2026-10-12 22:01:03 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `server/internal/state/store.go:230` — // metric_receipts 查询做幂等探测：每个新 sequence 首次到达必然查不到，
- `server/internal/state/store.go:604` — pg_get_serial_sequence('metric_receipts', 'id'),
- `server/internal/state/store.go:605` — GREATEST(COALESCE((SELECT MAX(id) FROM metric_receipts), 1), 1)
- [struct] `server/internal/state/store.go:189` — type MetricReceipt struct {
- [struct] `server/internal/state/store.go:269` — &ConfigDocument{}, &OutboxEvent{}, &MetricReceipt{},
- [struct] `server/internal/state/store.go:554` — var existing MetricReceipt
- [struct] `server/internal/state/store.go:562` — receipt := MetricReceipt{AgentID: agentID, Sequence: sequence}
- [struct] `server/internal/state/store.go:610` — return s.db.Where("agent_id = ? AND sequence = ?", agentID, sequence).Delete(&MetricReceipt{}).Error

### `outbox_events`

- 行数：444 行 
- 代码引用：9 次（server(9)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('outbox_events_id_seq'::regclass) |
| `topic` | character varying | YES |  |
| `key` | character varying | YES |  |
| `payload_json` | jsonb | YES |  |
| `available_at` | timestamp with time zone | YES |  |
| `claimed_at` | timestamp with time zone | YES |  |
| `created_at` | timestamp with time zone | YES |  |

索引：

- [普通] `idx_outbox_events_available_at`：`CREATE INDEX idx_outbox_events_available_at ON public.outbox_events USING btree (available_at)`
- [普通] `idx_outbox_events_created_at`：`CREATE INDEX idx_outbox_events_created_at ON public.outbox_events USING btree (created_at)`
- [普通] `idx_outbox_events_key`：`CREATE INDEX idx_outbox_events_key ON public.outbox_events USING btree (key)`
- [普通] `idx_outbox_events_topic`：`CREATE INDEX idx_outbox_events_topic ON public.outbox_events USING btree (topic)`
- [主键] `outbox_events_pkey`：`CREATE UNIQUE INDEX outbox_events_pkey ON public.outbox_events USING btree (id)`

样本行：

| id | topic | key | payload_json | available_at | claimed_at | created_at |
| --- | --- | --- | --- | --- | --- | --- | |
| 9317 | alerts | loca-windows | <111 字节> | 2026-10-07 21:04:16 | NULL | 2026-10-07 21:04:16 |
| 9188 | alerts | loca-windows | <110 字节> | 2026-10-07 20:44:16 | NULL | 2026-10-07 20:44:16 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `server/internal/state/store.go:179` — type OutboxEvent struct {
- [struct] `server/internal/state/store.go:269` — &ConfigDocument{}, &OutboxEvent{}, &MetricReceipt{},
- [struct] `server/internal/state/store.go:373` — return s.db.Create(&OutboxEvent{
- [struct] `server/internal/state/store.go:378` — func (s *Store) ClaimEvents(topic string, limit int) ([]OutboxEvent, error) {
- [struct] `server/internal/state/store.go:379` — var events []OutboxEvent
- [struct] `server/internal/state/store.go:389` — return tx.Model(&OutboxEvent{}).Where("id IN ?", eventIDs(events)).
- [struct] `server/internal/state/store.go:395` — func eventIDs(events []OutboxEvent) []uint {
- [struct] `server/internal/state/store.go:407` — return s.db.Where("id IN ?", ids).Delete(&OutboxEvent{}).Error

### `rdp_sessions`

- 行数：192 行 
- 代码引用：27 次（webserver(27)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('rdp_sessions_id_seq'::regclass) |
| `agent_id` | character varying | YES |  |
| `operator` | character varying | YES |  |
| `username` | character varying | YES |  |
| `guac_connection_id` | character varying | YES |  |
| `status` | character varying | YES |  |
| `started_at` | timestamp with time zone | YES |  |
| `ended_at` | timestamp with time zone | YES |  |
| `protocol` | character varying | YES | ''::character varying |
| `client_ip` | character varying | YES | ''::character varying |
| `close_reason` | character varying | YES | ''::character varying |
| `recording_path` | character varying | YES | ''::character varying |
| `bytes_in` | bigint | YES | 0 |
| `bytes_out` | bigint | YES | 0 |
| `duration_sec` | bigint | YES | 0 |

索引：

- [主键] `rdp_sessions_pkey`：`CREATE UNIQUE INDEX rdp_sessions_pkey ON public.rdp_sessions USING btree (id)`

样本行：

| id | agent_id | operator | username | guac_connection_id | status | started_at | ended_at | protocol | client_ip | close_reason | recording_path | bytes_in | bytes_out | duration_sec |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | loca-ubuntu16 | admin |  |  | closed | 2026-10-10 00:06:55 | 2026-10-10 00:07:01 | vnc | ::1 | 客户端断开 | 20261010/1-1791562015.guac | 132 | 4737 | 5 |
| 2 | loca-ubuntu16 | admin |  |  | closed | 2026-10-10 00:07:01 | 2026-10-10 00:07:31 | vnc | ::1 | 客户端断开 | 20261010/2-1791562021.guac | 644 | 5169 | 29 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `webserver/README.md:500` — 连接配置与审计数据存 PostgreSQL 监控库（`remote_endpoints` / `ssh_sessions` / `ssh_commands` / `rdp_sessions`，启动时 `AutoMigrate` 幂等建表）。
- `webserver/internal/remote/guacproxy.go:426` — result := s.db.Exec(`update rdp_sessions set
- [struct] `webserver/internal/remote/guacproxy.go:81` — session := &RDPSession{
- [struct] `webserver/internal/remote/guacproxy.go:354` — //   - session (*RDPSession): 会话行。
- [struct] `webserver/internal/remote/guacproxy.go:359` — func (s *Service) finishSession(session *RDPSession, bytesIn, bytesOut int64, reason, recordingPath string, failed bool) {
- [struct] `webserver/internal/remote/guacproxy.go:374` — if err := s.db.Model(&RDPSession{}).Where("id = ?", session.ID).Updates(updates).Error; err != nil {
- [struct] `webserver/internal/remote/guacproxy.go:402` — if err := s.db.Create(&RDPSession{
- `webserver/internal/remote/model.go:125` — // RDPSession 对应 rdp_sessions 表：一次远程桌面（RDP / VNC，经 guacd）连接记录。

### `remote_endpoints`

- 行数：4 行 
- 代码引用：30 次（webserver(27)、web(3)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('remote_endpoints_id_seq'::regclass) |
| `agent_id` | character varying | YES |  |
| `protocol` | character varying | YES |  |
| `host` | character varying | YES |  |
| `port` | bigint | YES |  |
| `username` | character varying | YES |  |
| `auth_type` | character varying | YES |  |
| `secret_cipher` | text | YES |  |
| `passphrase_cipher` | text | YES |  |
| `enabled` | boolean | YES |  |
| `remark` | character varying | YES |  |
| `created_by` | bigint | YES |  |
| `updated_by` | bigint | YES |  |
| `created_at` | timestamp with time zone | YES |  |
| `updated_at` | timestamp with time zone | YES |  |

索引：

- [主键] `remote_endpoints_pkey`：`CREATE UNIQUE INDEX remote_endpoints_pkey ON public.remote_endpoints USING btree (id)`
- [唯一] `uk_agent_protocol`：`CREATE UNIQUE INDEX uk_agent_protocol ON public.remote_endpoints USING btree (agent_id, protocol)`

样本行：

| id | agent_id | protocol | host | port | username | auth_type | secret_cipher | passphrase_cipher | enabled | remark | created_by | updated_by | created_at | updated_at |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 15 | loca-ubuntu16 | ssh | 192.168.1.18 | 22 | root | key | 9lzaKWXYVSPKC1NE8eTjSYuBAVxQlrGvagKpV97o/hpSt+5KdzoWqDuas8hvtxfAD8JeHJzLp5ravJovWxkh9/v31FUBifL6SZ0rJzmdnLGlMYZKXczDnHIy… |  | true |  | 0 | 1 | 2026-10-11 21:06:05 | 2026-10-11 21:06:05 |
| 12 | loca-windows | rdp | 192.168.1.17 | 3389 | DESKTOP-PQ5PGJI\pctest | password | 9Xm/MKmS4ZgI61qVggaq/knKwegr9ED1A5BF38xwSmPT3w== |  | true |  | 0 | 1 | 2026-10-09 21:07:16 | 2026-10-12 21:10:02 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `web/src/api/monitor/index.ts:31` — RemoteEndpoint,
- [struct] `web/src/api/monitor/index.ts:195` — return request<unknown, { configured: boolean; endpoint?: RemoteEndpoint }>({
- [struct] `web/src/api/monitor/types.ts:705` — export interface RemoteEndpoint {
- `webserver/README.md:500` — 连接配置与审计数据存 PostgreSQL 监控库（`remote_endpoints` / `ssh_sessions` / `ssh_commands` / `rdp_sessions`，启动时 `AutoMigrate` 幂等建表）。
- [struct] `webserver/internal/remote/guacd.go:137` — //   - endpoint (*RemoteEndpoint): 已校验的连接配置。
- [struct] `webserver/internal/remote/guacd.go:144` — func (c *GuacdClient) BuildConnectPlan(endpoint *RemoteEndpoint, password string, sessionID uint, now time.Time) ConnectPlan {
- [struct] `webserver/internal/remote/guacproto_test.go:137` — endpoint := &RemoteEndpoint{
- [struct] `webserver/internal/remote/guacproto_test.go:168` — endpoint := &RemoteEndpoint{

### `sa_job`

- 行数：5 行 
- 代码引用：14 次（database(8)、webserver(6)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('sa_job_id_seq'::regclass) |
| `job_name` | character varying | NO |  |
| `job_group` | character varying | NO | 'DEFAULT'::character varying |
| `invoke_target` | character varying | NO |  |
| `cron_expression` | character varying | YES |  |
| `misfire_policy` | character varying | YES | '3'::character varying |
| `concurrent` | character varying | YES | '1'::character varying |
| `status` | character varying | NO | '0'::character varying |
| `remark` | character varying | YES |  |
| `del_flag` | character varying | NO | '0'::character varying |
| `create_by` | character varying | NO | ''::character varying |
| `create_time` | timestamp with time zone | YES |  |
| `update_by` | character varying | NO | ''::character varying |
| `update_time` | timestamp with time zone | YES |  |
| `job_id` | bigint | NO | nextval('sa_job_job_id_seq'::regclass) |

索引：

- [主键] `sa_job_pkey`：`CREATE UNIQUE INDEX sa_job_pkey ON public.sa_job USING btree (id)`

样本行：

| id | job_name | job_group | invoke_target | cron_expression | misfire_policy | concurrent | status | remark | del_flag | create_by | create_time | update_by | update_time | job_id |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 2 | 清理登录日志 | DEFAULT | cleanLoginLog | 0 0 2 * * ? | 1 | 1 | 0 |  | 0 |  | 0001-01-01 08:00:00 | admin | 2026-10-07 20:00:11 | 2 |
| 5 | 备份PostgreSQL | DEFAULT | backupPostgres | 0 0 2 * * ? | 1 | 1 | 0 |  | 0 | admin | 2026-10-07 20:11:29 |  | 2026-10-07 20:11:29 | 4 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:747` — -- Table structure for `sa_job`
- `database/init.sql:749` — DROP TABLE IF EXISTS `sa_job`;
- `database/init.sql:750` — CREATE TABLE `sa_job` (
- `database/init.sql:769` — -- Records of sa_job
- `database/init.sql:771` — INSERT INTO `sa_job` VALUES ('1', '系统默认（无参）', 'DEFAULT', 'task.noParams', '0 0 0 * * 1', '3', '1', '1', 'admin', '2025-02-28 16:52:10.000000', 'admin', '2026-06…
- `database/init.sql:772` — INSERT INTO `sa_job` VALUES ('2', '系统默认（有参）', 'DEFAULT', 'task.params(\'ry\')', '0 0 0 * * 1', '3', '1', '1', 'admin', '2025-02-28 16:52:10.000000', '', '2026-0…
- `database/init.sql:773` — INSERT INTO `sa_job` VALUES ('3', '系统默认（多参）', 'DEFAULT', 'task.multipleParams(\'ry\', true, 2000L, 316.50D, 100)', '0/20 * * * * ?', '3', '1', '1', 'admin', '20…
- `database/init.sql:774` — INSERT INTO `sa_job` VALUES ('4', 'ceshi', 'DEFAULT', 'task.backupDatabase()', '0 1 1 * * *', '3', '0', '0', '', '2026-06-23 23:31:31.433830', '', '2026-06-23 2…

### `sa_job_log`

- 行数：65 行 
- 代码引用：30 次（database(24)、webserver(6)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('sa_job_log_id_seq'::regclass) |
| `job_name` | character varying | NO |  |
| `job_group` | character varying | NO |  |
| `invoke_target` | character varying | NO |  |
| `job_message` | character varying | YES |  |
| `status` | character varying | NO | '0'::character varying |
| `exception_info` | character varying | YES |  |
| `create_time` | timestamp with time zone | YES |  |

索引：

- [主键] `sa_job_log_pkey`：`CREATE UNIQUE INDEX sa_job_log_pkey ON public.sa_job_log USING btree (id)`

样本行：

| id | job_name | job_group | invoke_target | job_message | status | exception_info | create_time |
| --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | test | DEFAULT | cleanLoginLog | [admin] 执行失败: 错误: 关系 "sa_login_log" 不存在 (SQLSTATE 42P01) 耗时 1.5865ms | 1 | 错误: 关系 "sa_login_log" 不存在 (SQLSTATE 42P01) | 2026-10-07 19:56:11 |
| 2 | test | DEFAULT | cleanLoginLog | [admin] 已清理 30 天前的登录日志，影响 0 条 耗时 0s | 0 |  | 2026-10-07 19:59:30 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:777` — -- Table structure for `sa_job_log`
- `database/init.sql:779` — DROP TABLE IF EXISTS `sa_job_log`;
- `database/init.sql:780` — CREATE TABLE `sa_job_log` (
- `database/init.sql:793` — -- Records of sa_job_log
- `database/init.sql:795` — INSERT INTO `sa_job_log` VALUES ('2', '系统默认（无参）', 'DEFAULT', 'task.noParams', '执行成功，耗时 2ms', '0', '', '2026-06-11 21:11:30.010000');
- `database/init.sql:796` — INSERT INTO `sa_job_log` VALUES ('3', '系统默认（无参）', 'DEFAULT', 'task.noParams', '执行成功，耗时 2ms', '0', '', '2026-06-11 21:11:40.002000');
- `database/init.sql:797` — INSERT INTO `sa_job_log` VALUES ('4', '系统默认（无参）', 'DEFAULT', 'task.noParams', '执行成功，耗时 2ms', '0', '', '2026-06-11 21:11:50.013000');
- `database/init.sql:798` — INSERT INTO `sa_job_log` VALUES ('5', '系统默认（无参）', 'DEFAULT', 'task.noParams', '执行成功，耗时 2ms', '0', '', '2026-06-11 21:12:00.013000');

### `sa_system_attachment`

- 行数：2 行 
- 代码引用：24 次（database(15)、webserver(9)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `category_id` | integer | YES | 0 |
| `storage_mode` | integer | YES | 1 |
| `origin_name` | character varying | YES |  |
| `object_name` | character varying | NO |  |
| `hash` | character varying | YES |  |
| `mime_type` | character varying | YES |  |
| `storage_path` | character varying | NO |  |
| `suffix` | character varying | YES |  |
| `size_byte` | integer | YES |  |
| `size_info` | character varying | YES |  |
| `url` | character varying | NO |  |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_attachment_category_id`：`CREATE INDEX ix_sa_system_attachment_category_id ON public.sa_system_attachment USING btree (category_id)`
- [普通] `ix_sa_system_attachment_delete_time`：`CREATE INDEX ix_sa_system_attachment_delete_time ON public.sa_system_attachment USING btree (delete_time)`
- [主键] `sa_system_attachment_pkey`：`CREATE UNIQUE INDEX sa_system_attachment_pkey ON public.sa_system_attachment USING btree (id)`

样本行：

| id | category_id | storage_mode | origin_name | object_name | hash | mime_type | storage_path | suffix | size_byte | size_info | url | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 0 | 1 | 2205be50f7884aa2ad8c9fb214460729_weixin_36343299.jpg | 1791283713310_dd260d5aed2078e0.jpg | 4a5a5cae301074163209b84a5442659a | image/jpeg | upload/2026/10/06/1791283713310_dd260d5aed2078e0.jpg | jpg | 8776 | 8.57KB | /upload/2026/10/06/1791283713310_dd260d5aed2078e0.jpg | NULL | 1 | 1 | 2026-10-06 18:48:33 | 2026-10-06 18:48:33 | NULL |
| 2 | 0 | 1 | mjc.88aab0a2.png | 1791283720764_74b83693020be9d0.png | 9955a9a409100c212f218f6570ae5c5d | image/png | upload/2026/10/06/1791283720764_74b83693020be9d0.png | png | 6108 | 5.96KB | /upload/2026/10/06/1791283720764_74b83693020be9d0.png | NULL | 1 | 1 | 2026-10-06 18:48:40 | 2026-10-06 18:48:40 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:817` — -- Table structure for `sa_system_attachment`
- `database/init.sql:819` — DROP TABLE IF EXISTS `sa_system_attachment`;
- `database/init.sql:820` — CREATE TABLE `sa_system_attachment` (
- `database/init.sql:843` — -- Records of sa_system_attachment
- `database/init.sql:845` — INSERT INTO `sa_system_attachment` VALUES ('37', '0', '1', '6343299.jpg', '1781926045557_823e11c0a565406e.jpg', '4a5a5cae301074163209b84a5442659a', 'image/jpeg'…
- `database/init.sql:846` — INSERT INTO `sa_system_attachment` VALUES ('38', '0', '1', '2205be50f7884aa2ad8c9fb214460729_weixin_36343299.jpg', '1782043223796_c0df6bfd59164c15.jpg', null, '…
- `database/init.sql:847` — INSERT INTO `sa_system_attachment` VALUES ('39', '0', '1', '4601.jpg_wh860.jpg', '1782044544271_c20cbc6568d54597.jpg', null, 'image/jpeg', '1782044544271_c20cbc…
- `database/init.sql:848` — INSERT INTO `sa_system_attachment` VALUES ('40', '0', '1', 'mjc.88aab0a2.png', '1782220629962_33eba9649615455d.png', '9955a9a409100c212f218f6570ae5c5d', 'image/…

### `sa_system_category`

- 行数：5 行 
- 代码引用：21 次（database(11)、webserver(10)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `parent_id` | integer | NO | 0 |
| `level` | character varying | YES |  |
| `category_name` | character varying | NO | ''::character varying |
| `sort` | integer | NO | 0 |
| `status` | integer | YES | 1 |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_category_parent_id`：`CREATE INDEX ix_sa_system_category_parent_id ON public.sa_system_category USING btree (parent_id)`
- [主键] `sa_system_category_pkey`：`CREATE UNIQUE INDEX sa_system_category_pkey ON public.sa_system_category USING btree (id)`

样本行：

| id | parent_id | level | category_name | sort | status | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 0 | 0, | 全部分类 | 100 | 1 | 默认根分类 | 1 | 1 | 2026-10-06 18:35:20 | 2026-10-06 18:35:20 | NULL |
| 2 | 1 | 0,1, | 图片分类 | 100 | 1 |  | 1 | 1 | 2026-10-06 18:35:20 | 2026-10-06 18:35:20 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:858` — -- Table structure for `sa_system_category`
- `database/init.sql:860` — DROP TABLE IF EXISTS `sa_system_category`;
- `database/init.sql:861` — CREATE TABLE `sa_system_category` (
- `database/init.sql:880` — -- Records of sa_system_category
- `database/init.sql:882` — INSERT INTO `sa_system_category` VALUES ('1', '0', '0,', '全部分类', '100', '1', null, '1', '1', '2026-01-01 00:00:00', '2026-01-01 00:00:00', null);
- `database/init.sql:883` — INSERT INTO `sa_system_category` VALUES ('2', '1', '0,1,', '图片分类', '100', '1', null, '1', '1', '2026-01-01 00:00:00', '2026-04-21 01:04:51', null);
- `database/init.sql:884` — INSERT INTO `sa_system_category` VALUES ('3', '1', '0,1,', '文件分类', '100', '1', null, '1', '1', '2026-01-01 00:00:00', '2026-03-23 21:54:20', null);
- `database/init.sql:885` — INSERT INTO `sa_system_category` VALUES ('4', '1', '0,1,', '系统图片', '100', '1', null, '1', '1', '2026-01-01 00:00:00', '2026-01-01 00:00:00', null);

### `sa_system_config`

- 行数：10 行 
- 代码引用：85 次（database(68)、webserver(17)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `group_id` | integer | YES |  |
| `key` | character varying | NO |  |
| `value` | text | YES |  |
| `name` | character varying | YES |  |
| `input_type` | character varying | YES |  |
| `config_select_data` | character varying | YES |  |
| `sort` | integer | YES | 0 |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [主键] `sa_system_config_pkey`：`CREATE UNIQUE INDEX sa_system_config_pkey ON public.sa_system_config USING btree (id)`
- [唯一] `ux_sa_system_config_key`：`CREATE UNIQUE INDEX ux_sa_system_config_key ON public.sa_system_config USING btree (key)`

样本行：

| id | group_id | key | value | name | input_type | config_select_data | sort | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 1 | site_name | 服务器监控运维平台 | 网站名称 | input | NULL | 1 | NULL | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-06 19:51:53 | NULL |
| 2 | 1 | site_desc | Agent 采集 + 集中监控的后台管理端 | 网站描述 | textarea | NULL | 2 |  | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:891` — -- Table structure for `sa_system_config`
- `database/init.sql:893` — DROP TABLE IF EXISTS `sa_system_config`;
- `database/init.sql:894` — CREATE TABLE `sa_system_config` (
- `database/init.sql:913` — -- Records of sa_system_config
- `database/init.sql:915` — INSERT INTO `sa_system_config` VALUES ('1', '1', 'site_copyright', 'Copyright © 2026 FSSPHP Team', '版权信息', 'textarea', null, '96', '', '1', '1', '2026-01-01 00:…
- `database/init.sql:916` — INSERT INTO `sa_system_config` VALUES ('2', '1', 'site_desc', '基于Vue3 + FSSPHP 的极速开发框架', '网站描述', 'textarea', null, '97', null, '1', '1', '2026-01-01 00:00:00', …
- `database/init.sql:917` — INSERT INTO `sa_system_config` VALUES ('3', '1', 'site_keywords', 'FSSPHP, Workerman，symfony，Thinkphp，后台管理系统', '网站关键字', 'input', null, '98', null, '1', '1', '20…
- `database/init.sql:918` — INSERT INTO `sa_system_config` VALUES ('4', '1', 'site_name', 'FssAdmin后台管理系统', '网站名称', 'input', null, '99', null, '1', '1', '2026-01-01 00:00:00', '2026-04-23 …

### `sa_system_config_group`

- 行数：3 行 
- 代码引用：16 次（database(8)、webserver(8)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `name` | character varying | YES |  |
| `code` | character varying | YES |  |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [主键] `sa_system_config_group_pkey`：`CREATE UNIQUE INDEX sa_system_config_group_pkey ON public.sa_system_config_group USING btree (id)`

样本行：

| id | name | code | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 站点配置 | site_config |  | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |
| 2 | 上传配置 | upload_config |  | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:981` — -- Table structure for `sa_system_config_group`
- `database/init.sql:983` — DROP TABLE IF EXISTS `sa_system_config_group`;
- `database/init.sql:984` — CREATE TABLE `sa_system_config_group` (
- `database/init.sql:998` — -- Records of sa_system_config_group
- `database/init.sql:1000` — INSERT INTO `sa_system_config_group` VALUES ('1', '站点配置', 'site_config', '111', '1', '1', '2026-01-01 00:00:00', '2026-03-31 00:31:21', null);
- `database/init.sql:1001` — INSERT INTO `sa_system_config_group` VALUES ('2', '上传配置', 'upload_config', null, '1', '1', '2026-01-01 00:00:00', '2026-01-01 00:00:00', null);
- `database/init.sql:1002` — INSERT INTO `sa_system_config_group` VALUES ('3', '邮件服务', 'email_config', null, '1', '1', '2026-01-01 00:00:00', '2026-01-01 00:00:00', null);
- `database/init.sql:1003` — INSERT INTO `sa_system_config_group` VALUES ('10', 'AI 助手', 'ai', '大模型对话全局参数', '1', '1', '2026-06-21 21:59:30', '2026-06-21 21:59:30', null);

### `sa_system_dept`

- 行数：5 行 
- 代码引用：39 次（database(25)、webserver(14)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `parent_id` | integer | YES | 0 |
| `name` | character varying | NO |  |
| `code` | character varying | YES |  |
| `leader_id` | integer | YES |  |
| `level` | character varying | YES | ''::character varying |
| `tenant_id` | integer | NO | 0 |
| `sort` | integer | YES | 0 |
| `status` | integer | YES | 1 |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_dept_delete_time`：`CREATE INDEX ix_sa_system_dept_delete_time ON public.sa_system_dept USING btree (delete_time)`
- [普通] `ix_sa_system_dept_parent_id`：`CREATE INDEX ix_sa_system_dept_parent_id ON public.sa_system_dept USING btree (parent_id)`
- [主键] `sa_system_dept_pkey`：`CREATE UNIQUE INDEX sa_system_dept_pkey ON public.sa_system_dept USING btree (id)`

样本行：

| id | parent_id | name | code | leader_id | level | tenant_id | sort | status | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 0 | 监控平台 | MONITOR | NULL | 0, | 0 | 1 | 1 |  | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |
| 2 | 1 | 平台运维部 | OPS | NULL | 0,1, | 0 | 1 | 1 |  | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1006` — -- Table structure for `sa_system_dept`
- `database/init.sql:1008` — DROP TABLE IF EXISTS `sa_system_dept`;
- `database/init.sql:1009` — CREATE TABLE `sa_system_dept` (
- `database/init.sql:1029` — -- Records of sa_system_dept
- `database/init.sql:1031` — INSERT INTO `sa_system_dept` VALUES ('1', '0', '腾讯集团', 'GROUP', '100', '0,', '1', '0', '1', '00', '1', '1', '2026-01-01 00:00:00', '2026-06-23 21:04:07', null);
- `database/init.sql:1032` — INSERT INTO `sa_system_dept` VALUES ('2', '0', '总办', 'GMO', '0', '0,1,', '1', '1', '1', null, '1', '1', '2026-01-01 00:00:00', '2026-03-22 11:20:13', null);
- `database/init.sql:1033` — INSERT INTO `sa_system_dept` VALUES ('5', '0', '技术部A', null, null, '', '1', '0', '1', null, null, null, '2026-04-24 12:34:04', '2026-04-24 12:34:04', null);
- `database/init.sql:1034` — INSERT INTO `sa_system_dept` VALUES ('8', '0', '销售部B', null, null, '', '2', '0', '1', null, null, null, '2026-04-24 12:34:04', '2026-04-24 12:34:04', null);

### `sa_system_dict_data`

- 行数：14 行 
- 代码引用：48 次（database(33)、webserver(15)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `type_id` | integer | YES |  |
| `label` | character varying | YES |  |
| `value` | character varying | YES |  |
| `color` | character varying | YES |  |
| `code` | character varying | YES |  |
| `tag_type` | character varying | YES |  |
| `sort` | integer | YES | 0 |
| `status` | integer | YES | 1 |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_dict_data_code`：`CREATE INDEX ix_sa_system_dict_data_code ON public.sa_system_dict_data USING btree (code)`
- [主键] `sa_system_dict_data_pkey`：`CREATE UNIQUE INDEX sa_system_dict_data_pkey ON public.sa_system_dict_data USING btree (id)`

样本行：

| id | type_id | label | value | color | code | tag_type | sort | status | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 1 | 男 | 1 | #5d87ff | gender | N | 1 | 1 |  | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-06 19:19:16 | NULL |
| 2 | 1 | 女 | 2 | #ff4500 | gender | D | 2 | 1 |  | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1054` — -- Table structure for `sa_system_dict_data`
- `database/init.sql:1056` — DROP TABLE IF EXISTS `sa_system_dict_data`;
- `database/init.sql:1057` — CREATE TABLE `sa_system_dict_data` (
- `database/init.sql:1076` — -- Records of sa_system_dict_data
- `database/init.sql:1078` — INSERT INTO `sa_system_dict_data` VALUES ('2', '2', '本地存储', '1', '#60c041', 'upload_mode', '100', '1', '', '1', '1', '2026-01-01 00:00:00', '2026-09-21 21:58:28…
- `database/init.sql:1079` — INSERT INTO `sa_system_dict_data` VALUES ('3', '2', '阿里云OSS', '2', '#f9901f', 'upload_mode', '98', '1', '', '1', '1', '2026-01-01 00:00:00', '2026-09-21 21:58:2…
- `database/init.sql:1080` — INSERT INTO `sa_system_dict_data` VALUES ('4', '2', '七牛云', '3', '#00ced1', 'upload_mode', '97', '1', '', '1', '1', '2026-01-01 00:00:00', '2026-09-21 21:58:28',…
- `database/init.sql:1081` — INSERT INTO `sa_system_dict_data` VALUES ('5', '2', '腾讯云COS', '4', '#1d84ff', 'upload_mode', '96', '1', '', '1', '1', '2026-01-01 00:00:00', '2026-09-21 21:58:2…

### `sa_system_dict_type`

- 行数：6 行 
- 代码引用：26 次（database(13)、webserver(13)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `name` | character varying | YES |  |
| `code` | character varying | YES |  |
| `status` | integer | YES | 1 |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [主键] `sa_system_dict_type_pkey`：`CREATE UNIQUE INDEX sa_system_dict_type_pkey ON public.sa_system_dict_type USING btree (id)`
- [唯一] `ux_sa_system_dict_type_code`：`CREATE UNIQUE INDEX ux_sa_system_dict_type_code ON public.sa_system_dict_type USING btree (code)`

样本行：

| id | name | code | status | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 性别 | gender | 1 | NULL | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-06 19:15:56 | NULL |
| 2 | 数据状态 | data_status | 1 |  | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1109` — -- Table structure for `sa_system_dict_type`
- `database/init.sql:1111` — DROP TABLE IF EXISTS `sa_system_dict_type`;
- `database/init.sql:1112` — CREATE TABLE `sa_system_dict_type` (
- `database/init.sql:1127` — -- Records of sa_system_dict_type
- `database/init.sql:1129` — INSERT INTO `sa_system_dict_type` VALUES ('2', '存储模式', 'upload_mode', '1', '上传文件存储模式111', '1', '1', '2026-01-01 00:00:00', '2026-06-19 10:50:00', null);
- `database/init.sql:1130` — INSERT INTO `sa_system_dict_type` VALUES ('3', '数据状态', 'data_status', '1', '通用数据状态', '1', '1', '2026-01-01 00:00:00', '2026-06-23 18:43:44', null);
- `database/init.sql:1131` — INSERT INTO `sa_system_dict_type` VALUES ('4', '后台首页', 'dashboard', '1', '', '1', '1', '2026-01-01 00:00:00', '2026-06-23 18:43:47', null);
- `database/init.sql:1132` — INSERT INTO `sa_system_dict_type` VALUES ('5', '性别', 'gender', '1', '', '1', '1', '2026-01-01 00:00:00', '2026-03-23 21:24:56', null);

### `sa_system_login_log`

- 行数：242 行 
- 代码引用：53 次（database(40)、webserver(12)、web(1)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `username` | character varying | YES |  |
| `ip` | character varying | YES |  |
| `ip_location` | character varying | YES |  |
| `os` | character varying | YES |  |
| `browser` | character varying | YES |  |
| `status` | integer | YES | 1 |
| `message` | character varying | YES |  |
| `login_time` | timestamp without time zone | YES |  |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_login_log_login_time`：`CREATE INDEX ix_sa_system_login_log_login_time ON public.sa_system_login_log USING btree (login_time)`
- [主键] `sa_system_login_log_pkey`：`CREATE UNIQUE INDEX sa_system_login_log_pkey ON public.sa_system_login_log USING btree (id)`

样本行：

| id | username | ip | ip_location | os | browser | status | message | login_time | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | admin | 127.0.0.1 | 内网地址 | Windows | Unknown | 1 | 登录成功 | 2026-10-01 11:01:33 | NULL | NULL | NULL | NULL | NULL | NULL |
| 2 | admin | 127.0.0.1 | 内网地址 | Windows | Unknown | 1 | 登录成功 | 2026-10-01 11:03:03 | NULL | NULL | NULL | NULL | NULL | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1140` — -- Table structure for `sa_system_login_log`
- `database/init.sql:1142` — DROP TABLE IF EXISTS `sa_system_login_log`;
- `database/init.sql:1143` — CREATE TABLE `sa_system_login_log` (
- `database/init.sql:1163` — -- Records of sa_system_login_log
- `database/init.sql:1165` — INSERT INTO `sa_system_login_log` VALUES ('1', 'admin', '127.0.0.1', '', '', '', '1', '登录成功', '2026-07-18 19:11:16', null, null, null, '2026-07-18 19:11:16', '2…
- `database/init.sql:1166` — INSERT INTO `sa_system_login_log` VALUES ('2', 'admin', '127.0.0.1', '', '', '', '1', '登录成功', '2026-07-18 19:13:08', null, null, null, '2026-07-18 19:13:08', '2…
- `database/init.sql:1167` — INSERT INTO `sa_system_login_log` VALUES ('3', 'admin', '127.0.0.1', '', '', '', '1', '登录成功', '2026-07-18 21:15:59', null, null, null, '2026-07-18 21:15:59', '2…
- `database/init.sql:1168` — INSERT INTO `sa_system_login_log` VALUES ('4', 'admin', '127.0.0.1', '', '', '', '1', '登录成功', '2026-07-18 21:19:58', null, null, null, '2026-07-18 21:19:58', '2…

### `sa_system_menu`

- 行数：104 行 
- 代码引用：256 次（database(134)、webserver(122)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `parent_id` | integer | YES | 0 |
| `name` | character varying | NO |  |
| `code` | character varying | YES |  |
| `slug` | character varying | YES |  |
| `type` | integer | NO | 1 |
| `path` | character varying | YES |  |
| `component` | character varying | YES |  |
| `method` | character varying | YES |  |
| `icon` | character varying | YES |  |
| `sort` | integer | YES | 100 |
| `link_url` | character varying | YES |  |
| `is_iframe` | integer | YES | 2 |
| `is_keep_alive` | integer | YES | 2 |
| `is_hidden` | integer | YES | 2 |
| `is_fixed_tab` | integer | YES | 2 |
| `is_full_page` | integer | YES | 2 |
| `is_always_show` | integer | YES | 2 |
| `redirect` | character varying | YES |  |
| `params` | text | YES |  |
| `generate_id` | integer | YES | 0 |
| `generate_key` | character varying | YES |  |
| `status` | integer | YES | 1 |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_menu_delete_time`：`CREATE INDEX ix_sa_system_menu_delete_time ON public.sa_system_menu USING btree (delete_time)`
- [普通] `ix_sa_system_menu_parent_id`：`CREATE INDEX ix_sa_system_menu_parent_id ON public.sa_system_menu USING btree (parent_id)`
- [主键] `sa_system_menu_pkey`：`CREATE UNIQUE INDEX sa_system_menu_pkey ON public.sa_system_menu USING btree (id)`

样本行：

| id | parent_id | name | code | slug | type | path | component | method | icon | sort | link_url | is_iframe | is_keep_alive | is_hidden | is_fixed_tab | is_full_page | is_always_show | redirect | params | generate_id | generate_key | status | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 100 | 0 | 监控中心 | Monitor |  | 1 | /monitor | Layout |  | monitor | 10 |  | 2 | 2 | 2 | 2 | 2 | 1 |  | [] | 0 | NULL | 1 | 服务器 Agent 监控入口 | NULL | NULL | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |
| 101 | 100 | 监控总览 | MonitorOverview | monitor:overview | 2 | overview | monitor/overview/index |  | monitor | 11 |  | 2 | 2 | 2 | 2 | 2 | 2 |  | [] | 0 | NULL | 1 |  | NULL | NULL | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1229` — -- Table structure for `sa_system_menu`
- `database/init.sql:1231` — DROP TABLE IF EXISTS `sa_system_menu`;
- `database/init.sql:1232` — CREATE TABLE `sa_system_menu` (
- `database/init.sql:1263` — -- Records of sa_system_menu
- `database/init.sql:1265` — INSERT INTO `sa_system_menu` VALUES ('1', '0', '仪表盘', 'Dashboard', '', '1', 'dashboard', '', null, 'ri:pie-chart-line', '100', '', '2', '2', '2', '2', '2', '0',…
- `database/init.sql:1266` — INSERT INTO `sa_system_menu` VALUES ('2', '1', '工作台', 'Console', '', '2', 'console', '/dashboard/console', null, 'ri:home-smile-2-line', '100', '', '2', '2', '2…
- `database/init.sql:1267` — INSERT INTO `sa_system_menu` VALUES ('3', '0', '系统管理', 'System', null, '1', '/system', '', null, 'ri:user-3-line', '100', null, '2', '2', '2', '2', '2', '0', nu…
- `database/init.sql:1268` — INSERT INTO `sa_system_menu` VALUES ('4', '3', '用户管理', 'User', null, '2', 'user', '/system/user', null, 'ri:user-line', '100', null, '2', '2', '2', '2', '2', '0…

### `sa_system_meta`

- 行数：1 行 
- 代码引用：22 次（webserver(22)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `key` | character varying | NO |  |
| `value` | character varying | YES |  |
| `remark` | character varying | YES |  |
| `update_time` | timestamp without time zone | YES |  |

索引：

- [主键] `sa_system_meta_pkey`：`CREATE UNIQUE INDEX sa_system_meta_pkey ON public.sa_system_meta USING btree (key)`

样本行：

| key | value | remark | update_time |
| --- | --- | --- | --- | |
| seed_time_localtime | done | 种子数据时间已按本地时区写入 | 2026-10-01 13:39:24 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `webserver/README.md:251` — * 为对齐前端契约新增的少量扩展列（均在 SQL 中以 `[扩展]` 注释标出）：`sa_system_menu.is_always_show/redirect/params`、`sa_system_dict_data.tag_type`、`sa_system_notice.*`（发布状态等）、`sa_system_o…
- `webserver/README.md:252` — * 时间统一按本机本地时区写入；早期种子数据（UTC）会在首次启动时通过一次性订正脚本换算为本地时间，`sa_system_meta` 中的标记保证只执行一次。
- `webserver/docs/architecture.md:93` — * `sa_system_meta`（表）：一次性迁移标记（当前用于种子时间订正）
- `webserver/docs/architecture.md:101` — 3. `003_system_seed.sql`：基础数据 + 时区一次性订正 + 写入 `sa_system_meta` 标记；
- `webserver/internal/app/migrate.go:115` — // sa_system_meta（主键是 "key"）与 sa_system_refresh_token（主键是字符串 id）会被自动排除，
- `webserver/internal/app/migrate.go:130` — //     sa_system_meta（主键是 "key"，没有 id 列）同样不会入选。
- `webserver/internal/app/sql/001_schema.sql:29` — -- 元数据表 sa_system_meta（[扩展]）：记录一次性迁移标记，避免重复执行数据订正。
- `webserver/internal/app/sql/001_schema.sql:31` — CREATE TABLE IF NOT EXISTS sa_system_meta (

### `sa_system_notice`

- 行数：2 行 
- 代码引用：15 次（webserver(11)、database(4)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `title` | character varying | NO | ''::character varying |
| `type` | integer | NO | 1 |
| `content` | text | YES |  |
| `status` | integer | NO | 1 |
| `level` | character varying | YES |  |
| `publish_status` | integer | NO | 0 |
| `target_type` | integer | NO | 1 |
| `target_users` | text | YES |  |
| `publisher_id` | integer | YES |  |
| `publish_time` | timestamp without time zone | YES |  |
| `revoke_time` | timestamp without time zone | YES |  |
| `remark` | character varying | NO | ''::character varying |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [主键] `sa_system_notice_pkey`：`CREATE UNIQUE INDEX sa_system_notice_pkey ON public.sa_system_notice USING btree (id)`

样本行：

| id | title | type | content | status | level | publish_status | target_type | target_users | publisher_id | publish_time | revoke_time | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | ?????? | 1 | content | 1 | L | 0 | 1 | NULL | NULL | NULL | NULL |  | 1 | 1 | 2026-10-06 18:09:59 | 2026-10-06 18:09:59 | 2026-10-06 18:10:06 |
| 2 | xss-test | 1 | hello<img src=x alert(2)>world | 1 | L | 0 | 1 | NULL | NULL | NULL | NULL |  | 1 | 1 | 2026-10-06 20:12:35 | 2026-10-06 20:12:35 | 2026-10-06 20:13:43 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1538` — -- Table structure for `sa_system_notice`
- `database/init.sql:1540` — DROP TABLE IF EXISTS `sa_system_notice`;
- `database/init.sql:1541` — CREATE TABLE `sa_system_notice` (
- `database/init.sql:1557` — -- Records of sa_system_notice
- `webserver/README.md:251` — * 为对齐前端契约新增的少量扩展列（均在 SQL 中以 `[扩展]` 注释标出）：`sa_system_menu.is_always_show/redirect/params`、`sa_system_dict_data.tag_type`、`sa_system_notice.*`（发布状态等）、`sa_system_o…
- `webserver/docs/architecture.md:90` — * `sa_system_notice`：`level`、`publish_status`、`target_type`、`target_users`、`publisher_id`、`publish_time`、`revoke_time`
- `webserver/internal/app/migrate_test.go:92` — "sa_system_login_log", "sa_system_notice",
- `webserver/internal/app/sql/001_schema.sql:322` — -- 通知公告 sa_system_notice

### `sa_system_notice_read`

- 行数：空表 
- 代码引用：9 次（webserver(9)）
- 结论：在用但当前无数据：代码有读写引用，不能删

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `notice_id` | integer | NO |  |
| `user_id` | integer | NO |  |
| `read_time` | timestamp without time zone | YES |  |
| `create_time` | timestamp without time zone | YES |  |

索引：

- [主键] `sa_system_notice_read_pkey`：`CREATE UNIQUE INDEX sa_system_notice_read_pkey ON public.sa_system_notice_read USING btree (id)`
- [唯一] `ux_sa_system_notice_read`：`CREATE UNIQUE INDEX ux_sa_system_notice_read ON public.sa_system_notice_read USING btree (notice_id, user_id)`

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `webserver/README.md:251` — * 为对齐前端契约新增的少量扩展列（均在 SQL 中以 `[扩展]` 注释标出）：`sa_system_menu.is_always_show/redirect/params`、`sa_system_dict_data.tag_type`、`sa_system_notice.*`（发布状态等）、`sa_system_o…
- `webserver/docs/architecture.md:91` — * `sa_system_notice_read`（表）：公告已读记录
- `webserver/internal/app/sql/001_schema.sql:349` — CREATE TABLE IF NOT EXISTS sa_system_notice_read (
- `webserver/internal/app/sql/001_schema.sql:356` — CREATE UNIQUE INDEX IF NOT EXISTS ux_sa_system_notice_read ON sa_system_notice_read (notice_id, user_id);
- `webserver/internal/logic/notice.go:24` — // NoticeLogic 负责 sa_system_notice 与 sa_system_notice_read 的数据读写。
- `webserver/internal/logic/notice.go:267` — `INSERT INTO sa_system_notice_read (notice_id, user_id, read_time, create_time) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
- `webserver/internal/model/model.go:463` — // SysNoticeRead 对应 sa_system_notice_read 公告已读记录表（扩展表）。
- `webserver/internal/model/model.go:477` — // TableName 返回 sa_system_notice_read 表名。

### `sa_system_oper_log`

- 行数：866 行 
- 代码引用：245 次（database(229)、webserver(16)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `username` | character varying | YES |  |
| `app` | character varying | YES |  |
| `method` | character varying | YES |  |
| `router` | character varying | YES |  |
| `service_name` | character varying | YES |  |
| `ip` | character varying | YES |  |
| `ip_location` | character varying | YES |  |
| `request_data` | text | YES |  |
| `duration` | character varying | YES |  |
| `action_type` | character varying | YES |  |
| `operator_id` | integer | YES |  |
| `device` | character varying | YES |  |
| `browser` | character varying | YES |  |
| `os` | character varying | YES |  |
| `status` | integer | YES |  |
| `error_msg` | character varying | YES |  |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_oper_log_create_time`：`CREATE INDEX ix_sa_system_oper_log_create_time ON public.sa_system_oper_log USING btree (create_time)`
- [普通] `ix_sa_system_oper_log_username`：`CREATE INDEX ix_sa_system_oper_log_username ON public.sa_system_oper_log USING btree (username)`
- [主键] `sa_system_oper_log_pkey`：`CREATE UNIQUE INDEX sa_system_oper_log_pkey ON public.sa_system_oper_log USING btree (id)`

样本行：

| id | username | app | method | router | service_name | ip | ip_location | request_data | duration | action_type | operator_id | device | browser | os | status | error_msg | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | admin | posts | POST | /api/v1/posts | POST /api/v1/posts | 127.0.0.1 | 内网地址 | {"code":"smoke_test","name":"smoke","sort":9,"status":1} | 1.28 | create | 1 | PC | Unknown | Windows | 1 | NULL | NULL | NULL | NULL | NULL | NULL | NULL |
| 2 | admin | posts | DELETE | /api/v1/posts/4 | DELETE /api/v1/posts/:ids | 127.0.0.1 | 内网地址 |  | 0.70 | delete | 1 | PC | Unknown | Windows | 1 | NULL | NULL | NULL | NULL | 2026-10-01 12:35:21 | NULL | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1561` — -- Table structure for `sa_system_oper_log`
- `database/init.sql:1563` — DROP TABLE IF EXISTS `sa_system_oper_log`;
- `database/init.sql:1564` — CREATE TABLE `sa_system_oper_log` (
- `database/init.sql:1585` — -- Records of sa_system_oper_log
- `database/init.sql:1587` — INSERT INTO `sa_system_oper_log` VALUES ('1', 'admin', 'system', 'DELETE', '/api/core/server/redis/browser/delete', 'delete', '127.0.0.1', '', '{\"key\": \"apsc…
- `database/init.sql:1588` — INSERT INTO `sa_system_oper_log` VALUES ('2', 'admin', 'system', 'PUT', '/api/system/dict/type/update/14', 'update', '127.0.0.1', '', '{\"id\": 14, \"name\": \"…
- `database/init.sql:1589` — INSERT INTO `sa_system_oper_log` VALUES ('3', 'admin', 'system', 'DELETE', '/api/monitor/online/2e1c5e34071442c285d5f3614f45a37c', '2e1c5e34071442c285d5f3614f45…
- `database/init.sql:1590` — INSERT INTO `sa_system_oper_log` VALUES ('4', 'admin', 'system', 'DELETE', '/api/monitor/online/0e20345ab4ee4ca99412794041cf8773', '0e20345ab4ee4ca99412794041cf…

### `sa_system_post`

- 行数：5 行 
- 代码引用：21 次（database(11)、webserver(10)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `name` | character varying | YES |  |
| `code` | character varying | YES |  |
| `sort` | integer | YES | 0 |
| `status` | integer | YES | 1 |
| `tenant_id` | integer | NO | 0 |
| `remark` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_post_delete_time`：`CREATE INDEX ix_sa_system_post_delete_time ON public.sa_system_post USING btree (delete_time)`
- [主键] `sa_system_post_pkey`：`CREATE UNIQUE INDEX sa_system_post_pkey ON public.sa_system_post USING btree (id)`

样本行：

| id | name | code | sort | status | tenant_id | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 系统管理员 | sysadmin | 1 | 1 | 0 | NULL | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-06 19:14:53 | NULL |
| 2 | 运维工程师 | ops | 2 | 1 | 0 |  | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1814` — -- Table structure for `sa_system_post`
- `database/init.sql:1816` — DROP TABLE IF EXISTS `sa_system_post`;
- `database/init.sql:1817` — CREATE TABLE `sa_system_post` (
- `database/init.sql:1834` — -- Records of sa_system_post
- `database/init.sql:1836` — INSERT INTO `sa_system_post` VALUES ('1', '司机岗', 'driver', '100', '1', '1', '', '1', '1', '2026-01-01 00:00:00', '2026-06-21 19:34:09', null);
- `database/init.sql:1837` — INSERT INTO `sa_system_post` VALUES ('2', '保安岗', 'security', '100', '1', '1', '', '1', '1', '2026-01-01 00:00:00', '2026-06-23 18:01:02', null);
- `database/init.sql:1838` — INSERT INTO `sa_system_post` VALUES ('3', '11', '11', '100', '1', '1', '1233', '1', '1', '2026-03-22 12:12:55', '2026-03-22 12:13:12', '2026-03-22 12:13:12');
- `database/init.sql:1839` — INSERT INTO `sa_system_post` VALUES ('4', '111', '111', '100', '2', '1', '11111', '1', '1', '2026-03-22 12:47:53', '2026-03-22 13:33:02', '2026-03-22 13:33:02')…

### `sa_system_refresh_token`

- 行数：196 行 
- 代码引用：22 次（webserver(22)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | character varying | NO |  |
| `user_id` | integer | NO |  |
| `token_hash` | character varying | NO |  |
| `expires_at` | timestamp without time zone | NO |  |
| `revoked_at` | timestamp without time zone | YES |  |
| `created_at` | timestamp without time zone | YES |  |
| `ip` | character varying | YES |  |
| `ip_location` | character varying | YES |  |
| `device` | character varying | YES |  |
| `os` | character varying | YES |  |
| `browser` | character varying | YES |  |
| `last_active_at` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_refresh_token_expires_at`：`CREATE INDEX ix_sa_system_refresh_token_expires_at ON public.sa_system_refresh_token USING btree (expires_at)`
- [普通] `ix_sa_system_refresh_token_revoked_at`：`CREATE INDEX ix_sa_system_refresh_token_revoked_at ON public.sa_system_refresh_token USING btree (revoked_at)`
- [普通] `ix_sa_system_refresh_token_user_id`：`CREATE INDEX ix_sa_system_refresh_token_user_id ON public.sa_system_refresh_token USING btree (user_id)`
- [主键] `sa_system_refresh_token_pkey`：`CREATE UNIQUE INDEX sa_system_refresh_token_pkey ON public.sa_system_refresh_token USING btree (id)`
- [唯一] `ux_sa_system_refresh_token_hash`：`CREATE UNIQUE INDEX ux_sa_system_refresh_token_hash ON public.sa_system_refresh_token USING btree (token_hash)`

样本行：

| id | user_id | token_hash | expires_at | revoked_at | created_at | ip | ip_location | device | os | browser | last_active_at |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| cdfc46b4-c580-43ec-8889-b963c260b97b | 1 | fb617902eb9bae56b7af5c9a21998af27beaf5adc9d788406e5e43181ebae46c | 2026-10-31 11:01:33 | 2026-10-06 18:04:10 | 2026-10-01 11:01:33 | NULL | NULL | NULL | NULL | NULL | NULL |
| 0b6acd13-3433-442c-bb4b-cffe8a516001 | 1 | b8c9b64d26f2f0a4c46cfa1951e2e453dacdd81b16cef8fcb412d46d474c6a3f | 2026-10-31 11:03:03 | 2026-10-06 18:04:10 | 2026-10-01 11:03:03 | NULL | NULL | NULL | NULL | NULL | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `webserver/README.md:371` — * **refresh token**：随机 32 字节，明文只下发一次，库里只存 `sha256` 指纹（`sa_system_refresh_token.token_hash`），权威数据**始终在权限库（PostgreSQL）**，不写缓存——缓存一丢就全体掉登录，得不偿失。
- `webserver/internal/app/migrate.go:115` — // sa_system_meta（主键是 "key"）与 sa_system_refresh_token（主键是字符串 id）会被自动排除，
- `webserver/internal/app/migrate.go:129` — //     主键是字符串的 sa_system_refresh_token 会被自动排除，
- `webserver/internal/app/migrate.go:165` — // sessionColumns 是 sa_system_refresh_token 的会话元信息扩展列。
- `webserver/internal/app/migrate.go:175` — {"ip", "ALTER TABLE sa_system_refresh_token ADD COLUMN IF NOT EXISTS ip VARCHAR(45)"},
- `webserver/internal/app/migrate.go:176` — {"ip_location", "ALTER TABLE sa_system_refresh_token ADD COLUMN IF NOT EXISTS ip_location VARCHAR(255)"},
- `webserver/internal/app/migrate.go:177` — {"device", "ALTER TABLE sa_system_refresh_token ADD COLUMN IF NOT EXISTS device VARCHAR(32)"},
- `webserver/internal/app/migrate.go:178` — {"os", "ALTER TABLE sa_system_refresh_token ADD COLUMN IF NOT EXISTS os VARCHAR(50)"},

### `sa_system_role`

- 行数：3 行 
- 代码引用：32 次（webserver(19)、database(13)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `parent_id` | integer | NO | 0 |
| `name` | character varying | NO |  |
| `code` | character varying | NO |  |
| `level` | integer | YES | 1 |
| `data_scope` | integer | YES | 1 |
| `remark` | character varying | YES |  |
| `sort` | integer | YES | 100 |
| `tenant_id` | integer | NO | 0 |
| `status` | integer | YES | 1 |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_role_delete_time`：`CREATE INDEX ix_sa_system_role_delete_time ON public.sa_system_role USING btree (delete_time)`
- [主键] `sa_system_role_pkey`：`CREATE UNIQUE INDEX sa_system_role_pkey ON public.sa_system_role USING btree (id)`
- [唯一] `ux_sa_system_role_code`：`CREATE UNIQUE INDEX ux_sa_system_role_code ON public.sa_system_role USING btree (code)`

样本行：

| id | parent_id | name | code | level | data_scope | remark | sort | tenant_id | status | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 0 | 超级管理员 | super_admin | 100 | 1 | 系统内置角色，拥有全部权限 | 1 | 0 | 1 | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-06 18:03:26 | NULL |
| 2 | 0 | 运维人员 | ops | 50 | 2 | 负责服务器监控与日志查看 | 2 | 0 | 1 | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-06 21:30:42 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1845` — -- Table structure for `sa_system_role`
- `database/init.sql:1847` — DROP TABLE IF EXISTS `sa_system_role`;
- `database/init.sql:1848` — CREATE TABLE `sa_system_role` (
- `database/init.sql:1868` — -- Records of sa_system_role
- `database/init.sql:1870` — INSERT INTO `sa_system_role` VALUES ('1', '0', '超级管理员', 'super_admin', '100', '1', '系统维护者，拥有所有权限', '100', '1', '1', '1', '1', '2026-01-01 00:00:00', '2026-01-01…
- `database/init.sql:1871` — INSERT INTO `sa_system_role` VALUES ('2', '0', '集团总裁', 'ceo', '1', '5', '查看全集团数据11', '100', '1', '1', '1', '1', '2026-01-01 00:00:00', '2026-06-23 18:00:58', nu…
- `database/init.sql:1872` — INSERT INTO `sa_system_role` VALUES ('3', '0', 'BG总裁', 'bg_president', '1', '2', '', '100', '1', '1', '1', '1', '2026-01-01 00:00:00', '2026-03-22 18:19:47', nu…
- `database/init.sql:1873` — INSERT INTO `sa_system_role` VALUES ('4', '0', '部门总经理1', 'gm', '60', '2', '', '100', '1', '1', '1', '1', '2026-01-01 00:00:00', '2026-03-22 12:48:24', null);

### `sa_system_role_dept`

- 行数：空表 
- 代码引用：14 次（database(8)、webserver(6)）
- 结论：在用但当前无数据：代码有读写引用，不能删

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `role_id` | integer | NO |  |
| `dept_id` | integer | NO |  |

索引：

- [主键] `sa_system_role_dept_pkey`：`CREATE UNIQUE INDEX sa_system_role_dept_pkey ON public.sa_system_role_dept USING btree (id)`
- [唯一] `ux_sa_system_role_dept`：`CREATE UNIQUE INDEX ux_sa_system_role_dept ON public.sa_system_role_dept USING btree (role_id, dept_id)`

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1881` — -- Table structure for `sa_system_role_dept`
- `database/init.sql:1883` — DROP TABLE IF EXISTS `sa_system_role_dept`;
- `database/init.sql:1884` — CREATE TABLE `sa_system_role_dept` (
- `database/init.sql:1892` — -- Records of sa_system_role_dept
- `database/init.sql:1894` — INSERT INTO `sa_system_role_dept` VALUES ('1', '6', '10');
- `database/init.sql:1895` — INSERT INTO `sa_system_role_dept` VALUES ('2', '6', '2');
- `database/init.sql:1896` — INSERT INTO `sa_system_role_dept` VALUES ('3', '8', '2');
- `database/init.sql:1897` — INSERT INTO `sa_system_role_dept` VALUES ('4', '8', '5');

### `sa_system_role_menu`

- 行数：133 行 
- 代码引用：90 次（database(74)、webserver(16)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `role_id` | integer | NO |  |
| `menu_id` | integer | NO |  |

索引：

- [普通] `ix_sa_system_role_menu_role_id`：`CREATE INDEX ix_sa_system_role_menu_role_id ON public.sa_system_role_menu USING btree (role_id)`
- [主键] `sa_system_role_menu_pkey`：`CREATE UNIQUE INDEX sa_system_role_menu_pkey ON public.sa_system_role_menu USING btree (id)`
- [唯一] `ux_sa_system_role_menu`：`CREATE UNIQUE INDEX ux_sa_system_role_menu ON public.sa_system_role_menu USING btree (role_id, menu_id)`

样本行：

| id | role_id | menu_id |
| --- | --- | --- | |
| 1 | 1 | 100 |
| 2 | 1 | 101 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1900` — -- Table structure for `sa_system_role_menu`
- `database/init.sql:1902` — DROP TABLE IF EXISTS `sa_system_role_menu`;
- `database/init.sql:1903` — CREATE TABLE `sa_system_role_menu` (
- `database/init.sql:1911` — -- Records of sa_system_role_menu
- `database/init.sql:1913` — INSERT INTO `sa_system_role_menu` VALUES ('322', '3', '1');
- `database/init.sql:1914` — INSERT INTO `sa_system_role_menu` VALUES ('323', '3', '2');
- `database/init.sql:1915` — INSERT INTO `sa_system_role_menu` VALUES ('324', '3', '74');
- `database/init.sql:1916` — INSERT INTO `sa_system_role_menu` VALUES ('325', '3', '21');

### `sa_system_tenant`

- 行数：1 行 
- 代码引用：13 次（database(8)、webserver(5)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `tenant_name` | character varying | NO |  |
| `tenant_code` | character varying | NO |  |
| `contact_name` | character varying | YES |  |
| `contact_phone` | character varying | YES |  |
| `contact_email` | character varying | YES |  |
| `address` | character varying | YES |  |
| `logo_url` | character varying | YES |  |
| `status` | integer | NO | 1 |
| `expire_time` | timestamp without time zone | YES |  |
| `max_users` | integer | NO | 0 |
| `max_depts` | integer | NO | 0 |
| `max_roles` | integer | NO | 0 |
| `remark` | character varying | YES |  |
| `created_by` | integer | NO | 0 |
| `updated_by` | integer | NO | 0 |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [主键] `sa_system_tenant_pkey`：`CREATE UNIQUE INDEX sa_system_tenant_pkey ON public.sa_system_tenant USING btree (id)`

样本行：

| id | tenant_name | tenant_code | contact_name | contact_phone | contact_email | address | logo_url | status | expire_time | max_users | max_depts | max_roles | remark | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 默认租户 | default | 系统管理员 | 13800000000 | admin@localhost |  |  | 1 | NULL | 0 | 0 | 0 | 单租户部署，仅作数据保真 | 0 | 0 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:1985` — -- Table structure for `sa_system_tenant`
- `database/init.sql:1987` — DROP TABLE IF EXISTS `sa_system_tenant`;
- `database/init.sql:1988` — CREATE TABLE `sa_system_tenant` (
- `database/init.sql:2012` — -- Records of sa_system_tenant
- `database/init.sql:2014` — INSERT INTO `sa_system_tenant` VALUES ('1', '租户1', 'Tenant1', '张三丰', '88888888', 'admin@qq.com', '测试地址', '', '1', null, '0', '0', '0', '', '0', '100', null, '20…
- `database/init.sql:2015` — INSERT INTO `sa_system_tenant` VALUES ('2', '租户2', '88888', null, null, null, null, null, '1', null, '0', '0', '0', null, '1', '100', '2026-04-06 22:21:00', '20…
- `database/init.sql:2016` — INSERT INTO `sa_system_tenant` VALUES ('3', '租户3', '8888', '', '', '', '', '', '1', null, '0', '0', '0', '', '1', '1', '2026-04-06 22:31:31', '2026-07-18 23:25:…
- `database/init.sql:2017` — INSERT INTO `sa_system_tenant` VALUES ('10', '单租户测试', 'tenant_10', null, null, null, null, null, '1', null, '0', '0', '0', null, '0', '0', '2026-04-24 12:40:17'…

### `sa_system_user`

- 行数：7 行 
- 代码引用：49 次（webserver(25)、database(24)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `username` | character varying | NO |  |
| `password` | character varying | NO |  |
| `realname` | character varying | YES |  |
| `gender` | character varying | YES | '0'::character varying |
| `avatar` | character varying | NO | ''::character varying |
| `email` | character varying | YES |  |
| `phone` | character varying | YES |  |
| `signed` | character varying | YES |  |
| `dashboard` | character varying | YES | 'work'::character varying |
| `dept_id` | integer | YES |  |
| `is_super` | integer | YES | 0 |
| `status` | integer | YES | 1 |
| `remark` | character varying | YES |  |
| `login_time` | timestamp without time zone | YES |  |
| `login_ip` | character varying | YES |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_user_delete_time`：`CREATE INDEX ix_sa_system_user_delete_time ON public.sa_system_user USING btree (delete_time)`
- [普通] `ix_sa_system_user_dept_id`：`CREATE INDEX ix_sa_system_user_dept_id ON public.sa_system_user USING btree (dept_id)`
- [主键] `sa_system_user_pkey`：`CREATE UNIQUE INDEX sa_system_user_pkey ON public.sa_system_user USING btree (id)`
- [唯一] `ux_sa_system_user_username`：`CREATE UNIQUE INDEX ux_sa_system_user_username ON public.sa_system_user USING btree (username)`

样本行：

| id | username | password | realname | gender | avatar | email | phone | signed | dashboard | dept_id | is_super | status | remark | login_time | login_ip | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 2 | test#deleted#2 | $2a$10$LCVEyifQDUE8Pjvjjg50JuETtzyu5dlT8CZBmy8nK7YCmrtuhTclW | ?????2 | 2 |  | NULL | NULL | NULL | work | 2 | 0 | 0 | NULL | NULL | NULL | 1 | 1 | 2026-10-06 18:09:54 | 2026-10-06 18:09:59 | 2026-10-06 18:10:06 |
| 3 | zhangsan#deleted#3 | $2a$10$LXxk3tvfISGNic94C0.OLuBx9Zo7Uj1fZEBxMK/.rxd9fJ4rr6nnG | 张三丰 | 1 |  | zhangsan@example.com | 13800000001 | NULL | work | 2 | 0 | 1 | NULL | NULL | NULL | 1 | 1 | 2026-10-06 18:10:17 | 2026-10-06 18:10:17 | 2026-10-06 18:10:17 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:2020` — -- Table structure for `sa_system_user`
- `database/init.sql:2022` — DROP TABLE IF EXISTS `sa_system_user`;
- `database/init.sql:2023` — CREATE TABLE `sa_system_user` (
- `database/init.sql:2050` — -- Records of sa_system_user
- `database/init.sql:2052` — INSERT INTO `sa_system_user` VALUES ('1', 'admin', '$2y$10$wnixh48uDnaW/6D9EygDd.OHJK0vQY/4nHaTjMKBCVDBP2NiTatqS', '冷月如霜', '1', 'https://img1.ali213.net/glpic/2…
- `database/init.sql:2053` — INSERT INTO `sa_system_user` VALUES ('2', 'martin', '$2y$10$L3sEraye7Q8XPenbx5M8JOW6j9BP1B/E2Iox6o6mVYB1MjML942N2', '刘炽平', '1', 'https://static.wandongli.com/st…
- `database/init.sql:2054` — INSERT INTO `sa_system_user` VALUES ('3', 'allen', '$2y$10$H8d7riOjOiwPSopguEQ1fuKZz.fA0A54OvuzTqgJlbG1N3uOxEwM.', '张小龙', '1', 'https://static.wandongli.com/sta…
- `database/init.sql:2055` — INSERT INTO `sa_system_user` VALUES ('4', 'mark', '$2y$10$sY/4StKVV.N/8Ock8J8kdeIOK4jS4tAUoYjkzvB8Tzy0fLh.wA2KS', '任宇昕', '2', 'https://static.wandongli.com/stat…

### `sa_system_user_dept`

- 行数：1 行 
- 代码引用：22 次（database(14)、webserver(8)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `tenant_id` | integer | NO | 0 |
| `user_id` | integer | NO |  |
| `dept_id` | integer | NO |  |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [主键] `sa_system_user_dept_pkey`：`CREATE UNIQUE INDEX sa_system_user_dept_pkey ON public.sa_system_user_dept USING btree (id)`
- [唯一] `ux_sa_system_user_dept`：`CREATE UNIQUE INDEX ux_sa_system_user_dept ON public.sa_system_user_dept USING btree (user_id, dept_id)`

样本行：

| id | tenant_id | user_id | dept_id | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 0 | 1 | 1 | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:2074` — -- Table structure for `sa_system_user_dept`
- `database/init.sql:2076` — DROP TABLE IF EXISTS `sa_system_user_dept`;
- `database/init.sql:2077` — CREATE TABLE `sa_system_user_dept` (
- `database/init.sql:2091` — -- Records of sa_system_user_dept
- `database/init.sql:2093` — INSERT INTO `sa_system_user_dept` VALUES ('5', '2', '100', '129', '1', '1', null, '2026-04-24 21:47:04', null);
- `database/init.sql:2094` — INSERT INTO `sa_system_user_dept` VALUES ('6', '1', '100', '12', '1', '1', '2026-04-24 21:52:00', '2026-04-24 21:52:24', null);
- `database/init.sql:2095` — INSERT INTO `sa_system_user_dept` VALUES ('7', '1', '1', '1', '1', '1', null, null, null);
- `database/init.sql:2096` — INSERT INTO `sa_system_user_dept` VALUES ('8', '1', '10', '1', '1', '1', '2026-04-25 09:26:06', '2026-04-25 09:26:06', null);

### `sa_system_user_menu`

- 行数：8 行 
- 代码引用：22 次（webserver(14)、database(7)、web(1)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `user_id` | integer | NO |  |
| `menu_id` | integer | NO |  |
| `tenant_id` | integer | YES | 0 |
| `created_by` | integer | YES | 0 |
| `updated_by` | integer | YES | 0 |
| `status` | integer | NO | 1 |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |
| `is_show` | integer | NO | 1 |
| `is_create` | integer | NO | 1 |
| `is_update` | integer | NO | 1 |
| `is_delete` | integer | NO | 1 |

索引：

- [主键] `sa_system_user_menu_pkey`：`CREATE UNIQUE INDEX sa_system_user_menu_pkey ON public.sa_system_user_menu USING btree (id)`
- [唯一] `ux_sa_system_user_menu`：`CREATE UNIQUE INDEX ux_sa_system_user_menu ON public.sa_system_user_menu USING btree (user_id, menu_id, tenant_id)`

样本行：

| id | user_id | menu_id | tenant_id | created_by | updated_by | status | create_time | update_time | delete_time | is_show | is_create | is_update | is_delete |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 30 | 4 | 100 | 0 | 1 | 1 | 1 | 2026-10-06 21:19:57 | 2026-10-06 21:19:57 | NULL | 1 | 1 | 1 | 1 |
| 31 | 4 | 101 | 0 | 1 | 1 | 1 | 2026-10-06 21:19:57 | 2026-10-06 21:19:57 | NULL | 1 | 1 | 1 | 1 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:2105` — -- Table structure for `sa_system_user_menu`
- `database/init.sql:2107` — DROP TABLE IF EXISTS `sa_system_user_menu`;
- `database/init.sql:2108` — CREATE TABLE `sa_system_user_menu` (
- `database/init.sql:2129` — -- Records of sa_system_user_menu
- `database/init.sql:2131` — INSERT INTO `sa_system_user_menu` VALUES ('3', '100', '105', '1', '1', '1', '1', '2026-08-28 21:38:17', '2026-08-28 21:38:17', null, '1', '1', '1', '1');
- `database/init.sql:2132` — INSERT INTO `sa_system_user_menu` VALUES ('4', '100', '106', '1', '1', '1', '1', '2026-08-28 21:38:17', '2026-08-28 21:38:17', null, '1', '1', '1', '1');
- `database/init.sql:2133` — INSERT INTO `sa_system_user_menu` VALUES ('5', '100', '427', '1', '1', '1', '1', '2026-08-28 21:38:17', '2026-08-28 21:38:17', null, '1', '1', '1', '1');
- `web/src/views/system/user/index.vue:419` — // 用户个人菜单设置（sa_system_user_menu）

### `sa_system_user_post`

- 行数：2 行 
- 代码引用：24 次（database(14)、webserver(10)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `user_id` | integer | NO |  |
| `post_id` | integer | NO |  |
| `status` | integer | NO | 1 |
| `created_by` | integer | NO | 0 |
| `updated_by` | integer | NO | 0 |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |
| `tenant_id` | integer | NO | 0 |

索引：

- [主键] `sa_system_user_post_pkey`：`CREATE UNIQUE INDEX sa_system_user_post_pkey ON public.sa_system_user_post USING btree (id)`
- [唯一] `ux_sa_system_user_post`：`CREATE UNIQUE INDEX ux_sa_system_user_post ON public.sa_system_user_post USING btree (user_id, post_id)`

样本行：

| id | user_id | post_id | status | created_by | updated_by | create_time | update_time | delete_time | tenant_id |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 14 | 2 | 1 | 1 | 1 | 1 | 2026-10-06 18:09:59 | 2026-10-06 18:09:59 | 2026-10-06 18:10:06 | 0 |
| 21 | 1 | 1 | 1 | 0 | 1 | 2026-10-06 18:48:35 | 2026-10-06 18:48:35 | NULL | 0 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:2136` — -- Table structure for `sa_system_user_post`
- `database/init.sql:2138` — DROP TABLE IF EXISTS `sa_system_user_post`;
- `database/init.sql:2139` — CREATE TABLE `sa_system_user_post` (
- `database/init.sql:2154` — -- Records of sa_system_user_post
- `database/init.sql:2156` — INSERT INTO `sa_system_user_post` VALUES ('1', '1', '2', '1', '0', '0', null, null, null, '1');
- `database/init.sql:2157` — INSERT INTO `sa_system_user_post` VALUES ('4', '1', '1', '1', '0', '0', null, null, null, '1');
- `database/init.sql:2158` — INSERT INTO `sa_system_user_post` VALUES ('32', '116', '1', '1', '0', '0', null, null, null, '1');
- `database/init.sql:2159` — INSERT INTO `sa_system_user_post` VALUES ('33', '106', '2', '1', '0', '0', null, null, null, '1');

### `sa_system_user_role`

- 行数：4 行 
- 代码引用：36 次（database(24)、webserver(12)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `user_id` | integer | NO |  |
| `role_id` | integer | NO |  |
| `status` | integer | NO | 1 |
| `tenant_id` | integer | NO | 0 |
| `created_by` | integer | YES |  |
| `updated_by` | integer | YES |  |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |

索引：

- [普通] `ix_sa_system_user_role_user_id`：`CREATE INDEX ix_sa_system_user_role_user_id ON public.sa_system_user_role USING btree (user_id)`
- [主键] `sa_system_user_role_pkey`：`CREATE UNIQUE INDEX sa_system_user_role_pkey ON public.sa_system_user_role USING btree (id)`
- [唯一] `ux_sa_system_user_role`：`CREATE UNIQUE INDEX ux_sa_system_user_role ON public.sa_system_user_role USING btree (user_id, role_id)`

样本行：

| id | user_id | role_id | status | tenant_id | created_by | updated_by | create_time | update_time | delete_time |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 15 | 2 | 2 | 1 | 0 | 1 | 1 | 2026-10-06 18:09:59 | 2026-10-06 18:09:59 | 2026-10-06 18:10:06 |
| 16 | 3 | 2 | 1 | 0 | 1 | 1 | 2026-10-06 18:10:17 | 2026-10-06 18:10:17 | 2026-10-06 18:10:17 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:2168` — -- Table structure for `sa_system_user_role`
- `database/init.sql:2170` — DROP TABLE IF EXISTS `sa_system_user_role`;
- `database/init.sql:2171` — CREATE TABLE `sa_system_user_role` (
- `database/init.sql:2186` — -- Records of sa_system_user_role
- `database/init.sql:2188` — INSERT INTO `sa_system_user_role` VALUES ('1', '1', '1', '1', '1', null, null, null, null, null);
- `database/init.sql:2189` — INSERT INTO `sa_system_user_role` VALUES ('12', '1', '2', '1', '1', null, null, null, null, null);
- `database/init.sql:2190` — INSERT INTO `sa_system_user_role` VALUES ('43', '116', '8', '1', '1', '1', '1', '2026-03-28 17:49:22', '2026-03-28 17:49:22', null);
- `database/init.sql:2191` — INSERT INTO `sa_system_user_role` VALUES ('44', '106', '4', '1', '1', '1', '1', '2026-03-28 17:50:29', '2026-03-28 17:50:29', null);

### `sa_system_user_tenant`

- 行数：1 行 
- 代码引用：28 次（database(20)、webserver(8)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | integer | NO |  |
| `user_id` | integer | NO |  |
| `tenant_id` | integer | NO |  |
| `is_default` | integer | NO | 0 |
| `join_time` | timestamp without time zone | YES |  |
| `is_super` | integer | NO | 0 |
| `created_by` | integer | NO | 0 |
| `updated_by` | integer | NO | 0 |
| `create_time` | timestamp without time zone | YES |  |
| `update_time` | timestamp without time zone | YES |  |
| `delete_time` | timestamp without time zone | YES |  |
| `status` | integer | NO | 1 |

索引：

- [主键] `sa_system_user_tenant_pkey`：`CREATE UNIQUE INDEX sa_system_user_tenant_pkey ON public.sa_system_user_tenant USING btree (id)`
- [唯一] `ux_sa_system_user_tenant`：`CREATE UNIQUE INDEX ux_sa_system_user_tenant ON public.sa_system_user_tenant USING btree (user_id, tenant_id)`

样本行：

| id | user_id | tenant_id | is_default | join_time | is_super | created_by | updated_by | create_time | update_time | delete_time | status |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 1 | 1 | 1 | 1 | 2026-10-01 03:01:18 | 1 | 1 | 1 | 2026-10-01 11:01:18 | 2026-10-01 11:01:18 | NULL | 1 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- `database/init.sql:2210` — -- Table structure for `sa_system_user_tenant`
- `database/init.sql:2212` — DROP TABLE IF EXISTS `sa_system_user_tenant`;
- `database/init.sql:2213` — CREATE TABLE `sa_system_user_tenant` (
- `database/init.sql:2230` — -- Records of sa_system_user_tenant
- `database/init.sql:2232` — INSERT INTO `sa_system_user_tenant` VALUES ('1', '1', '1', '1', '2026-07-18 19:10:39', '0', '0', '1', null, '2026-06-23 20:32:36', null, '1');
- `database/init.sql:2233` — INSERT INTO `sa_system_user_tenant` VALUES ('3', '104', '1', '0', '2026-07-18 19:10:39', '0', '1', '1', '2026-03-22 21:58:24', '2026-04-18 23:46:42', null, '1')…
- `database/init.sql:2234` — INSERT INTO `sa_system_user_tenant` VALUES ('5', '106', '1', '0', '2026-07-18 19:10:39', '0', '1', '1', '2026-03-25 21:59:21', '2026-04-19 00:12:53', null, '1')…
- `database/init.sql:2235` — INSERT INTO `sa_system_user_tenant` VALUES ('6', '116', '1', '0', '2026-07-18 19:10:39', '0', '1', '1', '2026-03-27 21:12:03', '2026-04-19 00:12:51', null, '1')…

### `service_probe_states`

- 行数：空表 
- 代码引用：10 次（server(5)、webserver(5)）
- 结论：在用但当前无数据：代码有读写引用，不能删

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('service_probe_states_id_seq'::regclass) |
| `agent_id` | character varying | YES |  |
| `target_id` | character varying | YES |  |
| `name` | character varying | YES |  |
| `state` | character varying | YES |  |
| `check_stage` | character varying | YES |  |
| `latency_ms` | bigint | YES |  |
| `last_checked_at` | timestamp with time zone | YES |  |
| `last_error` | text | YES |  |

索引：

- [普通] `idx_service_probe_states_agent_id`：`CREATE INDEX idx_service_probe_states_agent_id ON public.service_probe_states USING btree (agent_id)`
- [普通] `idx_service_probe_states_last_checked_at`：`CREATE INDEX idx_service_probe_states_last_checked_at ON public.service_probe_states USING btree (last_checked_at)`
- [普通] `idx_service_probe_states_state`：`CREATE INDEX idx_service_probe_states_state ON public.service_probe_states USING btree (state)`
- [普通] `idx_service_probe_states_target_id`：`CREATE INDEX idx_service_probe_states_target_id ON public.service_probe_states USING btree (target_id)`
- [主键] `service_probe_states_pkey`：`CREATE UNIQUE INDEX service_probe_states_pkey ON public.service_probe_states USING btree (id)`

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `server/internal/state/store.go:96` — type ServiceProbeState struct {
- [struct] `server/internal/state/store.go:267` — &Agent{}, &AgentIPHistory{}, &ServiceProbeState{}, &DockerContainerState{},
- [struct] `server/internal/state/store.go:456` — if err := tx.Where("agent_id = ?", agentID).Delete(&ServiceProbeState{}).Error; err != nil {
- [struct] `server/internal/state/store.go:495` — func (s *Store) ListServiceProbes(agentID string) ([]ServiceProbeState, error) {
- [struct] `server/internal/state/store.go:496` — var probes []ServiceProbeState
- `webserver/README.md:17` — \| PostgreSQL \| `127.0.0.1:5432`（`postgres` 库） \| 权限与治理数据：`sa_system_user/role/dept/menu/post/dict_*/config*/notice*/login_log/oper_log/user_*/role_*` 等；监控数据：`…
- `webserver/docs/architecture.md:24` — \| PostgreSQL（监控表） \| `agents`/`alerts`/`service_probe_states`/`docker_container_states`/`maintenance_windows` \| 否（Collector 写入，本服务只查） \|
- `webserver/internal/monitor/monitor.go:153` — // ServiceProbe 对应 service_probe_states 表。

### `ssh_commands`

- 行数：21 行 
- 代码引用：17 次（webserver(12)、web(5)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('ssh_commands_id_seq'::regclass) |
| `session_id` | bigint | YES |  |
| `seq` | bigint | YES |  |
| `command` | text | YES |  |
| `recorded_at` | timestamp with time zone | YES |  |

索引：

- [普通] `idx_ssh_commands_session_id`：`CREATE INDEX idx_ssh_commands_session_id ON public.ssh_commands USING btree (session_id)`
- [主键] `ssh_commands_pkey`：`CREATE UNIQUE INDEX ssh_commands_pkey ON public.ssh_commands USING btree (id)`

样本行：

| id | session_id | seq | command | recorded_at |
| --- | --- | --- | --- | --- | |
| 36 | 43 | 1 | apt update | 2026-10-07 20:39:17 |
| 37 | 44 | 1 | top | 2026-10-09 13:11:13 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `web/src/api/monitor/index.ts:34` — SshCommand,
- [struct] `web/src/api/monitor/index.ts:284` — return request<unknown, SshCommand[]>({
- [struct] `web/src/api/monitor/types.ts:747` — export interface SshCommand {
- [struct] `web/src/views/monitor/audit/index.vue:173` — import MonitorAPI, { type SshCommand, type SshSession } from "@/api/monitor";
- [struct] `web/src/views/monitor/audit/index.vue:204` — const commands = ref<SshCommand[]>([]);
- `webserver/README.md:500` — 连接配置与审计数据存 PostgreSQL 监控库（`remote_endpoints` / `ssh_sessions` / `ssh_commands` / `rdp_sessions`，启动时 `AutoMigrate` 幂等建表）。
- `webserver/internal/remote/model.go:108` — // SSHCommand 对应 ssh_commands 表：会话中输入的命令流（按回车聚合）。
- `webserver/internal/remote/model.go:122` — // TableName 返回 ssh_commands 表名。

### `ssh_sessions`

- 行数：113 行 
- 代码引用：30 次（webserver(20)、web(10)）
- 结论：正常使用中

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | bigint | NO | nextval('ssh_sessions_id_seq'::regclass) |
| `agent_id` | character varying | YES |  |
| `operator` | character varying | YES |  |
| `username` | character varying | YES |  |
| `client_ip` | character varying | YES |  |
| `status` | character varying | YES |  |
| `close_reason` | character varying | YES |  |
| `recording_path` | character varying | YES |  |
| `bytes_in` | bigint | YES |  |
| `bytes_out` | bigint | YES |  |
| `started_at` | timestamp with time zone | YES |  |
| `ended_at` | timestamp with time zone | YES |  |

索引：

- [主键] `ssh_sessions_pkey`：`CREATE UNIQUE INDEX ssh_sessions_pkey ON public.ssh_sessions USING btree (id)`

样本行：

| id | agent_id | operator | username | client_ip | status | close_reason | recording_path | bytes_in | bytes_out | started_at | ended_at |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 40 | loca-ubuntu16 | admin | root | ::1 | closed | 正常断开 | 20261007\00000040.cast | 0 | 731 | 2026-10-07 18:28:05 | 2026-10-07 18:28:07 |
| 61 | loca-ubuntu16 | admin | root | ::1 | closed | 正常断开 | 20261009\00000061.cast | 0 | 858 | 2026-10-09 13:49:12 | 2026-10-09 13:49:16 |

引用点（`[struct]` 表示命中由表名推导的 GORM 模型名，其余为表名字面量）：

- [struct] `web/src/api/monitor/index.ts:35` — SshSession,
- [struct] `web/src/api/monitor/index.ts:275` — return request<unknown, PageResult<SshSession>>({
- [struct] `web/src/api/monitor/types.ts:731` — export interface SshSession {
- [struct] `web/src/views/monitor/audit/index.vue:92` — <el-button type="primary" size="small" link @click="openCommands(row as SshSession)">命令</el-button>
- [struct] `web/src/views/monitor/audit/index.vue:98` — @click="openReplay(row as SshSession)"
- [struct] `web/src/views/monitor/audit/index.vue:173` — import MonitorAPI, { type SshCommand, type SshSession } from "@/api/monitor";
- [struct] `web/src/views/monitor/audit/index.vue:180` — const list = ref<SshSession[]>([]);
- [struct] `web/src/views/monitor/audit/index.vue:187` — useTableSelection<SshSession>();

### `t_history_record`

- 行数：30 行 
- 代码引用：0 次（—）
- 结论：有数据但代码零引用：可能是历史数据表，删除前先确认无人再写

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | character varying | NO |  |
| `source` | character varying | YES | NULL::character varying |
| `pattern` | character varying | YES | NULL::character varying |
| `name` | character varying | YES | NULL::character varying |
| `create_time` | timestamp without time zone | YES |  |

索引：

- [主键] `t_history_record_pkey`：`CREATE UNIQUE INDEX t_history_record_pkey ON public.t_history_record USING btree (id)`

样本行：

| id | source | pattern | name | create_time |
| --- | --- | --- | --- | --- | |
| 3255c5b4-9710-4611-a910-8b4a5ea39020 | llm | NULL | 你是谁呢？ | 2026-06-25 21:25:00 |
| feb7f41a-e044-4ef4-8e7c-ff93d8c95333 | llm | NULL | 你是谁，用的是什么模型？ | 2026-06-25 21:25:59 |

### `t_memory_detail`

- 行数：55 行 
- 代码引用：0 次（—）
- 结论：有数据但代码零引用：可能是历史数据表，删除前先确认无人再写

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | character varying | NO |  |
| `source_id` | character varying | YES | NULL::character varying |
| `type` | character varying | YES | NULL::character varying |
| `content` | text | YES |  |
| `create_time` | timestamp without time zone | YES |  |

索引：

- [主键] `t_memory_detail_pkey`：`CREATE UNIQUE INDEX t_memory_detail_pkey ON public.t_memory_detail USING btree (id)`

样本行：

| id | source_id | type | content | create_time |
| --- | --- | --- | --- | --- | |
| 69e3a9be-fefa-4b42-b49c-d17bf5615b4a | 3255c5b4-9710-4611-a910-8b4a5ea39020 | user | 你是谁呢？ | 2026-06-25 21:25:00 |
| 393cfb91-30c3-40f4-a3e1-b45c5746ed55 | 3255c5b4-9710-4611-a910-8b4a5ea39020 | ai | Error code: 400 - {'error': {'message': 'The supported API model names are deepseek-v4-pro or deepseek-v4-flash, but you… | 2026-06-25 21:25:02 |

### `t_system_document`

- 行数：5 行 
- 代码引用：0 次（—）
- 结论：有数据但代码零引用：可能是历史数据表，删除前先确认无人再写

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | character varying | NO |  |
| `document_name` | character varying | YES | NULL::character varying |
| `document_type` | character varying | YES | NULL::character varying |
| `document_size` | integer | YES | 0 |
| `library_number` | character varying | YES | NULL::character varying |
| `document_summary` | character varying | YES | NULL::character varying |
| `upload_time` | timestamp without time zone | YES |  |

索引：

- [主键] `t_system_document_pkey`：`CREATE UNIQUE INDEX t_system_document_pkey ON public.t_system_document USING btree (id)`

样本行：

| id | document_name | document_type | document_size | library_number | document_summary | upload_time |
| --- | --- | --- | --- | --- | --- | --- | |
| bd82fd19-86ce-4ba7-8184-62b0df478eb5 | 关于做好春节期间网络及信息安全工作的通知.doc | doc | 0 | cca730c08b63fadd | 您没有提供需要总结的文本内容。请粘贴或输入具体文本，我将为您概括其核心要点。 | 2026-06-25 23:06:39 |
| 65e75a99-3f96-4336-92af-1794d63e9d86 | Auto stacking  machine调机手册 Rev.B.doc | doc | 4 | 92dbab52772e5cbd | 请提供需要总结概括的文本内容，以便我按照要求进行处理。 | 2026-06-25 23:11:39 |

### `t_system_model`

- 行数：8 行 
- 代码引用：0 次（—）
- 结论：有数据但代码零引用：可能是历史数据表，删除前先确认无人再写

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | character varying | NO |  |
| `model_name` | character varying | YES | NULL::character varying |
| `base_url` | character varying | YES | NULL::character varying |
| `api_key` | character varying | YES | NULL::character varying |
| `type` | character varying | YES | NULL::character varying |
| `source` | character varying | YES | NULL::character varying |
| `create_time` | timestamp without time zone | YES |  |

索引：

- [主键] `t_system_model_pkey`：`CREATE UNIQUE INDEX t_system_model_pkey ON public.t_system_model USING btree (id)`

样本行：

| id | model_name | base_url | api_key | type | source | create_time |
| --- | --- | --- | --- | --- | --- | --- | |
| 7f2dfb39-7f3a-4961-9d9f-d9258220d7ac | deepseek-v4-flash | https://api.deepseek.com | sk-8eec70ede55c466d82ded8f75e2c62f4 | llm | modelscope | 2026-06-25 21:23:05 |
| cf401801-de67-49bd-842e-4a8160d2c2fd | deepseek-v4-pro | https://api.deepseek.com | sk-xxx-aaxxxxxx | llm | modelscope | 2026-06-25 21:28:23 |

### `t_system_setting`

- 行数：2 行 
- 代码引用：0 次（—）
- 结论：有数据但代码零引用：可能是历史数据表，删除前先确认无人再写

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | character varying | NO |  |
| `source` | character varying | YES | NULL::character varying |
| `content` | json | YES |  |
| `create_time` | timestamp without time zone | YES |  |

索引：

- [主键] `t_system_setting_pkey`：`CREATE UNIQUE INDEX t_system_setting_pkey ON public.t_system_setting USING btree (id)`

样本行：

| id | source | content | create_time |
| --- | --- | --- | --- | |
| bf1fdae8-d367-477b-ac09-93fc7bbec083 | llm | <257 字节> | 2026-06-28 20:39:55 |
| 84371986-6103-4e7e-9109-8ee593246ce4 | rag | <411 字节> | 2026-06-28 20:41:14 |

### `t_system_user`

- 行数：6 行 
- 代码引用：0 次（—）
- 结论：有数据但代码零引用：可能是历史数据表，删除前先确认无人再写

| 列 | 类型 | 可空 | 默认值 |
| --- | --- | --- | --- |
| `id` | character varying | NO |  |
| `user_name` | character varying | YES | NULL::character varying |
| `password` | character varying | YES | NULL::character varying |
| `phone_number` | character varying | YES | NULL::character varying |
| `email` | character varying | YES | NULL::character varying |
| `create_time` | timestamp without time zone | YES |  |
| `resume` | character varying | YES | NULL::character varying |
| `photo` | text | YES |  |
| `visit` | bigint | YES | 0 |

索引：

- [主键] `t_system_user_pkey`：`CREATE UNIQUE INDEX t_system_user_pkey ON public.t_system_user USING btree (id)`

样本行：

| id | user_name | password | phone_number | email | create_time | resume | photo | visit |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | |
| 024cfcf9-a423-481d-9b3a-23fb8c2ad3d2 | 111 | 222 | 333 | 444 | 2025-11-25 14:41:39 | 12345 | data:image/jpeg;base64,/9j/4AAQSkZJRgABAQEAYABgAAD/2wBDAAMCAgMCAgMDAwMEAwMEBQgFBQQEBQoHBwYIDAoMDAsKCwsNDhIQDQ4RDgsLEBYQE… | 0 |
| eedc86e54e5d4ccab81fb4de8127f1f4 | guest | 12345678 | 13523454323 | 12345@126.com | 2024-09-20 17:31:44 | guest13523454323 | data:image/jpeg;base64,/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAYEBQYFBAYGBQYHBwYIChAKCgkJChQODwwQFxQYGBcUFhYaHSUfGhsjHBYWICwgI… | 0 |

## 四、规划/引用过但库里没有的表

### 建表脚本里 CREATE TABLE 过、库里不存在（规划了但没落地）

多见于最初抄来的模板脚本（Alembic / APScheduler / Casbin / 内容管理 / 代码生成器等），
对应功能从未实现，因此库里没有对应的表。

- `alembic_version`
- `apscheduler_jobs`
- `batches`
- `casbin_rule`
- `demo`
- `if`
- `metadata`
- `migrations`
- `platform_video`
- `platform_video_download`
- `plugin_migrations`
- `sa_article`
- `sa_article_banner`
- `sa_article_category`
- `sa_system_mail`
- `sa_system_menu_copy`
- `sa_tool_crontab`
- `sa_tool_crontab_log`
- `sa_tool_generate_columns`
- `sa_tool_generate_tables`
- `task_job`
- `task_node`

### 代码 SQL 里引用过、库里不存在（疑似，需二次核对）

这些名字出现在 FROM/JOIN/INTO/UPDATE/TABLE 之后且出现 ≥2 次，
可能是历史迁移残留、命名写错，或由其它服务按需建表。

- `align`
- `any`
- `batches`
- `current_timestamp`
- `demo`
- `goods`
- `happening`
- `if`
- `metadata`
- `platform_order`
- `platform_tenant`
- `ref`
- `string`
- `structure`
- `the`
- `v`
- `vm3`

