#!/usr/bin/env bash
# Start center host: PostgreSQL, InfluxDB, Collector, webserver.
# Package root = this file, up 3 levels (scripts/linux/server -> package).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../../.." && pwd)"
[ -d "$ROOT/scripts" ] || { echo "package root not found from $0"; exit 1; }
export MONITOR_ROOT="$ROOT"
cd "$ROOT"

have() { command -v "$1" >/dev/null 2>&1; }
port_up() {
  local port="$1"
  if have ss; then ss -lnt 2>/dev/null | grep -qE "[:.]${port}[[:space:]]"; return $?; fi
  netstat -lnt 2>/dev/null | grep -qE "[:.]${port}[[:space:]]"
}

first_exe() {
  local c
  for c in "$@"; do
    [ -n "$c" ] && [ -x "$c" ] && { echo "$c"; return 0; }
  done
  return 1
}

first_file() {
  local c
  for c in "$@"; do
    [ -n "$c" ] && [ -f "$c" ] && { echo "$c"; return 0; }
  done
  return 1
}

echo "==> center host start  $ROOT"

echo "-- PostgreSQL"
if port_up 5432; then
  echo "[SKIP] :5432 already listening"
elif have systemctl; then
  sudo systemctl start postgresql 2>/dev/null || sudo systemctl start postgresql-16 2>/dev/null || true
  port_up 5432 || { echo "PostgreSQL :5432 is down"; exit 1; }
else
  echo "PostgreSQL :5432 is down and systemctl is missing"; exit 1
fi

