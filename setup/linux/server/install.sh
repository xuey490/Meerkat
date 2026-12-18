#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Meerkat Monitor 服务端一键安装 / 升级入口（Linux Ubuntu）。
#
# 在「解压后的发布包目录」里以 root 运行：
#   sudo ./install.sh --server-address 192.168.1.21
# 行为取决于安装目录（默认 /opt/meerkat）的状态：
#   全新机器 → 安装；已安装 → 等价升级；上次没装完 → 接着装；卸载过保留数据 → 在数据上重装。
#
# 常用参数（完整列表见 docs/linux.md）：
#   --server-address 中心地址（Agent 访问本机所用 IP / 域名，可逗号分隔多个）
#   --with-local-agent    顺带把服务端自己也纳入监控
#   --pg-mode auto|existing   复用已有 PostgreSQL 用 existing
#   --yes                 跳过确认
# ---------------------------------------------------------------------------
set -u
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
MON_PKG_DIR="$SCRIPT_DIR"
MON_INSTALL_ROOT="${MON_INSTALL_ROOT:-/opt/meerkat}"
MON_YES=0; MON_WITH_LOCAL_AGENT=0; MON_NO_FIREWALL=0; MON_SKIP_VERIFY=0

while [ $# -gt 0 ]; do
  case "$1" in
    --install-root) shift; MON_INSTALL_ROOT="$1" ;;
    --server-address) shift; MON_SERVER_ADDRESS="$1" ;;
    --console-port) shift; MON_CONSOLE_PORT="$1" ;;
    --grpc-port) shift; MON_GRPC_PORT="$1" ;;
    --web-port) shift; MON_WEB_PORT="$1" ;;
    --influx-port) shift; MON_INFLUX_PORT="$1" ;;
    --admin-api-port) shift; MON_ADMIN_API_PORT="$1" ;;
    --pg-port) shift; MON_PG_PORT="$1" ;;
    --pg-mode) shift; MON_PG_MODE="$1" ;;
    --pg-database) shift; MON_PG_DATABASE="$1" ;;
    --pg-user) shift; MON_PG_USER="$1" ;;
    --pg-admin-password) shift; PG_ADMIN_PASSWORD="$1" ;;
    --influx-org) shift; MON_INFLUX_ORG="$1" ;;
    --influx-bucket) shift; MON_INFLUX_BUCKET="$1" ;;
    --influx-retention-days) shift; MON_INFLUX_RETENTION="$1" ;;
    --admin-password) shift; MON_ADMIN_PASSWORD="$1" ;;
    --time-zone) shift; MON_TIME_ZONE="$1" ;;
    --with-local-agent) MON_WITH_LOCAL_AGENT=1 ;;
    --no-firewall) MON_NO_FIREWALL=1 ;;
    --name-prefix) shift; MON_NAME_PREFIX="$1" ;;
    --yes|-y) MON_YES=1 ;;
    --skip-verify) MON_SKIP_VERIFY=1 ;;
    --upgrade-third-party) MON_UPGRADE_THIRD_PARTY=1 ;;
    --skip-db-backup) MON_SKIP_DB_BACKUP=1 ;;
    *) echo "未知参数：$1"; exit 1 ;;
  esac
  shift
done
export MON_YES

# shellcheck source=lib/common.sh
. "$SCRIPT_DIR/lib/common.sh"
# shellcheck source=lib/stack.sh
. "$SCRIPT_DIR/lib/stack.sh"
# shellcheck source=lib/doctor.sh
. "$SCRIPT_DIR/lib/doctor.sh"
# shellcheck source=lib/setup-server.sh
. "$SCRIPT_DIR/lib/setup-server.sh"
# shellcheck source=lib/setup-agent.sh
. "$SCRIPT_DIR/lib/setup-agent.sh"

MON_ROOT="$MON_INSTALL_ROOT"
MON_PREFIX="${MON_NAME_PREFIX:-}"

if [ ! -f "$SCRIPT_DIR/release.json" ]; then
  c_bad "在 $SCRIPT_DIR 里找不到 release.json。
本脚本必须从解压后的发布包目录里运行（tar xzf monitor-server-*.tar.gz 后进入解压目录）。"
  exit 1
fi

install_server
exit 0
