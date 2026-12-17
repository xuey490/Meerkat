-- =============================================================================
-- 菜单种子：AI 中心（大模型服务商管理）。字段约定与 002_menu_seed.sql 一致：
--   type 1 目录 / 2 菜单 / 3 按钮 / 4 外链
--   component 顶层目录固定 Layout；子菜单写视图路径
--   slug 权限标识（前端 v-hasPerm / 后端 RequirePerm）
-- 全部语句幂等：ON CONFLICT DO NOTHING + 固定主键，可随服务启动重复执行。
-- =============================================================================

-- ---------------------------------------------------------------------------
-- AI 中心（目录 + 页面）
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (300, 0,   'AI 中心', 'AiCenter',       '',                  1, '/ai',       'Layout',                '', 'api', 15, '', 2, 2, 2, 2, 2, 1, '', '[]', 0, NULL, 1, '大模型服务商、助手设置与 AI 运维入口', localtimestamp, localtimestamp),
  (301, 300, 'AI 服务商', 'AiProvider',   'ai:provider:list',  2, 'provider',  'ai/provider/index',     '', 'setting', 31, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1, '大模型服务商接入：添加服务商、管理模型与助手设置', localtimestamp, localtimestamp) ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- 按钮权限（type=3，slug 与前端 v-hasPerm / 后端 guard 字面量一致）
-- ---------------------------------------------------------------------------
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (3011, 301, '新增服务商', 'AiProviderCreate', 'ai:provider:create', 3, '', '', '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '添加大模型服务商', localtimestamp, localtimestamp),
  (3012, 301, '修改服务商', 'AiProviderUpdate', 'ai:provider:update', 3, '', '', '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '编辑服务商连接信息 / API Key / 模型目录', localtimestamp, localtimestamp),
  (3013, 301, '删除服务商', 'AiProviderDelete', 'ai:provider:delete', 3, '', '', '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '删除大模型服务商', localtimestamp, localtimestamp),
  (3014, 301, '连通测试', 'AiProviderTest', 'ai:provider:test', 3, '', '', '', '', 4, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '服务商连通测试与模型目录刷新', localtimestamp, localtimestamp),
  (3015, 301, '助手设置', 'AiSettingsUpdate', 'ai:settings:update', 3, '', '', '', '', 5, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1, '修改助手行为设置与清除对话历史', localtimestamp, localtimestamp) ON CONFLICT DO NOTHING;
