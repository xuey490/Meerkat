#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Meerkat Monitor（Linux）组件启停 / 状态 / 健康检查。
# 依赖 common.sh（必须先加载）。
#
# 组件分两类：
#   systemd 自有单元：influxdb / collector / webserver / agent（meerkat-*）
#   发行版服务：      postgresql / nginx(=console) / telegraf
# 启动顺序：postgresql → influxdb → collector → webserver → console → agent → telegraf
# 与 Windows 版一致：start/stop all 默认不包含 postgresql（由系统服务自己管理）。
# ---------------------------------------------------------------------------

MON_STACK_ORDER=(postgresql influxdb collector webserver console agent telegraf)

# installed_components → 按启动顺序输出本机已安装组件
installed_components() {
  local comps; comps=$(state_get components)   # JSON 数组: ["influxdb",...]
  [ -n "$comps" ] || return 0
  python3 - "$comps" <<'PY'
import sys, json
have = set(json.loads(sys.argv[1]))
for c in ["postgresql", "influxdb", "collector", "webserver", "console", "agent", "telegraf"]:
    if c in have:
        print(c)
PY
}

# filter_components <组件|all ...> → 输出与已安装组件的交集
filter_components() {
  local installed; installed=$(installed_components)
  local want_all=0
  for arg in "$@"; do
    [ "$arg" = "all" ] && want_all=1
  done
  if [ "$want_all" = "1" ]; then echo "$installed"; return 0; fi
  for arg in "$@"; do
    echo "$installed" | grep -qx "$arg" || die "本机没有安装组件「$arg」。已安装：$(echo "$installed" | paste -sd' ')"
    echo "$arg"
  done
}

comp_port() {  # comp_port <组件>
  case "$1" in
    postgresql) state_get pgPort ;;
    influxdb)   state_get influxPort ;;
    collector)  state_get grpcPort ;;
    webserver)  state_get webPort ;;
    console)    state_get consolePort ;;
    agent)      state_get healthPort ;;
  esac
}

comp_health() {  # comp_health <组件> → 输出 "ok|bad 说明"
  local comp="$1"
  case "$comp" in
    postgresql)
      local svc; svc=$(unit_name postgresql)
      if port_listening "$(comp_port postgresql)"; then
        if service_active "$svc"; then
          echo "ok 服务运行中，端口 $(comp_port postgresql) 在监听"
        else
          echo "ok PostgreSQL 端口 $(comp_port postgresql) 在监听（由面板/外部进程管理）"
        fi
      else
        echo "bad 服务 $(systemctl is-active "$svc" 2>/dev/null || echo missing)，端口 $(comp_port postgresql) 未监听"
      fi ;;
    influxdb)
      local r; r=$(http_probe "http://127.0.0.1:$(comp_port influxdb)/health")
      [ "${r%%$'\t'*}" = "200" ] && echo "ok GET /health 200" || echo "bad GET /health 失败（${r%%$'\t'*}）" ;;
    collector)
      if port_listening "$(comp_port collector)" && port_listening "$(state_get adminApiPort)"; then
        echo "ok gRPC :$(comp_port collector) / 管理端口 :$(state_get adminApiPort) 在监听"
      else
        echo "bad gRPC :$(comp_port collector) / 管理 :$(state_get adminApiPort) 未监听"
      fi ;;
    webserver)
      local r; r=$(http_probe "http://127.0.0.1:$(comp_port webserver)/healthz")
      local body; body=$(printf '%s' "$r" | cut -f2-)
      if [ "${r%%$'\t'*}" = "200" ] && printf '%s' "$body" | grep -q '"code"[[:space:]]*:[[:space:]]*"00000"'; then
        echo "ok GET /healthz 200 / 00000"
      else
        echo "bad GET /healthz 失败（${r%%$'\t'*}）"
      fi ;;
    console)
      local r; r=$(probe_code "http://127.0.0.1:$(comp_port console)/console-healthz")
      [ "$r" = "200" ] && echo "ok GET /console-healthz 200" || echo "bad GET /console-healthz 失败（$r）" ;;
    agent)
      local r; r=$(probe_code "http://127.0.0.1:$(comp_port agent)/healthz")
      [ "$r" = "200" ] && echo "ok GET /healthz 200" || echo "bad GET /healthz 失败（$r）" ;;
    telegraf)
      if service_active telegraf; then echo "ok 服务运行中"; else echo "bad 服务 $(systemctl is-active telegraf 2>/dev/null || echo missing)"; fi ;;
  esac
}

