#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Meerkat Monitor（Linux）Agent 安装 / 升级 / 卸载。依赖 common.sh、stack.sh。
#
# Agent 两个进程：
#   monitor-agent —— systemd 单元 ${前缀}meerkat-agent（收本机 Telegraf 指标，mTLS gRPC 上报中心）
#   telegraf      —— 发行版服务（apt 官方源；看护发现不在时 systemctl restart）
#
# 服务端内嵌本机 Agent 时复用本文件（AGENT_INTO_SERVER=1，MON_ROOT 为服务端根）。
# ---------------------------------------------------------------------------

agent_root() {
  if [ "${AGENT_INTO_SERVER:-0}" = "1" ]; then echo "$MON_ROOT"; else echo "${MON_INSTALL_ROOT:-/opt/meerkat-agent}"; fi
}

agent_paths() {  # 设置 AP_* 变量
  AP_ROOT=$(agent_root)
  AP_APP="$AP_ROOT/app"; AP_LIB="$AP_ROOT/app/lib"
  AP_CONFIG="$AP_ROOT/config"; AP_AGENT_CFG="$AP_ROOT/config/agent"; AP_CERTS="$AP_ROOT/config/certs"
  AP_STATE_DIR="$AP_ROOT/data/agent"; AP_BUFFER="$AP_ROOT/data/telegraf-buffer"
  AP_AGENT_EXE="$AP_APP/agent/monitor-agent"
  AP_TELEGRAF_BIN=$(command -v telegraf 2>/dev/null || echo /usr/bin/telegraf)
}

# ensure_telegraf —— 确保 Telegraf 可用：已有 → 沿用；没有 → influxdata apt 源，失败则二进制直装
ensure_telegraf() {
  if command -v telegraf >/dev/null 2>&1; then
    c_note "Telegraf 已安装：$(telegraf --version 2>/dev/null | head -1)"
    service_exists telegraf || systemctl enable telegraf >/dev/null 2>&1 || true
    return 0
  fi
  c_step "安装 Telegraf（influxdata apt 源）"
  local keyf=/tmp/influxdata-archive.key
  if curl -fsSL https://repos.influxdata.com/influxdata-archive.key -o "$keyf" 2>/dev/null &&
     gpg --dearmor < "$keyf" > /etc/apt/trusted.gpg.d/influxdata-archive.gpg 2>/dev/null &&
     echo 'deb [signed-by=/etc/apt/trusted.gpg.d/influxdata-archive.gpg] https://repos.influxdata.com/debian stable main' > /etc/apt/sources.list.d/influxdata.list; then
    apt-get update -qq >/dev/null 2>&1 || true
    DEBIAN_FRONTEND=noninteractive apt-get install -y telegraf >/dev/null 2>&1 || true
  fi
  rm -f "$keyf"
  if command -v telegraf >/dev/null 2>&1; then
    systemctl enable telegraf >/dev/null 2>&1 || true
    c_ok "Telegraf 已通过 apt 安装"
    return 0
  fi
  # 兜底：官方二进制直装
  c_warn "apt 源不可用，改用官方二进制直装"
  local ver="1.40.1" arch; arch=$(dpkg --print-architecture 2>/dev/null || echo amd64)
  local tmp; tmp=$(mktemp -d)
  curl -fsSL "https://dl.influxdata.com/telegraf/releases/telegraf-${ver}_linux_${arch}.tar.gz" -o "$tmp/tg.tar.gz" ||
    die "Telegraf 下载失败：请手动安装 telegraf 后重新运行。"
  tar -xzf "$tmp/tg.tar.gz" -C "$tmp"
  local bin svc
  bin=$(find "$tmp" -name telegraf -type f | head -1)
  svc=$(find "$tmp" -name telegraf.service -type f | head -1)
  [ -n "$bin" ] || die "解压后未找到 telegraf 二进制。"
  install -Dm755 "$bin" /usr/local/bin/telegraf
  [ -n "$svc" ] && install -Dm644 "$svc" /etc/systemd/system/telegraf.service
  systemctl daemon-reload; systemctl enable telegraf >/dev/null 2>&1 || true
  rm -rf "$tmp"
  c_ok "Telegraf 已直装（/usr/local/bin/telegraf）"
}