echo "-- InfluxDB"
INFLUXD="${INFLUXD_BIN:-}"
if [ -z "$INFLUXD" ]; then
  for c in "$ROOT"/influxdb2/*/influxd "$ROOT/influxdb2/influxd"; do
    [ -x "$c" ] && { INFLUXD="$c"; break; }
  done
fi
[ -z "$INFLUXD" ] && INFLUXD="$(command -v influxd 2>/dev/null || true)"
if port_up 8086; then
  echo "[SKIP] :8086 already listening"
elif [ -n "$INFLUXD" ]; then
  echo "starting $INFLUXD"
  nohup "$INFLUXD" >/tmp/influxd.monitor.log 2>&1 &
  ok=0
  for _ in $(seq 1 25); do
    if port_up 8086; then ok=1; break; fi
    sleep 1
  done
  if [ "$ok" != 1 ]; then
    echo "InfluxDB :8086 is down. log: /tmp/influxd.monitor.log"
    tail -n 80 /tmp/influxd.monitor.log 2>/dev/null || true
    exit 1
  fi
elif have systemctl; then
  sudo systemctl start influxdb 2>/dev/null || sudo systemctl start influxdb2 2>/dev/null || true
  ok=0
  for _ in $(seq 1 25); do
    if port_up 8086; then ok=1; break; fi
    sleep 1
  done
  if [ "$ok" != 1 ]; then
    echo "InfluxDB :8086 is down"
    if have systemctl; then
      sudo systemctl status influxdb --no-pager -l 2>/dev/null || sudo systemctl status influxdb2 --no-pager -l 2>/dev/null || true
    fi
    exit 1
  fi
else
  echo "InfluxDB :8086 is down"; exit 1
fi

COLLECTOR="${COLLECTOR_BIN:-}"
[ -z "$COLLECTOR" ] && COLLECTOR="$(first_exe \
  "$ROOT/server/collector" \
  "$ROOT/dist/linux-amd64/collector" \
  /usr/local/bin/monitor-collector || true)"
if [ -z "$COLLECTOR" ]; then
  have go || { echo "go not found and collector binary missing"; exit 1; }
  mkdir -p "$ROOT/dist/linux-amd64"
  echo "building collector"
  ( cd "$ROOT/server" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/linux-amd64/collector" ./cmd/collector )
  COLLECTOR="$ROOT/dist/linux-amd64/collector"
fi

WEBSERVER="${WEBSERVER_BIN:-}"
[ -z "$WEBSERVER" ] && WEBSERVER="$(first_exe \
  "$ROOT/webserver/webserver" \
  "$ROOT/dist/linux-amd64/webserver" \
  /usr/local/bin/monitor-webserver || true)"
if [ -z "$WEBSERVER" ]; then
  have go || { echo "go not found and webserver binary missing"; exit 1; }
  mkdir -p "$ROOT/dist/linux-amd64"
  echo "building webserver"
  ( cd "$ROOT/webserver" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/linux-amd64/webserver" ./cmd/webserver )
  WEBSERVER="$ROOT/dist/linux-amd64/webserver"
fi

COL_CFG="${COLLECTOR_CONFIG:-}"
[ -z "$COL_CFG" ] && COL_CFG="$(first_file \
  "$ROOT/server/configs/server.local.yaml" \
  /etc/monitor-server/server.yaml || true)"
WEB_CFG="${WEBSERVER_CONFIG:-}"
[ -z "$WEB_CFG" ] && WEB_CFG="$(first_file \
  "$ROOT/webserver/configs/webserver.yaml" \
  /etc/monitor-webserver/webserver.yaml || true)"

echo "-- Collector"
if port_up 9500; then
  echo "[SKIP] :9500 already listening"
else
  [ -n "$COLLECTOR" ] || { echo "collector binary not found"; exit 1; }
  [ -n "$COL_CFG" ] || { echo "collector yaml not found under $ROOT"; exit 1; }
  echo "starting $COLLECTOR -config $COL_CFG"
  nohup "$COLLECTOR" -config "$COL_CFG" >/tmp/monitor-collector.log 2>&1 &
fi

echo "-- webserver"
if port_up 8090; then
  echo "[SKIP] :8090 already listening"
else
  [ -n "$WEBSERVER" ] || { echo "webserver binary not found"; exit 1; }
  [ -n "$WEB_CFG" ] || { echo "webserver yaml not found under $ROOT"; exit 1; }
  : "${WEBSERVER_ADMIN_PASSWORD:=Monitor123!}"
  export WEBSERVER_ADMIN_PASSWORD
  echo "starting $WEBSERVER -config $WEB_CFG"
  nohup "$WEBSERVER" -config "$WEB_CFG" >/tmp/monitor-webserver.log 2>&1 &
fi

# 密钥自 P0 整改后统一放仓库根目录 .env（MONITOR_INFLUX_TOKEN）。
# .env 优先于预置环境变量：交互 shell 可能残留历史导出值（会话污染），以 .env 为准。
influx_token=""
if [ -n "${ROOT:-}" ] && [ -f "$ROOT/.env" ]; then
  influx_token="$(grep -E '^MONITOR_INFLUX_TOKEN=' "$ROOT/.env" 2>/dev/null | head -1 | cut -d= -f2- | tr -d ' ' || true)"
  # 去除值两侧可能的成对引号（参数展开，避免 tr 引号嵌套转义）
  influx_token="${influx_token%\"}"; influx_token="${influx_token#\"}"
  influx_token="${influx_token%\'}"; influx_token="${influx_token#\'}"
fi
if [ -z "$influx_token" ]; then
  influx_token="${MONITOR_INFLUX_TOKEN:-}"
  case "$influx_token" in ''|'""'|"''") influx_token="";; esac
fi
if [ -z "$influx_token" ] && [ -n "${COL_CFG:-}" ]; then
  influx_token="$(grep -E '^\s*token:' "$COL_CFG" 2>/dev/null | head -1 | sed -E 's/^[^:]+:\s*"?([^"#]+)"?\s*$/\1/' | tr -d ' "' || true)"
  case "$influx_token" in ''|'""'|"''") influx_token="";; esac
fi
if [ -z "$influx_token" ] && [ -n "${WEB_CFG:-}" ]; then
  influx_token="$(grep -E '^\s*token:' "$WEB_CFG" 2>/dev/null | head -1 | sed -E 's/^[^:]+:\s*"?([^"#]+)"?\s*$/\1/' | tr -d ' "' || true)"
  case "$influx_token" in ''|'""'|"''") influx_token="";; esac
fi
if have curl && [ -n "$influx_token" ]; then
  if curl -fsS -H "Authorization: Token ${influx_token}" "http://127.0.0.1:8086/api/v2/orgs" >/dev/null 2>&1; then
    echo "[OK] InfluxDB token accepted"
  else
    echo "[NEED] InfluxDB :8086 is up but token/org is unauthorized."
    echo "  请核对仓库根目录 .env 的 MONITOR_INFLUX_TOKEN 与 InfluxDB（org=hkc bucket=bucket）的授权一致；"
    echo "  首次部署先打开 http://127.0.0.1:8086 完成 setup。UI 查询时序数据失败几乎都是这个不匹配。"
  fi
fi

echo "done. stop: scripts/linux/server/stop.sh"
echo "health: http://127.0.0.1:8086/health  http://127.0.0.1:8090/healthz"
echo "Linux does not open extra consoles (Windows Start-Process does). Logs:"
echo "  tail -f /tmp/monitor-collector.log /tmp/monitor-webserver.log"
echo "  tail -f /tmp/influxd.monitor.log    # only if this script started influxd"
if [ "${MONITOR_TAIL_LOGS:-}" = "1" ]; then
  echo "MONITOR_TAIL_LOGS=1: following logs (Ctrl-C does not stop services)"
  tail -F /tmp/monitor-collector.log /tmp/monitor-webserver.log /tmp/influxd.monitor.log 2>/dev/null
fi
