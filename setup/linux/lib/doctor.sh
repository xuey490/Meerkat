#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Meerkat Monitor（Linux）体检（monitor.sh doctor）。依赖 common.sh、stack.sh；
# 服务端还会用到 setup-server.sh。
# ---------------------------------------------------------------------------

DOCTOR_ERRORS=0
DOCTOR_WARNINGS=0
DOCTOR_SECTION=0

doc_check() {  # doc_check <标签> [ok|warn|bad] [说明] [处理提示]
  local label="${1:-}" level="${2:-ok}" detail="${3:-}" hint="${4:-}"
  local tag color
  case "$level" in
    ok)   tag="[ OK ]"; color=32 ;;
    warn) tag="[WARN]"; color=33; DOCTOR_WARNINGS=$((DOCTOR_WARNINGS+1)) ;;
    bad)  tag="[FAIL]"; color=31; DOCTOR_ERRORS=$((DOCTOR_ERRORS+1)) ;;
  esac
  printf '  \033[%sm%s %s\033[0m\n' "$color" "$tag" "$label"
  [ -n "$detail" ] && printf '         %s\n' "$detail"
  [ -n "$hint" ] && [ "$level" != "ok" ] && printf '         处理：%s\n' "$hint"
  return 0
}
doc_section() { DOCTOR_SECTION=$((DOCTOR_SECTION+1)); printf '\n-- %s. %s %s\n' "$DOCTOR_SECTION" "$*" "$(printf -- '-%.0s' $(seq 4))"; }
doc_info()   { printf '         %s\n' "$*"; }
dir_size_human() {
  local b; b=$(du -sb "$1" 2>/dev/null | cut -f1); [ -n "$b" ] || { echo "-"; return; }
  if [ "$b" -ge 1073741824 ]; then echo "$(( b / 1073741824 )).$(( (b % 1073741824) / 107374182 ))GB"
  elif [ "$b" -ge 1048576 ]; then echo "$(( b / 1048576 ))MB"
  else echo "$(( b / 1024 ))KB"; fi
}

cmd_doctor() {
  local role; role=$(state_get role)
  echo ""
  echo "================ Meerkat Monitor 体检 ================"
  echo "角色：$( [ "$role" = "server" ] && echo 服务端 || echo Agent )    版本：$(state_get version)    目录：$MON_ROOT"

  # ---- 1. 运行环境
  doc_section "运行环境"
  local st; st=$(state_get installState)
  doc_check "安装状态完整" $([ "$st" = "ok" ] && echo ok || echo bad) "" "上一次安装 / 升级没有正常收尾：到发布包目录重新运行 install.sh 接着完成。"
  local free_kb; free_kb=$(df -Pk "$MON_ROOT" | tail -1 | awk '{print $4}')
  local free_gb=$(( free_kb / 1048576 ))
  doc_check "磁盘空间" $([ "$free_gb" -lt 5 ] && echo bad || { [ "$free_gb" -lt 20 ] && echo warn || echo ok; }) \
    "$(df -h "$MON_ROOT" | tail -1 | awk '{print "剩余 " $4 " / 共 " $2}')"
  for d in logs data backup; do
    [ -d "$MON_ROOT/$d" ] && doc_info "目录占用  $d/  $(dir_size_human "$MON_ROOT/$d")"
  done
  doc_info "系统      $(grep PRETTY_NAME /etc/os-release 2>/dev/null | cut -d'"' -f2)，已开机 $(( SECONDS / 3600 ))h+（uptime $(uptime -p 2>/dev/null)）"

  # ---- 2. 组件
  doc_section "组件"
  status_rows | tail -n +2 | while IFS=$'\t' read -r name kind state port detail; do
    printf '  %-12s %-8s %-9s %-7s %s\n' "$name" "$kind" "$state" "$port" "$detail"
  done
  while IFS= read -r name; do
    [ -n "$name" ] || continue
    local unit; unit=$(unit_name "$name")
    service_exists "$unit" || doc_check "$name 的服务单元已登记" bad "" "重新运行 install.sh 即可重建。"
    case "$name" in telegraf|postgresql)
      systemctl is-enabled "$unit" >/dev/null 2>&1 || doc_check "$name 服务开机自启" warn "当前为 $(systemctl is-enabled "$unit" 2>/dev/null)" "systemctl enable $unit" ;;
    esac
    local h; h=$(comp_health "$name")
    if [ "${h%% *}" = "stopped" ] && ! comp_running "$name"; then
      doc_check "$name 在运行" bad "${h#* }" "./monitor.sh start $name；仍起不来时看 ./monitor.sh logs $name"
    elif [ "${h%% *}" = "bad" ]; then
      doc_check "$name 健康检查通过" warn "进程在，但健康检查未通过：${h#* }" "./monitor.sh logs $name"
    fi
  done < <(installed_components)

  # ---- 3. 网络
  if [ "$role" = "server" ]; then
    doc_section "网络暴露面"
    local lname port
    while IFS=':' read -r lname port; do
      [ -n "$port" ] || continue
      local nonlocal; nonlocal=$(ss -lntH "sport = :$port" | awk '{print $4}' | grep -cvE '127\.0\.0\.1:|\[::1\]:')
      if [ "${nonlocal:-0}" -gt 0 ]; then
        doc_check "$lname（:$port）只对本机开放" bad "$(ss -lntH "sport = :$port" | awk '{print "监听地址: " $4}')" \
          "该端口承载带凭据的内部接口，只能监听回环地址。检查配置后 ./monitor.sh restart。"
      else
        doc_check "$lname（:$port）只对本机开放"
      fi
    done <<EOF
