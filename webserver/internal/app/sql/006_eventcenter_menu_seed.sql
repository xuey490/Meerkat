-- =============================================================================
-- 菜单种子：事件中心（移植自 OpsMini 事件中心：信号/事件/策略/动作审计/隔离封禁/信号流）。
-- 字段约定与 005_porting_menu_seed.sql 一致：
--   type 1 目录 / 2 菜单 / 3 按钮 / 4 外链
--   component 顶层目录固定 Layout；子菜单写视图路径
--   slug 权限标识（前端 v-hasPerm / 后端 RequirePerm）
-- 全部语句幂等：ON CONFLICT DO NOTHING + 固定主键，可随服务启动重复执行。
-- 事件中心挂在「监控中心」（100）目录下，读接口 view、处置 act、配置 config。
-- =============================================================================

INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (111, 100, '事件中心', 'MonitorEventCenter', 'monitor:eventcenter:view', 2, 'event-center', 'monitor/event-center/index', '', 'el-icon-Bell', 21, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '采集器信号按策略聚合为事件：可审计、可处置、可回滚（移植自 OpsMini 事件中心）', localtimestamp, localtimestamp),
  (1111, 111, '事件处置', 'MonitorEventCenterAct', 'monitor:eventcenter:act', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '忽略/接管/判定事件，执行隔离、封禁、冻结与还原', localtimestamp, localtimestamp),
  (1112, 111, '事件中心配置', 'MonitorEventCenterConfig', 'monitor:eventcenter:config', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '管理触发策略、降噪窗口、数据保留与急停', localtimestamp, localtimestamp),
  -- 处置动作与删除单独授权：能看事件不等于能隔离文件/封禁 IP/冻结进程，更不等于能删记录。
  (1113, 111, '删除事件', 'MonitorEventCenterDelete', 'monitor:eventcenter:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '批量删除事件、攻击链、动作审计、信号、策略与隔离/封禁记录（不可逆）', localtimestamp, localtimestamp),
  (1114, 111, '隔离文件', 'MonitorEventCenterQuarantine', 'monitor:eventcenter:quarantine', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '隔离目标主机上的文件、还原或删除隔离记录', localtimestamp, localtimestamp),
  (1115, 111, '封禁 IP', 'MonitorEventCenterBlock', 'monitor:eventcenter:block', 3, '', '', '', '', 5, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '临时封禁来源 IP、解封或删除封禁记录', localtimestamp, localtimestamp),
  (1116, 111, '冻结进程', 'MonitorEventCenterFreeze', 'monitor:eventcenter:freeze', 3, '', '', '', '', 6, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '冻结/恢复目标主机上的进程（SIGSTOP/SIGCONT）', localtimestamp, localtimestamp) ON CONFLICT DO NOTHING;

-- 与 002 的口径一致：内置超管角色可见全部菜单（超管在后端按 IsSuper 直通，
-- 这里补一条角色授权只为口径统一；普通角色由管理员在「角色管理/菜单管理」里分配）。
INSERT INTO sa_system_role_menu (role_id, menu_id)
SELECT 1, id FROM sa_system_menu WHERE id IN (111, 1111, 1112, 1113, 1114, 1115, 1116) ON CONFLICT DO NOTHING;
