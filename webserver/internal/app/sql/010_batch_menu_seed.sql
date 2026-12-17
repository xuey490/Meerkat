-- =============================================================================
-- 批量管理菜单种子（010）
--
-- 批量管理提供「批量上传文件到多台机器指定目录」与「批量执行 Shell / Python 脚本」，
-- 并保留上传记录与执行记录。由于 Linux 与 Windows 内核/Shell/路径规则不同，
-- 上传与执行在接口与页面上均按系统分开（/monitor/batch/linux/* 与 /monitor/batch/windows/*）。
--
-- 权限标识：
--   monitor:batch:view    查看批量管理页面、可选机器列表、上传/执行记录与详情
--   monitor:batch:upload  发起批量上传（向多台机器写文件）
--   monitor:batch:exec    发起批量执行（在多台机器执行脚本，高危）
--   monitor:batch:delete  删除上传/执行记录
--
-- 全部语句幂等：ON CONFLICT DO NOTHING + 固定主键，可随服务启动重复执行。
-- =============================================================================

-- ---------------------------------------------------------------------------
-- 菜单节点（type=2）
--   sort 23 排在「变更管理」(22) 之后，挂在监控中心（100）下。
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (113, 100, '批量管理', 'MonitorBatch', 'monitor:batch:view', 2, 'batch',
   'monitor/batch/index', '', 'upload', 23, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1,
   '批量上传文件与批量执行 Shell/Python 脚本（Linux/Windows 分开），保留上传与执行记录',
   localtimestamp, localtimestamp)
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- 按钮权限（type=3）
--   批量执行会在多台机器上运行任意脚本，单独授权，不与查看合并。
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (1131, 113, '批量上传', 'MonitorBatchUpload', 'monitor:batch:upload', 3, '', '', '', '', 1, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '批量上传文件到多台 Linux/Windows 机器的指定目录',
   localtimestamp, localtimestamp),
  (1132, 113, '批量执行', 'MonitorBatchExec', 'monitor:batch:exec', 3, '', '', '', '', 2, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '在多台 Linux/Windows 机器上批量执行 Shell/Python 脚本（高危）',
   localtimestamp, localtimestamp),
  (1133, 113, '删除记录', 'MonitorBatchDelete', 'monitor:batch:delete', 3, '', '', '', '', 3, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '批量删除上传记录与执行记录（含明细，不可逆）',
   localtimestamp, localtimestamp)
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- slug 回填（幂等；只在为空时写入，绝不覆盖人工修改）
--   原因同 002_menu_seed.sql：种子用 ON CONFLICT DO NOTHING，
--   老库里已存在的行拿不到后补的 slug，表现为「菜单可见但接口 403」。
-- ---------------------------------------------------------------------------
UPDATE sa_system_menu SET slug = 'monitor:batch:view' WHERE id = 113 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:batch:upload' WHERE id = 1131 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:batch:exec' WHERE id = 1132 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:batch:delete' WHERE id = 1133 AND (slug IS NULL OR slug = '');

-- ---------------------------------------------------------------------------
-- 角色菜单授权
--   超级管理员（1）：全部
--   运维人员（2）：可查看、可上传、可执行（不含删除记录）
--   只读访客（3）：仅可查看页面与记录
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_role_menu (role_id, menu_id) VALUES
  (1, 113), (1, 1131), (1, 1132), (1, 1133),
  (2, 113), (2, 1131), (2, 1132),
  (3, 113)
ON CONFLICT DO NOTHING;
