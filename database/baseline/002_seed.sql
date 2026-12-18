-- ============================================================
-- Meerkat 数据库基线（种子数据）——仅参考/配置类表，运行时数据不在其中
-- sa_system_user 有意排除：admin 由 webserver 首次启动自建（bootstrap）。
-- 使用显式 ID 插入，导入后由 003_sequences.sql 推进序列。
-- ============================================================
--
-- PostgreSQL database dump
--

\restrict GJ5eKFsNBlmmihYcOLNhPtZtNIFZljVc09M2mGDVzEbIZx0EWZuaoafwkJu5phW

-- Dumped from database version 18.4
-- Dumped by pg_dump version 18.4

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Data for Name: alert_rule_channels; Type: TABLE DATA; Schema: public; Owner: -
--

SET SESSION AUTHORIZATION DEFAULT;

ALTER TABLE public.alert_rule_channels DISABLE TRIGGER ALL;



ALTER TABLE public.alert_rule_channels ENABLE TRIGGER ALL;

--
-- Data for Name: alert_rules; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.alert_rules DISABLE TRIGGER ALL;

INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (71, '', 'cpu_usage', 85, 95, 0, 0, true, '{}', '2026-10-11 11:25:51.34+08', '2026-10-11 11:25:51.34+08', 'cpu_usage', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (72, '', 'mem_usage', 15, 95, 0, 0, true, '{}', '2026-10-11 11:25:51.341+08', '2026-10-11 11:25:51.341+08', 'mem_usage', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (73, '', 'load_per_core', 1.2, 2, 0, 0, true, '{}', '2026-10-11 11:25:51.341+08', '2026-10-11 11:25:51.341+08', 'load_per_core', 'global', '', 300, 0.8, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (74, '', 'disk_usage', 80, 92, 0, 0, true, '{}', '2026-10-11 11:25:51.341+08', '2026-10-11 11:25:51.341+08', 'disk_usage', 'global', '', 300, 0.9, 1800, 600, '{"ignoreFstypes":["tmpfs","devtmpfs","overlay","squashfs","ramfs","autofs","nfs","nfs4","cifs"]}', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (1, 'Swap 利用率', 'swap_usage', 70, 85, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'swap_usage', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (2, 'CPU 温度', 'cpu_temp', 80, 90, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'cpu_temp', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (3, '进程总数', 'process_count', 500, 1000, 0, 0, false, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'process_count', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (4, '上下文切换速率', 'ctxt_rate', 100000, 300000, 0, 0, false, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'ctxt_rate', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (5, '僵尸进程数', 'zombie_count', 5, 20, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'zombie_count', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (6, '系统运行时长', 'uptime', 300, 120, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'uptime', 'global', '', 0, 1, 1800, 600, '', 600, '<', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (7, '磁盘 inode 利用率', 'disk_inode_usage', 85, 92, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'disk_inode_usage', 'global', '', 300, 0.9, 1800, 600, '{"ignoreFstypes":["tmpfs","devtmpfs","overlay","squashfs","ramfs","autofs","nfs","nfs4","cifs"]}', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (8, '磁盘 IO 利用率', 'disk_io_util', 85, 95, 0, 0, false, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'disk_io_util', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (9, '网卡错误速率', 'net_err_rate', 0, 1, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'net_err_rate', 'global', '', 300, 0.9, 1800, 600, '', 600, '>', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (10, 'TCP 连接数', 'tcp_conn', 1000, 5000, 0, 0, false, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'tcp_conn', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (11, 'Docker 服务不可用', 'docker_down', 0, 1, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'docker_down', 'global', '', 300, 0.9, 1800, 600, '', 600, '>', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (12, '容器异常退出数', 'container_crash', 0, 1, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'container_crash', 'global', '', 60, 0.9, 1800, 600, '', 600, '>', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (13, 'NTP 时间偏移', 'ntp_offset', 5, 30, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'ntp_offset', 'global', '', 300, 0.9, 1800, 600, '', 600, '>=', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (14, '只读文件系统数', 'readonly_fs', 0, 1, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'readonly_fs', 'global', '', 60, 0.5, 1800, 600, '', 600, '>', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (15, '文件系统错误数', 'fs_error_count', 0, 1, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'fs_error_count', 'global', '', 60, 0.5, 1800, 600, '', 600, '>', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (16, 'OOM 事件数', 'oom_count', 0, 1, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'oom_count', 'global', '', 60, 0.5, 1800, 600, '', 600, '>', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (17, '硬件错误数', 'hw_error_count', 0, 1, 0, 0, false, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'hw_error_count', 'global', '', 60, 0.5, 1800, 600, '', 600, '>', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (18, '计划任务失败数', 'cron_fail', 0, 1, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'cron_fail', 'global', '', 300, 0.5, 1800, 600, '', 600, '>', 0);
INSERT INTO public.alert_rules (id, name, metric, warning_threshold, critical_threshold, trigger_cycles, recovery_cycles, enabled, selector_json, created_at, updated_at, metric_key, scope, target, for_seconds, breach_ratio, remind_interval_seconds, cooldown_seconds, params_json, remind_interval_critical_seconds, operator, notify_window_seconds) VALUES (19, '备份任务失败数', 'backup_fail', 0, 1, 0, 0, true, '{}', '2026-12-14 21:31:26.091138+08', '2026-12-14 21:31:26.091138+08', 'backup_fail', 'global', '', 300, 0.5, 1800, 600, '', 600, '>', 0);


ALTER TABLE public.alert_rules ENABLE TRIGGER ALL;

--
-- Data for Name: change_settings; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.change_settings DISABLE TRIGGER ALL;



ALTER TABLE public.change_settings ENABLE TRIGGER ALL;

--
-- Data for Name: dangerous_commands; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.dangerous_commands DISABLE TRIGGER ALL;

INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (15, '写入磁盘设备', '>\s*/dev/[sh]d[a-z]?\d*', 'regex', true, '禁止向磁盘设备写入数据', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');
INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (16, 'Fork炸弹', '\w*\s*$$\s*\{[^}]*\|[^}]*&[^}]*\}', 'regex', true, '禁止执行 fork 炸弹', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');
INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (17, '系统关机', 'shutdown', 'prefix', true, '禁止执行系统关机命令', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');
INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (18, '系统重启', 'reboot', 'prefix', true, '禁止执行系统重启命令', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');
INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (19, '停止系统', 'halt', 'exact', true, '禁止执行停止系统命令', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');
INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (20, '关闭电源', 'poweroff', 'prefix', true, '禁止执行关闭电源命令', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');
INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (21, '切换运行级别0', 'init 0', 'exact', true, '禁止切换到关机运行级别', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');
INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (22, '移动根目录到黑洞', '(?:sudo\s+)?mv(?:\s+-[a-zA-Z]+)*\s+/\s+/dev/null', 'regex', true, '禁止将根目录移动到 /dev/null', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');
INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (23, '递归修改根目录权限', 'chmod(?:\s+-[a-zA-Z]+)*\s+-R[a-zA-Z]*\s+000\s+/', 'regex', true, '禁止递归修改根目录权限为 000', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');
INSERT INTO public.dangerous_commands (id, name, pattern, match_type, enabled, description, created_at, updated_at) VALUES (24, '系统关机(systemctl)', '(?:sudo\s+)?systemctl(?:\s+-[-\w]+)*\s+(?:poweroff|halt|reboot|shutdown)', 'regex', true, '禁止通过 systemctl 执行关机/重启操作', '2026-10-07 18:26:20.29+08', '2026-10-07 18:26:20.29+08');


ALTER TABLE public.dangerous_commands ENABLE TRIGGER ALL;

--
-- Data for Name: ec_policies; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.ec_policies DISABLE TRIGGER ALL;

INSERT INTO public.ec_policies (id, name, enabled, family, min_severity, mode, cooldown_sec, max_writes, max_steps, max_seconds, allow_tools, deny_tools, auto_tools, verify, no_auto_rollback, notify, prompt, description, consecutive_failures, disabled_reason, last_run_at, created_at, updated_at) VALUES (1, 'auth-anomaly', true, 'auth.anomaly', 'high', 'assist', 1800, 2, 10, 240, '["sys_overview","list_processes","list_ports","list_disks","list_services","read_file","search_logs","list_network"],"block_ip"', '["exec_command","write_file","delete_path","modify_sshd"]', '["block_ip"]', '', false, 'panel', '事件「{title}」已确认，请按 playbook 处置：
1) 只读取证：谁在什么时候从哪里登录、认证方式、当前会话；
2) 判断是正常运维、误报还是入侵，说明依据；
3) 若高度可疑：block_ip 临时封禁来源 IP（带 TTL）；不要修改 sshd 配置；
4) 列出需人工确认的深处置项。', '登录行为异常：取证登录来源与现场，必要时临时封禁 IP', 0, '', NULL, '2026-12-14 00:26:05.868839+08', '2026-12-14 00:26:05.868839+08');
INSERT INTO public.ec_policies (id, name, enabled, family, min_severity, mode, cooldown_sec, max_writes, max_steps, max_seconds, allow_tools, deny_tools, auto_tools, verify, no_auto_rollback, notify, prompt, description, consecutive_failures, disabled_reason, last_run_at, created_at, updated_at) VALUES (2, 'proc-anomaly', true, 'proc.anomaly', 'critical', 'assist', 1800, 3, 10, 240, '["sys_overview","list_processes","list_ports","list_disks","list_services","read_file","search_logs","list_network"],"freeze_process"', '["exec_command","delete_path"]', '', '', false, 'panel', '事件「{title}」已确认，请处置：
1) 只读取证进程 cmdline、父子链、打开的文件、网络连接；
2) 判断是否恶意，说明依据；
3) 若确认恶意：freeze_process 冻结（不要 kill）；
4) 列出需人工确认的清理与持久化排查项。', '可疑进程（挖矿/反弹 shell/web 用户派生 shell）：冻结而非杀', 0, '', NULL, '2026-12-14 00:26:05.871548+08', '2026-12-14 00:26:05.871548+08');
INSERT INTO public.ec_policies (id, name, enabled, family, min_severity, mode, cooldown_sec, max_writes, max_steps, max_seconds, allow_tools, deny_tools, auto_tools, verify, no_auto_rollback, notify, prompt, description, consecutive_failures, disabled_reason, last_run_at, created_at, updated_at) VALUES (6, 'security-response', true, 'security', 'high', 'assist', 1800, 2, 10, 300, '["sys_overview","list_processes","list_ports","list_disks","list_services","read_file","search_logs","list_network"],"quarantine_file","snapshot_path"', '["exec_command","delete_path","modify_sshd","firewall_rule"]', '["quarantine_file"]', '', false, 'panel', '主机安全模块发现：{title}。请先核实这条发现是否真实，不要假设它一定是攻击。
确认为恶意的，用 quarantine_file 隔离相关文件并说明理由；只是正常运维改动的，说明判断依据即可。', '文件完整性变更或主机威胁被发现时，先取证再隔离', 0, '', NULL, '2026-12-14 00:26:05.882863+08', '2026-12-14 00:26:05.882863+08');
INSERT INTO public.ec_policies (id, name, enabled, family, min_severity, mode, cooldown_sec, max_writes, max_steps, max_seconds, allow_tools, deny_tools, auto_tools, verify, no_auto_rollback, notify, prompt, description, consecutive_failures, disabled_reason, last_run_at, created_at, updated_at) VALUES (5, 'change-review', true, 'change', 'high', 'shadow', 600, 0, 12, 240, '["sys_overview","list_processes","list_ports","list_disks","list_services","read_file","search_logs","list_network"]', '["exec_command","write_file","delete_path","modify_sshd","service_control","kill_process","firewall_rule"]', '', '', false, 'panel', '主机上发生了一次被规则判为可疑的配置变更，事件「{title}」。请做深度分析，不要修改任何东西。
1) 先看这次变更本身：改了什么、语义上是否危险；
2) 再核对操作者：近期登录日志、该账号是否常用；
3) 判断这是孤立运维操作，还是攻击链的一环（参考同期事件）。
结论格式：【判定】正常运维 / 需人工确认 / 高度可疑；【依据】；【建议】。', '可疑变更：判断这次修改是否恶意，给出回滚或放行建议（只读）', 0, '', '2026-12-17 20:37:15.99807+08', '2026-12-14 00:26:05.880365+08', '2026-12-17 20:37:16.001462+08');
INSERT INTO public.ec_policies (id, name, enabled, family, min_severity, mode, cooldown_sec, max_writes, max_steps, max_seconds, allow_tools, deny_tools, auto_tools, verify, no_auto_rollback, notify, prompt, description, consecutive_failures, disabled_reason, last_run_at, created_at, updated_at) VALUES (3, 'net-anomaly', true, 'net.anomaly', 'high', 'shadow', 1800, 1, 8, 180, '["sys_overview","list_processes","list_ports","list_disks","list_services","read_file","search_logs","list_network"]', '["exec_command"]', '', '', false, 'panel', '事件「{title}」：请只读排查该外联的发起进程、目标与是否为已知业务，不要做任何写操作。', '异常外联（默认关闭）：仅观察', 0, '', '2026-12-14 18:36:20.90682+08', '2026-12-14 00:26:05.872908+08', '2026-12-14 18:36:20.914877+08');
INSERT INTO public.ec_policies (id, name, enabled, family, min_severity, mode, cooldown_sec, max_writes, max_steps, max_seconds, allow_tools, deny_tools, auto_tools, verify, no_auto_rollback, notify, prompt, description, consecutive_failures, disabled_reason, last_run_at, created_at, updated_at) VALUES (4, 'log-growth', true, 'log_growth', 'high', 'shadow', 1800, 1, 8, 180, '["sys_overview","list_processes","list_ports","list_disks","list_services","read_file","search_logs","list_network"],"truncate_log"', '["exec_command","delete_path"]', '["truncate_log"]', '', false, 'panel', '事件「{title}」：请只读排查是哪个进程在写、写了什么模板、是否日志轮转失效；给出处置建议（轮转/截断/重启应用），影子模式下不要执行任何写操作。', '日志暴涨（影子模式）：找出持有进程与原因，只记录打算怎么做', 0, '', '2026-12-16 01:00:13.683197+08', '2026-12-14 00:26:05.878677+08', '2026-12-16 01:00:13.690123+08');


ALTER TABLE public.ec_policies ENABLE TRIGGER ALL;

--
-- Data for Name: ec_settings; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.ec_settings DISABLE TRIGGER ALL;

INSERT INTO public.ec_settings (key, value, updated_at) VALUES ('ec_retention', '{"signalDays":3,"incidentDays":30,"actionDays":7,"runDays":30,"quarantineDays":30,"blockDays":30}', '2026-12-16 20:10:25.416576+08');


ALTER TABLE public.ec_settings ENABLE TRIGGER ALL;

--
-- Data for Name: sa_job; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_job DISABLE TRIGGER ALL;

INSERT INTO public.sa_job (id, job_name, job_group, invoke_target, cron_expression, misfire_policy, concurrent, status, remark, del_flag, create_by, create_time, update_by, update_time, job_id, agent_prompt, agent_max_steps, agent_timeout_seconds, fail_count, last_report, last_status, last_run_at, skipped_tools) VALUES (1, 'cleaninfluxdb', 'DEFAULT', 'cleanInfluxDB', '0 0 2 * * ?', '1', '1', '0', '', '0', 'admin', '2026-10-12 11:34:34.68253+08', '', '2026-10-12 11:34:34.68253+08', 1, NULL, 12, 600, 0, '', '', NULL, '');
INSERT INTO public.sa_job (id, job_name, job_group, invoke_target, cron_expression, misfire_policy, concurrent, status, remark, del_flag, create_by, create_time, update_by, update_time, job_id, agent_prompt, agent_max_steps, agent_timeout_seconds, fail_count, last_report, last_status, last_run_at, skipped_tools) VALUES (2, 'bakupdatabse', 'DEFAULT', 'backupPostgres', '0 0 3 * * ?', '1', '1', '0', '', '0', 'admin', '2026-10-12 11:34:54.750524+08', '', '2026-10-12 11:34:54.750524+08', 2, NULL, 12, 600, 0, '', '', NULL, '');
INSERT INTO public.sa_job (id, job_name, job_group, invoke_target, cron_expression, misfire_policy, concurrent, status, remark, del_flag, create_by, create_time, update_by, update_time, job_id, agent_prompt, agent_max_steps, agent_timeout_seconds, fail_count, last_report, last_status, last_run_at, skipped_tools) VALUES (3, 'AIx巡检', 'DEFAULT', 'aiAgentTask', '0 0 2 * * ?', '2', '0', '0', '', '0', 'admin', '2026-12-13 19:26:46.659992+08', '', '2026-12-16 02:00:16.94471+08', 3, '检查192.168.1.18服务器最近登录的五条日志，报告服务器状态，内存，cpu占用情况。', 30, 600, 0, 'AIx巡检/AIx巡检-20261216-020016.html', 'success', '2026-12-16 02:00:16.941121+08', '');
INSERT INTO public.sa_job (id, job_name, job_group, invoke_target, cron_expression, misfire_policy, concurrent, status, remark, del_flag, create_by, create_time, update_by, update_time, job_id, agent_prompt, agent_max_steps, agent_timeout_seconds, fail_count, last_report, last_status, last_run_at, skipped_tools) VALUES (4, 'AI', 'DEFAULT', 'aiAgentTask', '0 0 2 * * ?', '2', '1', '0', '', '0', 'admin', '2026-12-13 19:28:29.36797+08', '', '2026-12-16 02:00:32.55461+08', 4, '检查磁盘占用最高的 3 个目录与最近登录情况，给出清理建议', 12, 600, 0, 'AI/AI-20261216-020032.html', 'success', '2026-12-16 02:00:32.550681+08', '');
INSERT INTO public.sa_job (id, job_name, job_group, invoke_target, cron_expression, misfire_policy, concurrent, status, remark, del_flag, create_by, create_time, update_by, update_time, job_id, agent_prompt, agent_max_steps, agent_timeout_seconds, fail_count, last_report, last_status, last_run_at, skipped_tools) VALUES (5, '日常巡检', 'DEFAULT', 'aiAgentTask', '0 0 4 * * ?', '2', '0', '0', '', '0', 'admin', '2026-12-13 20:24:06.115412+08', 'admin', '2026-12-16 04:02:00.914625+08', 5, '对平台全部纳管服务器做一次全面巡检：
先用 list_agents 列出所有主机及其在线状态；
逐台用 host_resources 检查最近 60 分钟的 CPU/内存/磁盘/负载趋势；
用 query_alerts 查看当前活动告警；
用 agents_security 检查各主机安全基线得分与未通过项。
对异常主机给出具体证据（指标值/告警/基线项），按严重程度排序。
最后按四段结构输出：问题环节、证据（事实）、推断（置信度）、下一步与证据缺口（附可复制的整改命令）。', 20, 600, 1, '日常巡检/日常巡检-20261216-040200.html', 'failed', '2026-12-16 04:02:00.911223+08', '');


ALTER TABLE public.sa_job ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_category; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_category DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_category (id, parent_id, level, category_name, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, 0, '0,', '全部分类', 100, 1, '默认根分类', 1, 1, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_category (id, parent_id, level, category_name, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2, 1, '0,1,', '图片分类', 100, 1, '', 1, 1, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_category (id, parent_id, level, category_name, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3, 1, '0,1,', '文件分类', 100, 1, '', 1, 1, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_category (id, parent_id, level, category_name, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (4, 1, '0,1,', '系统图片', 100, 1, '头像等系统内置图片', 1, 1, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_category (id, parent_id, level, category_name, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (5, 1, '0,1,', '其他分类', 100, 1, '', 1, 1, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);


ALTER TABLE public.sa_system_category ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_config; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_config DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, 1, 'site_name', '服务器监控运维平台', '网站名称', 'input', NULL, 1, NULL, 1, 1, '2026-10-01 11:01:18', '2026-10-06 19:51:53.287', NULL);
INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2, 1, 'site_desc', 'Agent 采集 + 集中监控的后台管理端', '网站描述', 'textarea', NULL, 2, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3, 1, 'site_copyright', 'Copyright © 2026 Monitor Team', '版权信息', 'textarea', NULL, 3, NULL, 1, 1, '2026-10-01 11:01:18', '2026-10-06 21:36:15.333', NULL);
INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (4, 1, 'site_record_number', '粤备ICP-00001', '网站备案号', 'input', NULL, 4, NULL, 1, 1, '2026-10-01 11:01:18', '2026-10-06 17:23:31.758', NULL);
INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (5, 2, 'upload_mode', '1', '上传模式', 'select', '[{"label":"本地上传","value":"1"},{"label":"阿里云OSS","value":"2"},{"label":"腾讯云COS","value":"4"}]', 5, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (6, 2, 'upload_size', '52428800', '上传大小', 'input', NULL, 6, '单位 Byte，1MB=1024*1024Byte', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (7, 2, 'upload_allow_file', 'txt,doc,docx,xls,xlsx,ppt,pptx,rar,zip,7z,pdf,md,jpg,png,jpeg', '文件类型', 'input', NULL, 7, NULL, 1, 1, '2026-10-01 11:01:18', '2026-10-06 21:36:17.38', NULL);
INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (8, 2, 'upload_allow_image', 'jpg,jpeg,png,gif,svg,bmp', '图片类型', 'input', NULL, 8, NULL, 1, 1, '2026-10-01 11:01:18', '2026-10-06 21:36:20.156', NULL);
INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (9, 3, 'alert_retention_events_days', '90', '告警事件保留天数', 'input', NULL, 9, '删除 alert_events 中超过该天数的事件；0 表示不清理', 1, 1, '2026-10-11 13:00:27.243955', '2026-10-11 13:00:27.243955', NULL);
INSERT INTO public.sa_system_config (id, group_id, key, value, name, input_type, config_select_data, sort, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (10, 3, 'alert_retention_alerts_days', '180', '已结束告警保留天数', 'input', NULL, 10, '删除 alerts 中结束时间超过该天数的告警；0 表示不清理', 1, 1, '2026-10-11 13:00:27.243955', '2026-10-11 13:00:27.243955', NULL);


ALTER TABLE public.sa_system_config ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_config_group; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_config_group DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_config_group (id, name, code, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, '站点配置', 'site_config', '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_config_group (id, name, code, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2, '上传配置', 'upload_config', '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_config_group (id, name, code, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3, '告警配置', 'alert_config', '告警数据保留策略，由计划任务 cleanAlertData 读取', 1, 1, '2026-10-11 13:00:27.243955', '2026-10-11 13:00:27.243955', NULL);


ALTER TABLE public.sa_system_config_group ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_dept; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_dept DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_dept (id, parent_id, name, code, leader_id, level, tenant_id, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, 0, '监控平台', 'MONITOR', NULL, '0,', 0, 1, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dept (id, parent_id, name, code, leader_id, level, tenant_id, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2, 1, '平台运维部', 'OPS', NULL, '0,1,', 0, 1, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dept (id, parent_id, name, code, leader_id, level, tenant_id, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3, 1, '研发中心', 'RD', NULL, '0,1,', 0, 2, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dept (id, parent_id, name, code, leader_id, level, tenant_id, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (4, 3, '后端组', 'BACKEND', NULL, '0,1,3,', 0, 1, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dept (id, parent_id, name, code, leader_id, level, tenant_id, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (5, 3, '前端组', 'FRONTEND', NULL, '0,1,3,', 0, 2, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);


ALTER TABLE public.sa_system_dept ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_dict_data; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_dict_data DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, 1, '男', '1', '#5d87ff', 'gender', 'N', 1, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-06 19:19:16.823', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2, 1, '女', '2', '#ff4500', 'gender', 'D', 2, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3, 1, '未知', '0', '#909399', 'gender', 'N', 3, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (4, 2, '正常', '1', '#60c041', 'data_status', 'S', 1, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (5, 2, '停用', '0', '#ff4d4f', 'data_status', 'D', 2, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (6, 3, '是', '1', '#60c041', 'yes_or_no', 'S', 1, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (7, 3, '否', '0', '#ff4d4f', 'yes_or_no', 'D', 2, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (8, 4, '通知', '1', '#00ced1', 'notice_type', 'I', 1, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (9, 4, '公告', '2', '#5d87ff', 'notice_type', 'P', 2, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (10, 5, '普通', 'normal', '#909399', 'notice_level', 'N', 1, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (11, 5, '重要', 'high', '#ff8c00', 'notice_level', 'W', 2, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (12, 5, '紧急', 'urgent', '#ff4d4f', 'notice_level', 'D', 3, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (13, 6, '成功', '1', '#60c041', 'log_status', 'S', 1, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_data (id, type_id, label, value, color, code, tag_type, sort, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (14, 6, '失败', '0', '#ff4d4f', 'log_status', 'D', 2, 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);


ALTER TABLE public.sa_system_dict_data ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_dict_type; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_dict_type DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_dict_type (id, name, code, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, '性别', 'gender', 1, NULL, 1, 1, '2026-10-01 11:01:18', '2026-10-06 19:15:56.673', NULL);
INSERT INTO public.sa_system_dict_type (id, name, code, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2, '数据状态', 'data_status', 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_type (id, name, code, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3, '是否', 'yes_or_no', 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_type (id, name, code, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (4, '公告类型', 'notice_type', 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_type (id, name, code, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (5, '公告级别', 'notice_level', 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_dict_type (id, name, code, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (6, '日志状态', 'log_status', 1, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);


ALTER TABLE public.sa_system_dict_type ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_menu; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_menu DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (100, 0, '监控中心', 'Monitor', '', 1, '/monitor', 'Layout', '', 'monitor', 10, '', 2, 2, 2, 2, 2, 1, '', '[]', 0, NULL, 1, '服务器 Agent 监控入口', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (101, 100, '监控总览', 'MonitorOverview', 'monitor:overview', 2, 'overview', 'monitor/overview/index', '', 'monitor', 11, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (102, 100, '服务器列表', 'MonitorAgents', 'monitor:agent:list', 2, 'agents', 'monitor/agent/index', '', 'table', 12, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (103, 100, '服务器详情', 'MonitorAgentDetail', 'monitor:agent:detail', 2, 'agents/:id', 'monitor/agent-detail/index', '', 'document', 13, '', 2, 2, 1, 2, 2, 2, '', '[]', 0, NULL, 1, '参数路由，菜单中隐藏', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (104, 100, '告警中心', 'MonitorAlerts', 'monitor:alert:list', 2, 'alerts', 'monitor/alert/index', '', 'shield', 14, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (106, 100, '高危命令', NULL, 'monitor:dangerous-command:list', 2, 'dangerous-command', 'monitor/dangerous-command/index', NULL, 'el-icon-WalletFilled', 16, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, 'SSH 高危命令拦截规则管理', NULL, 1, '2026-10-07 13:59:58', '2026-10-07 18:19:04.5', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (107, 100, '计划任务', NULL, 'monitor:job:list', 2, 'job', 'monitor/job/index', NULL, 'el-icon-Clock', 17, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, '定时任务调度与管理', NULL, 1, '2026-10-07 19:46:24', '2026-10-07 20:43:00.817', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (108, 100, '任务日志', 'MonitorJobLog', 'monitor:job-log:list', 2, 'job-log', 'monitor/job/log', '', 'document', 18, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '计划任务执行日志', NULL, NULL, '2026-10-07 19:46:24', '2026-10-07 19:46:24', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (200, 0, '系统管理', 'System', '', 1, '/system', 'Layout', '', 'system', 20, '', 2, 2, 2, 2, 2, 1, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (201, 200, '用户管理', 'User', 'sys:user:list', 2, 'user', 'system/user/index', '', 'group', 21, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (202, 200, '部门管理', 'Dept', 'sys:dept:list', 2, 'dept', 'system/dept/index', '', 'tree', 22, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (203, 200, '角色管理', 'Role', 'sys:role:list', 2, 'role', 'system/role/index', '', 'role', 23, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (204, 200, '岗位管理', 'Post', 'sys:post:list', 2, 'post', 'system/post/index', '', 'security', 24, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (205, 200, '菜单管理', 'Menu', 'sys:menu:list', 2, 'menu', 'system/menu/index', '', 'menu', 25, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (206, 200, '字典管理', 'Dict', 'sys:dict:list', 2, 'dict', 'system/dict/index', '', 'dict', 26, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (207, 200, '系统配置', 'SysConfig', 'sys:config:list', 2, 'config', 'system/config/index', '', 'setting', 27, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (208, 200, '通知公告', 'Notice', 'sys:notice:list', 2, 'notice', 'system/notice/index', '', 'file', 28, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (209, 200, '操作日志', 'OperLog', 'sys:log:list', 2, 'log', 'system/log/index', '', 'code', 29, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (210, 200, '登录日志', 'LoginLog', 'sys:login-log:list', 2, 'login-log', 'system/login-log/index', '', 'api', 30, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (211, 200, '附件管理', NULL, 'sys:attachment:list', 2, 'attachment', 'system/attachment/index', NULL, 'el-icon-Paperclip', 31, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, '附件分类树 + 附件上传', NULL, 1, '2026-10-06 18:35:20', '2026-10-06 18:49:35.661', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (212, 200, '缓存管理', NULL, 'sys:cache:list', 2, 'cache', 'system/cache/index', NULL, 'el-icon-SuitcaseLine', 32, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, 'Redis / 进程内缓存浏览与清理', NULL, 1, '2026-10-06 18:59:03', '2026-10-06 19:13:44.513', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (213, 200, '在线用户', NULL, 'sys:online:list', 2, 'online', 'system/online/index', NULL, 'el-icon-UserFilled', 33, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, '登录会话列表与强制下线', NULL, 1, '2026-10-06 19:44:37', '2026-10-06 20:00:33.699', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1021, 102, '连接配置', 'MonitorAccessManage', 'monitor:access:manage', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '编辑服务器 SSH/RDP 连接信息', NULL, NULL, '2026-10-06 22:32:31', '2026-10-06 22:32:31', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1022, 102, 'SSH连接', 'MonitorSSHConnect', 'monitor:ssh:connect', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '发起 SSH 终端连接', NULL, NULL, '2026-10-06 22:32:31', '2026-10-06 22:32:31', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1023, 102, 'RDP连接', 'MonitorRDPConnect', 'monitor:rdp:connect', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '发起 RDP 远程桌面连接', NULL, NULL, '2026-10-06 22:32:31', '2026-10-06 22:32:31', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1024, 102, '告警设置', 'MonitorAlertRuleUpdate', 'monitor:alert:rule:update', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '设置该服务器的资源告警阈值（单机覆盖）', NULL, NULL, '2026-10-08 23:58:48', '2026-10-08 23:58:48', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1061, 106, '新增规则', 'DangerousCommandCreate', 'monitor:dangerous-command:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '新增高危命令拦截规则', NULL, NULL, '2026-10-07 13:59:58', '2026-10-07 13:59:58', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1062, 106, '修改规则', 'DangerousCommandUpdate', 'monitor:dangerous-command:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '修改高危命令拦截规则', NULL, NULL, '2026-10-07 13:59:58', '2026-10-07 13:59:58', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1063, 106, '删除规则', 'DangerousCommandDelete', 'monitor:dangerous-command:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '删除高危命令拦截规则', NULL, NULL, '2026-10-07 13:59:58', '2026-10-07 13:59:58', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1071, 107, '新增任务', 'JobCreate', 'monitor:job:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '新增计划任务', NULL, NULL, '2026-10-07 19:46:24', '2026-10-07 19:46:24', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1072, 107, '修改任务', 'JobUpdate', 'monitor:job:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '修改计划任务', NULL, NULL, '2026-10-07 19:46:24', '2026-10-07 19:46:24', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1073, 107, '删除任务', 'JobDelete', 'monitor:job:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '删除计划任务', NULL, NULL, '2026-10-07 19:46:24', '2026-10-07 19:46:24', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1074, 107, '手动执行', 'JobRun', 'monitor:job:run', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '手动执行计划任务', NULL, NULL, '2026-10-07 19:46:24', '2026-10-07 19:46:24', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1081, 108, '清空日志', 'JobLogClean', 'monitor:job-log:delete', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '清空任务执行日志', NULL, NULL, '2026-10-07 19:46:24', '2026-10-07 19:46:24', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2010, 201, '列表', 'UserList', 'sys:user:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2011, 201, '用户新增', 'UserCreate', 'sys:user:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2012, 201, '用户修改', 'UserUpdate', 'sys:user:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2013, 201, '用户删除', 'UserDelete', 'sys:user:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2014, 201, '重置密码', 'UserResetPassword', 'sys:user:reset-password', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (105, 100, '会话审计', NULL, 'monitor:audit:view', 2, 'audit', 'monitor/audit/index', NULL, 'el-icon-Calendar', 15, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, '统一会话审计：SSH / RDP / VNC 会话记录、命令流与录像回放', NULL, 1, '2026-10-06 22:32:31', '2026-12-17 17:46:04.366138', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2015, 201, '用户导出', 'UserExport', 'sys:user:export', 3, '', '', '', '', 5, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2016, 201, '用户导入', 'UserImport', 'sys:user:import', 3, '', '', '', '', 6, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2017, 201, '菜单设置', 'UserAssignMenu', 'sys:user:assign-menu', 3, '', '', '', '', 7, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '为用户单独授权可见菜单', NULL, NULL, '2026-10-06 20:47:53', '2026-10-06 20:47:53', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2020, 202, '列表', 'DeptList', 'sys:dept:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2021, 202, '部门新增', 'DeptCreate', 'sys:dept:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2022, 202, '部门修改', 'DeptUpdate', 'sys:dept:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2023, 202, '部门删除', 'DeptDelete', 'sys:dept:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2030, 203, '列表', 'RoleList', 'sys:role:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2031, 203, '角色新增', 'RoleCreate', 'sys:role:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2032, 203, '角色修改', 'RoleUpdate', 'sys:role:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2033, 203, '角色删除', 'RoleDelete', 'sys:role:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2034, 203, '分配菜单', 'RoleAssignMenu', 'sys:role:assign-menu', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2040, 204, '列表', 'PostList', 'sys:post:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2041, 204, '岗位新增', 'PostCreate', 'sys:post:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2042, 204, '岗位修改', 'PostUpdate', 'sys:post:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2043, 204, '岗位删除', 'PostDelete', 'sys:post:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2050, 205, '列表', 'MenuList', 'sys:menu:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2051, 205, '菜单新增', 'MenuCreate', 'sys:menu:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2052, 205, '菜单修改', 'MenuUpdate', 'sys:menu:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2053, 205, '菜单删除', 'MenuDelete', 'sys:menu:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2060, 206, '列表', 'DictList', 'sys:dict:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2061, 206, '字典新增', 'DictCreate', 'sys:dict:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2062, 206, '字典修改', 'DictUpdate', 'sys:dict:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2063, 206, '字典删除', 'DictDelete', 'sys:dict:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2070, 207, '列表', 'ConfigList', 'sys:config:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2071, 207, '配置新增', 'ConfigCreate', 'sys:config:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2072, 207, '配置修改', 'ConfigUpdate', 'sys:config:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2073, 207, '配置删除', 'ConfigDelete', 'sys:config:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2074, 207, '刷新缓存', 'ConfigRefresh', 'sys:config:refresh', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2080, 208, '列表', 'NoticeList', 'sys:notice:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2081, 208, '公告新增', 'NoticeCreate', 'sys:notice:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2082, 208, '公告修改', 'NoticeUpdate', 'sys:notice:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2083, 208, '公告删除', 'NoticeDelete', 'sys:notice:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2084, 208, '公告发布', 'NoticePublish', 'sys:notice:publish', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2085, 208, '公告撤回', 'NoticeRevoke', 'sys:notice:revoke', 3, '', '', '', '', 5, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2090, 209, '列表', 'OperLogList', 'sys:log:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2091, 209, '日志删除', 'OperLogDelete', 'sys:log:delete', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2100, 210, '列表', 'LoginLogList', 'sys:login-log:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2101, 210, '登录日志删除', 'LoginLogDelete', 'sys:login-log:delete', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2110, 211, '列表', 'AttachmentList', 'sys:attachment:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2111, 211, '分类新增', 'AttachmentCategoryCreate', 'sys:attachment:category:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2112, 211, '分类修改', 'AttachmentCategoryUpdate', 'sys:attachment:category:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2113, 211, '分类删除', 'AttachmentCategoryDelete', 'sys:attachment:category:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2114, 211, '附件上传', 'AttachmentUpload', 'sys:attachment:upload', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2115, 211, '附件修改', 'AttachmentUpdate', 'sys:attachment:update', 3, '', '', '', '', 5, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2116, 211, '附件删除', 'AttachmentDelete', 'sys:attachment:delete', 3, '', '', '', '', 6, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-06 18:35:20', '2026-10-06 18:35:20', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2120, 212, '列表', 'CacheList', 'sys:cache:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2121, 212, '缓存清理', 'CacheClear', 'sys:cache:clear', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-06 18:59:03', '2026-10-06 18:59:03', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2130, 213, '列表', 'OnlineList', 'sys:online:list', 3, '', '', '', '', 0, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '只读授权入口', NULL, NULL, '2026-10-06 21:16:34', '2026-10-06 21:16:34', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2131, 213, '强制下线', 'OnlineKick', 'sys:online:kick', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '', NULL, NULL, '2026-10-06 19:44:37', '2026-10-06 19:44:37', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1025, 102, '结束进程', 'MonitorSSHProcessKill', 'monitor:ssh:process:kill', 3, '', '', '', '', 5, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '在 SSH 终端的系统进程面板中结束进程（高危）', NULL, NULL, '2026-10-09 13:24:44.94', '2026-10-09 13:24:44.94', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1026, 102, '重启进程', 'MonitorSSHProcessRestart', 'monitor:ssh:process:restart', 3, '', '', '', '', 6, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '重启 systemd 托管的进程（高危）', NULL, NULL, '2026-10-09 13:29:31.961', '2026-10-09 13:29:31.961', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1027, 102, '文件读取', 'SftpFileRead', 'monitor:sftp:read', 3, '', '', '', '', 7, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, 'SSH 终端 SFTP 在线读取远程文件', NULL, NULL, '2026-10-12 23:49:17.075994', '2026-10-12 23:49:17.075994', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1028, 102, '文件写入', 'SftpFileWrite', 'monitor:sftp:write', 3, '', '', '', '', 8, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, 'SSH 终端 SFTP 在线写入远程文件', NULL, NULL, '2026-10-12 23:49:17.075994', '2026-10-12 23:49:17.075994', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1029, 102, '服务操作', 'MonitorSSHServiceManage', 'monitor:ssh:service:manage', 3, '', '', '', '', 9, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, 'SSH 控制台系统服务面板的启停/重启/开机自启（高危）', NULL, NULL, '2026-10-12 23:49:17.075994', '2026-10-12 23:49:17.075994', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1030, 102, '清理数据', 'MonitorMetricsClean', 'monitor:metrics:clean', 3, '', '', '', '', 10, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '清理该服务器在时序库中的采集指标与采集回执（不可逆）', NULL, NULL, '2026-10-12 23:49:17.075994', '2026-10-12 23:49:17.075994', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1041, 104, '清理告警', 'MonitorAlertDelete', 'monitor:alert:delete', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '批量清理告警记录（仍在活动的告警会被同时结束）', NULL, NULL, '2026-10-12 23:49:17.075994', '2026-10-12 23:49:17.075994', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1082, 108, '清理日志', 'JobLogDelete', 'monitor:job-log:delete', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '批量清理选中的任务执行日志', NULL, NULL, '2026-10-12 23:49:17.075994', '2026-10-12 23:49:17.075994', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (300, 0, 'AI 中心', 'AiCenter', '', 1, '/ai', 'Layout', '', 'api', 15, '', 2, 2, 2, 2, 2, 1, '', '[]', 0, NULL, 1, '大模型服务商、助手设置与 AI 运维入口', NULL, NULL, '2026-12-13 11:39:22.80707', '2026-12-13 11:39:22.80707', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (301, 300, 'AI 服务商', 'AiProvider', 'ai:provider:list', 2, 'provider', 'ai/provider/index', '', 'setting', 31, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '大模型服务商接入：添加服务商、管理模型与助手设置', NULL, NULL, '2026-12-13 11:39:22.80707', '2026-12-13 11:39:22.80707', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3011, 301, '新增服务商', 'AiProviderCreate', 'ai:provider:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '添加大模型服务商', NULL, NULL, '2026-12-13 11:39:22.80707', '2026-12-13 11:39:22.80707', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3012, 301, '修改服务商', 'AiProviderUpdate', 'ai:provider:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '编辑服务商连接信息 / API Key / 模型目录', NULL, NULL, '2026-12-13 11:39:22.80707', '2026-12-13 11:39:22.80707', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3013, 301, '删除服务商', 'AiProviderDelete', 'ai:provider:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '删除大模型服务商', NULL, NULL, '2026-12-13 11:39:22.80707', '2026-12-13 11:39:22.80707', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3014, 301, '连通测试', 'AiProviderTest', 'ai:provider:test', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '服务商连通测试与模型目录刷新', NULL, NULL, '2026-12-13 11:39:22.80707', '2026-12-13 11:39:22.80707', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3015, 301, '助手设置', 'AiSettingsUpdate', 'ai:settings:update', 3, '', '', '', '', 5, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '修改助手行为设置与清除对话历史', NULL, NULL, '2026-12-13 11:39:22.80707', '2026-12-13 11:39:22.80707', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3031, 303, '修改工具策略', 'AiToolPolicy', 'ai:settings:update', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '修改按工具的分级授权策略', NULL, NULL, '2026-12-13 19:11:49.111013', '2026-12-13 19:11:49.111013', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3211, 321, '基线体检', 'SecurityScan', 'security:scan', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '执行本机基线体检与远程主机扫描', NULL, NULL, '2026-12-13 19:11:49.111013', '2026-12-13 19:11:49.111013', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3212, 321, '防火墙管理', 'SecurityFirewall', 'security:firewall', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '放行/封禁端口、启停防火墙', NULL, NULL, '2026-12-13 19:11:49.111013', '2026-12-13 19:11:49.111013', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3213, 321, 'FIM 管理', 'SecurityFim', 'security:fim', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '重建文件完整性基线', NULL, NULL, '2026-12-13 19:11:49.111013', '2026-12-13 19:11:49.111013', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3214, 321, '威胁处置', 'SecurityThreat', 'security:threat', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '立即扫描威胁与标记已处理', NULL, NULL, '2026-12-13 19:11:49.111013', '2026-12-13 19:11:49.111013', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (111, 100, '事件中心', 'MonitorEventCenter', 'monitor:eventcenter:view', 2, 'event-center', 'monitor/event-center/index', '', 'el-icon-Bell', 21, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '采集器信号按策略聚合为事件：可审计、可处置、可回滚（移植自 OpsMini 事件中心）', NULL, NULL, '2026-12-14 00:26:04.895198', '2026-12-14 00:26:04.895198', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1111, 111, '事件处置', 'MonitorEventCenterAct', 'monitor:eventcenter:act', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '忽略/接管/判定事件，执行隔离、封禁、冻结与还原', NULL, NULL, '2026-12-14 00:26:04.895198', '2026-12-14 00:26:04.895198', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1112, 111, '事件中心配置', 'MonitorEventCenterConfig', 'monitor:eventcenter:config', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '管理触发策略、降噪窗口、数据保留与急停', NULL, NULL, '2026-12-14 00:26:04.895198', '2026-12-14 00:26:04.895198', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (112, 100, '变更管理', 'MonitorChange', 'monitor:change:view', 2, 'change', 'monitor/change/index', '', 'document', 22, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '主机变更事实：配置/软件包/服务/账号/防火墙/定时任务，含哈希链校验与回滚', NULL, NULL, '2026-12-14 22:20:45.754612', '2026-12-14 22:20:45.754612', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1121, 112, '变更回滚', 'MonitorChangeAct', 'monitor:change:act', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '按快照回滚配置/账号变更（需二次确认 RESTORE，仅限非敏感路径）', NULL, NULL, '2026-12-14 22:20:45.754612', '2026-12-14 22:20:45.754612', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1122, 112, '采集配置', 'MonitorChangeConfig', 'monitor:change:config', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '维护变更采集设置与忽略规则（硬黑名单不可解除）', NULL, NULL, '2026-12-14 22:20:45.754612', '2026-12-14 22:20:45.754612', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (320, 0, '安全中心', NULL, NULL, 1, '/security', 'Layout', NULL, 'el-icon-Opportunity', 16, NULL, 2, 2, 2, 2, 2, 1, NULL, '[]', 0, NULL, 1, '主机安全：基线体检、登录安全、防火墙、文件完整性、威胁检测与安全评分', NULL, 1, '2026-12-13 19:11:49.111013', '2026-12-15 19:35:59.272345', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (321, 320, '安全态势', NULL, NULL, 2, 'overview', 'security/index', NULL, 'client', 1, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, '安全总览、基线体检、登录安全、防火墙、FIM、威胁检测与多机扫描', NULL, 1, '2026-12-13 19:11:49.111013', '2026-12-15 19:36:19.263849', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (302, 300, 'MCP 管理', NULL, NULL, 2, 'mcp', 'ai/mcp/index', NULL, 'el-icon-Cherry', 32, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, '双向 MCP：对外发布工具端点与接入外部 MCP 服务', NULL, 1, '2026-12-13 19:11:49.111013', '2026-12-15 19:36:54.098342', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (303, 300, 'AI 工具权限', NULL, NULL, 2, 'permissions', 'ai/permissions/index', NULL, 'el-icon-ColdDrink', 33, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, '分级授权：按工具配置免确认/需确认/禁用，查看审批留痕', NULL, 1, '2026-12-13 19:11:49.111013', '2026-12-15 19:37:07.946236', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1051, 105, '清理会话', 'MonitorAuditDelete', 'monitor:audit:delete', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '批量清理会话审计记录（SSH / RDP / VNC，含命令流与录像）', NULL, NULL, '2026-10-12 23:49:17.075994', '2026-12-17 17:46:04.366138', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (109, 100, '告警规则', NULL, 'monitor:alert:rule:list', 2, 'alert-rule', 'monitor/alert-rule/index', NULL, 'el-icon-EditPen', 19, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, '资源告警阈值：全局默认与按角色配置', NULL, 1, '2026-10-08 23:58:48', '2026-12-15 19:37:59.777644', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1031, 102, '删除服务器', 'MonitorAgentDelete', 'monitor:agent:delete', 3, '', '', '', '', 11, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '删除该服务器及其全部关联数据（事件、告警、规则、变更、序列化数据与指标，不可逆）', NULL, NULL, '2026-12-16 20:46:08.533285', '2026-12-16 20:46:08.533285', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1032, 102, '系统管理', 'MonitorAgentSystem', 'monitor:agent:system', 3, '', '', '', '', 12, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '查看服务器进程/网络/端口/磁盘/用户/用户组（SSH 或 Agent 控制通道实时采集）', NULL, NULL, '2026-12-16 21:18:53.946708', '2026-12-16 21:18:53.946708', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1113, 111, '删除事件', 'MonitorEventCenterDelete', 'monitor:eventcenter:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '批量删除事件、攻击链、动作审计、信号、策略与隔离/封禁记录（不可逆）', NULL, NULL, '2026-12-16 21:18:54.002997', '2026-12-16 21:18:54.002997', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1114, 111, '隔离文件', 'MonitorEventCenterQuarantine', 'monitor:eventcenter:quarantine', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '隔离目标主机上的文件、还原或删除隔离记录', NULL, NULL, '2026-12-16 21:18:54.002997', '2026-12-16 21:18:54.002997', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1115, 111, '封禁 IP', 'MonitorEventCenterBlock', 'monitor:eventcenter:block', 3, '', '', '', '', 5, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '临时封禁来源 IP、解封或删除封禁记录', NULL, NULL, '2026-12-16 21:18:54.002997', '2026-12-16 21:18:54.002997', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1116, 111, '冻结进程', 'MonitorEventCenterFreeze', 'monitor:eventcenter:freeze', 3, '', '', '', '', 6, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '冻结/恢复目标主机上的进程（SIGSTOP/SIGCONT）', NULL, NULL, '2026-12-16 21:18:54.002997', '2026-12-16 21:18:54.002997', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1123, 112, '删除变更', 'MonitorChangeDelete', 'monitor:change:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '批量删除变更记录（连带差异正文、复核结果与快照索引，不可逆）', NULL, NULL, '2026-12-16 21:18:54.005734', '2026-12-16 21:18:54.005734', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1131, 113, '批量上传', 'MonitorBatchUpload', 'monitor:batch:upload', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '批量上传文件到多台 Linux/Windows 机器的指定目录', NULL, NULL, '2026-12-16 22:49:49.11482', '2026-12-16 22:49:49.11482', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1132, 113, '批量执行', 'MonitorBatchExec', 'monitor:batch:exec', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '在多台 Linux/Windows 机器上批量执行 Shell/Python 脚本（高危）', NULL, NULL, '2026-12-16 22:49:49.11482', '2026-12-16 22:49:49.11482', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1133, 113, '删除记录', 'MonitorBatchDelete', 'monitor:batch:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '批量删除上传记录与执行记录（含明细，不可逆）', NULL, NULL, '2026-12-16 22:49:49.11482', '2026-12-16 22:49:49.11482', NULL);
INSERT INTO public.sa_system_menu (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url, is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params, generate_id, generate_key, status, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (113, 100, '批量管理', NULL, 'monitor:batch:view', 2, 'batch', 'monitor/batch/index', NULL, 'hot', 23, NULL, 2, 2, 2, 2, 2, 2, NULL, '[]', 0, NULL, 1, '批量上传文件与批量执行 Shell/Python 脚本（Linux/Windows 分开），保留上传与执行记录', NULL, 1, '2026-12-16 22:49:49.11482', '2026-12-16 22:57:50.032421', NULL);


ALTER TABLE public.sa_system_menu ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_meta; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_meta DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_meta (key, value, remark, update_time) VALUES ('seed_time_localtime', 'done', '种子数据时间已按本地时区写入', '2026-10-01 13:39:24');


ALTER TABLE public.sa_system_meta ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_notice; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_notice DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_notice (id, title, type, content, status, level, publish_status, target_type, target_users, publisher_id, publish_time, revoke_time, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, '??????', 1, 'content', 1, 'L', 0, 1, NULL, NULL, NULL, NULL, '', 1, 1, '2026-10-06 18:09:59.17', '2026-10-06 18:09:59.17', '2026-10-06 18:10:06.481');
INSERT INTO public.sa_system_notice (id, title, type, content, status, level, publish_status, target_type, target_users, publisher_id, publish_time, revoke_time, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2, 'xss-test', 1, 'hello<img src=x alert(2)>world', 1, 'L', 0, 1, NULL, NULL, NULL, NULL, '', 1, 1, '2026-10-06 20:12:35.912', '2026-10-06 20:12:35.912', '2026-10-06 20:13:43.39');


ALTER TABLE public.sa_system_notice ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_post; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_post DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_post (id, name, code, sort, status, tenant_id, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, '系统管理员', 'sysadmin', 1, 1, 0, NULL, 1, 1, '2026-10-01 11:01:18', '2026-10-06 19:14:53.612', NULL);
INSERT INTO public.sa_system_post (id, name, code, sort, status, tenant_id, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (2, '运维工程师', 'ops', 2, 1, 0, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_post (id, name, code, sort, status, tenant_id, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (3, '开发工程师', 'dev', 3, 1, 0, '', 1, 1, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);
INSERT INTO public.sa_system_post (id, name, code, sort, status, tenant_id, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (4, 'smoke', 'smoke_test', 9, 1, 0, NULL, NULL, NULL, NULL, NULL, '2026-10-01 12:35:21.594');
INSERT INTO public.sa_system_post (id, name, code, sort, status, tenant_id, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (5, 'smoke', 'smoke2', 9, 1, 0, NULL, 1, 1, '2026-10-06 18:00:13.271', '2026-10-06 18:00:13.271', '2026-10-06 18:00:13.294');


ALTER TABLE public.sa_system_post ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_role; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_role DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_role (id, parent_id, name, code, level, data_scope, remark, sort, tenant_id, status, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, 0, '超级管理员', 'super_admin', 100, 1, '系统内置角色，拥有全部权限', 1, 0, 1, 1, 1, '2026-10-01 11:01:18', '2026-10-06 18:03:26.393', NULL);
INSERT INTO public.sa_system_role (id, parent_id, name, code, level, data_scope, remark, sort, tenant_id, status, created_by, updated_by, create_time, update_time, delete_time) VALUES (2, 0, '运维人员', 'ops', 50, 2, '负责服务器监控与日志查看', 2, 0, 1, 1, 1, '2026-10-01 11:01:18', '2026-10-06 21:30:42.225', NULL);
INSERT INTO public.sa_system_role (id, parent_id, name, code, level, data_scope, remark, sort, tenant_id, status, created_by, updated_by, create_time, update_time, delete_time) VALUES (3, 0, '只读访客', 'viewer', 10, 4, '仅可查看监控数据', 3, 0, 1, 1, 1, '2026-10-01 11:01:18', '2026-10-06 21:07:10.589', NULL);


ALTER TABLE public.sa_system_role ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_role_menu; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_role_menu DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1, 1, 100);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (2, 1, 101);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3, 1, 102);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (4, 1, 103);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (5, 1, 104);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6, 1, 200);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (7, 1, 201);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8, 1, 202);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9, 1, 203);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (10, 1, 204);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (11, 1, 205);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (12, 1, 206);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (13, 1, 207);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (14, 1, 208);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (15, 1, 209);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (16, 1, 210);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (17, 1, 2011);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (18, 1, 2012);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (19, 1, 2013);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (20, 1, 2014);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (21, 1, 2015);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (22, 1, 2016);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (23, 1, 2021);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (24, 1, 2022);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (25, 1, 2023);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (26, 1, 2031);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (27, 1, 2032);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (28, 1, 2033);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (29, 1, 2034);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (30, 1, 2041);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (31, 1, 2042);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (32, 1, 2043);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (33, 1, 2051);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (34, 1, 2052);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (35, 1, 2053);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (36, 1, 2061);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (37, 1, 2062);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (38, 1, 2063);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (39, 1, 2071);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (40, 1, 2072);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (41, 1, 2073);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (42, 1, 2074);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (43, 1, 2081);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (44, 1, 2082);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (45, 1, 2083);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (46, 1, 2084);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (47, 1, 2085);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (48, 1, 2091);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (49, 1, 2101);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1071, 1, 211);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1105, 1, 2111);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1106, 1, 2112);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1107, 1, 2113);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1108, 1, 2114);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1109, 1, 2115);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1110, 1, 2116);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1210, 1, 212);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1250, 1, 2121);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1637, 1, 213);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (1678, 1, 2131);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (2828, 1, 2017);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3030, 2, 100);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3031, 2, 101);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3032, 2, 102);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3033, 2, 103);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3034, 2, 104);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3035, 2, 200);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3036, 2, 209);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3037, 2, 210);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3038, 2, 213);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3414, 3, 100);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3415, 3, 101);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3416, 3, 102);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3417, 3, 103);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3418, 3, 104);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3419, 3, 200);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3420, 3, 209);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3421, 3, 2091);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3422, 3, 210);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3423, 3, 2101);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3424, 3, 213);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3425, 3, 2131);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3520, 1, 2010);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3528, 1, 2020);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3532, 1, 2030);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3537, 1, 2040);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3541, 1, 2050);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3545, 1, 2060);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3549, 1, 2070);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3554, 1, 2080);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3560, 1, 2090);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3562, 1, 2100);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3564, 1, 2110);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3571, 1, 2120);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (3573, 1, 2130);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (4122, 1, 105);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (4137, 1, 1021);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (4138, 1, 1022);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (4139, 1, 1023);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (5871, 1, 106);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (5889, 1, 1061);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (5890, 1, 1062);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (5891, 1, 1063);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (5952, 2, 106);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (5962, 3, 106);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6460, 1, 107);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6461, 1, 108);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6482, 1, 1071);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6483, 1, 1072);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6484, 1, 1073);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6485, 1, 1074);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6486, 1, 1081);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6548, 2, 107);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6549, 2, 108);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6560, 3, 107);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (6561, 3, 108);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (7988, 1, 109);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8006, 1, 1024);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8098, 1, 1025);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8191, 1, 1026);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8380, 1, 1027);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8381, 1, 1028);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8382, 1, 1029);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8383, 1, 1030);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8384, 1, 1041);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8385, 1, 1051);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8386, 1, 1082);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8408, 2, 1027);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8409, 2, 1028);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8512, 1, 300);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8513, 1, 301);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8514, 1, 3011);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8515, 1, 3012);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8516, 1, 3013);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8517, 1, 3014);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8518, 1, 3015);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8628, 1, 302);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8629, 1, 303);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8630, 1, 3031);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8631, 1, 320);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8632, 1, 321);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8633, 1, 3211);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8634, 1, 3212);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8635, 1, 3213);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8636, 1, 3214);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8777, 1, 111);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8778, 1, 1111);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8779, 1, 1112);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8929, 2, 111);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8930, 2, 1111);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8931, 2, 1112);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (8932, 3, 111);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9086, 1, 112);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9087, 1, 1121);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9088, 1, 1122);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9089, 2, 112);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9090, 2, 1121);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9091, 2, 1122);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9092, 3, 112);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9215, 1, 1031);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9339, 1, 1032);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9365, 1, 1113);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9366, 1, 1114);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9367, 1, 1115);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9368, 1, 1116);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9379, 1, 1123);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9553, 1, 113);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9554, 1, 1131);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9555, 1, 1132);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9556, 1, 1133);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9557, 2, 113);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9558, 2, 1131);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9559, 2, 1132);
INSERT INTO public.sa_system_role_menu (id, role_id, menu_id) VALUES (9560, 3, 113);


