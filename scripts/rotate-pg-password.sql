-- PostgreSQL 角色口令轮换模板（与 .env 的 MONITOR_POSTGRES_PASSWORD 配套）。
-- 用法（两步必须同一次变更内完成，否则 collector/webserver 将连不上库）：
--   1. psql -U postgres -h localhost -c "ALTER ROLE postgres WITH PASSWORD '<新口令>';"
--   2. 更新仓库根目录 .env 的 MONITOR_POSTGRES_PASSWORD=<新口令>
--   3. 重启 collector 与 webserver。
-- 首次轮换已于 2026-12-17 完成（初始口令 123456 已废弃）。
ALTER ROLE postgres WITH PASSWORD '此处替换为新口令';
