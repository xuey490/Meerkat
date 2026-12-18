#!/usr/bin/env bash
# Start agent host only: monitor-agent + telegraf.
# Package root = this file, up 3 levels (scripts/linux/agent -> package).
#
# Telegraf launcher (formerly Telegraf/run-linux.sh) is merged into this file:
#   --telegraf-only   skip monitor-agent, prepare MONITOR_* env, per-agent buffer
#                     dir and single-instance flock, then run telegraf in the
#                     CURRENT shell (exec, so $! is telegraf's PID). Extra args
#                     are passed through to telegraf, e.g. `--telegraf-only --test`.
# Default (no flag): make sure monitor-agent is listening on :9510, then start
# telegraf via `nohup "$0" --telegraf-only`.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../../.." && pwd)"
[ -d "$ROOT/scripts" ] || { echo "package root not found from $0"; exit 1; }
cd "$ROOT"

if [ -f /etc/monitor/monitor.env ]; then
  set -a
  # shellcheck source=/dev/null
  . /etc/monitor/monitor.env
  set +a
elif [ -f "$ROOT/scripts/linux/monitor.env" ]; then
  set -a
  # shellcheck source=/dev/null
  . "$ROOT/scripts/linux/monitor.env"
  set +a
fi

# monitor.env 里也有一行 export MONITOR_ROOT="/opt/monitor"（写死的路径）。它可能是旧路径、
# 空值或 "/"，一旦覆盖成功，Telegraf 就会去找 "//Telegraf/telegraf-linux.conf" 而启动失败。
# 因此以 start.sh 自身推断出的包根为权威，放在 source 之后最后导出。
export MONITOR_ROOT="$ROOT"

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

dist_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo linux-amd64 ;;
    aarch64|arm64) echo linux-arm64 ;;
    *) echo linux-amd64 ;;
  esac
}

yaml_scalar() {
  local key="$1" file="$2"
  [ -f "$file" ] || return 0
  grep -E "^${key}:" "$file" 2>/dev/null | head -1 | sed -E 's/^[^:]+:\s*"?([^"#]+)"?\s*$/\1/' | tr -d ' ' || true
}

yaml_label() {
  local key="$1" file="$2"
  [ -f "$file" ] || return 0
  awk -v k="$key" '$0 ~ "^  " k ":" { gsub(/^.*: *"?|"?$/, ""); print; exit }' "$file" 2>/dev/null
}

placeholder_id() {
  case "$1" in
    ""|replace-with-stable-ulid|local-windows-002|local-linux-001) return 0 ;;
    *) return 1 ;;
  esac
}

# ---------------------------------------------------------------------------
# Telegraf launcher (merged from Telegraf/run-linux.sh)
# ---------------------------------------------------------------------------