ALTER TABLE public.sa_system_role_menu ENABLE TRIGGER ALL;

--
-- Data for Name: sa_system_tenant; Type: TABLE DATA; Schema: public; Owner: -
--

ALTER TABLE public.sa_system_tenant DISABLE TRIGGER ALL;

INSERT INTO public.sa_system_tenant (id, tenant_name, tenant_code, contact_name, contact_phone, contact_email, address, logo_url, status, expire_time, max_users, max_depts, max_roles, remark, created_by, updated_by, create_time, update_time, delete_time) VALUES (1, '默认租户', 'default', '系统管理员', '13800000000', 'admin@localhost', '', '', 1, NULL, 0, 0, 0, '单租户部署，仅作数据保真', 0, 0, '2026-10-01 11:01:18', '2026-10-01 11:01:18', NULL);


ALTER TABLE public.sa_system_tenant ENABLE TRIGGER ALL;

--
-- Name: alert_rules_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.alert_rules_id_seq', 19, true);


--
-- Name: dangerous_commands_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.dangerous_commands_id_seq', 1, false);


--
-- Name: ec_policies_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.ec_policies_id_seq', 6, true);


--
-- Name: sa_job_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_job_id_seq', 5, true);


--
-- Name: sa_job_job_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_job_job_id_seq', 5, true);


