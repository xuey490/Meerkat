#!/usr/bin/env bash
# 生成仓库根目录 .env（密钥/口令统一入口）。
# 用法：bash scripts/gen-secrets.sh [-f]   （-f 覆盖已有 .env）
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
env_file="$root/.env"

if [[ -f "$env_file" && "${1:-}" != "-f" ]]; then
  echo ".env 已存在，跳过（如需重新生成：gen-secrets.sh -f）"
  exit 0
fi

jwt="$(openssl rand -hex 32)"
cred_key="$(openssl rand -hex 32)"
admin_token="$(openssl rand -hex 24)"
# 去除易混淆字符的 20 位字母数字口令
pg_password="$(tr -dc 'abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789' < /dev/urandom | head -c 20)"

cat > "$env_file" <<EOF
# 本文件包含全部敏感凭据：已被 .gitignore 排除，绝不提交 git、绝不随包分发。
# 重新生成：bash scripts/gen-secrets.sh -f（或 powershell -File scripts/gen-secrets.ps1 -Force）

# ---- PostgreSQL（webserver + collector 共用）----
# 注意：修改后需同步改数据库口令：scripts/rotate-pg-password.sql
MONITOR_POSTGRES_PASSWORD=$pg_password

# ---- InfluxDB ----
# 在 InfluxDB 初始化（http://<中心>:8086，org=hkc，bucket=bucket）后，
# 用 UI 或 influx auth create 生成的 write token 填到下面，然后重启 collector 与 webserver。
MONITOR_INFLUX_TOKEN=

# ---- webserver JWT 签名密钥 ----
WEBSERVER_JWT_SECRET=$jwt

# ---- webserver 凭据加密主密钥（SSH/RDP/通知/AI 凭据的 AES-GCM key 派生源）----
# 必须与 WEBSERVER_JWT_SECRET 不同值；更换后已加密的存量凭据需重新录入。
WEBSERVER_SECRET_KEY=$cred_key

# ---- Collector 管理 API 访问令牌（collector 与 webserver 共用）----
MONITOR_COLLECTOR_ADMIN_TOKEN=$admin_token
EOF
chmod 600 "$env_file"

echo "已生成 $env_file"
echo "待办：1) 在 InfluxDB 初始化后填入 MONITOR_INFLUX_TOKEN；2) 运行 scripts/rotate-pg-password.sql 同步数据库口令"
