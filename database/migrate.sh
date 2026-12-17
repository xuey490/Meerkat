#!/usr/bin/env bash
# Meerkat 数据库迁移执行器（Linux）。用法见 migrate.ps1 头注释（参数：--adopt-baseline / --status）。
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# ---- 连接参数：环境变量 > 仓库根 .env > 默认值 ----
if [ -f "$ROOT/.env" ] && [ -z "${PGPASSWORD:-}" ]; then
  PGPASSWORD="$(grep -E '^MONITOR_POSTGRES_PASSWORD=' "$ROOT/.env" | head -1 | cut -d= -f2- | tr -d ' ' || true)"
  # 去除值两侧可能的成对引号（参数展开，避免 tr 引号嵌套转义）
  PGPASSWORD="${PGPASSWORD%\"}"; PGPASSWORD="${PGPASSWORD#\"}"
  PGPASSWORD="${PGPASSWORD%\'}"; PGPASSWORD="${PGPASSWORD#\'}"
  export PGPASSWORD
fi
: "${MONITOR_PG_HOST:=localhost}" ; : "${MONITOR_PG_PORT:=5432}" ; : "${MONITOR_PG_USER:=postgres}" ; : "${MONITOR_PG_DB:=postgres}"
export MONITOR_PG_HOST MONITOR_PG_PORT MONITOR_PG_USER MONITOR_PG_DB

PSQL="${MONITOR_PG_BIN:-}"
if [ -z "$PSQL" ]; then PSQL="$(command -v psql || true)"; fi
if [ -z "$PSQL" ]; then echo "找不到 psql：请设置 MONITOR_PG_BIN 或加入 PATH" >&2; exit 1; fi

psql_run() { "$PSQL" -U "$MONITOR_PG_USER" -h "$MONITOR_PG_HOST" -p "$MONITOR_PG_PORT" -d "$MONITOR_PG_DB" "$@"; }
apply_file() {
  echo "执行 $1 ..."
  psql_run -v ON_ERROR_STOP=1 -q -1 -f "$1"
}
scalar() { psql_run -tAc "$1"; }

# ---- 迁移账本 ----
if ! scalar "SELECT to_regclass('schema_migrations');" | grep -q schema_migrations; then
  scalar "CREATE TABLE schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now());" >/dev/null
  echo "[OK] 已创建迁移账本 schema_migrations"
fi
declare -A applied
while IFS= read -r v; do [ -n "$v" ] && applied["$v"]=1; done < <(scalar "SELECT version FROM schema_migrations ORDER BY version;")

adopt=0; status=0
case "${1:-}" in --adopt-baseline) adopt=1 ;; --status) status=1 ;; esac

# ---- 基线 ----
if [ -z "${applied[baseline]:-}" ]; then
  if [ "$adopt" = "1" ]; then
    scalar "INSERT INTO schema_migrations(version) VALUES ('baseline') ON CONFLICT DO NOTHING;" >/dev/null
    applied[baseline]=1
    echo "[OK] 已登记 baseline（既有库不重放）"
  elif [ "$status" = "1" ]; then
    echo "[待执行] baseline（001_schema + 002_seed + 003_sequences）"
  else
    for f in baseline/001_schema.sql baseline/002_seed.sql baseline/003_sequences.sql; do
      apply_file "$ROOT/database/$f"
    done
    scalar "INSERT INTO schema_migrations(version) VALUES ('baseline') ON CONFLICT DO NOTHING;" >/dev/null
    applied[baseline]=1
    echo "[OK] 基线导入完成"
  fi
fi

# ---- 增量迁移 ----
pending=()
if [ -d "$ROOT/database/migrations" ]; then
  while IFS= read -r f; do
    base="$(basename "$f" .sql)"
    [ -z "${applied[$base]:-}" ] && pending+=("$f")
  done < <(ls "$ROOT/database/migrations"/*.sql 2>/dev/null | sort)
fi
if [ "$status" = "1" ]; then
  for f in "${pending[@]:-}"; do [ -n "$f" ] && echo "[待执行] $(basename "$f" .sql)"; done
  [ ${#pending[@]:-0} -eq 0 ] && echo "无待执行迁移"
  exit 0
fi
n=0
for f in "${pending[@]:-}"; do
  [ -n "$f" ] || continue
  base="$(basename "$f" .sql)"
  echo "应用迁移 $base ..."
  apply_file "$f"
  scalar "INSERT INTO schema_migrations(version) VALUES ('$base') ON CONFLICT DO NOTHING;" >/dev/null
  echo "[OK] $base"
  n=$((n + 1))
done
echo "完成：$((n)) 个迁移应用"
