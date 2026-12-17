-- =============================================================================
-- 告警通知渠道菜单种子（007）
--
-- 背景：告警通知渠道从「全局 settings 键」改成独立表 + 发送日志后，需要一个配置入口。
-- 渠道配置页的字段完全由后端下发（internal/notify/meta.go 的 TypeSpecs），
-- 因此这个菜单只挂一个页面，不再随渠道类型变化。
--
-- 权限标识划分：
--   monitor:alert:channel:list    查看渠道与发送记录
--   monitor:alert:channel:update  新建/修改/删除/启停渠道
--   monitor:alert:channel:test    发送测试消息（会真的往群里/邮箱发消息）
--
-- 全部语句幂等：ON CONFLICT DO NOTHING + 固定主键，可随服务启动重复执行。
-- =============================================================================

-- ---------------------------------------------------------------------------
-- 菜单节点（type=2）
--   sort 21 紧跟「告警规则」(19) 与「远程桌面会话」(20)，
--   让「告警中心 → 告警规则 → 通知渠道」在侧边栏连成一组。
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (111, 100, '通知渠道', 'MonitorAlertChannel', 'monitor:alert:channel:list', 2, 'alert-channel',
   'monitor/alert-channel/index', '', 'message', 21, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1,
   '告警通知渠道：面板 / 邮件 / 企业微信 / 钉钉 / 飞书 / Webhook', localtimestamp, localtimestamp)
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- 按钮权限（type=3）
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (1111, 111, '修改渠道', 'MonitorAlertChannelUpdate', 'monitor:alert:channel:update', 3, '', '', '', '', 1, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '新建/修改/删除/启停通知渠道', localtimestamp, localtimestamp),
  (1112, 111, '测试发送', 'MonitorAlertChannelTest', 'monitor:alert:channel:test', 3, '', '', '', '', 2, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '向渠道发送测试消息（会真的投递到群/邮箱）', localtimestamp, localtimestamp)
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- slug 回填（幂等；只在为空时写入，绝不覆盖人工修改）
--   原因同 002_menu_seed.sql 的说明：种子用 ON CONFLICT DO NOTHING，
--   老库里已存在的行拿不到后补的 slug，表现为「菜单可见但接口 403」。
-- ---------------------------------------------------------------------------
UPDATE sa_system_menu SET slug = 'monitor:alert:channel:list' WHERE id = 111 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:alert:channel:update' WHERE id = 1111 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:alert:channel:test' WHERE id = 1112 AND (slug IS NULL OR slug = '');

-- ---------------------------------------------------------------------------
-- 角色菜单授权
--   超级管理员（1）：全部菜单（含本次新增）
--   运维人员（2）：可看可配可测 —— 值班人员需要自己加群机器人
--   只读访客（3）：只给查看，不给改配置，也不给发测试消息
--     （测试消息会真的投递到运维群，只读角色不该有这个能力）
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_role_menu (role_id, menu_id) VALUES
  (1, 111), (1, 1111), (1, 1112),
  (2, 111), (2, 1111), (2, 1112),
  (3, 111)
ON CONFLICT DO NOTHING;
