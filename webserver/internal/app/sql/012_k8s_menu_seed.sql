-- Kubernetes 独立集群入口；只登记接入关系，不创建/销毁实际集群。
-- 固定主键 + ON CONFLICT 保持启动迁移幂等。
INSERT INTO sa_system_menu
  (id, parent_id, name, code, slug, type, path, component, method, icon, sort, link_url,
   is_iframe, is_keep_alive, is_hidden, is_fixed_tab, is_full_page, is_always_show, redirect, params,
   generate_id, generate_key, status, remark, create_time, update_time)
VALUES
  (114, 100, 'Kubernetes', 'MonitorK8s', 'monitor:k8s:view', 2, 'k8s',
   'monitor/k8s/index', '', 'monitor', 24, '', 2, 2, 2, 2, 2, 2, '', '[]', 0, NULL, 1,
   'Kubernetes 集群状态、节点、工作负载、Pod 日志与节点运维', localtimestamp, localtimestamp),
  (115, 100, 'Kubernetes 集群详情', 'MonitorK8sDetail', 'monitor:k8s:view', 2, 'k8s/:id',
   'monitor/k8s/detail', '', 'document', 25, '', 2, 2, 1, 2, 2, 2, '', '[]', 0, NULL, 1,
   '集群参数路由，侧栏隐藏', localtimestamp, localtimestamp),
  (1142, 114, 'K8s 运维', 'MonitorK8sOperate', 'monitor:k8s:operate', 3, '', '',
   '', '', 1, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   'Cordon、uncordon 和重启工作负载', localtimestamp, localtimestamp),
  (1143, 114, 'K8s 管理', 'MonitorK8sAdmin', 'monitor:k8s:admin', 3, '', '',
   '', '', 2, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   '登记/注销集群、worker 加入与移出（含 kubeadm reset）', localtimestamp, localtimestamp),
  (1144, 114, 'K8s 高风险运维', 'MonitorK8sDisrupt', 'monitor:k8s:disrupt', 3, '', '',
   '', '', 3, '', 2, 2, 2, 2, 2, 2, '', '', 0, NULL, 1,
   'drain、扩缩容、删除 Pod 和受控部署；会直接影响业务可用性，可按需从运维角色收回', localtimestamp, localtimestamp)
ON CONFLICT DO NOTHING;

-- 超管全部；运维读写；访客只读。管理权限不自动授予运维。
-- 高风险运维（1144）默认授予运维，保持拆分前的能力不变；管理员可按角色收回。
-- 已安装环境的 1142 备注仍停留在权限拆分前；启动时校正，不改角色授权。
UPDATE sa_system_menu
SET remark = 'Cordon、uncordon 和重启工作负载', update_time = localtimestamp
WHERE id = 1142;

UPDATE sa_system_menu
SET remark = 'drain、扩缩容、删除 Pod 和受控部署；会直接影响业务可用性，可按需从运维角色收回', update_time = localtimestamp
WHERE id = 1144;

INSERT INTO sa_system_role_menu (role_id, menu_id) VALUES
  (1, 114), (1, 115), (1, 1142), (1, 1143), (1, 1144),
  (2, 114), (2, 115), (2, 1142), (2, 1144),
  (3, 114), (3, 115)
ON CONFLICT DO NOTHING;
