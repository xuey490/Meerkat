#!/usr/bin/env bash
#
# guacd 诊断脚本（在 WSL / Linux 内以 root 执行）。
#
# 用途：当「端口通但握手无应答」时，判断 guacd 到底卡在哪里。
# 关键指标：
#   wchan            进程当前阻塞的内核等待点。若为 inet_csk_accept 说明在正常等新连接；
#                    若为其它值（且握手测试后不变），说明主循环没在处理连接。
#   socket fd 数量   是否持有监听 socket。
#   握手前后 wchan   若完全相同，说明新连接没有被 accept。
#
# 用法：
#   sudo bash scripts/guacd/diag-guacd.sh
#   sudo bash scripts/guacd/diag-guacd.sh 4822

set -u

PORT="${1:-4822}"
PROBE="/tmp/probe-guacd.py"

pid="$(pgrep -x guacd | head -1)"
if [ -z "$pid" ]; then
    echo "guacd 未运行：systemctl status guacd"
    exit 1
fi

echo "=== guacd 进程 ==="
echo "pid=$pid"
tr '\0' ' ' < "/proc/$pid/cmdline"
echo

echo "=== 线程数 ==="
grep -E '^Threads' "/proc/$pid/status" || true

echo "=== 监听状态 ==="
ss -lntp 2>/dev/null | grep ":$PORT" || echo "（未找到 $PORT 的监听）"

echo "=== socket 类型 fd 数量 ==="
ls -l "/proc/$pid/fd" 2>/dev/null | grep -c socket || echo 0

echo "=== 握手前 wchan ==="
cat "/proc/$pid/wchan" 2>/dev/null || echo "(不可读)"
echo

if [ ! -f "$PROBE" ]; then
    echo "缺少探测脚本 $PROBE（可从 scripts/guacd/probe-guacd.py 复制过去）"
    echo "==== 诊断结束 ===="
    exit 0
fi

echo "=== 握手测试 ==="
python3 "$PROBE" rdp 2>&1 | tail -4

echo "=== 握手后 wchan（与握手前相同则说明连接未被 accept）==="
cat "/proc/$pid/wchan" 2>/dev/null || echo "(不可读)"
echo

echo "=== 握手后的连接状态 ==="
ss -tn 2>/dev/null | grep ":$PORT" | head -5 || echo "（无连接）"

echo "==== 诊断结束 ===="