--
-- Name: sa_system_category_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_category_id_seq', 5, true);


--
-- Name: sa_system_config_group_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_config_group_id_seq', 3, true);


--
-- Name: sa_system_config_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_config_id_seq', 10, true);


--
-- Name: sa_system_dept_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_dept_id_seq', 5, true);


--
-- Name: sa_system_dict_data_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_dict_data_id_seq', 14, true);


--
-- Name: sa_system_dict_type_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_dict_type_id_seq', 6, true);


--
-- Name: sa_system_menu_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_menu_id_seq', 3214, true);


--
-- Name: sa_system_notice_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_notice_id_seq', 2, true);


--
-- Name: sa_system_post_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_post_id_seq', 5, true);


--
-- Name: sa_system_role_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_role_id_seq', 3, true);


--
-- Name: sa_system_role_menu_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_role_menu_id_seq', 9560, true);


--
-- Name: sa_system_tenant_id_seq; Type: SEQUENCE SET; Schema: public; Owner: -
--

SELECT pg_catalog.setval('public.sa_system_tenant_id_seq', 1, true);


--
-- PostgreSQL database dump complete
--

\unrestrict GJ5eKFsNBlmmihYcOLNhPtZtNIFZljVc09M2mGDVzEbIZx0EWZuaoafwkJu5phW

