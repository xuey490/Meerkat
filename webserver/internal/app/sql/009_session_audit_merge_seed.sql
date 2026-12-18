-- =============================================================================
-- 会话审计菜单合并（009）
--
-- 原「会话审计」(105，SSH) 与「远程桌面会话」(110，RDP/VNC) 合并为统一的「会话审计」：
-- 页面默认展示全部协议（SSH / RDP / VNC），支持按协议、主机、操作人、状态、时间与关键字筛选。
-- 后端新增统一接口 /api/v1/monitor/sessions（列表 / 录像 / 批量清理），旧接口保留兼容。
--
-- 本脚本幂等：每次启动都会清理旧菜单节点与角色授权，并把清理权限说明更新为统一口径。
-- =============================================================================

DELETE FROM sa_system_role_menu WHERE menu_id IN (110, 1101);
DELETE FROM sa_system_menu WHERE id IN (110, 1101);

UPDATE sa_system_menu
SET remark = '统一会话审计：SSH / RDP / VNC 会话记录、命令流与录像回放',
    update_time = localtimestamp
WHERE id = 105;

UPDATE sa_system_menu
SET remark = '批量清理会话审计记录（SSH / RDP / VNC，含命令流与录像）',
    update_time = localtimestamp
WHERE id = 1051;
