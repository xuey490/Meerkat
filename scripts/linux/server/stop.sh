#!/usr/bin/env bash
# Stop center host: collector + webserver + InfluxDB (:8086). INFRA=1 also stops PostgreSQL.
set -euo pipefail

stop_port() {
  local port="$1" label="$2"
  local pids=""
  if command -v ss >/dev/null 2>&1; then
    pids=$(ss -lntp 2>/dev/null | awk -v p=":${port}" '
      $0 ~ p {
        while (match($0, /pid=[0-9]+/)) {
          print substr($0, RSTART+4, RLENGTH-4)
          $0 = substr($0, RSTART+RLENGTH)
        }
      }')
  fi
  if [ -z "$pids" ] && command -v lsof >/dev/null 2>&1; then
    pids=$(lsof -tiTCP:"$port" -sTCP:LISTEN 2>/dev/null || true)
  fi
  if [ -z "$pids" ]; then
    pids=$(netstat -lntp 2>/dev/null | awk -v p=":${port}" '
      $0 ~ p && /LISTEN/ { split($NF, a, "/"); if (a[1] ~ /^[0-9]+$/) print a[1] }')
  fi
  pids=$(echo "$pids" | awk 'NF && $1 > 1 && !seen[$1]++')
  if [ -z "$pids" ]; then
    echo "[SKIP] nothing listening on :$port ($label)"
    return 0
  fi
  for pid in $pids; do
    echo "stopping $label pid=$pid on :$port"
    kill -TERM "$pid" 2>/dev/null || true
    sleep 0.2
    kill -KILL "$pid" 2>/dev/null || true
  done
}

echo "==> center host stop"
if command -v systemctl >/dev/null 2>&1; then
  sudo systemctl stop monitor-collector 2>/dev/null || true
  sudo systemctl stop monitor-webserver 2>/dev/null || true
fi
pkill -f "monitor-collector|cmd/collector|/collector -config" 2>/dev/null || true
pkill -x collector 2>/dev/null || true
pkill -x webserver 2>/dev/null || true
pkill -x monitor-webserver 2>/dev/null || true

echo "-- InfluxDB :8086"
stop_port 8086 InfluxDB

if [ "${INFRA:-0}" = "1" ]; then
  echo "stopping PostgreSQL (INFRA=1)"
  if command -v systemctl >/dev/null 2>&1; then
    sudo systemctl stop postgresql 2>/dev/null || sudo systemctl stop postgresql-16 2>/dev/null || true
  fi
else
  echo "[SKIP] PostgreSQL left running (INFRA=1 to stop it)"
fi

echo "center app processes signaled."
