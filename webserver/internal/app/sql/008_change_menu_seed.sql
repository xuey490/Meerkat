-- =============================================================================
-- 变更管理菜单种子（008）
--
-- 变更模块是「主机上发生过的修改」的事实层：配置改动、软件包安装升级、
-- 服务状态变化、账号权限变更、防火墙规则、定时任务。
-- 它是排查故障的**上下文**，不是告警 —— 所以放在监控中心里与告警平级，
-- 而不是塞进事件中心（事件中心管的是「异常信号」，变更是「事实记录」）。
--
-- 权限标识：
--   monitor:change:view    查看变更列表/详情/时间轴/链校验
--   monitor:change:act     回滚变更（会覆盖线上配置文件，独立授权）
--   monitor:change:config  维护忽略规则与采集设置
--
-- 全部语句幂等：ON CONFLICT DO NOTHING + 固定主键，可随服务启动重复执行。
-- =============================================================================

-- ---------------------------------------------------------------------------
-- 菜单节点（type=2）
--   sort 22 排在「通知渠道」(21) 之后，形成
--   「告警中心 → 告警规则 → 通知渠道 → 变更管理」的排查动线。
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (112, 100, '变更管理', 'MonitorChange', 'monitor:change:view', 2, 'change',
   'monitor/change/index', '', 'document', 22, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1,
   '主机变更事实：配置/软件包/服务/账号/防火墙/定时任务，含哈希链校验与回滚',
   localtimestamp, localtimestamp)
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- 按钮权限（type=3）
--   回滚单独授权：它会覆盖线上配置文件，误触一次就可能让服务起不来，
--   因此不与「查看」合并 —— 只读角色不该有回滚能力。
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (1121, 112, '变更回滚', 'MonitorChangeAct', 'monitor:change:act', 3, '', '', '', '', 1, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '按快照回滚配置/账号变更（需二次确认 RESTORE，仅限非敏感路径）',
   localtimestamp, localtimestamp),
  (1122, 112, '采集配置', 'MonitorChangeConfig', 'monitor:change:config', 3, '', '', '', '', 2, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '维护变更采集设置与忽略规则（硬黑名单不可解除）',
   localtimestamp, localtimestamp),
  (1123, 112, '删除变更', 'MonitorChangeDelete', 'monitor:change:delete', 3, '', '', '', '', 3, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '批量删除变更记录（连带差异正文、复核结果与快照索引，不可逆）',
   localtimestamp, localtimestamp)
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- slug 回填（幂等；只在为空时写入，绝不覆盖人工修改）
--   原因同 002_menu_seed.sql：种子用 ON CONFLICT DO NOTHING，
--   老库里已存在的行拿不到后补的 slug，表现为「菜单可见但接口 403」。
-- ---------------------------------------------------------------------------
UPDATE sa_system_menu SET slug = 'monitor:change:view' WHERE id = 112 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:change:act' WHERE id = 1121 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:change:config' WHERE id = 1122 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:change:delete' WHERE id = 1123 AND (slug IS NULL OR slug = '');

-- ---------------------------------------------------------------------------
-- 角色菜单授权
--   超级管理员（1）：全部
--   运维人员（2）：可看可配可回滚 —— 值班人员需要自己回滚一次改错的配置
--   只读访客（3）：只给查看，不给回滚、不给改采集配置
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_role_menu (role_id, menu_id) VALUES
  (1, 112), (1, 1121), (1, 1122), (1, 1123),
  (2, 112), (2, 1121), (2, 1122),
  (3, 112)
ON CONFLICT DO NOTHING;