comp_running() {  # 组件进程是否在跑（不看健康）
  case "$1" in
    postgresql)
      service_active "$(unit_name postgresql)" || port_listening "$(comp_port postgresql)" ;;
    *)
      service_active "$(unit_name "$1")" ;;
  esac
}

start_component() {  # start_component <组件> [超时秒]
  local comp="$1" timeout="${2:-90}"
  local h; h=$(comp_health "$comp")
  if [ "${h%% *}" = "ok" ]; then c_note "$comp 已在运行"; return 0; fi
  c_step "启动 $comp"
  local unit; unit=$(unit_name "$comp")
  if [ "$comp" = "postgresql" ] && ! service_exists postgresql && [ -x /etc/init.d/pgsql ]; then
    # 宝塔等面板安装的 PostgreSQL 不是 systemd 单元，使用其 init 脚本启动
    /etc/init.d/pgsql start >/dev/null 2>&1 || true
  else
    service_exists "$unit" || die "systemd 单元 $unit 不存在，无法启动 $comp。请重新运行 install.sh 修复。"
    # 上一次异常退出留下的停止标记（Windows 版概念，Linux 无）；直接启动
    systemctl restart "$unit" 2>&1 | grep -v '^$' || true
  fi
  local deadline=$((SECONDS + timeout))
  while [ $SECONDS -lt $deadline ]; do
    h=$(comp_health "$comp")
    [ "${h%% *}" = "ok" ] && { c_ok "$comp 就绪（${h#* }）"; return 0; }
    sleep 0.9
  done
  c_bad "$comp 在 ${timeout}s 内未就绪：${h#* }"
  echo "   查看日志：monitor.sh logs $comp"
  return 1
}

stop_component() {  # stop_component <组件> [超时秒]
  local comp="$1" timeout="${2:-60}"
  local unit; unit=$(unit_name "$comp")
  if [ "$comp" = "postgresql" ] && ! service_exists postgresql; then
    [ -x /etc/init.d/pgsql ] || return 0
    c_step "停止 $comp"
    /etc/init.d/pgsql stop >/dev/null 2>&1 || true
  else
    service_exists "$unit" || return 0
    c_step "停止 $comp"
    systemctl stop "$unit" 2>/dev/null || true
  fi
  local deadline=$((SECONDS + timeout))
  while [ $SECONDS -lt $deadline ]; do
    service_active "$unit" || break
    sleep 0.5
  done
  # 兜底：nginx master/worker 与被 systemd 杀剩的进程
  case "$comp" in
    console)
      pkill -f "nginx: (master|worker)" 2>/dev/null || true ;;
  esac
}

start_stack() {  # start_stack [组件|all ...]；默认 all，不含 postgresql
  local comps
  if [ $# -gt 0 ]; then comps=$(filter_components "$@"); else comps=$(filter_components all); fi
  local need_pg=0
  for c in "$@"; do [ "$c" = "postgresql" ] && need_pg=1; done
  local name
  while IFS= read -r name; do
    [ -n "$name" ] || continue
    if [ "$name" = "postgresql" ] && [ $need_pg -eq 0 ]; then
      comp_running postgresql || die "PostgreSQL 没有运行。请先执行：monitor.sh start postgresql"
      continue
    fi
    start_component "$name" || return 1
  done <<< "$comps"
}

stop_stack() {  # stop_stack [组件|all ...]；默认 all（不含 postgresql）
  local comps
  if [ $# -gt 0 ]; then comps=$(filter_components "$@"); else comps=$(filter_components all); fi
  local need_pg=0
  for c in "$@"; do [ "$c" = "postgresql" ] && need_pg=1; done
  local reversed; reversed=$(echo "$comps" | tac)
  local name
  while IFS= read -r name; do
    [ -n "$name" ] || continue
    if [ "$name" = "postgresql" ] && [ $need_pg -eq 0 ]; then continue; fi
    stop_component "$name"
  done <<< "$reversed"
}

restart_stack() {
  stop_stack "$@"
  start_stack "$@"
}

# status_rows → 输出状态表（制表符分隔）
status_rows() {
  printf 'Component\tKind\tState\tPort\tDetail\n'
  local name h state kind port
  while IFS= read -r name; do
    [ -n "$name" ] || continue
    h=$(comp_health "$name")
    case "${h%% *}" in ok) state="running" ;; *) if comp_running "$name"; then state="degraded"; else state="stopped"; fi ;; esac
    case "$name" in postgresql|telegraf) kind="service" ;; *) kind="unit" ;; esac
    printf '%s\t%s\t%s\t%s\t%s\n' "$name" "$kind" "$state" "$(comp_port "$name")" "${h#* }"
  done < <(installed_components)
}