InfluxDB:$(state_get influxPort)
Web API:$(state_get webPort)
管理 API:$(state_get adminApiPort)
EOF
    for pair in "Agent 接入 gRPC:$(state_get grpcPort)" "控制台:$(state_get consolePort)"; do
      lname=${pair%%:*}; port=${pair##*:}
      if ss -lntH "sport = :$port" | grep -q .; then
        doc_check "$lname（:$port）对外监听"
      else
        doc_check "$lname（:$port）对外监听" bad "端口未监听" "./monitor.sh start"
      fi
    done
    if [ "$(state_get firewall)" != "1" ]; then
      doc_info "防火墙    安装时选择了 --no-firewall，未检查（请自行确认 TCP $(state_get consolePort) / $(state_get grpcPort) 的放行情况）"
    elif command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
      doc_check "防火墙放行 TCP $(state_get consolePort)" $([ "$(state_get firewall)" = "1" ] && ufw status | grep -q "$(state_get consolePort)" && echo ok || echo bad) "" "sudo ufw allow $(state_get consolePort)/tcp"
      doc_check "防火墙放行 TCP $(state_get grpcPort)" $([ "$(state_get firewall)" = "1" ] && ufw status | grep -q "$(state_get grpcPort)" && echo ok || echo bad) "" "sudo ufw allow $(state_get grpcPort)/tcp"
    fi
  else
    doc_section "与中心的连接"
    local addr; addr=$(state_get serverAddress)
    if tcp_connect "$addr" "$(state_get grpcPort)" 4; then
      doc_check "TCP ${addr}:$(state_get grpcPort) 可达"
    else
      doc_check "TCP ${addr}:$(state_get grpcPort) 可达" bad "" \
        "依次确认：服务端已启动（服务端 ./monitor.sh status）；中间防火墙 / 安全组放行 TCP $(state_get grpcPort)；./monitor.sh set-server <地址> 改成正确的中心地址。"
    fi
    local san; san=$(timeout 6 openssl s_client -connect "${addr}:$(state_get grpcPort)" </dev/null 2>/dev/null | openssl x509 -noout -ext subjectAltName 2>/dev/null)
    if [ -n "$san" ]; then
      printf '%s' "$san" | grep -qi "${addr}" && doc_check "中心证书包含本机使用的地址「$addr」" ||
        doc_check "中心证书包含本机使用的地址「$addr」" bad "中心证书 SAN：$(printf '%s' "$san" | tr '\n' ' ')" \
          "在服务端执行 ./monitor.sh reissue-certs --address $addr，再给本机更新证书。"
    fi
  fi

  # ---- 服务端：数据层 / 站点 / Agent 上报
  if [ "$role" = "server" ]; then
    doc_section "PostgreSQL（$(state_get pgMode)，$(state_get pgHost):$(state_get pgPort)）"
    local v; v=$(pg_app_sql "SELECT version();" 2>/dev/null | head -1)
    if [ -n "$v" ]; then
      doc_check "用应用账号 $(state_get pgUser) 连接数据库" ok "${v%%,*}"
      local conns tables
      conns=$(pg_app_sql "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database();" 2>/dev/null)
      tables=$(pg_app_sql "SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public';" 2>/dev/null)
      doc_info "业务库 $(state_get pgDatabase)：当前连接 $conns 个，业务表 $tables 张"
      local at; at=$(pg_app_sql "SELECT to_regclass('public.agents') IS NOT NULL;" 2>/dev/null)
      doc_check "Collector 的元数据表（agents）已建好" $([ "$at" = "t" ] && echo ok || echo bad) "" "表由 Collector 首次启动时自动创建：./monitor.sh logs collector"
      local ut; ut=$(pg_app_sql "SELECT to_regclass('public.sa_system_user') IS NOT NULL;" 2>/dev/null)
      doc_check "控制台的业务表（sa_system_user 等）已建好" $([ "$ut" = "t" ] && echo ok || echo bad) "" "表由 webserver 首次启动时自动迁移：./monitor.sh logs webserver"
      if [ "$at" = "t" ]; then
        doc_section "Agent 上报情况"
        pg_app_sql "SELECT hostname, online_state, telegraf_state, agent_version, COALESCE(to_char(last_heartbeat_at, 'MM-DD HH24:MI:SS'),'-'), COALESCE(to_char(last_metric_at, 'MM-DD HH24:MI:SS'),'-'), current_ip FROM agents ORDER BY online_state DESC, hostname;" 2>/dev/null |
          while IFS='|' read -r host on tg ver hb mt ip; do
            printf '  %-22s %-8s %-8s %-10s 心跳 %s  指标 %s  %s\n' "$host" "$on" "$tg" "$ver" "$hb" "$mt" "$ip"
          done
        local offline; offline=$(pg_app_sql "SELECT count(*) FROM agents WHERE online_state <> 'online';" 2>/dev/null)
        doc_check "所有 Agent 在线" $([ "${offline:-0}" = "0" ] && echo ok || echo warn) \
          "$([ "${offline:-0}" != "0" ] && echo "$offline 台离线")" \
          "到离线的 Agent 机器上执行 ./monitor.sh doctor 看具体原因。"
      fi
    else
      doc_check "用应用账号 $(state_get pgUser) 连接数据库" bad "" \
        "数据库没启动时：./monitor.sh start postgresql；复用外部实例时请确认该实例在运行。"
    fi

    doc_section "InfluxDB（127.0.0.1:$(state_get influxPort)）"
    local code; code=$(probe_code "http://127.0.0.1:$(state_get influxPort)/health")
    doc_check "InfluxDB 就绪" $([ "$code" = "200" ] && echo ok || echo bad) "" "./monitor.sh logs influxdb"
    doc_info "时序数据占用 $(dir_size_human "$MON_ROOT/data/influxdb")（data/influxdb）"

    doc_section "控制台与 API"
    code=$(probe_code "http://127.0.0.1:$(state_get consolePort)/")
    doc_check "控制台页面（:$(state_get consolePort)）可以打开" $([ "$code" = "200" ] && echo ok || echo bad) "HTTP $code" "./monitor.sh logs console"
    local body; body=$(probe_body "http://127.0.0.1:$(state_get consolePort)/prod-api/healthz")
    printf '%s' "$body" | grep -q '"code"[[:space:]]*:[[:space:]]*"00000"' &&
      doc_check "经控制台访问后端 API（/prod-api/healthz）" ||
      doc_check "经控制台访问后端 API（/prod-api/healthz）" bad "HTTP $(probe_code "http://127.0.0.1:$(state_get consolePort)/prod-api/healthz")" "确认 webserver 在运行：./monitor.sh status"
  else
    doc_section "本机采集链路"
    local body; body=$(probe_body "http://127.0.0.1:$(state_get healthPort)/healthz")
    if [ -n "$body" ]; then
      doc_check "Agent 运行中" ok "$(printf '%s' "$body" | python3 -c '
import sys, json
try:
    d = json.load(sys.stdin)
    up = d.get("uptime_seconds", 0)
    print("已运行 %d 小时 %d 分，内存 %.0f MB" % (up // 3600, up % 3600 // 60, d.get("memory_bytes", 0) / 1048576))
except Exception:
    pass')"
      local tg_ok tg_last
      tg_ok=$(printf '%s' "$body" | python3 -c '
import sys, json
try:
    tg = json.load(sys.stdin).get("telegraf", {})
    print("ok" if (tg.get("running") or tg.get("Running")) else "bad")
except Exception:
    print("bad")')
      tg_last=$(printf '%s' "$body" | python3 -c '
import sys, json
try:
    tg = json.load(sys.stdin).get("telegraf", {})
    print(tg.get("lastMetricAt") or tg.get("LastMetricAt") or "")
except Exception:
    print("")')
      doc_check "Agent 已发现 Telegraf 在采集" $([ "$tg_ok" = "ok" ] && echo ok || echo bad) "" \
        "./monitor.sh start telegraf；Telegraf 自己的报错在 journalctl -u telegraf 里。"
      local stale=ok
      if [ -n "$tg_last" ]; then
        local last_ts; last_ts=$(date -d "$tg_last" +%s 2>/dev/null || echo 0)
        [ $(( $(date +%s) - last_ts )) -gt 180 ] && stale=warn
      else
        stale=warn
      fi
      doc_check "Telegraf 在持续上报指标" $stale "最近一批指标：${tg_last:-从未收到}" "./monitor.sh restart telegraf"
      printf '%s' "$body" | python3 -c '
import sys, json
try:
    q = json.load(sys.stdin).get("queue", {})
    mb, cap = q.get("bytes", 0) / 1048576, q.get("capacity", 0) / 1048576
    pct = (q.get("usage") or 0) * 100
    if pct >= 80:
        print("  [WARN] 积压队列  占用 %.1f MB / %.0f MB（%.1f%%），累计丢弃 %s 批" % (mb, cap, pct, q.get("dropped", 0)))
    else:
        print("  [ OK ] 积压队列  占用 %.1f MB / %.0f MB（%.1f%%），累计丢弃 %s 批" % (mb, cap, pct, q.get("dropped", 0)))
except Exception:
    pass'
    else
      doc_check "Agent 健康接口" bad "$(probe_body "http://127.0.0.1:$(state_get healthPort)/healthz")" "./monitor.sh start agent"
    fi
  fi

  # ---- 证书与密钥
  doc_section "证书与密钥"
  local certdir="$MON_ROOT/config/certs" cnf
  for cnf in ca.pem client.pem; do
    local f="$certdir/$cnf"
    if [ ! -f "$f" ]; then
      doc_check "证书 $cnf 存在" bad "" "服务端重新运行 install.sh 可补签；Agent 请用服务端新生成的分发包 --with-certs 更新。"
      continue
    fi
    local days; days=$(cert_days_left "$f")
    doc_check "证书 $cnf（剩余 $days 天，到期 $(date -d "@$(($(date +%s) + days * 86400))" +"%Y-%m-%d" 2>/dev/null)）" \
      $([ "$days" -lt 0 ] && echo bad || { [ "$days" -lt 30 ] && echo warn || echo ok; }) \
      "" "在服务端执行 ./monitor.sh reissue-certs 重新签发，再用新的分发包给所有 Agent 更新证书（--with-certs）。"
  done
  [ "$role" = "server" ] && doc_check "证书 server.pem（到期 $(server_cert_not_after 2>/dev/null)）" ok
  local sf
  for sf in admin.json env-collector env-webserver; do
    [ "$role" = "agent" ] && break
    doc_check "密钥文件 config/secrets/$sf 存在" $([ -f "$MON_ROOT/config/secrets/$sf" ] && echo ok || echo bad) "" \
      "从 backup/ 下最近一次备份的 config/secrets 里恢复。"
  done
  if [ "$role" = "server" ] && grep -q '^WEBSERVER_ADMIN_PASSWORD=' "$MON_ROOT/config/secrets/env-webserver" 2>/dev/null; then
    doc_check "初始密码注入项已从密钥文件移除" bad "env-webserver 里仍有 WEBSERVER_ADMIN_PASSWORD：每次重启都会把 admin 密码重置成这个值。" \
      "编辑该文件删掉这一行，然后 ./monitor.sh restart webserver。"
  fi
  local newf
  for newf in "$MON_ROOT/config/server"/*.new "$MON_ROOT/config/agent"/*.new; do
    [ -f "$newf" ] || continue
    doc_check "配置文件没有待合并的新模板" warn "存在：$(basename "$newf")" \
      "该配置被手工改过，升级没有覆盖。对照 .new 文件合并新增配置项后删除 .new 文件。"
    break
  done

  echo ""
  if [ $DOCTOR_ERRORS -eq 0 ] && [ $DOCTOR_WARNINGS -eq 0 ]; then
    c_ok "体检通过：没有发现问题。"
  elif [ $DOCTOR_ERRORS -eq 0 ]; then
    c_warn "体检完成：有 $DOCTOR_WARNINGS 项需要留意（上面标 [WARN] 的条目），没有异常。"
  else
    c_bad "体检完成：发现 $DOCTOR_ERRORS 项异常、$DOCTOR_WARNINGS 项警告。请按每条的「处理」提示逐一排查。"
    exit 1
  fi
}