# run_telegraf <self_root> [extra telegraf args...]
# Prepares MONITOR_* env from agent.yaml, per-agent buffer dir and the
# single-instance flock, then execs telegraf (so the caller's $! is telegraf).
run_telegraf() {
  local self_root="$1"; shift
  local cfg_root="$MONITOR_ROOT"

  # MONITOR_ROOT 有值但与实际目录结构不符（例如被 monitor.env 覆盖成了空目录或 "/"，
  # 表现为「missing telegraf config: //Telegraf/telegraf-linux.conf」）。
  # 用脚本自身位置推断包根并纠正。
  if [ ! -d "$cfg_root/Telegraf" ] || [ ! -d "$cfg_root/client" ]; then
    echo "[WARN] MONITOR_ROOT='$cfg_root' 不像包根目录，改用脚本位置推断：'$self_root'" >&2
    cfg_root="$self_root"
  fi
  export MONITOR_ROOT="${cfg_root//\\//}"

  local agent_cfg="${AGENT_CFG:-$MONITOR_ROOT/client/configs/agent.yaml}"
  if [ ! -f "$agent_cfg" ]; then
    local c
    for c in "$MONITOR_ROOT/client/configs/agent.example.yaml" "$MONITOR_ROOT/client/configs/agent.windows.yaml"; do
      [ -f "$c" ] && { agent_cfg="$c"; break; }
    done
  fi

  if placeholder_id "${MONITOR_AGENT_ID:-}"; then
    unset MONITOR_AGENT_ID
    local id
    id="$(yaml_scalar agent_id "$agent_cfg")"
    placeholder_id "$id" || MONITOR_AGENT_ID="$id"
  fi
  if [ -z "${MONITOR_ENVIRONMENT:-}" ]; then
    local val
    val="$(yaml_label environment "$agent_cfg")"
    MONITOR_ENVIRONMENT="${val:-test}"
  fi
  if [ -z "${MONITOR_SITE:-}" ]; then
    local val
    val="$(yaml_label site "$agent_cfg")"
    MONITOR_SITE="${val:-local}"
  fi
  if [ -z "${MONITOR_ROLE:-}" ]; then
    local val
    val="$(yaml_label role "$agent_cfg")"
    MONITOR_ROLE="${val:-linux}"
  fi
  if placeholder_id "${MONITOR_AGENT_ID:-}"; then
    echo "agent_id missing in $agent_cfg. Start monitor-agent once so it writes a stable id." >&2
    exit 1
  fi

  : "${MONITOR_MYSQL_DSN:=root:root@tcp(127.0.0.1:3306)/?parseTime=true}"
  : "${MONITOR_REDIS_URL:=tcp://127.0.0.1:6379}"
  : "${MONITOR_POSTGRES_ADDRESS:=postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable}"

  export MONITOR_AGENT_ID MONITOR_ENVIRONMENT MONITOR_SITE MONITOR_ROLE
  export MONITOR_MYSQL_DSN MONITOR_REDIS_URL MONITOR_POSTGRES_ADDRESS

  local telegraf_bin="${TELEGRAF_BIN:-}"
  if [ -z "$telegraf_bin" ]; then
    local c
    for c in "$MONITOR_ROOT/Telegraf/telegraf" "$(command -v telegraf 2>/dev/null || true)"; do
      [ -n "$c" ] && [ -x "$c" ] && { telegraf_bin="$c"; break; }
    done
  fi
  [ -n "$telegraf_bin" ] || { echo "telegraf binary not found under $MONITOR_ROOT/Telegraf or PATH" >&2; exit 1; }

  local config="${TELEGRAF_CONFIG:-$MONITOR_ROOT/Telegraf/telegraf-linux.conf}"
  [ -f "$config" ] || { echo "missing telegraf config: $config (MONITOR_ROOT='$MONITOR_ROOT')" >&2; exit 1; }

  local buffer_root="$MONITOR_ROOT/Telegraf/buffer"
  local buffer="$buffer_root/$MONITOR_AGENT_ID"
  mkdir -p "$buffer"

  local lock="/tmp/monitor-telegraf-${MONITOR_AGENT_ID}.lock"
  exec 9>"$lock"
  if ! flock -n 9; then
    echo "Telegraf is already running for agent $MONITOR_AGENT_ID (lock $lock)" >&2
    exit 1
  fi

  # --non-strict-env-handling 只在 Telegraf 1.19~1.2x 存在，之后被移除。传入未知参数会让
  # Telegraf 直接以「flag provided but not defined」退出，表现为「启动后立即消失」。
  # 这里探测 help 输出再决定是否传；用不带横线的关键字匹配，兼容单横线/双横线两种写法。
  local telegraf_args=(--config "$config")
  if "$telegraf_bin" --help 2>&1 | grep -q 'non-strict-env-handling'; then
    telegraf_args+=(--non-strict-env-handling)
  else
    echo "telegraf $(basename "$telegraf_bin") 不支持 --non-strict-env-handling，已自动跳过该参数" >&2
  fi

  echo "telegraf: $telegraf_bin ${telegraf_args[*]} ${*:-} (agent_id=$MONITOR_AGENT_ID, root=$MONITOR_ROOT)" >&2

  # 允许透传额外参数，例如 `start.sh --telegraf-only --test` 只做配置校验并打印一轮指标后退出。
  # 注意用 "$#" 判断而不是直接 "${@}"，以兼容 set -u 下较老的 bash。
  if [ "$#" -gt 0 ]; then
    exec "$telegraf_bin" "${telegraf_args[@]}" "$@"
  fi
  exec "$telegraf_bin" "${telegraf_args[@]}"
}