cmd_status() {
  local version; version=$(state_get version)
  local role; role=$(state_get role)
  echo ""
  echo "Meerkat Monitor $( [ "$role" = "server" ] && echo 服务端 || echo Agent )    版本 $version    目录 $MON_ROOT"
  local st; st=$(state_get installState)
  [ "$st" = "ok" ] || c_warn "安装状态为「$st」：上一次安装 / 升级没有完成，请在发布包目录重新运行 install.sh。"
  echo ""
  printf '%-12s %-9s %-9s %-7s %s\n' "Component" "Kind" "State" "Port" "Detail"
  local name h state kind port
  while IFS= read -r name; do
    [ -n "$name" ] || continue
    h=$(comp_health "$name")
    case "${h%% *}" in ok) state="running" ;; *) if comp_running "$name"; then state="degraded"; else state="stopped"; fi ;; esac
    case "$name" in postgresql|telegraf) kind="service" ;; *) kind="unit" ;; esac
    printf '%-12s %-9s %-9s %-7s %s\n' "$name" "$kind" "$state" "$(comp_port "$name")" "${h#* }"
  done < <(installed_components)
  echo ""
  if [ "$role" = "server" ]; then
    local addrs; addrs=$(state_get serverAddresses)
    echo "控制台：    $(printf '%s' "$addrs" | python3 -c 'import sys,json; print("   ".join("http://%s:%s/" % (a, sys.argv[1]) for a in json.load(sys.stdin)))' "$(state_get consolePort)")"
    local ext; ext=$(printf '%s' "$addrs" | python3 -c 'import sys,json; a=[x for x in json.load(sys.stdin) if x not in ("localhost","127.0.0.1")]; print(" 或 ".join(a) if a else json.loads(sys.argv[1])[0])' "$addrs")
    echo "Agent 接入：${ext}:$(state_get grpcPort)    PostgreSQL：$(state_get pgMode)（$(state_get pgHost):$(state_get pgPort)）"
    if [ -f "$MON_ROOT/config/INITIAL-ADMIN-PASSWORD.txt" ]; then
      c_warn "管理员初始密码：config/INITIAL-ADMIN-PASSWORD.txt（首次登录修改密码后请删除该文件）"
    else
      echo "管理员密码：不落盘（安装摘要仅展示一次）。忘记时：install.sh --admin-password <新密码> 重置"
    fi
    echo "内部密钥：  config/secrets/env-collector / env-webserver（PG/InfluxDB/JWT/凭据加密/管理 API 令牌）"
    local cert="$MON_ROOT/config/certs/server.pem"
    if [ -f "$cert" ]; then
      local days; days=$(cert_days_left "$cert")
      if [ "$days" -lt 30 ]; then
        printf '\033[31m服务端证书：到期 %s（剩余 %s 天）\033[0m\n' "$(server_cert_not_after 2>/dev/null)" "$days"
        c_warn "证书即将到期：请执行 monitor.sh reissue-certs 重新签发，并给所有 Agent 更新证书。"
      else
        echo "服务端证书：到期 $(server_cert_not_after 2>/dev/null)（剩余 $days 天）"
      fi
    fi
  else
    echo "中心：      $(state_get serverAddress):$(state_get grpcPort)    agent_id：$(state_get agentId)"
    local nva; nva=$(state_get serverCertNotAfter)
    [ -n "$nva" ] && echo "中心证书：  $nva 到期（到期后需由服务端重签并更新本机证书）"
  fi
  echo ""
}
