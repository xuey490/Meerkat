#!/usr/bin/env bash
# Stop agent host only: telegraf + monitor-agent.
#
# 说明：agent/start.sh 会停用发行版自带的 telegraf.service（它跑的是默认配置
# /etc/telegraf/telegraf.conf），改用 Telegraf/telegraf-linux.conf 由
# start.sh --telegraf-only 拉起。
# 本脚本只负责停止进程，不恢复 systemd 的自启设置。
set -euo pipefail

echo "==> agent host stop"
if command -v systemctl >/dev/null 2>&1; then
  sudo systemctl stop telegraf 2>/dev/null || true
  sudo systemctl stop monitor-agent 2>/dev/null || true
fi
# Processes started via start.sh --telegraf-only hold flock on /tmp/monitor-telegraf-*.lock
pkill -x telegraf 2>/dev/null || true
rm -f /tmp/monitor-telegraf-*.lock 2>/dev/null || true
pkill -x monitor-agent 2>/dev/null || true

# 等进程真正退出，避免「刚 stop 完就 start」时 flock 还没释放。
for _ in $(seq 1 5); do
  pgrep -x telegraf >/dev/null 2>&1 || pgrep -x monitor-agent >/dev/null 2>&1 || break
  sleep 1
done

if pgrep -x telegraf >/dev/null 2>&1 || pgrep -x monitor-agent >/dev/null 2>&1; then
  echo "[WARN] 仍有进程存活，请检查：" >&2
  pgrep -a -x telegraf 2>/dev/null | sed 's/^/       /' >&2 || true
  pgrep -a -x monitor-agent 2>/dev/null | sed 's/^/       /' >&2 || true
else
  echo "agent processes stopped."
fi

echo "提示：systemd 的 telegraf.service 已被 start.sh 停用（防止默认配置抢占）；如需恢复：sudo systemctl enable --now telegraf"