# render_agent_configs —— agent.yaml（本安装目录）+ /etc/telegraf/telegraf.conf（系统服务读取）
render_agent_configs() {
  agent_paths
  local lib="$AP_LIB"
  [ -d "$lib" ] || lib="$MON_PKG_DIR/lib"
  local addrs; addrs=$(state_get serverAddresses)
  local addr; addr=$(printf '%s' "$addrs" | python3 -c 'import sys,json; print(json.loads(sys.argv[1])[0])' "$addrs" 2>/dev/null)
  addr=$(state_get serverAddress)
  local model=()
  model+=("GeneratedAt=$(date '+%Y-%m-%d %H:%M:%S')")
  model+=("AgentId=$(state_get agentId)" "AgentVersion=$(state_get agentVersion)")
  model+=("Environment=$(state_get environment)" "Site=$(state_get site)" "Role=$(state_get agentRole)")
  model+=("MetricsPort=$(state_get metricsPort)" "HealthPort=$(state_get healthPort)")
  model+=("ServerAddress=$addr" "GrpcPort=$(state_get grpcPort)")
  local rip; rip=$(state_get reportIp)
  model+=("ReportIpLine=$( [ -n "$rip" ] && echo "report_ip: \"$rip\"" || echo '# report_ip: "203.0.113.10"' )")
  model+=("CertsDir=$AP_CERTS" "StateDir=$AP_STATE_DIR" "InstallRoot=$AP_ROOT")
  model+=("TelegrafBin=$AP_TELEGRAF_BIN" "TelegrafService=$(state_get telegrafService)")
  model+=("BufferDir=$AP_BUFFER/$(state_get agentId)")
  model+=("ExtraInputs=$(cat "$MON_ROOT/config/agent/extra-inputs.conf" 2>/dev/null || echo "#（当前未启用数据库采集）")")
  model+=("ExtraProbeUrls=$(state_get extraProbeUrls)")
  mkdir -p "$AP_AGENT_CFG" "$AP_STATE_DIR" "$AP_BUFFER"
  render_template "$lib/templates/agent/agent.yaml.tmpl" /tmp/mon-render.$$ "${model[@]}"
  write_rendered_config "$AP_AGENT_CFG/agent.yaml" "$(cat /tmp/mon-render.$$)" "agent.yaml"
  # agent.yaml 被手工改过时模板不覆盖，但版本号单独对齐
  local curv; curv=$(yaml_get "$AP_AGENT_CFG/agent.yaml" agent_version)
  [ "$curv" = "$(state_get agentVersion)" ] || yaml_set "$AP_AGENT_CFG/agent.yaml" agent_version "$(state_get agentVersion)"
  render_template "$lib/templates/telegraf-linux.conf.tmpl" /tmp/mon-render.$$ "${model[@]}"
  # Telegraf 配置接管：原有配置先备份
  if [ -f /etc/telegraf/telegraf.conf ] && [ ! -f /etc/telegraf/telegraf.conf.pre-meerkat ] &&
     ! grep -q "meerkat\|agent_id" /etc/telegraf/telegraf.conf 2>/dev/null; then
    cp /etc/telegraf/telegraf.conf /etc/telegraf/telegraf.conf.pre-meerkat
    c_note "已有 Telegraf 配置备份到 /etc/telegraf/telegraf.conf.pre-meerkat（卸载时自动还原）"
  fi
  mkdir -p /etc/telegraf
  write_rendered_config /etc/telegraf/telegraf.conf "$(cat /tmp/mon-render.$$)" "telegraf.conf"
  rm -f /tmp/mon-render.$$
  # 发行版 telegraf 服务以 telegraf 用户运行，配置需要可读
  chmod 640 /etc/telegraf/telegraf.conf
  chown root:telegraf /etc/telegraf/telegraf.conf 2>/dev/null || chmod 644 /etc/telegraf/telegraf.conf
  # 版本号对齐后重新校验哈希记录
  c_ok "Agent 配置已渲染（agent.yaml + /etc/telegraf/telegraf.conf）"
}

write_agent_unit() {
  agent_paths
  write_unit "${MON_PREFIX}meerkat-agent" "Meerkat Monitor Agent（收本机 Telegraf 指标并上报中心）" \
    "$AP_ROOT" - \
    "$AP_AGENT_EXE --config $AP_AGENT_CFG/agent.yaml" "postgresql.service"
}

# copy_agent_certs <来源目录>
copy_agent_certs() {
  local src="$1"
  local f
  for f in ca.pem client.pem client-key.pem; do
    [ -f "$src/$f" ] || die "目录 $src 里缺少 Agent 证书（$f）。
请使用服务端生成的分发包（包内自带证书），或用 --certs-dir 指定证书所在目录。"
  done
  mkdir -p "$AP_CERTS"
  cp -f "$src/ca.pem" "$src/client.pem" "$src/client-key.pem" "$AP_CERTS/"
  chmod 700 "$AP_CERTS"; chmod 600 "$AP_CERTS"/*-key.pem
}

resolve_agent_id() {
  local req="${MON_AGENT_ID:-}"
  if [ -n "$req" ]; then
    valid_agent_id "$req" || die "--agent-id 只允许字母、数字、下划线、中划线，长度 1~64。"
    echo "$req"; return 0
  fi
  local cur; cur=$(yaml_get "$AP_AGENT_CFG/agent.yaml" agent_id 2>/dev/null)
  case "$cur" in
    ""|"replace-with-stable-ulid"|"local-linux-001"|"local-windows-002") echo "$(gen_agent_id)" ;;
    *) echo "$cur" ;;
  esac
}

# assert_agent_prereqs —— 端口没被占、能连中心、没有别的 Telegraf 在跑
assert_agent_prereqs() {
  agent_paths
  local port
  for port in "$(state_get metricsPort)" "$(state_get healthPort)"; do
    if port_listening "$port"; then
      die "端口 $port 已被其它程序占用。请先停掉它，或换 --metrics-port / --health-port 后重试。"
    fi
  done
  local other
  for other in $(pgrep -x telegraf 2>/dev/null || true); do
    local exe; exe=$(tr '\0' ' ' < /proc/$other/cmdline 2>/dev/null)
    case "$exe" in *"$AP_ROOT"*) ;; *) die "本机已有另一个 Telegraf 在运行（pid=$other）。一台机器只能有一个 Telegraf 向本机 Agent 上报，请先停止它再安装。" ;; esac
  done
  if ! tcp_connect "$(state_get serverAddress)" "$(state_get grpcPort)" 4; then
    die "无法连接中心 Collector $(state_get serverAddress):$(state_get grpcPort)。
请依次确认：
  1. 服务端已安装并启动（服务端执行 ./monitor.sh status）；
  2. Agent 到服务端之间的防火墙 / 安全组放行了 TCP $(state_get grpcPort)；
  3. --server-address 填的是 Agent 所在网络能访问到的服务端地址。"
  fi
  c_ok "可以连通中心 $(state_get serverAddress):$(state_get grpcPort)"
}

# warn_cert_mismatch —— 检查中心证书 SAN 是否包含本机连接地址
warn_cert_mismatch() {
  local addr; addr=$(state_get serverAddress)
  local san; san=$(timeout 6 openssl s_client -connect "${addr}:$(state_get grpcPort)" </dev/null 2>/dev/null |
    openssl x509 -noout -ext subjectAltName 2>/dev/null)
  [ -n "$san" ] || { c_warn "连上了端口但 TLS 握手没有返回证书（中心可能不是 Collector）。"; return 0; }
  if ! printf '%s' "$san" | grep -qiE "IP Address[:=]${addr}\b|(DNS|IP)[^,]*[:=]${addr}," &&
     ! printf '%s' "$san" | grep -qi "${addr}"; then
    c_warn "中心服务端证书的 SAN 不包含「$addr」，Agent 将因 TLS 校验失败而连不上中心！"
    c_warn "解决办法：在服务端执行 ./monitor.sh reissue-certs --address $addr 重新签发，再给所有 Agent 更新证书。"
  fi
}

start_agent_components() {
  systemctl daemon-reload
  start_component agent 60
  if installed_components | grep -qx telegraf; then
    systemctl reset-failed telegraf 2>/dev/null || true
    systemctl restart telegraf
    # 机器上原有 Telegraf 配置起不来、而我们渲染的新配置在 .new 时：自动接管
    #（原配置先备份到 .pre-meerkat，卸载时还原）。
    local tg_deadline=$((SECONDS + 12))
    while [ $SECONDS -lt $tg_deadline ]; do
      service_active telegraf && break
      sleep 1
    done
    if ! service_active telegraf && [ -f /etc/telegraf/telegraf.conf.new ]; then
      c_warn "现有 Telegraf 配置无法启动：接管并启用一键部署渲染的配置（原配置备份为 telegraf.conf.pre-meerkat）"
      [ -f /etc/telegraf/telegraf.conf.pre-meerkat ] ||
        cp /etc/telegraf/telegraf.conf /etc/telegraf/telegraf.conf.pre-meerkat 2>/dev/null || true
      mv -f /etc/telegraf/telegraf.conf.new /etc/telegraf/telegraf.conf
      systemctl enable telegraf >/dev/null 2>&1 || true
      systemctl reset-failed telegraf 2>/dev/null || true
      systemctl restart telegraf
    fi
    start_component telegraf 60
    # 等 Agent 的看护看到 Telegraf（最多 20 秒）
    local deadline=$((SECONDS + 20))
    while [ $SECONDS -lt $deadline ]; do
      local body; body=$(probe_body "http://127.0.0.1:$(state_get healthPort)/healthz")
      printf '%s' "$body" | python3 -c '
import sys, json
try:
    tg = json.load(sys.stdin).get("telegraf", {})
    if tg.get("running") or tg.get("Running"):
        print("ok")
except Exception:
    pass' 2>/dev/null | grep -q ok && { c_ok "Agent 已看到 Telegraf 在运行"; return 0; }
      sleep 1.5
    done
    c_warn "Agent 暂未报告 Telegraf 运行状态，稍后用 monitor.sh status 确认；Telegraf 日志：journalctl -u telegraf"
  fi
}

# install_agent_core —— 安装 / 续装 / 升级 的统一入口（install.sh 与服务端内嵌都会调用）
install_agent_core() {
  require_root
  ensure_base_deps
  agent_paths
  local pkg="$MON_PKG_DIR"
  [ -d "$AP_APP" ] || mkdir -p "$MON_ROOT" 2>/dev/null
  if [ "${AGENT_INTO_SERVER:-0}" != "1" ]; then
    mkdir -p "$MON_ROOT"; MON_ROOT=$(cd "$MON_ROOT" && pwd); MON_PREFIX="${MON_NAME_PREFIX:-}"
  fi
  local cur_state=""; [ -f "$MON_ROOT/config/installed.json" ] && cur_state=$(json_get "$MON_ROOT/config/installed.json" installState)
  if [ "$cur_state" = "ok" ] && [ "${AGENT_INTO_SERVER:-0}" != "1" ]; then
    # 已安装 → 走升级
    upgrade_agent "$pkg"
    return 0
  fi
  if [ -n "$cur_state" ] && [ "$cur_state" != "uninstalled" ] && [ "$cur_state" != "ok" ]; then
    c_warn "检测到上一次未完成的安装（$MON_ROOT），按已保存的参数继续。"
    MON_AGENT_SERVER_ADDRESS=$(state_get serverAddress)
  fi
  local ver; ver=$(json_get "$pkg/release.json" version)
  verify_package "$pkg" agent || true
  # 参数默认值（bundle.json 兜底）
  local bundle="$pkg/bundle.json"
  local srv; srv=${MON_AGENT_SERVER_ADDRESS:-}
  [ -n "$srv" ] || srv=$(json_get "$bundle" serverAddress 2>/dev/null)
  [ -n "$srv" ] || srv=$(state_get serverAddress 2>/dev/null)
  [ -n "$srv" ] || die "必须用 --server-address 指定中心 Collector 的地址（Agent 能访问到的服务端 IP 或域名）。"
  echo "$srv" | grep -qE '^[A-Za-z0-9.\-]+$' || die "--server-address 只填 IP 或域名（不带协议、不带端口）：$srv"
  local grpc; grpc=${MON_GRPC_PORT:-$(json_get "$bundle" grpcPort 2>/dev/null)}
  grpc=${grpc:-9500}
  local envt=${MON_ENVIRONMENT:-$(state_get environment)}; envt=${envt:-production}
  local site=${MON_SITE:-$(state_get site)}; site=${site:-local}
  local role=${MON_ROLE:-$(state_get agentRole)}; role=${role:-$( [ "${AGENT_INTO_SERVER:-0}" = "1" ] && echo server || echo linux )}
  local metrics=${MON_METRICS_PORT:-$(state_get metricsPort)}; metrics=${metrics:-9510}
  local health=${MON_HEALTH_PORT:-$(state_get healthPort)}; health=${health:-9511}
  local rip=${MON_REPORT_IP:-$(state_get reportIp)}
  [ -z "$rip" ] || echo "$rip" | grep -qE '^[0-9]{1,3}(\.[0-9]{1,3}){3}$' || die "--report-ip 必须是 IPv4 地址。"
  # 写状态
  json_put "$(state_file)" "{
    'role': 'agent', 'version': '$ver', 'agentVersion': '$ver', 'installState': 'installing',
    'root': '$MON_ROOT', 'namePrefix': '$MON_PREFIX',
    'components': ['agent', 'telegraf'],
    'serverAddress': '$srv', 'grpcPort': $grpc,
    'metricsPort': $metrics, 'healthPort': $health,
    'environment': '$envt', 'site': '$site', 'agentRole': '$role',
    'reportIp': '$rip', 'telegrafService': 'telegraf',
    'serverVersion': '$(json_get "$bundle" serverVersion 2>/dev/null)',
    'serverCertNotAfter': '$(json_get "$bundle" serverCertNotAfter 2>/dev/null)'
  }"
  agent_paths
  assert_agent_prereqs
  local certsrc="${MON_AGENT_CERTS_DIR:-$pkg/certs}"
  local plan="Meerkat Monitor Agent 安装计划
  安装目录     $MON_ROOT
  版本         $ver
  中心地址     $srv:$grpc
  标签         environment=$envt  site=$site  role=$role
  上报 IP      $( [ -n "$rip" ] && echo "$rip" || echo 自动探测 )
  证书来源     $certsrc"
  [ -n "$cur_state" ] && [ "$cur_state" != "ok" ] && plan="$plan
  说明         上一次安装没有完成 / 之前卸载过，这次沿用已保存的参数与数据"
  confirm "$plan" || die "已取消。"

  local log="$MON_ROOT/logs/install-$(date +%Y%m%d-%H%M%S).log"
  mkdir -p "$MON_ROOT/logs"
  exec > >(tee -a "$log") 2>&1
  echo "安装日志：$log"
  # 程序文件
  c_step "部署程序文件到 $AP_APP"
  mkdir -p "$AP_APP/agent"
  cp -a "$pkg/payload/agent/." "$AP_APP/agent/"
  # lib + 安装入口（服务端内嵌时 lib 已在位）
  if [ "${AGENT_INTO_SERVER:-0}" != "1" ]; then
    rm -rf "$AP_LIB"; cp -a "$pkg/lib" "$AP_LIB"
    cp "$pkg/monitor.sh" "$MON_ROOT/" 2>/dev/null || true
  fi
  chmod +x "$AP_AGENT_EXE" "$MON_ROOT/monitor.sh" 2>/dev/null || true
  mkdir -p "$MON_ROOT/config" "$MON_ROOT/logs"
  chmod 700 "$MON_ROOT/config"
  copy_agent_certs "$certsrc"
  local aid; aid=$(resolve_agent_id)
  json_put "$(state_file)" "{'agentId': '$aid'}"
  ensure_telegraf
  agent_paths
  json_put "$(state_file)" "{'telegrafVersion': '$("$AP_TELEGRAF_BIN" --version 2>/dev/null | grep -oE "[0-9]+\.[0-9]+\.[0-9]+" | head -1)'}"
  render_agent_configs
  write_agent_unit
  systemctl daemon-reload
  warn_cert_mismatch
  start_agent_components
  protect_config
  json_put "$(state_file)" "{'installState': 'ok', 'updatedAt': '$(date -Is)'}"

  echo ""
  echo "================ Agent 安装完成 ================"
  echo "  版本        $ver"
  echo "  agent_id    $aid"
  echo "  中心        $srv:$grpc"
  echo "  安装目录    $MON_ROOT"
  echo "  健康检查    http://127.0.0.1:$health/healthz"
  echo ""
  echo "  稍等 1~2 分钟，控制台的「服务器列表」里就会出现这台机器。"
  echo "  常用命令（sudo，进入 $MON_ROOT）：./monitor.sh status | restart | logs agent | doctor"
  echo ""
}

# ---------------------------------------------------------------- 升级 / 卸载 / 改中心地址
list_upgrade_backups() { ls -1d "$MON_ROOT/backup"/pre-upgrade-* 2>/dev/null | sort -r; }

verify_certs_dir() { copy_agent_certs "${1:?}"; }

upgrade_agent() {  # upgrade_agent <包目录>
  local pkg="$1"
  local target; target=$(json_get "$pkg/release.json" version)
  [ -n "$target" ] || die "包目录里没有 release.json。"
  local cur; cur=$(state_get agentVersion)
  local reltxt=""; case "$(version_cmp "$target" "$cur")" in -1) reltxt="（降级）" ;; 0) reltxt="（同版本，仅修复程序文件）" ;; esac
  echo ""
  echo "Agent 升级：$cur  ->  $target $reltxt"
  echo "安装目录：$MON_ROOT    agent_id：$(state_get agentId)"
  confirm "升级会重启本机的 monitor-agent 与 Telegraf（中断约 10~30 秒，期间指标由缓存补传）；配置、证书、agent_id、积压数据都会保留。失败自动回滚。" || die "已取消。"
  local id="pre-upgrade-$(date +%Y%m%d-%H%M%S)"
  local bdir="$MON_ROOT/backup/$id"; mkdir -p "$bdir"; chmod 700 "$MON_ROOT/backup" 2>/dev/null
  local log="$MON_ROOT/logs/upgrade-$id.log"; mkdir -p "$MON_ROOT/logs"
  exec > >(tee -a "$log") 2>&1
  agent_paths
  stop_component agent; stop_component telegraf
  c_step "备份当前程序与配置到 $bdir"
  cp -a "$AP_APP" "$bdir/app"
  cp -a "$MON_ROOT/config" "$bdir/config"
  if ! upgrade_agent_do "$pkg" "$bdir" "$target"; then
    c_bad "升级失败：正在回滚到升级前的程序与配置……"
    rm -rf "$AP_APP"; cp -a "$bdir/app" "$AP_APP"
    rm -rf "$MON_ROOT/config"; cp -a "$bdir/config" "$MON_ROOT/config"
    chmod 700 "$MON_ROOT/config"
    systemctl daemon-reload
    start_agent_components || c_bad "回滚后仍未能启动：请查看 monitor.sh logs agent"
    die "升级未完成，已恢复到升级前状态。备份目录：$bdir"
  fi
  list_upgrade_backups | tail -n +6 | while read -r old; do rm -rf "$old"; done
  c_ok "Agent 已升级到 $target"
}

upgrade_agent_do() {
  local pkg="$1" bdir="$2" target="$3"
  agent_paths
  c_step "部署程序文件到 $AP_APP"
  mkdir -p "$AP_APP/agent"
  cp -a "$pkg/payload/agent/." "$AP_APP/agent/"
  chmod +x "$AP_AGENT_EXE" "$MON_ROOT/monitor.sh" 2>/dev/null || true
  if [ "${AGENT_INTO_SERVER:-0}" != "1" ]; then
    rm -rf "$AP_LIB"; cp -a "$pkg/lib" "$AP_LIB"
    cp "$pkg/monitor.sh" "$MON_ROOT/" 2>/dev/null || true
  fi
  if [ "${MON_WITH_CERTS:-0}" = "1" ]; then
    local certsrc="${MON_AGENT_CERTS_DIR:-$pkg/certs}"
    copy_agent_certs "$certsrc"
    c_ok "已更新 Agent 证书"
  fi
  json_put "$(state_file)" "{'version': '$target', 'agentVersion': '$target', 'installState': 'upgrading'}"
  agent_paths
  json_put "$(state_file)" "{'telegrafVersion': '$("$AP_TELEGRAF_BIN" --version 2>/dev/null | grep -oE "[0-9]+\.[0-9]+\.[0-9]+" | head -1)'}"
  render_agent_configs
  write_agent_unit
  systemctl daemon-reload
  start_agent_components || return 1
  protect_config
  json_put "$(state_file)" "{'installState': 'ok'}"
  return 0
}

cmd_set_server() {
  local addr="${MON_NEW_SERVER:-}"
  [ -n "$addr" ] || die "用法：monitor.sh set-server <中心地址>    例如：./monitor.sh set-server 192.168.1.100"
  echo "$addr" | grep -qE '^[A-Za-z0-9.\-]+$' || die "地址不合法：$addr（只填 IP 或域名，不带协议和端口）"
  local grpc; grpc=$(state_get grpcPort)
  json_put "$(state_file)" "{'serverAddress': '$addr'}"
  agent_paths
  yaml_set "$AP_AGENT_CFG/agent.yaml" server_address "${addr}:${grpc}"
  # 新地址不在中心证书 SAN 里时提前告警（不阻止，方便先改后重签）
  warn_cert_mismatch
  stop_component agent
  start_agent_components
  c_ok "中心地址已改为 ${addr}:${grpc}"
}

uninstall_agent() {
  local purge="${MON_PURGE:-0}"
  agent_paths
  confirm "将卸载 Meerkat Monitor Agent：$MON_ROOT
  会移除   systemd 单元（agent）、Telegraf 接管配置、app 目录、管理脚本
  $([ $purge -eq 1 ] && echo '会删除   整个安装目录（配置、证书、积压数据，不可恢复）！' || echo '会保留   config/（配置与证书）  data/（待补传的积压数据）  logs/')
发行版软件包 telegraf 本体不会被卸载。" || die "已取消。"
  stop_component agent
  systemctl disable --now "$(unit_name agent)" >/dev/null 2>&1 || true
  rm -f "/etc/systemd/system/$(unit_name agent).service"
  systemctl daemon-reload
  # Telegraf：还原接管前的配置
  stop_component telegraf
  if [ -f /etc/telegraf/telegraf.conf.pre-meerkat ]; then
    mv /etc/telegraf/telegraf.conf.pre-meerkat /etc/telegraf/telegraf.conf
    systemctl restart telegraf 2>/dev/null || true
    c_note "已还原 Telegraf 原始配置 /etc/telegraf/telegraf.conf.pre-meerkat"
  elif [ $purge -eq 1 ]; then
    systemctl disable --now telegraf >/dev/null 2>&1 || true
    c_note "Telegraf 服务已停止并禁用（软件包保留，可用 apt 卸载）"
  fi
  if [ $purge -eq 1 ]; then
    cd /
    rm -rf "$MON_ROOT"
    c_ok "已删除整个安装目录 $MON_ROOT"
  else
    rm -rf "$AP_APP"
    json_put "$(state_file)" "{'installState': 'uninstalled'}"
    c_ok "已移除程序文件；配置与数据保留在 $MON_ROOT"
  fi
  c_ok "Agent 已卸载"
}
