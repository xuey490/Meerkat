-- ============================================================
-- 种子导入后的序列推进（表用显式 ID 插入，serial/identity 需同步）
-- 由 pg_get_serial_sequence 动态生成，仅覆盖存在序列的种子表
-- ============================================================
SELECT setval('public.sa_system_menu_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_menu), 0) + 1, false);
SELECT setval('public.sa_system_role_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_role), 0) + 1, false);
SELECT setval('public.sa_system_role_menu_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_role_menu), 0) + 1, false);
SELECT setval('public.sa_system_dept_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_dept), 0) + 1, false);
SELECT setval('public.sa_system_post_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_post), 0) + 1, false);
SELECT setval('public.sa_system_tenant_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_tenant), 0) + 1, false);
SELECT setval('public.sa_system_dict_type_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_dict_type), 0) + 1, false);
SELECT setval('public.sa_system_dict_data_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_dict_data), 0) + 1, false);
SELECT setval('public.sa_system_config_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_config), 0) + 1, false);
SELECT setval('public.sa_system_config_group_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_config_group), 0) + 1, false);
SELECT setval('public.sa_system_category_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_category), 0) + 1, false);
SELECT setval('public.sa_system_notice_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_system_notice), 0) + 1, false);
SELECT setval('public.dangerous_commands_id_seq', COALESCE((SELECT MAX(id) FROM public.dangerous_commands), 0) + 1, false);
SELECT setval('public.alert_rules_id_seq', COALESCE((SELECT MAX(id) FROM public.alert_rules), 0) + 1, false);
SELECT setval('public.ec_policies_id_seq', COALESCE((SELECT MAX(id) FROM public.ec_policies), 0) + 1, false);
SELECT setval('public.sa_job_id_seq', COALESCE((SELECT MAX(id) FROM public.sa_job), 0) + 1, false);
