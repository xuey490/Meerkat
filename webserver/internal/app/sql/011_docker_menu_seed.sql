-- =============================================================================
-- Docker 管理按钮权限（011）
--
-- Docker 状态与容器/镜像/存储卷/网络管理挂在「服务器列表」下，按单机操作授权。
-- 数据由目标机 Agent 控制通道（Linux）或 SSH 实时采集，不再依赖 Telegraf docker 插件。
--
-- 权限标识：
--   monitor:docker:view     查看 Docker 状态、容器/镜像/卷/网络、日志与详情
--   monitor:docker:operate  启动/停止/重启容器，拉取镜像，创建卷与网络
--   monitor:docker:delete   删除容器、镜像、存储卷、网络
--
-- 全部语句幂等：ON CONFLICT DO NOTHING + 固定主键，可随服务启动重复执行。
-- =============================================================================

INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (1033, 102, 'Docker查看', 'MonitorDockerView', 'monitor:docker:view', 3, '', '', '', '', 13, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '查看服务器 Docker 状态以及容器、镜像、存储卷、网络',
   localtimestamp, localtimestamp),
  (1034, 102, 'Docker操作', 'MonitorDockerOperate', 'monitor:docker:operate', 3, '', '', '', '', 14, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '启动/停止/重启容器，拉取镜像，创建存储卷与网络',
   localtimestamp, localtimestamp),
  (1035, 102, 'Docker删除', 'MonitorDockerDelete', 'monitor:docker:delete', 3, '', '', '', '', 15, '',
   2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '删除容器、镜像、存储卷与网络（不可逆）',
   localtimestamp, localtimestamp)
ON CONFLICT DO NOTHING;

UPDATE sa_system_menu SET slug = 'monitor:docker:view' WHERE id = 1033 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:docker:operate' WHERE id = 1034 AND (slug IS NULL OR slug = '');
UPDATE sa_system_menu SET slug = 'monitor:docker:delete' WHERE id = 1035 AND (slug IS NULL OR slug = '');

-- 超级管理员全部；运维可看可操作；只读访客只看。删除默认不授予运维，需管理员显式勾选。
INSERT INTO sa_system_role_menu (role_id, menu_id) VALUES
  (1, 1033), (1, 1034), (1, 1035),
  (2, 1033), (2, 1034),
  (3, 1033)
ON CONFLICT DO NOTHING;
