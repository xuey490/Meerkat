#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Meerkat Monitor 管理入口（服务端与 Agent 通用）。日常通过 ./monitor.sh 调用。
#
# 用法：./monitor.sh <命令> [参数]
#   status | start | stop | restart | logs | doctor | open | upgrade | rollback
#   backup | bundle | reissue-certs | set-server | uninstall
# 详见 ./monitor.sh help
# ---------------------------------------------------------------------------

set -u
SELF_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
MON_ROOT="$SELF_DIR"
MON_PKG_DIR="$MON_ROOT"
MON_YES=0

VERB="${1:-status}"; shift || true

# ---- 通用参数解析
ARGS=()
while [ $# -gt 0 ]; do
  case "$1" in
    -Yes|--yes|-y) MON_YES=1 ;;
    -Package|--package) shift; MON_PACKAGE="${1:-}" ;;
    -Out|--out|-OutputDir|--output-dir) shift; MON_BACKUP_OUT="${1:-}" ;;
    -To|--to) shift; ROLLBACK_TO="${1:-}" ;;
    -Tail|--tail) shift; MON_TAIL="${1:-200}" ;;
    -Follow|--follow) MON_FOLLOW=1 ;;
    -RestoreDatabase|--restore-database) MON_RESTORE_DB=1 ;;
    -UpgradeThirdParty|--upgrade-third-party) MON_UPGRADE_THIRD_PARTY=1 ;;
    -SkipDbBackup|--skip-db-backup) MON_SKIP_DB_BACKUP=1 ;;
    -WithCerts|--with-certs) MON_WITH_CERTS=1 ;;
    -CertsDir|--certs-dir) shift; MON_AGENT_CERTS_DIR="${1:-}" ;;
    -ServerAddress|--server-address) shift; MON_NEW_SERVER="${1:-}" ;;
    -Address|--address) shift; MON_NEW_ADDRESSES="${1:-}" ;;
    -AdminPassword|--admin-password) shift; MON_ADMIN_PASSWORD="${1:-}" ;;
    -OS|--os) shift; MON_BUNDLE_OS="${1:-}" ;;
    -Purge|--purge) MON_PURGE=1 ;;
    -Debug|--debug) MON_DEBUG=1 ;;
    --) shift; break ;;
    -*) echo "未知参数：$1"; exit 1 ;;
    *) ARGS+=("$1") ;;
  esac
  shift
done
for a in "${ARGS[@]:-}"; do
  [ -n "$a" ] && POSITIONAL+=("$a")
done 2>/dev/null

case "$VERB" in
  help|-h|--help)
    cat <<'USAGE'
Meerkat Monitor 管理命令（./monitor.sh <命令>）

  status                            各组件状态、端口、健康检查、版本、证书有效期
  start   [组件|all]                启动（按依赖顺序，等待就绪）
  stop    [组件|all]                停止（默认不停 PostgreSQL；停库用：stop postgresql）
  restart [组件|all]                重启
  logs    <组件> [-Tail N] [-Follow]     查看日志
  doctor                            体检
  open                              打开控制台（服务端）

  upgrade  -Package <包|目录>       升级（自动备份、健康检查、失败回滚）
  rollback [-To 备份ID] [--restore-database]
  backup   [--out 目录]             手动备份配置与数据库（服务端）
  bundle                           重新生成 Agent 分发包（服务端）
  reissue-certs [-Address a,b]      重新签发证书（服务端）
  set-server <地址>                 Agent 修改中心地址
  uninstall [-Purge]

组件名：postgresql influxdb collector webserver console agent telegraf
USAGE
    exit 0 ;;
esac

# ---- 加载安装目录里的函数库
LIB="$MON_ROOT/app/lib"
[ -d "$LIB" ] || { echo "在 $MON_ROOT 下找不到 app/lib：这里不是 Meerkat Monitor 的安装目录。"; exit 1; }
command -v python3 >/dev/null 2>&1 || { echo "缺少 python3：请先 apt-get install -y python3。"; exit 1; }
# shellcheck source=lib/common.sh
. "$LIB/common.sh"
# shellcheck source=lib/stack.sh
. "$LIB/stack.sh"
# shellcheck source=lib/setup-agent.sh
. "$LIB/setup-agent.sh"
. "$LIB/doctor.sh"
role=$(state_get role)
[ "$role" = "server" ] && . "$LIB/setup-server.sh"

# 名称前缀（安装时保存）
MON_PREFIX=$(state_get namePrefix 2>/dev/null || echo "")
export MON_PREFIX

[ "$(id -u)" = "0" ] || die "monitor.sh 需要管理员权限：请用 sudo 运行。"

MON_TAIL=${MON_TAIL:-200}; MON_FOLLOW=${MON_FOLLOW:-0}
MON_PURGE=${MON_PURGE:-0}

