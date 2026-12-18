#!/usr/bin/env bash
#
# guacd 部署脚本（Linux 生产环境）
#
# 【什么时候需要本脚本】VNC 默认走 native 模式（webserver 内置 RFB 直连目标机，
# 无需 guacd）；只有需要浏览器内 RDP、或显式配置 guac.vnc_mode=guacd 时才部署 guacd。
#
# 与 Windows 开发机上的 deploy-guacd.ps1 语义一致：安装 guacd、绑定 0.0.0.0、
# 通过 systemd 常驻、准备录像目录、做连通性自检。需要 root 权限执行。
#
# 幂等：可重复执行；只在仍指向官方源时才替换 apt 源，只在字段缺失时才追加配置项。
#
# 用法：
#   sudo bash scripts/guacd/deploy-guacd.sh
#   sudo RECORD_DIR=/var/lib/monitor/guac-recordings bash scripts/guacd/deploy-guacd.sh
#
# 说明：生产环境通常 guacd 与 webserver 同机部署。如果分机部署，请确保
#       RECORD_DIR 通过 NFS/rsync/对象存储等方式对 webserver 可见，
#       并把 webserver 配置里的 local_recording_dir 指向对应的本地挂载点。

set -euo pipefail

PORT="${PORT:-4822}"
RECORD_DIR="${RECORD_DIR:-/var/lib/monitor/guac-recordings}"
APT_MIRROR="${APT_MIRROR:-mirrors.aliyun.com}"

if [ "$(id -u)" -ne 0 ]; then
    echo '请以 root 运行（sudo bash scripts/guacd/deploy-guacd.sh）' >&2
    exit 1
fi

echo "[1/5] 配置 apt 镜像源（${APT_MIRROR}）..."
CODENAME=$(. /etc/os-release && echo "${VERSION_CODENAME:-}")
SOURCES="/etc/apt/sources.list.d/ubuntu.sources"
if [ -f "$SOURCES" ] && grep -q 'archive.ubuntu.com' "$SOURCES"; then
    cp -n "$SOURCES" "$SOURCES.bak" 2>/dev/null || true
    sed -i \
        -e "s|http://archive.ubuntu.com/ubuntu/|http://${APT_MIRROR}/ubuntu/|g" \
        -e "s|http://security.ubuntu.com/ubuntu/|http://${APT_MIRROR}/ubuntu/|g" \
        "$SOURCES"
    echo "      已替换为 ${APT_MIRROR}"
fi

# ponytail: 只修会阻断 apt 的 docker-ce 源（USTC 已撤 focal Release），不接管整机镜像。
for f in /etc/apt/sources.list /etc/apt/sources.list.d/*; do
    [ -f "$f" ] || continue
    grep -q 'docker-ce' "$f" || continue
    cp -n "$f" "$f.bak" 2>/dev/null || true
    sed -i "s#mirrors.ustc.edu.cn/docker-ce#${APT_MIRROR}/docker-ce#g" "$f"
    if [ -n "$CODENAME" ]; then
        sed -i -E "s#(docker-ce/linux/ubuntu)[[:space:]]+[a-z]+#\1 ${CODENAME}#" "$f"
        if grep -qi 'docker-ce' "$f" && grep -q '^Suites:' "$f"; then
            sed -i -E "s/^Suites:.*/Suites: ${CODENAME}/" "$f"
        fi
    fi
    echo "      已对齐 docker-ce 源: $f → ${APT_MIRROR} ${CODENAME}"
done

# guacd 在 universe。宝塔机常只有 main，或 sources.list 里根本没有 Ubuntu 仓库。
_has_ubuntu=0
for f in /etc/apt/sources.list /etc/apt/sources.list.d/*; do
    [ -f "$f" ] || continue
    grep -q 'docker-ce' "$f" && continue
    if grep -qE '^[[:space:]]*deb .*/ubuntu' "$f" || grep -qE '^URIs:.*ubuntu' "$f"; then
        _has_ubuntu=1
        cp -n "$f" "$f.bak" 2>/dev/null || true
        sed -i -E '/docker-ce/b; \|/ubuntu| { /^[[:space:]]*deb/ { /universe/! s/$/ universe/ } }' "$f"
        sed -i -E '/^Components:/ { /universe/! s/$/ universe/ }' "$f"
    fi
done
if [ "$_has_ubuntu" -eq 0 ]; then
    [ -n "$CODENAME" ] || { echo '      无法识别发行版，且没有 Ubuntu 仓库' >&2; exit 1; }
    cat > /etc/apt/sources.list.d/ubuntu-archive.list <<EOF
deb http://${APT_MIRROR}/ubuntu/ ${CODENAME} main restricted universe multiverse
deb http://${APT_MIRROR}/ubuntu/ ${CODENAME}-updates main restricted universe multiverse
deb http://${APT_MIRROR}/ubuntu/ ${CODENAME}-security main restricted universe multiverse
EOF
    echo "      已添加 Ubuntu ${CODENAME} 仓库（${APT_MIRROR}，含 universe）"
else
    echo '      已确保 Ubuntu 仓库包含 universe'
fi

