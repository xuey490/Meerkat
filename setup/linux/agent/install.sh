#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Meerkat Monitor Agent 一键安装 / 升级入口（Linux Ubuntu）。
#
# 把服务端生成的 Agent 分发包（monitor-agent-<版本>-linux-x64.tar.gz）拷到被监控机器，
# 解压后以 root 运行（中心地址与证书已内置，无需参数）：
#   sudo ./install.sh
# 也可改中心地址：sudo ./install.sh --server-address 192.168.1.21
#
# 常用参数（完整列表见 docs/linux.md）：
#   --environment / --site / --role   标签（控制台分组筛选）
#   --postgres-address / --mysql-dsn / --redis-url   顺带采集本机数据库指标（可选）
#   --yes                              跳过确认
# ---------------------------------------------------------------------------
set -u
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
MON_PKG_DIR="$SCRIPT_DIR"
MON_INSTALL_ROOT="${MON_INSTALL_ROOT:-/opt/meerkat-agent}"
MON_YES=0; MON_SKIP_VERIFY=0

while [ $# -gt 0 ]; do
  case "$1" in
    --install-root) shift; MON_INSTALL_ROOT="$1" ;;
    --server-address) shift; MON_AGENT_SERVER_ADDRESS="$1" ;;
    --grpc-port) shift; MON_GRPC_PORT="$1" ;;
    --certs-dir) shift; MON_AGENT_CERTS_DIR="$1" ;;
    --agent-id) shift; MON_AGENT_ID="$1" ;;
    --environment) shift; MON_ENVIRONMENT="$1" ;;
    --site) shift; MON_SITE="$1" ;;
    --role) shift; MON_ROLE="$1" ;;
    --report-ip) shift; MON_REPORT_IP="$1" ;;
    --metrics-port) shift; MON_METRICS_PORT="$1" ;;
    --health-port) shift; MON_HEALTH_PORT="$1" ;;
    --postgres-address) shift; MON_POSTGRES_ADDRESS="$1" ;;
    --mysql-dsn) shift; MON_MYSQL_DSN="$1" ;;
    --redis-url) shift; MON_REDIS_URL="$1" ;;
    --redis-password) shift; MON_REDIS_PASSWORD="$1" ;;
    --name-prefix) shift; MON_NAME_PREFIX="$1" ;;
    --with-certs) MON_WITH_CERTS=1 ;;
    --yes|-y) MON_YES=1 ;;
    --skip-verify) MON_SKIP_VERIFY=1 ;;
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
# shellcheck source=lib/setup-agent.sh
. "$SCRIPT_DIR/lib/setup-agent.sh"

MON_ROOT="$MON_INSTALL_ROOT"
MON_PREFIX="${MON_NAME_PREFIX:-}"

if [ ! -f "$SCRIPT_DIR/release.json" ]; then
  c_bad "在 $SCRIPT_DIR 里找不到 release.json。
本脚本必须从解压后的分发包目录里运行（tar xzf monitor-agent-*.tar.gz 后进入解压目录）。
日常分发请使用服务端生成的分发包：服务端执行 ./monitor.sh bundle。"
  exit 1
fi

require_root
ensure_base_deps
verify_package "$SCRIPT_DIR" agent
install_agent_core
exit 0
