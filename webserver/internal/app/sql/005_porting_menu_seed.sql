-- =============================================================================
-- 菜单种子：运维移植批次（MCP 双向 / AI 工具权限 / 主机安全中心）。
-- 字段约定与 004_ai_menu_seed.sql 一致：
--   type 1 目录 / 2 菜单 / 3 按钮 / 4 外链
--   component 顶层目录固定 Layout；子菜单写视图路径
--   slug 权限标识（前端 v-hasPerm / 后端 RequirePerm）
-- 全部语句幂等：ON CONFLICT DO NOTHING + 固定主键，可随服务启动重复执行。
-- =============================================================================

-- ---------------------------------------------------------------------------
-- AI 中心新增：MCP 管理（302）、AI 工具权限（303）
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (302, 300, 'MCP 管理', 'AiMcp',         'ai:mcp:manage',      2, 'mcp',         'ai/mcp/index',         '', 'connection', 32, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '双向 MCP：对外发布工具端点与接入外部 MCP 服务', localtimestamp, localtimestamp),
  (303, 300, 'AI 工具权限', 'AiTools',    'ai:provider:list',   2, 'permissions', 'ai/permissions/index', '', 'key',        33, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '分级授权：按工具配置免确认/需确认/禁用，查看审批留痕', localtimestamp, localtimestamp),
  (3031, 303, '修改工具策略', 'AiToolPolicy', 'ai:settings:update', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '修改按工具的分级授权策略', localtimestamp, localtimestamp) ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- 安全中心（目录 320 + 页面 321 + 按钮权限）
-- 读接口登录即可（无独立权限点）；写操作按模块拆分权限点。
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (320, 0,   '安全中心', 'SecurityCenter', '',               1, '/security',       'Layout',              '', 'lock',    16, '', 2, 2, 2, 2, 2, 1, '', '[]', 0, NULL, 1, '主机安全：基线体检、登录安全、防火墙、文件完整性、威胁检测与安全评分', localtimestamp, localtimestamp),
  (321, 320, '安全态势', 'SecurityOverview', 'security:view', 2, 'overview',      'security/index',      '', 'view',    1, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '安全总览、基线体检、登录安全、防火墙、FIM、威胁检测与多机扫描', localtimestamp, localtimestamp),
  (3211, 321, '基线体检', 'SecurityScan',     'security:scan',    3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '执行本机基线体检与远程主机扫描', localtimestamp, localtimestamp),
  (3212, 321, '防火墙管理', 'SecurityFirewall', 'security:firewall', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '放行/封禁端口、启停防火墙', localtimestamp, localtimestamp),
  (3213, 321, 'FIM 管理', 'SecurityFim',      'security:fim',     3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '重建文件完整性基线', localtimestamp, localtimestamp),
  (3214, 321, '威胁处置', 'SecurityThreat',   'security:threat',  3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '立即扫描威胁与标记已处理', localtimestamp, localtimestamp) ON CONFLICT DO NOTHING;