echo '[2/5] 安装 guacd（含 RDP/VNC 客户端库）...'
export DEBIAN_FRONTEND=noninteractive
if ! apt-get update -qq; then
    # ponytail: docker-ce 源再挂也与 guacd 无关，禁用后重试一次。
    echo '      apt update 仍失败，暂时禁用 docker-ce 源后重试'
    for f in /etc/apt/sources.list /etc/apt/sources.list.d/*; do
        [ -f "$f" ] || continue
        grep -q 'docker-ce' "$f" || continue
        sed -i -E 's/^[[:space:]]*deb/# deb/; s/^[[:space:]]*Types:/# Types:/' "$f"
    done
    apt-get update -qq
fi
# 宝塔常关 Install-Recommends，VNC/RDP 客户端库要显式装。
apt-get install -y guacd libguac-client-vnc0 libguac-client-rdp0
guacd -v 2>&1 | head -1

echo "[3/5] 绑定 0.0.0.0:${PORT} 并以前台模式交给 systemd 托管..."
# 为什么必须加 -f（踩过的坑，不要删）：
#   guacd 1.3.0 默认按 Type=forking 自行 daemonize：先绑定 socket 的进程打印
#   "Exiting and passing control to PID ..." 后退出，把控制权交给 fork 出的进程。
#   在 systemd 下这会留下一种「半死」状态——端口在监听、进程也在、wchan 停在
#   inet_csk_accept，但 accept 到连接后不处理请求，表现为【握手永远无应答】，
#   且日志里不会出现任何连接记录，极易被误判成协议实现错误。
#   用 -f 让它前台运行、由 systemd 直接托管，即可彻底绕开。
ENV_FILE=/etc/default/guacd
cp -n "$ENV_FILE" "$ENV_FILE.bak" 2>/dev/null || true
sed -i \
    -e "s|^LISTEN_ADDRESS=.*|LISTEN_ADDRESS=0.0.0.0|" \
    -e "s|^LISTEN_PORT=.*|LISTEN_PORT=${PORT}|" \
    -e "s|^DAEMON_ARGS=.*|DAEMON_ARGS=-f|" \
    "$ENV_FILE"
grep -q '^LISTEN_ADDRESS=' "$ENV_FILE" || echo 'LISTEN_ADDRESS=0.0.0.0' >> "$ENV_FILE"
grep -q '^LISTEN_PORT=' "$ENV_FILE" || echo "LISTEN_PORT=${PORT}" >> "$ENV_FILE"
grep -q '^DAEMON_ARGS=' "$ENV_FILE" || echo 'DAEMON_ARGS=-f' >> "$ENV_FILE"

OVERRIDE_DIR=/etc/systemd/system/guacd.service.d
mkdir -p "$OVERRIDE_DIR"
# FreeRDP 做 NLA/TLS（CredSSP）时要在 $HOME/.config/freerdp 建证书库；guacd 默认以
# daemon 用户运行、其 home 是 /usr/sbin（不可写），会导致开启 NLA 的目标机连接报
# guacd 769（Security negotiation failed）。给 guacd 指定一个可写 HOME。
GUACD_USER=$(systemctl show -p User --value guacd 2>/dev/null || true)
[ -n "$GUACD_USER" ] || GUACD_USER=daemon
install -d -o "$GUACD_USER" -g "$GUACD_USER" -m 0750 /var/lib/guacd
printf '[Service]\nType=simple\nPIDFile=\nEnvironment=HOME=/var/lib/guacd\n' > "$OVERRIDE_DIR/override.conf"

systemctl daemon-reload
systemctl enable guacd >/dev/null 2>&1 || true
systemctl restart guacd
sleep 3

# 清掉可能残留的多余实例：多个 guacd 抢同一个 socket 同样会造成握手无应答。
EXTRA=$(pgrep -x guacd | wc -l)
if [ "$EXTRA" -gt 1 ]; then
    echo "      检测到 ${EXTRA} 个 guacd 实例，清理后重启"
    systemctl stop guacd >/dev/null 2>&1 || true
    pkill -x guacd || true
    sleep 2
    systemctl start guacd
    sleep 3
fi

echo -n '      服务状态: '
systemctl is-active guacd
echo -n '      开机自启: '
systemctl is-enabled guacd
echo -n '      进程: '
pgrep -ax guacd | head -1

echo "[4/5] 准备录像目录 ${RECORD_DIR} ..."
mkdir -p "${RECORD_DIR}/sessions"
# guacd 以 guacd 用户运行，录像目录必须对它有写权限。
# 开发机把目录放在 /mnt/c 下（drvfs）时 chown/chmod 都可能被内核拒绝；
# 末尾的 || true 保证这种情况下不会因 set -e 中断部署——权限设置失败不影响 guacd 写入。
chown -R guacd:guacd "${RECORD_DIR}" 2>/dev/null || chmod -R 0770 "${RECORD_DIR}" 2>/dev/null || true
echo "      OK: ${RECORD_DIR}/sessions"

echo "[5/5] 连通性自检..."
if ! ss -lntp | grep -q ":${PORT}"; then
    echo "      guacd 未在 ${PORT} 监听，请查看：journalctl -u guacd -n 50" >&2
    exit 1
fi
ss -lntp | grep ":${PORT}"
echo '      OK'

cat <<EOF

guacd 部署完成。
  监听         : 0.0.0.0:${PORT}
  guacd 录像路径: ${RECORD_DIR}/sessions
  本地录像路径  : ${RECORD_DIR}/sessions（同机部署时两者一致）

webserver 侧配置（configs/webserver.yaml）：
  guac:
    enabled: true
    address: "127.0.0.1:${PORT}"
    recording_dir_in_guacd: "${RECORD_DIR}/sessions"
    local_recording_dir: "${RECORD_DIR}/sessions"

若 guacd 与 webserver 分机部署，请把 recording_dir_in_guacd 设为 guacd 所在机的可见路径，
local_recording_dir 设为 webserver 本机可读的挂载点，并确保两者指向同一份文件。
EOF