case "$VERB" in
  status)  cmd_status ;;
  start)   start_stack "${POSITIONAL[@]:-all}" && c_ok "启动完成" ;;
  stop)    stop_stack "${POSITIONAL[@]:-all}" && c_ok "已停止" ;;
  restart) restart_stack "${POSITIONAL[@]:-all}" && c_ok "重启完成" ;;
  doctor)  cmd_doctor ;;
  open)
    [ "$role" = "server" ] || die "Agent 没有 Web 控制台。"
    url="http://127.0.0.1:$(state_get consolePort)/"
    command -v xdg-open >/dev/null 2>&1 && xdg-open "$url" || echo "请用浏览器打开：$url" ;;
  logs)
    target="${POSITIONAL[0]:-}"
    [ -n "$target" ] || { [ "$role" = "server" ] && target=collector || target=agent; }
    case "$target" in
      telegraf)  echo "Telegraf 日志在 journald：journalctl -u telegraf -n ${MON_TAIL} $( [ "${MON_FOLLOW:-0}" = "1" ] && echo -f )";;
      postgresql) journalctl -u postgresql -n "${MON_TAIL}" $( [ "${MON_FOLLOW:-0}" = "1" ] && echo -f ) ;;
      *) latest=$(ls -1t /var/log/meerkat/"$(unit_name "$target")".log 2>/dev/null | head -1)
         if [ -z "$latest" ]; then echo "还没有日志（/var/log/meerkat/）"; exit 0; fi
         echo "（$latest，按 Ctrl+C 退出）"
         tail -n "$MON_TAIL" "$latest"; [ "${MON_FOLLOW:-0}" = "1" ] && tail -F -n 0 "$latest" ;;
    esac ;;
  upgrade)
    pkg="${MON_PACKAGE:-}"
    [ -n "$pkg" ] || die "请用 -Package 指定新的发布包（tar.gz / zip 文件或解压后的目录）。示例：./monitor.sh upgrade -Package /tmp/monitor-server-1.0.0-linux-x64.tar.gz"
    tmpdir=""
    if [ -f "$pkg" ]; then
      c_step "解压 $pkg"
      tmpdir=$(mktemp -d)
      case "$pkg" in
        *.tar.gz|*.tgz) tar xzf "$pkg" -C "$tmpdir" ;;
        *.zip) python3 - "$pkg" "$tmpdir" <<'PY'
import sys, zipfile
zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])
PY
        ;;
        *) die "不支持的包格式：$pkg（支持 .tar.gz 与 .zip）" ;;
      esac
      inner=$(find "$tmpdir" -maxdepth 1 -mindepth 1 -type d | head -1)
      [ -n "$inner" ] && pkg="$inner"
    fi
    if [ "$(state_get role)" = "server" ]; then
      upgrade_server "$pkg"
    else
      upgrade_agent "$pkg"
    fi
    [ -n "$tmpdir" ] && rm -rf "$tmpdir" ;;
  rollback)
    [ "$role" = "server" ] || die "rollback 仅服务端可用。Agent 升级失败时会自动回滚。"
    cmd_rollback ;;
  backup)
    [ "$role" = "server" ] || die "backup 仅服务端可用（Agent 没有需要备份的数据库）。"
    backup_server "${MON_BACKUP_OUT:-}" ;;
  bundle)
    [ "$role" = "server" ] || die "bundle 仅服务端可用。"
    os="${MON_BUNDLE_OS:-all}"
    case "$os" in
      linux) new_agent_bundle linux >/dev/null ;;
      windows)
        out=$(new_agent_bundle windows) >/dev/null
        echo "把 $out 拷到被监控的 Windows 机器，解压后以管理员身份运行 install.ps1 即可。" ;;
      all)
        out=$(new_agent_bundle linux) >/dev/null
        echo "Linux  Agent 分发包：$out（拷过去解压后 sudo 运行 install.sh）"
        winzip='"'
        for c in "$MON_ROOT/app/agent-windows/monitor-agent-*-win-x64.zip"; do
          [ -f "$c" ] && winzip="$c" && break
        done
        if [ -f "$winzip" ]; then
          outw=$(new_agent_bundle windows) >/dev/null
          echo "Windows Agent 分发包：$outw（拷过去解压后以管理员身份运行 install.ps1）"
        else
          c_note "本服务端包未内嵌 Windows Agent 载荷，Windows Agent 请使用发布产物里的原始 zip + --certs-dir 安装（见 docs）。"
        fi ;;
      *) die "-OS 只能是 linux / windows / all" ;;
    esac
    rm -rf "$MON_ROOT/bundle"/staging-* ;;
  reissue-certs)
    [ "$role" = "server" ] || die "reissue-certs 仅服务端可用。"
    reissue_certs ;;
  set-server)
    [ "$role" = "agent" ] || die "set-server 用于 Agent。"
    addr="${POSITIONAL[0]:-}"; [ -n "$addr" ] || die "用法：./monitor.sh set-server <中心地址>    例如：./monitor.sh set-server 192.168.1.100"
    MON_NEW_SERVER="$addr"; cmd_set_server ;;
  uninstall)
    if [ "$role" = "server" ]; then uninstall_server; else uninstall_agent; fi ;;
  *)
    echo "未知命令：$VERB（./monitor.sh help 查看用法）"; exit 1 ;;
esac