# --telegraf-only: run Telegraf in this shell (no monitor-agent, no nohup).
# Extra args after --telegraf-only are passed through to telegraf.
if [ "${1:-}" = "--telegraf-only" ]; then
  shift
  run_telegraf "$ROOT" "$@"
fi

echo "==> agent host start  $ROOT"

DIST="${MONITOR_DIST_ARCH:-$(dist_arch)}"

AGENT_BIN="${AGENT_BIN:-}"
[ -z "$AGENT_BIN" ] && AGENT_BIN="$(first_exe \
  "$ROOT/client/monitor-agent" \
  "$ROOT/dist/$DIST/monitor-agent" \
  /usr/local/bin/monitor-agent || true)"
if [ -z "$AGENT_BIN" ]; then
  have go || { echo "go not found and monitor-agent binary missing"; exit 1; }
  mkdir -p "$ROOT/dist/$DIST"
  echo "building $ROOT/dist/$DIST/monitor-agent"
  ( cd "$ROOT/client" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/$DIST/monitor-agent" ./cmd/monitor-agent )
  AGENT_BIN="$ROOT/dist/$DIST/monitor-agent"
fi

AGENT_CFG="${AGENT_CFG:-}"
[ -z "$AGENT_CFG" ] && AGENT_CFG="$(first_file \
  "$ROOT/client/configs/agent.yaml" \
  "$ROOT/client/configs/agent.example.yaml" \
  /etc/monitor-agent/agent.yaml || true)"
[ -n "$AGENT_CFG" ] || { echo "agent yaml not found under $ROOT"; exit 1; }

if port_up 9510; then
  echo "[SKIP] :9510 already listening"
elif have systemctl && [ ! -x "$ROOT/client/monitor-agent" ] && [ ! -x "$ROOT/dist/$DIST/monitor-agent" ] \
  && systemctl list-unit-files --type=service --no-legend 2>/dev/null | awk '{print $1}' | grep -qx monitor-agent.service; then
  sudo systemctl start monitor-agent
else
  echo "starting $AGENT_BIN --config $AGENT_CFG"
  nohup "$AGENT_BIN" --config "$AGENT_CFG" >/tmp/monitor-agent.log 2>&1 &
fi

if ! port_up 9510; then
  for _ in $(seq 1 15); do
    port_up 9510 && break
    sleep 1
  done
fi
port_up 9510 || { echo "Agent :9510 did not come up; see /tmp/monitor-agent.log"; exit 1; }

# Agent may have just written a stable id. Export after it is up so Telegraf does not tag the placeholder.
if placeholder_id "${MONITOR_AGENT_ID:-}"; then
  unset MONITOR_AGENT_ID
  id="$(yaml_scalar agent_id "$AGENT_CFG")"
  placeholder_id "$id" || export MONITOR_AGENT_ID="$id"
fi
for pair in environment:MONITOR_ENVIRONMENT site:MONITOR_SITE role:MONITOR_ROLE; do
  label="${pair%%:*}"
  var="${pair##*:}"
  if [ -z "${!var:-}" ]; then
    val="$(yaml_label "$label" "$AGENT_CFG")"
    [ -n "$val" ] && export "$var=$val"
  fi
done

TG_CFG="$ROOT/Telegraf/telegraf-linux.conf"

# telegraf_service_exists：发行版/官方包安装后会自带 telegraf.service 开机自启。
telegraf_service_exists() {
  have systemctl && systemctl list-unit-files --type=service --no-legend 2>/dev/null |
    awk '{print $1}' | grep -qx 'telegraf.service'
}

# telegraf_cmdline 读取进程的实际命令行（/proc/<pid>/cmdline 参数以 NUL 分隔）。
telegraf_cmdline() {
  tr '\0' ' ' <"/proc/$1/cmdline" 2>/dev/null || true
}

# telegraf_uses_config 判断「所有运行中的 telegraf 进程」是否都使用目标配置 $1。
#
# 为什么不能只判断「有 telegraf 进程就跳过」：apt/yum 安装 telegraf 时，官方包的
# postinst 会自动 enable --now telegraf，跑的是默认配置 /etc/telegraf/telegraf.conf——
# 那份配置既拿不到 start.sh 注入的 MONITOR_* 环境变量（global_tags 与 buffer_directory
# 都依赖它们），也没有 --non-strict-env-handling，采集出来的数据是不可用的。
# 所以必须比对进程命令行里的配置路径，才能区分「已经在用我们的配置」与「被系统服务占着」。
telegraf_uses_config() {
  local want="$1" pid cmd seen=0
  for pid in $(pgrep -x telegraf 2>/dev/null || true); do
    cmd="$(telegraf_cmdline "$pid")"
    case "$cmd" in
      *"$want"*) ;;
      *) return 1 ;;
    esac
    seen=1
  done
  [ "$seen" = 1 ]
}

# takeover_foreign_telegraf 停掉「不是用我们配置」的 telegraf，默认同时禁止其开机自启，
# 否则下次重启又会用默认配置抢占上报通道。
# 设 MONITOR_TELEGRAF_TAKEOVER=0 可只停止本次进程、不影响 systemd 的自启设置。
takeover_foreign_telegraf() {
  if telegraf_service_exists; then
    if [ "${MONITOR_TELEGRAF_TAKEOVER:-1}" = "1" ]; then
      echo "[WARN] 检测到 systemd telegraf.service（默认配置 /etc/telegraf/telegraf.conf），停用并禁止开机自启"
      sudo systemctl disable --now telegraf >/dev/null 2>&1 ||
        sudo systemctl stop telegraf >/dev/null 2>&1 || true
    else
      echo "[WARN] 检测到 systemd telegraf.service，仅本次停止（MONITOR_TELEGRAF_TAKEOVER=0）"
      sudo systemctl stop telegraf >/dev/null 2>&1 || true
    fi
  fi
  # 兜底：非 systemd 拉起的残留进程
  pkill -x telegraf >/dev/null 2>&1 || true
  local i
  for i in $(seq 1 10); do
    pgrep -x telegraf >/dev/null 2>&1 || return 0
    sleep 1
  done
  pkill -9 -x telegraf >/dev/null 2>&1 || true
  sleep 1
}

[ -f "$TG_CFG" ] || { echo "[FAIL] missing telegraf config: $TG_CFG" >&2; exit 1; }

if telegraf_uses_config "$TG_CFG"; then
  echo "[SKIP] telegraf already running with $TG_CFG"
else
  if pgrep -x telegraf >/dev/null 2>&1; then
    echo "[WARN] telegraf is running with another config, taking over:"
    pgrep -a telegraf 2>/dev/null | sed 's/^/       /' || true
    takeover_foreign_telegraf
  elif telegraf_service_exists; then
    # 进程没在跑，但服务是自启状态：开机后会以默认配置抢占，提前处理掉
    takeover_foreign_telegraf
  fi

  echo "starting Telegraf via scripts/linux/agent/start.sh --telegraf-only (config telegraf-linux.conf)"
  nohup "$0" --telegraf-only >/tmp/telegraf.log 2>&1 &
  # run_telegraf 内部用 exec 启动 telegraf，$! 即 telegraf 的 PID。
  # 不能用「pgrep 抓到过一次」判定成功：参数或配置错误时 telegraf 会「闪现即退」，
  # 单次轮询可能刚好碰到它，结果是「报成功但实际没起来」。这里按 PID 存活判定。
  tg_pid=$!
  sleep 3
  if ! kill -0 "$tg_pid" 2>/dev/null; then
    echo "[FAIL] telegraf 启动后立即退出，日志尾部：" >&2
    tail -n 30 /tmp/telegraf.log >&2 2>/dev/null || true
    echo "[提示] 完整日志见 /tmp/telegraf.log；前台复现（错误直接可见）：cd $ROOT && scripts/linux/agent/start.sh --telegraf-only（加 --test 只校验配置并退出）" >&2
    exit 1
  fi
  if telegraf_uses_config "$TG_CFG"; then
    echo "[OK] telegraf started with $TG_CFG"
  else
    echo "[WARN] telegraf 进程在运行，但命令行未确认配置路径；请核对：pgrep -a telegraf" >&2
  fi
fi

echo "done. Agent health: http://127.0.0.1:9511/healthz"
echo "stop: scripts/linux/agent/stop.sh"
