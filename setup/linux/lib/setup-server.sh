#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Meerkat Monitor（Linux）服务端安装 / 升级 / 回滚 / 备份 / 卸载 / Agent 分发包。
# 依赖 common.sh、stack.sh（必须先加载）。
#
# 目录约定（默认 /opt/meerkat，与 Windows 版同构）：
#   monitor.sh                    管理入口
#   app\{bin,agent,influxdb,console,lib}
#   config\{installed.json,rendered.json,server\,agent\,certs\,secrets\}
#   data\{influxdb,webserver,agent}
#   logs\  backup\  bundle\
# 组件托管：自有 systemd 单元（influxdb/collector/webserver/agent）+ 发行版服务
# （postgresql / nginx=console / telegraf）。
# ---------------------------------------------------------------------------

SERVER_DEFAULT_PORTS="console=8088 grpc=9500 web=8090 influx=8086 admin=18080 pg=5432"

# ---------------------------------------------------------------- 依赖
# ensure_pg_apt —— 内置模式缺 PostgreSQL 时通过 apt 安装发行版包
ensure_pg_apt() {
  if command -v psql >/dev/null 2>&1 || pg_lsclusters >/dev/null 2>&1; then return 0; fi
  c_step "安装 PostgreSQL（发行版包）" >&2
  apt_install postgresql postgresql-contrib || die "PostgreSQL 安装失败，请手动安装后重试（或用 --pg-mode existing 复用已有实例）。"
  systemctl enable --now postgresql >/dev/null 2>&1 || true
}

pg_bin_dir() {
  # 优先发行版安装的版本目录（pg_wrapper 的 dirname 不是客户端工具目录），其次 PATH
  local d; d=$(ls -d /usr/lib/postgresql/*/bin 2>/dev/null | sort -V | tail -1)
  if [ -n "$d" ] && [ -x "$d/psql" ]; then echo "$d"; return 0; fi
  if command -v psql >/dev/null 2>&1; then dirname "$(readlink -f "$(command -v psql)")"; return 0; fi
  return 1
}

pg_admin_sql() {  # pg_admin_sql <SQL> [库] —— 以 postgres 系统账号执行（peer 认证）
  local sql="$1" db="${2:-postgres}"
  sudo -u postgres psql -X -q -tA -v ON_ERROR_STOP=1 -d "$db" -c "$sql"
}

pg_app_sql() {  # pg_app_sql <SQL> [库] —— 以应用账号执行（密码走 PGPASSWORD）
  local sql="$1" db="${2:-}"
  local host port user pass adb
  host=$(state_get pgHost); port=$(state_get pgPort)
  user=$(json_get "$MON_ROOT/config/secrets/admin.json" pgApp.user)
  pass=$(json_get "$MON_ROOT/config/secrets/admin.json" pgApp.password)
  adb=${db:-$(json_get "$MON_ROOT/config/secrets/admin.json" pgApp.database)}
  [ -n "$adb" ] || adb="$db"
  PGPASSWORD="$pass" PGCLIENTENCODING=UTF8 \
    "$(pg_bin_dir)/psql" -h "$host" -p "$port" -U "$user" -d "$adb" -X -q -tA -v ON_ERROR_STOP=1 -c "$sql"
}

# ---------------------------------------------------------------- 密钥
secret_get() {  # secret_get <文件> <点分路径>
  json_get "$MON_ROOT/config/secrets/$1" "$2"
}
secret_set() {  # secret_set <文件> <python dict 表达式>
  json_put "$MON_ROOT/config/secrets/$1" "$2"
}
ensure_secret() {  # ensure_secret <文件> <点分路径> [长度] → 输出值（缺则生成并写回）
  local f="$1" path="$2" len="${3:-32}"
  local v; v=$(secret_get "$f" "$path")
  if [ -z "$v" ]; then
    v=$(new_token "$len")
    python3 - "$MON_ROOT/config/secrets/$f" "$path" "$v" <<'PY'
import sys, json, os
path, dotted, value = sys.argv[1], sys.argv[2], sys.argv[3]
data = {}
if os.path.exists(path):
    with open(path, encoding="utf-8") as fh:
        try: data = json.load(fh)
        except Exception: data = {}
node = data
parts = dotted.split(".")
for p in parts[:-1]:
    node = node.setdefault(p, {})
node[parts[-1]] = value
with open(path, "w", encoding="utf-8", newline="\n") as fh:
    json.dump(data, fh, ensure_ascii=False, indent=2, sort_keys=True)
    fh.write("\n")
PY
  fi
  echo "$v"
}

# ---------------------------------------------------------------- PostgreSQL
resolve_pg_mode() {  # resolve_pg_mode <auto|bundled|existing>
  local mode="${1:-auto}"
  local port; port=$(state_get pgPort)
  if tcp_connect 127.0.0.1 "$port" 2; then
    echo "existing"; return 0
  fi
  if [ "$mode" = "existing" ]; then
    die "指定了 --pg-mode existing，但连不上 PostgreSQL 127.0.0.1:$port。请确认数据库已启动，或用 --pg-port 指定正确端口。"
  fi
  if [ "$mode" = "bundled" ]; then
    die "Linux 版没有内置 PostgreSQL 二进制：--pg-mode auto 会通过 apt 安装发行版包，或用 --pg-mode existing 复用已有实例。"
  fi
  [ "$mode" = "auto" ] || die "--pg-mode 只能是 auto 或 existing（Linux 版）。"
  ensure_pg_apt >&2
  wait_port "$port" 20 || die "PostgreSQL 安装后未在端口 $port 监听。请查看：journalctl -u postgresql"
  echo "existing"
}

init_pg() {  # init_pg <pgAdminPassword 可空>
  local files="$MON_ROOT/config/secrets/admin.json"
  secret_set admin.json "{
    'pg': {'host': '$(state_get pgHost)', 'port': $(state_get pgPort), 'user': 'postgres'},
    'pgApp': {'user': '$(state_get pgUser)', 'database': '$(state_get pgDatabase)'}
  }"
  # 应用密码：续装沿用
  local appPass; appPass=$(secret_get admin.json pgApp.password)
  [ -n "$appPass" ] || { appPass=$(new_token 32); secret_set admin.json "{'pgApp': {'password': '$appPass'}}"; }

  c_step "准备 PostgreSQL（$(state_get pgMode)，127.0.0.1:$(state_get pgPort)）"
  # 管理员访问：发行版 PostgreSQL 用 postgres 系统账号 peer 认证；外部实例要求口令时用 -pg-admin-password
  if [ -n "${PG_ADMIN_PASSWORD:-}" ]; then
    local host port
    host=$(state_get pgHost); port=$(state_get pgPort)
    PGPASSWORD="$PG_ADMIN_PASSWORD" "$(pg_bin_dir)/psql" -h "$host" -p "$port" -U postgres -d postgres -X -q -tA -c "SELECT 1;" >/dev/null ||
      die "无法用 --pg-admin-password 连接 PostgreSQL $host:$port。请确认账号口令。"
  fi
  local user db
  user=$(state_get pgUser); db=$(state_get pgDatabase)
  local roleExists dbExists
  roleExists=$(pg_admin_sql "SELECT 1 FROM pg_roles WHERE rolname='$user';" | head -1)
  if [ "$roleExists" != "1" ]; then
    pg_admin_sql "CREATE ROLE $user LOGIN PASSWORD '$appPass';" || die "创建数据库角色 $user 失败。"
  else
    pg_admin_sql "ALTER ROLE $user WITH LOGIN PASSWORD '$appPass';"
  fi
  dbExists=$(pg_admin_sql "SELECT 1 FROM pg_database WHERE datname='$db';" | head -1)
  if [ "$dbExists" != "1" ]; then
    pg_admin_sql "CREATE DATABASE $db OWNER $user TEMPLATE template0 ENCODING 'UTF8' LC_COLLATE 'C' LC_CTYPE 'C';" ||
      die "创建数据库 $db 失败。"
    c_ok "已创建数据库 $db（属主 $user）"
  else
    local owner; owner=$(pg_admin_sql "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname='$db';")
    [ "$owner" = "$user" ] || die "数据库 $db 已存在，但属主是「$owner」而不是「$user」。为避免影响现有业务，请换一个 --pg-database 名称。"
    c_note "数据库 $db 已存在，沿用"
  fi
  pg_app_sql "SELECT current_user;" >/dev/null ||
    die "应用账号 $user 无法登录数据库 $db。"
  c_ok "应用账号 $user / 数据库 $db 就绪（PostgreSQL 127.0.0.1:$(state_get pgPort)，模式：$(state_get pgMode)）"
  chmod 700 "$MON_ROOT/config/secrets"
  chmod 600 "$MON_ROOT/config/secrets/admin.json" 2>/dev/null || true
}

# sync_webserver_env —— 把 env-webserver.json 里的全部密钥 + 两个 MONITOR_* 值
# 写成 systemd 的 KEY=VALUE 环境文件（env-webserver）。调用时机：init_influx 结束、
# 升级注入初始密码后——保证文件与 JSON 始终一致。
sync_webserver_env() {
  local pgPass="${1:-}" influxToken="${2:-}"
  local out="$MON_ROOT/config/secrets/env-webserver"
  {
    # env-webserver.json 里的全部密钥（JWT / SECRET_KEY / 初始密码注入项）
    python3 -c 'import sys, json
d = json.load(open(sys.argv[1], encoding="utf-8"))
for k in sorted(d):
    if d[k]:
        print(f"{k}={d[k]}")' "$MON_ROOT/config/secrets/env-webserver.json"
    echo "MONITOR_POSTGRES_PASSWORD=$pgPass"
    echo "MONITOR_INFLUX_TOKEN=$influxToken"
  } > "$out"
  chmod 600 "$out"
}

install_failed() {
  c_bad "${1:-安装失败}"
  c_warn "修复上面的问题后重新执行 install.sh 即可接着完成（已生成的数据、证书、密钥都会沿用）。"
  exit 1
}

# ---------------------------------------------------------------- InfluxDB
init_influx() {
  local port; port=$(state_get influxPort)
  local unit; unit=$(unit_name influxdb)
  mkdir -p "$MON_ROOT/data/influxdb"
  # 单元已在 write_units 阶段写好；这里确保在跑
  systemctl daemon-reload
  systemctl enable --now "$unit" >/dev/null 2>&1 || systemctl restart "$unit"
  local deadline=$((SECONDS + 120))
  while [ $SECONDS -lt $deadline ]; do
    [ "$(probe_code "http://127.0.0.1:$port/health")" = "200" ] && break
    sleep 1
  done
  [ "$(probe_code "http://127.0.0.1:$port/health")" = "200" ] || die "InfluxDB 未就绪：journalctl -u $unit -n 50"

  local org bucket user pass
  org=$(state_get influxOrg); bucket=$(state_get influxBucket)
  secret_set admin.json "{'influx': {'org': '$org', 'bucket': '$bucket'}}"
  user=$(secret_get admin.json influx.username); [ -n "$user" ] || { user="meerkat"; secret_set admin.json "{'influx': {'username': '$user'}}"; }
  pass=$(ensure_secret admin.json influx.password 24)

  local base="http://127.0.0.1:$port"
  local setup_body allowed
  allowed=$(probe_body "$base/api/v2/setup")
  local opToken; opToken=$(secret_get admin.json influx.operatorToken)
  if printf '%s' "$allowed" | grep -q '"allowed"[[:space:]]*:[[:space:]]*true'; then
    c_step "初始化 InfluxDB（org=$org  bucket=$bucket）"
    local ret days
    days=$(state_get influxRetentionDays)
    ret=0; [ "$days" -gt 0 ] && ret=$((days * 86400))
    local resp; resp=$(http_probe "$base/api/v2/setup" POST \
      "{\"username\":\"$user\",\"password\":\"$pass\",\"org\":\"$org\",\"bucket\":\"$bucket\",\"retentionPeriodSeconds\":$ret}")
    [ "${resp%%$'\t'*}" = "201" ] || die "InfluxDB 初始化失败：$(printf '%s' "$resp" | cut -f2- | head -c 200)"
    printf '%s' "$resp" | cut -f2- | python3 -c '
import sys, json
d = json.load(sys.stdin)
print(d["org"]["id"]); print(d["bucket"]["id"]); print(d["auth"]["token"])' > /tmp/mon-influx-setup.$$
    secret_set admin.json "{
      'influx': {'orgId': '$(sed -n 1p /tmp/mon-influx-setup.$$)', 'bucketId': '$(sed -n 2p /tmp/mon-influx-setup.$$)', 'operatorToken': '$(sed -n 3p /tmp/mon-influx-setup.$$)'}
    }"
    rm -f /tmp/mon-influx-setup.$$
    c_ok "InfluxDB 已初始化"
  elif [ -z "$opToken" ]; then
    die "InfluxDB 数据目录里已有初始化过的数据，但本安装没有对应的管理员 Token（config/secrets 丢失，或 data/influxdb 被别处复制来）。请恢复原 config 目录，或清空 data/influxdb 后重装。"
  fi
  opToken=$(secret_get admin.json influx.operatorToken)

  # ---- 业务 Token：沿用旧 Token（验证可写）否则停用旧的同名 Token 后新建
  local appPass; appPass=$(secret_get admin.json pgApp.password)
  local token; token=$(secret_get env-collector.json MONITOR_INFLUX_TOKEN)
  local ok=0
  if [ -n "$token" ]; then
    local w; w=$(probe_code "$base/api/v2/write?org=$org&bucket=$bucket" POST \
      'setup_probe,agent_id="setup-probe" value=1i' "text/plain; charset=utf-8" "Authorization: Token $token")
    if [ "$w" = "204" ]; then
      ok=1
    else
      c_warn "之前保存的 InfluxDB 业务 Token 已失效，重新创建一枚"
    fi
  fi
  if [ $ok -eq 0 ]; then
    local auths ids
    auths=$(probe_body "$base/api/v2/authorizations?org=$org" GET "" "" "Authorization: Token $opToken")
    ids=$(printf '%s' "$auths" | python3 -c '
import sys, json
try:
    d = json.load(sys.stdin)
except Exception:
    sys.exit(0)
for a in d.get("authorizations", []):
    if a.get("description") == "meerkat-monitor" and a.get("status") == "active":
        print(a["id"])')
    local id
    while IFS= read -r id; do
      [ -n "$id" ] || continue
      http_probe "$base/api/v2/authorizations/$id" PATCH '{"status":"inactive"}' "" "Authorization: Token $opToken" >/dev/null
    done <<< "$ids"
    local orgId bucketId
    orgId=$(secret_get admin.json influx.orgId)
    bucketId=$(secret_get admin.json influx.bucketId)
    [ -n "$orgId" ] || orgId=$(printf '%s' "$auths" | python3 -c "import sys,json; print('')" )
    if [ -z "$orgId" ] || [ -z "$bucketId" ]; then
      orgId=$(probe_body "$base/api/v2/orgs" GET "" "" "Authorization: Token $opToken" | python3 -c '
import sys, json
for o in json.load(sys.stdin).get("orgs", []):
    if o["name"] == sys.argv[1]:
        print(o["id"]); break' "$org")
      bucketId=$(probe_body "$base/api/v2/buckets?org=$org" GET "" "" "Authorization: Token $opToken" | python3 -c '
import sys, json
for b in json.load(sys.stdin).get("buckets", []):
    if b["name"] == sys.argv[1]:
        print(b["id"]); break' "$bucket")
    fi
    [ -n "$orgId" ] && [ -n "$bucketId" ] || die "InfluxDB 里找不到 org「$org」或 bucket「$bucket」。"
    local body; body=$(printf '{"orgID":"%s","description":"meerkat-monitor","permissions":[{"action":"read","resource":{"orgID":"%s","type":"buckets","id":"%s","name":"%s","org":"%s"}},{"action":"write","resource":{"orgID":"%s","type":"buckets","id":"%s","name":"%s","org":"%s"}}]}' \
      "$orgId" "$orgId" "$bucketId" "$bucket" "$org" "$orgId" "$bucketId" "$bucket" "$org")
    resp=$(http_probe "$base/api/v2/authorizations" POST "$body" "" "Authorization: Token $opToken")
    [ "${resp%%$'\t'*}" = "201" ] || die "创建 InfluxDB 业务 Token 失败：$(printf '%s' "$resp" | cut -f2- | head -c 200)"
    token=$(printf '%s' "$resp" | cut -f2- | python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])')
  fi
  # 写入两份环境变量文件（systemd EnvironmentFile）
  cat > "$MON_ROOT/config/secrets/env-collector" <<EOF
MONITOR_POSTGRES_PASSWORD=$appPass
MONITOR_INFLUX_TOKEN=$token
MONITOR_COLLECTOR_ADMIN_TOKEN=$(secret_get env-collector.json MONITOR_COLLECTOR_ADMIN_TOKEN)
EOF
  sync_webserver_env "$appPass" "$token"
  c_ok "InfluxDB 就绪（org=$org bucket=$bucket，业务 Token 已验证）"
}

# ---------------------------------------------------------------- mTLS 证书
init_certs() {
  local certdir="$MON_ROOT/config/certs"
  local need=0
  local f
  for f in ca.pem ca-key.pem server.pem server-key.pem client.pem client-key.pem; do
    [ -f "$certdir/$f" ] || need=1
  done
  if [ $need -eq 0 ]; then
    c_ok "mTLS 证书已存在，沿用（剩余 $(cert_days_left "$certdir/server.pem") 天）"
    return 0
  fi
  local addrs; addrs=$(state_get serverAddresses)
  c_step "签发 mTLS 证书（SAN：DNS=$(san_dns "$addrs")  IP=$(san_ip "$addrs")）"
  mkdir -p "$certdir"
  "$MON_ROOT/app/bin/certgen" -out "$certdir" -dns "$(san_dns "$addrs")" -ip "$(san_ip "$addrs")" >/dev/null ||
    die "证书签发失败：请查看 certgen 输出。"
  chmod 700 "$certdir"; chmod 600 "$certdir"/*-key.pem
  c_ok "证书已签发（叶子证书有效期 1 年；到期前用 monitor.sh reissue-certs 重新签发）"
}

san_dns() {
  printf '%s' "$1" | python3 -c '
import sys, json, socket
out = ["localhost"]
for a in json.load(sys.stdin):
    try:
        socket.inet_aton(a)
    except OSError:
        if a.lower() not in out: out.append(a.lower())
print(",".join(out))'
}

san_ip() {
  printf '%s' "$1" | python3 -c '
import sys, json, socket
out = ["127.0.0.1"]
for a in json.load(sys.stdin):
    try:
        socket.inet_aton(a)
        if a not in out: out.append(a)
    except OSError:
        pass
print(",".join(out))'
}

# ---------------------------------------------------------------- 配置渲染
render_server_configs() {
  local lib="$MON_PKG_DIR/app/lib"
  [ -d "$lib" ] || lib="$MON_PKG_DIR/lib"
  local model=()
  model+=("GeneratedAt=$(date '+%Y-%m-%d %H:%M:%S')")
  model+=("GrpcPort=$(state_get grpcPort)" "AdminApiPort=$(state_get adminApiPort)" "WebPort=$(state_get webPort)")
  model+=("InfluxPort=$(state_get influxPort)" "ConsolePort=$(state_get consolePort)")
  model+=("PgHost=$(state_get pgHost)" "PgPort=$(state_get pgPort)" "PgUser=$(state_get pgUser)")
  model+=("PgDatabase=$(state_get pgDatabase)" "PgSslMode=disable" "TimeZone=$(state_get timeZone)")
  model+=("InfluxOrg=$(state_get influxOrg)" "InfluxBucket=$(state_get influxBucket)")
  model+=("CertsDir=$MON_ROOT/config/certs" "DataDir=$MON_ROOT/data")
  model+=("NgxMimeTypes=/etc/nginx/mime.types" "ConsoleRoot=$MON_ROOT/app/console" "UploadLimitMb=64")
  model+=("GuacEnabled=false" "GuacAddress=" "RedisEnabled=false" "RedisAddr=" "RedisPassword=")
  mkdir -p "$MON_ROOT/config/server" "$MON_ROOT/data/webserver" "$MON_ROOT/data/influxdb"
  local name
  for name in collector.yaml webserver.yaml; do
    render_template "$lib/templates/server/$name.tmpl" /tmp/mon-render.$$ "${model[@]}"
    write_rendered_config "$MON_ROOT/config/server/$name" "$(cat /tmp/mon-render.$$)" "$name"
  done
  # nginx 站点（发行版 nginx）：渲染后写入 conf.d，nginx -t 校验后 reload
  render_template "$lib/templates/nginx-linux.conf.tmpl" /tmp/mon-render.$$ "${model[@]}"
  write_rendered_config "/etc/nginx/conf.d/${MON_PREFIX}meerkat-monitor.conf" "$(cat /tmp/mon-render.$$)" "nginx-linux.conf"
  rm -f /tmp/mon-render.$$
  if service_exists nginx; then
    nginx -t >/dev/null 2>&1 ||
      die "nginx 配置校验失败（nginx -t）。请检查 /etc/nginx/conf.d/${MON_PREFIX}meerkat-monitor.conf 与遗留的 *.new 文件。"
    systemctl reload nginx 2>/dev/null || systemctl restart nginx
    c_ok "nginx 站点已生效（端口 $(state_get consolePort)）"
  else
    c_warn "本机没有安装 nginx：控制台站点配置已生成但未生效。apt 安装 nginx 后执行 monitor.sh restart console。"
  fi
  c_ok "配置已渲染（collector.yaml / webserver.yaml / nginx 站点）"
}

# ---------------------------------------------------------------- systemd 单元

write_units() {
  mkdir -p "$MON_ROOT/data/influxdb"
  write_unit "${MON_PREFIX}meerkat-influxdb" "Meerkat Monitor InfluxDB" \
    "$MON_ROOT/data/influxdb" - \
    "$MON_ROOT/app/influxdb/influxd run --bolt-path $MON_ROOT/data/influxdb/influxd.bolt --engine-path $MON_ROOT/data/influxdb/engine --sqlite-path $MON_ROOT/data/influxdb/influxd.sqlite --http-bind-address 127.0.0.1:$(state_get influxPort) --reporting-disabled"
  write_unit "${MON_PREFIX}meerkat-collector" "Meerkat Monitor Collector（Agent 接入，mTLS gRPC）" \
    "$MON_ROOT" "$MON_ROOT/config/secrets/env-collector" \
    "$MON_ROOT/app/bin/collector -config $MON_ROOT/config/server/collector.yaml" "postgresql.service"
  write_unit "${MON_PREFIX}meerkat-webserver" "Meerkat Monitor Web API" \
    "$MON_ROOT/data/webserver" "$MON_ROOT/config/secrets/env-webserver" \
    "$MON_ROOT/app/bin/webserver -config $MON_ROOT/config/server/webserver.yaml" "postgresql.service"
  cat > /etc/logrotate.d/meerkat-monitor <<UNIT
/var/log/meerkat/*.log {
    daily
    rotate 14
    maxsize 100M
    compress
    copytruncate
    missingok
    notifempty
}
UNIT
  systemctl daemon-reload
  c_ok "systemd 单元已就绪（${MON_PREFIX}meerkat-influxdb / -collector / -webserver）"
}

ensure_firewall() {
  [ "$(state_get firewall)" = "1" ] || { c_note "安装时选择了 --no-firewall，未改动防火墙"; return 0; }
  if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
    ufw allow "$(state_get consolePort)"/tcp >/dev/null 2>&1 && c_ok "ufw 已放行 TCP $(state_get consolePort)"
    ufw allow "$(state_get grpcPort)"/tcp >/dev/null 2>&1 && c_ok "ufw 已放行 TCP $(state_get grpcPort)"
  else
    c_note "ufw 未启用，未改动防火墙（如云服务器请自行放行 TCP $(state_get consolePort) 与 TCP $(state_get grpcPort)）"
  fi
}

# ---------------------------------------------------------------- Agent 分发包
manifest_files() {  # manifest_files <根目录> <相对根...> → JSON 文件清单（stdout）
  python3 - "$@" <<'PY'
import sys, os, hashlib
base = sys.argv[1]
out = []
for root in sys.argv[2:]:
    p = os.path.join(base, root)
    if os.path.isfile(p):
        files = [p]
    elif os.path.isdir(p):
        files = []
        for dirpath, _, names in os.walk(p):
            for n in sorted(names):
                files.append(os.path.join(dirpath, n))
    else:
        continue
    for f in sorted(files):
        rel = os.path.relpath(f, base).replace(os.sep, "/")
        h = hashlib.sha256(open(f, "rb").read()).hexdigest()
        out.append('{"path": "%s", "size": %d, "sha256": "%s"}' % (rel, os.path.getsize(f), h))
print("[" + ", ".join(out) + "]")
PY
}

server_cert_not_after() {
  openssl x509 -in "$MON_ROOT/config/certs/server.pem" -noout -enddate 2>/dev/null | cut -d= -f2 |
    python3 -c '
import sys, datetime
raw = sys.stdin.read().strip()
print(dt.strftime("%Y-%m-%d") if (raw and (dt := datetime.datetime.strptime(raw, "%b %d %H:%M:%S %Y %Z"))) else "")'
}

new_agent_bundle() {  # new_agent_bundle <linux|windows> → 产物路径（stdout）
  local os="$1" ver; ver=$(state_get version)
  local bdir="$MON_ROOT/bundle"; mkdir -p "$bdir"
  local staging; staging=$(mktemp -d "$bdir/staging-XXXXXX")
  local out
  if [ "$os" = "linux" ]; then
    local name="monitor-agent-$ver-linux-x64"
    local dir="$staging/$name"
    mkdir -p "$dir/lib/templates" "$dir/payload/agent" "$dir/certs"
    cp "$MON_ROOT/monitor.sh" "$dir/"
    cp "$MON_ROOT/app/lib/agent/install.sh" "$dir/install.sh"
    local f
    for f in common.sh stack.sh setup-agent.sh doctor.sh; do cp "$MON_ROOT/app/lib/$f" "$dir/lib/$f"; done
    local libt="$MON_ROOT/app/lib/templates"
    mkdir -p "$dir/lib/templates"
    mkdir -p "$dir/lib/templates/agent"
    cp "$libt/agent/agent.yaml.tmpl" "$dir/lib/templates/agent/agent.yaml.tmpl"
    cp "$libt/telegraf-linux.conf.tmpl" "$dir/lib/templates/telegraf-linux.conf.tmpl"
    [ -d "$MON_ROOT/app/lib/docs" ] && cp -r "$MON_ROOT/app/lib/docs/." "$dir/docs/"
    cp "$MON_ROOT/app/agent/monitor-agent" "$dir/payload/agent/"
    for f in ca.pem client.pem client-key.pem; do cp "$MON_ROOT/config/certs/$f" "$dir/certs/"; done
    local addrs ext; addrs=$(state_get serverAddresses)
    ext=$(printf '%s' "$addrs" | python3 -c '
import sys, json
a = [x for x in json.load(sys.stdin) if x not in ("localhost", "127.0.0.1")]
print(a[0] if a else json.loads(sys.argv[1])[0])' "$addrs")
    python3 - "$dir/bundle.json" <<UNIT
import json
json.dump({
    "serverAddress": "$ext", "grpcPort": $(state_get grpcPort), "serverVersion": "$ver",
    "serverAddresses": $addrs, "serverCertNotAfter": "$(server_cert_not_after)",
    "issuedAt": "$(date -Is)"
}, open("$dir/bundle.json", "w", encoding="utf-8"), ensure_ascii=False, indent=2)
UNIT
    chmod +x "$dir/payload/agent/monitor-agent" "$dir/install.sh" "$dir/monitor.sh"
    manifest_files "$dir" payload lib certs docs > /tmp/mon-manifest.$$
    python3 - "$dir/release.json" "$ver" /tmp/mon-manifest.$$ <<UNIT
import sys, json, datetime
files = json.load(open(sys.argv[3], encoding="utf-8"))
json.dump({"role": "agent", "version": sys.argv[2], "builtAt": datetime.datetime.now().isoformat(), "files": files},
          open(sys.argv[1], "w", encoding="utf-8"), ensure_ascii=False, indent=2)
UNIT
    rm -f /tmp/mon-manifest.$$
    (cd "$staging" && tar czf "$bdir/$name.tar.gz" "$name")
    rm -rf "$staging"
    out="$bdir/$name.tar.gz"
    c_ok "Agent 分发包（Linux）：$out（$(( $(stat -c%s "$out") / 1048576 )) MB）"
  else
    # Windows 分发包：基于打包时内嵌的原始 Windows Agent zip，注入证书与 bundle.json
    local src
    local addrs; addrs=$(state_get serverAddresses)
    src=$(ls "$MON_PKG_DIR"/payload/agent-windows/monitor-agent-*-win-x64.zip 2>/dev/null | head -1)
    [ -n "$src" ] || src=$(ls "$MON_ROOT"/app/agent-windows/monitor-agent-*-win-x64.zip 2>/dev/null | head -1)
    [ -n "$src" ] || die "本服务端包没有内嵌 Windows Agent 包：请把发布产物里的 monitor-agent-*-win-x64.zip 放到包目录 payload/agent-windows/ 下重新执行，或用原始 zip 配合 --certs-dir 安装 Windows Agent。"
    local name; name=$(basename "$src")
    python3 - "$src" "$bdir/$name" "$MON_ROOT/config/certs" "$(state_get grpcPort)" "$addrs" "$ver" <<UNIT
import sys, zipfile, os, json, datetime, subprocess
src, dst, certdir, grpc, addrs, ver = sys.argv[1:7]
addrs = json.loads(addrs)
ext = [a for a in addrs if a not in ("localhost", "127.0.0.1")] or addrs
zin = zipfile.ZipFile(src)
prefix = zin.namelist()[0].split("/")[0]
end = subprocess.run(["openssl", "x509", "-in", os.path.join(certdir, "server.pem"), "-noout", "-enddate"],
                     capture_output=True, text=True).stdout.strip().split("=", 1)[-1]
nota = datetime.datetime.strptime(end, "%b %d %H:%M:%S %Y %Z").strftime("%Y-%m-%d") if end else ""
with zipfile.ZipFile(dst, "w", zipfile.ZIP_DEFLATED) as zout:
    for item in zin.infolist():
        rel = item.filename[len(prefix) + 1:]
        if not rel or rel.endswith("/"):
            continue
        zout.writestr(rel, zin.read(item.filename))
    for f in ("ca.pem", "client.pem", "client-key.pem"):
        zout.writestr("certs/" + f, open(os.path.join(certdir, f), "rb").read())
    bundle = {"serverAddress": ext[0], "grpcPort": int(grpc), "serverVersion": ver,
              "serverAddresses": addrs, "serverCertNotAfter": nota,
              "issuedAt": datetime.datetime.now().isoformat()}
    zout.writestr("bundle.json", json.dumps(bundle, ensure_ascii=False, indent=2))
print(dst)
UNIT
    out="$bdir/$name"
    c_ok "Agent 分发包（Windows）：$out"
  fi
  echo "$out"
}

# ---------------------------------------------------------------- 备份 / 恢复
find_pg_dump() {
  if command -v pg_dump >/dev/null 2>&1; then echo "pg_dump"; return 0; fi
  local d; d=$(ls -d /usr/lib/postgresql/*/bin 2>/dev/null | sort -V | tail -1)
  [ -n "$d" ] && [ -x "$d/pg_dump" ] && { echo "$d/pg_dump"; return 0; }
  return 1
}

backup_server_db() {  # backup_server_db <输出文件>
  local dump_bin; dump_bin=$(find_pg_dump) || die "找不到 pg_dump。请安装 postgresql-client 后重试。"
  local host port user pass db
  host=$(state_get pgHost); port=$(state_get pgPort)
  user=$(secret_get admin.json pgApp.user); pass=$(secret_get admin.json pgApp.password); db=$(secret_get admin.json pgApp.database)
  mkdir -p "$(dirname "$1")"
  PGPASSWORD="$pass" "$dump_bin" -h "$host" -p "$port" -U "$user" -d "$db" -Fc -f "$1" ||
    die "数据库导出失败。"
  c_ok "数据库已导出：$1（$(( $(stat -c%s "$1") / 1024 )) KB）"
}

backup_server() {  # backup_server [输出目录]
  local outdir="${1:-$MON_ROOT/backup}"
  local id="manual-$(date +%Y%m%d-%H%M%S)"
  local target="$outdir/$id"; mkdir -p "$target"; chmod 700 "$target" 2>/dev/null
  cp -r "$MON_ROOT/config" "$target/config"
  backup_server_db "$target/database.dump"
  new_agent_bundle linux >/dev/null
  ls "$MON_ROOT/app/agent-windows/"monitor-agent-*-win-x64.zip >/dev/null 2>&1 && new_agent_bundle windows >/dev/null || true
  c_ok "备份完成：$target"
  echo "  包含：config/（配置、证书、密钥——请妥善保管）与 database.dump（元数据、账号、告警规则）"
  echo "  不含：InfluxDB 时序数据（体量大，需要时停服后直接复制 data/influxdb 目录）"
}

restore_server_db() {  # restore_server_db <dump 文件>
  local dump="$1"; [ -f "$dump" ] || die "找不到数据库导出文件：$dump"
  local dump_bin; dump_bin=$(find_pg_dump) || die "找不到 pg_restore。"
  local restore="${dump_bin%pg_dump}pg_restore"
  local host port user pass db
  host=$(state_get pgHost); port=$(state_get pgPort)
  user=$(secret_get admin.json pgApp.user); pass=$(secret_get admin.json pgApp.password); db=$(secret_get admin.json pgApp.database)
  PGPASSWORD="$pass" "$restore" -h "$host" -p "$port" -U "$user" -d "$db" --clean --if-exists --no-owner "$dump" ||
    die "数据库恢复失败。"
  c_ok "数据库已恢复：$dump"
}

# ---------------------------------------------------------------- 升级 / 回滚
list_upgrade_backups() { ls -1d "$MON_ROOT/backup"/pre-upgrade-* 2>/dev/null | sort -r; }

publish_payload() {  # publish_payload <包目录>
  local pkg="$1"
  c_step "部署程序文件到 $MON_ROOT/app"
  rm -rf "$MON_ROOT/app.new"
  cp -a "$pkg/payload" "$MON_ROOT/app.new"
  rm -rf "$MON_ROOT/app.new/lib"
  cp -a "$pkg/lib" "$MON_ROOT/app.new/lib"
  rm -rf "$MON_ROOT/app"
  mv "$MON_ROOT/app.new" "$MON_ROOT/app"
  chmod +x "$MON_ROOT/app/bin/"* "$MON_ROOT/app/agent/"* "$MON_ROOT/app/influxdb/influxd" "$MON_ROOT/app/lib/agent/install.sh" 2>/dev/null || true
  # 管理入口复制到安装根（Windows 版 Publish-PackageFiles 的对应动作）
  cp -f "$pkg/monitor.sh" "$MON_ROOT/monitor.sh" 2>/dev/null || true
  chmod +x "$MON_ROOT/monitor.sh" 2>/dev/null || true
  c_ok "程序文件已就位"
}

upgrade_server() {  # upgrade_server <包目录>
  local pkg="$1"
  local target; target=$(json_get "$pkg/release.json" version)
  [ -n "$target" ] || die "包目录里没有 release.json：请在解压后的发布包目录运行。"
  local cur; cur=$(state_get version)
  local reltxt=""; case "$(version_cmp "$target" "$cur")" in -1) reltxt="（降级）" ;; 0) reltxt="（同版本，仅修复程序文件）" ;; esac
  echo ""
  echo "服务端升级：$cur  ->  $target $reltxt"
  confirm "升级会：导出数据库 -> 停服务 -> 备份当前程序与配置 -> 替换程序文件 -> 重启并健康检查。
中断约 1~3 分钟（Agent 端缓存本地指标，恢复后自动补传）。失败自动回滚。" || die "已取消。"
  local id="pre-upgrade-$(date +%Y%m%d-%H%M%S)"
  local bdir="$MON_ROOT/backup/$id"; mkdir -p "$bdir"; chmod 700 "$MON_ROOT/backup" 2>/dev/null
  local log="$MON_ROOT/logs/upgrade-$id.log"; mkdir -p "$MON_ROOT/logs"
  exec > >(tee -a "$log") 2>&1
  if ! upgrade_server_do "$pkg" "$bdir" "$target"; then
    c_bad "升级失败：正在回滚到升级前的程序与配置……"
    rollback_apply "$bdir" || true
    die "升级未完成，已恢复到升级前状态。备份目录：$bdir"
  fi
  list_upgrade_backups | tail -n +6 | while read -r old; do rm -rf "$old"; done
}

upgrade_server_do() {  # 返回非 0 = 失败（调用方回滚）
  local pkg="$1" bdir="$2" target="$3"
  # 1. 导出数据库
  if [ "${MON_SKIP_DB_BACKUP:-0}" = "1" ]; then c_warn "已跳过数据库导出（--skip-db-backup）"; else backup_server_db "$bdir/database.dump" || return 1; fi
  # 2. 停我们的服务（PostgreSQL / nginx 是发行版服务，程序不在 app 里，不停）
  stop_stack
  # 3. 备份
  c_step "备份当前程序与配置到 $bdir"
  cp -a "$MON_ROOT/app" "$bdir/app"
  cp -a "$MON_ROOT/config" "$bdir/config"
  cp "$MON_ROOT/monitor.sh" "$bdir/" 2>/dev/null || true
  # 4. 替换程序文件
  publish_payload "$pkg"
  # 第三方保护：InfluxDB 是包内自带二进制，默认保留旧版本
  if [ "${MON_UPGRADE_THIRD_PARTY:-0}" != "1" ] && [ -x "$bdir/app/influxdb/influxd" ] && [ -x "$MON_ROOT/app/influxdb/influxd" ]; then
    if [ "$(sha256_file "$bdir/app/influxdb/influxd")" != "$(sha256_file "$MON_ROOT/app/influxdb/influxd")" ]; then
      cp -f "$bdir/app/influxdb/influxd" "$MON_ROOT/app/influxdb/influxd"
      c_warn "新包里的 InfluxDB 与当前版本不同，已保留当前版本；如需一并升级请加 --upgrade-third-party"
    fi
  fi
  # 5. 密码重置（--admin-password 时注入一次）
  local webenv="$MON_ROOT/config/secrets/env-webserver"
  if [ -n "${MON_ADMIN_PASSWORD:-}" ]; then
    sed -i '/^WEBSERVER_ADMIN_PASSWORD=/d' "$webenv" 2>/dev/null
    echo "WEBSERVER_ADMIN_PASSWORD=${MON_ADMIN_PASSWORD}" >> "$webenv"
  fi
  # 6. 配置 / 单元 / 状态
  json_put "$(state_file)" "{'version': '$target', 'agentVersion': '$target', 'installState': 'upgrading'}"
  write_units
  render_server_configs
  if [ "$(state_get localAgent)" = "1" ] && declare -F write_agent_unit >/dev/null; then
    write_agent_unit
    render_agent_configs
  fi
  save_state_field updatedAt "$(date -Is)"
  # 7. 启动并校验
  if ! start_stack influxdb collector webserver console; then return 1; fi
  if [ -n "${MON_ADMIN_PASSWORD:-}" ]; then
    sed -i '/^WEBSERVER_ADMIN_PASSWORD=/d' "$webenv"
    systemctl daemon-reload
    c_ok "管理员 admin 的密码已重置为 --admin-password 指定的值"
  fi
  if [ "$(state_get localAgent)" = "1" ]; then
    systemctl restart "$(unit_name agent)" 2>/dev/null || true
  fi
  json_put "$(state_file)" "{'installState': 'ok'}"
  save_state_field updatedAt "$(date -Is)"
  return 0
}

rollback_apply() {  # rollback_apply <备份目录>
  local bdir="$1"
  stop_stack
  rm -rf "$MON_ROOT/app"; cp -a "$bdir/app" "$MON_ROOT/app"
  rm -rf "$MON_ROOT/config"; cp -a "$bdir/config" "$MON_ROOT/config"
  chmod 700 "$MON_ROOT/config"
  cp "$bdir/monitor.sh" "$MON_ROOT/" 2>/dev/null || true
  systemctl daemon-reload
  start_stack influxdb collector webserver console
}

cmd_rollback() {
  local backups; backups=$(list_upgrade_backups)
  [ -n "$backups" ] || die "没有可用的升级备份（$MON_ROOT/backup）。"
  local to="${ROLLBACK_TO:-}"
  if [ -z "$to" ]; then
    echo ""
    echo "可用的升级备份（新 -> 旧）。不带 --to 时回滚到最近一次升级之前："
    local b
    while IFS= read -r b; do
      printf '  %s   升级前 %s  ->  升级后 %s\n' "$(basename "$b")" \
        "$(json_get "$b/backup.json" fromVersion)" "$(json_get "$b/backup.json" toVersion)"
    done <<< "$backups"
    echo ""
    to=$(echo "$backups" | head -1)
  else
    to=$(echo "$backups" | grep -F "$to" | head -1)
    [ -n "$to" ] || die "找不到备份「$ROLLBACK_TO」。"
  fi
  local cur; cur=$(state_get version)
  confirm "将把程序与配置恢复到升级前：$(json_get "$to/backup.json" fromVersion)（当前 $cur）
  备份目录   $to
  恢复数据库 $([ "${MON_RESTORE_DB:-0}" = "1" ] && echo '是——当前数据库里的数据会被备份时刻的数据覆盖！' || echo '否（保留当前数据）')
执行过程会停止服务 1~2 分钟。" || die "已取消。"
  rollback_apply "$to"
  if [ "${MON_RESTORE_DB:-0}" = "1" ]; then restore_server_db "$to/database.dump"; fi
  start_stack influxdb collector webserver console
  c_ok "已回滚到 $(state_get version)"
}

# ---------------------------------------------------------------- 卸载
uninstall_server() {
  local purge="${MON_PURGE:-0}"
  local keep_note="会保留   config/（配置、证书、密钥）  data/（全部数据）  logs/  backup/"
  [ $purge -eq 1 ] && keep_note="会删除   整个安装目录（数据库、时序数据、证书密钥，不可恢复）！"
  confirm "将卸载 Meerkat Monitor 服务端：$MON_ROOT
  会移除   systemd 单元（influxdb/collector/webserver$([ "$(state_get localAgent)" = "1" ] && echo /agent)）、nginx 站点配置、防火墙规则、app 目录、管理脚本
  $keep_note
发行版软件包（postgresql / nginx / telegraf）不会被卸载。" || die "已取消。"
  if [ $purge -eq 1 ] && [ "${MON_YES:-0}" != "1" ]; then
    printf '再次确认：输入 yes 删除全部数据与密钥: '
    local a; read -r a
    case "$a" in yes) ;; *) die "已取消。" ;; esac
  fi
  # 1. 停我们的单元（agent 先于其余；postgresql/nginx 是发行版服务，不卸不停；
  #    console=发行版 nginx，只卸站点不停服务——机器上可能跑着别的站点）
  stop_stack $(installed_components | grep -v -e postgresql -e console | paste -sd' ')
  systemctl stop "$(unit_name agent)" 2>/dev/null || true
  systemctl disable --now "$(unit_name agent)" 2>/dev/null || true
  systemctl disable --now "$(unit_name telegraf)" 2>/dev/null || true
  local u
  for u in agent influxdb collector webserver; do
    local unit; unit=$(unit_name "$u")
    systemctl disable --now "$unit" >/dev/null 2>&1 || true
    rm -f "/etc/systemd/system/$unit.service"
  done
  systemctl daemon-reload
  # 2. nginx 站点
  if [ -f "/etc/nginx/conf.d/${MON_PREFIX}meerkat-monitor.conf" ]; then
    rm -f "/etc/nginx/conf.d/${MON_PREFIX}meerkat-monitor.conf"
    nginx -t >/dev/null 2>&1 && systemctl reload nginx 2>/dev/null || true
  fi
  # 3. telegraf 配置还原（被本安装接管过时）
  if [ -f /etc/telegraf/telegraf.conf.pre-meerkat ]; then
    mv /etc/telegraf/telegraf.conf.pre-meerkat /etc/telegraf/telegraf.conf
    systemctl restart telegraf 2>/dev/null || true
    c_note "已还原 Telegraf 原始配置 /etc/telegraf/telegraf.conf.pre-meerkat"
  fi
  # 4. 防火墙
  if [ "$(state_get firewall)" = "1" ] && command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
    ufw delete allow "$(state_get consolePort)"/tcp >/dev/null 2>&1 || true
    ufw delete allow "$(state_get grpcPort)"/tcp >/dev/null 2>&1 || true
  fi
  # 5. 外部 PostgreSQL：删掉我们创建的业务库与角色（发行版实例本身不动）
  if [ $purge -eq 1 ]; then
    local db user
    db=$(state_get pgDatabase); user=$(state_get pgUser)
    pg_admin_sql "DROP DATABASE IF EXISTS $db;" >/dev/null 2>&1 && c_note "已删除数据库 $db"
    pg_admin_sql "DROP ROLE IF EXISTS $user;" >/dev/null 2>&1 && c_note "已删除角色 $user"
  fi
  # 6. 目录（Linux 上 bash 可安全删除正在运行的脚本）
  if [ $purge -eq 1 ]; then
    cd /
    rm -rf "$MON_ROOT"
    c_ok "已删除整个安装目录 $MON_ROOT"
  else
    rm -rf "$MON_ROOT/app"
    json_put "$(state_file)" "{'installState': 'uninstalled'}"
    c_ok "已移除程序文件；配置与数据保留在 $MON_ROOT（config/、data/、logs/、backup/）"
  fi
  c_ok "服务端已卸载"
}

# ---------------------------------------------------------------- 证书重签
reissue_certs() {
  local certdir="$MON_ROOT/config/certs"
  local addrs; addrs=$(state_get serverAddresses)
  if [ -n "${MON_NEW_ADDRESSES:-}" ]; then
    addrs=$(printf '%s' "$MON_NEW_ADDRESSES" | python3 -c '
import sys, json
print(json.dumps([p.strip() for p in sys.argv[1].replace(",", " ").split() if p.strip()]))' "$MON_NEW_ADDRESSES")
    json_put "$(state_file)" "{'serverAddresses': $addrs}"
  fi
  confirm "重新签发 mTLS 证书。注意：CA 会一并更换，Collector 重启后所有 Agent 手里的旧证书立即失效——
必须给每一台 Agent 更新证书（新分发包 + --with-certs）它们才能重新上报。请安排在可以批量更新 Agent 的时间执行。" || die "已取消。"
  local backup="$MON_ROOT/backup/certs-$(date +%Y%m%d-%H%M%S)"
  mkdir -p "$backup"; cp -r "$certdir/." "$backup/"
  # 先停 Agent（看护者）再停 Collector
  stop_component agent; stop_component collector
  rm -f "$certdir"/*.pem
  if ! "$MON_ROOT/app/bin/certgen" -out "$certdir" -dns "$(san_dns "$addrs")" -ip "$(san_ip "$addrs")" >/dev/null; then
    c_bad "重签失败：正在恢复旧证书……"
    rm -f "$certdir"/*.pem; cp -r "$backup/." "$certdir/"
    start_component collector 90
    die "证书重签失败。"
  fi
  chmod 700 "$certdir"; chmod 600 "$certdir"/*-key.pem
  start_component collector 90
  if [ "$(state_get localAgent)" = "1" ]; then start_component agent 60; fi
  new_agent_bundle linux >/dev/null
  if ls "$MON_PKG_DIR"/payload/agent-windows/monitor-agent-*-win-x64.zip >/dev/null 2>&1; then
    new_agent_bundle windows >/dev/null
  fi
  c_ok "证书已重新签发，有效期至 $(server_cert_not_after)"
  echo "新的 Agent 分发包（含新证书）：见 $MON_ROOT/bundle/"
  echo "已安装的 Agent 更新证书：monitor.sh upgrade -Package <新包> --with-certs"
}

# ---------------------------------------------------------------- 安装总结 / 主流程
show_summary() {
  local addrs; addrs=$(state_get serverAddresses)
  local ext; ext=$(printf '%s' "$addrs" | python3 -c '
import sys, json
a = [x for x in json.load(sys.stdin) if x not in ("localhost", "127.0.0.1")]
print(" 或 ".join(a) if a else json.loads(sys.argv[1])[0])' "$addrs")
  echo ""
  echo "================ Meerkat Monitor 服务端安装完成 ================"
  echo "  版本          $(state_get version)"
  echo "  安装目录      $MON_ROOT"
  echo ""
  echo "  控制台        $(printf '%s' "$addrs" | python3 -c 'import sys,json; print("   ".join("http://%s:%s/" % (a, sys.argv[1]) for a in json.load(sys.stdin)))' "$(state_get consolePort)")"
  if [ -n "${MON_BOOTSTRAP_PASSWORD_SHOWN:-}" ]; then
    echo "  初始管理员    admin / $MON_BOOTSTRAP_PASSWORD_SHOWN"
    echo "                （首次登录后请立即在「个人中心」修改；密码同时保存在 config/INITIAL-ADMIN-PASSWORD.txt）"
  else
    echo "  管理员        密码沿用之前设置的（忘记时：install.sh --admin-password 新密码 走一次升级并重置）"
  fi
  echo "  Agent 接入    ${ext}:$(state_get grpcPort)（mTLS gRPC）"
  echo ""
  echo "  给被监控机器安装 Agent：把下面这些包拷过去，解压后 sudo 运行 install.sh"
  echo "      Linux 机器：bundle/monitor-agent-$(state_get version)-linux-x64.tar.gz"
  ls "$MON_ROOT/bundle"/monitor-agent-*-win-x64.zip >/dev/null 2>&1 && echo "      Windows 机器：bundle/monitor-agent-$(state_get version)-win-x64.zip"
  echo ""
  echo "  常用命令（sudo，进入 $MON_ROOT）："
  echo "      ./monitor.sh status | start | stop | restart | logs <组件> | doctor"
  echo "      ./monitor.sh upgrade -Package <新的服务端包>      ./monitor.sh rollback"
  echo "      ./monitor.sh backup                               ./monitor.sh uninstall"
  echo ""
}

# install_server —— 由 server/install.sh 在设置好 OPT_* 变量后调用
install_server() {
  require_root
  ensure_base_deps
  # 完整性校验
  verify_package "$MON_PKG_DIR" server || true
  MON_ROOT="$MON_INSTALL_ROOT"
  MON_ROOT=$(echo "$MON_ROOT" | sed 's:/*$::')
  local pkg="$MON_PKG_DIR"
  mkdir -p "$MON_ROOT"
  MON_ROOT=$(cd "$MON_ROOT" && pwd)
  MON_PREFIX="${MON_NAME_PREFIX:-}"
  local current_json="$MON_ROOT/config/installed.json"
  local current_state=""; [ -f "$current_json" ] && current_state=$(json_get "$current_json" installState)

  if [ -f "$current_json" ] && [ "$(json_get "$current_json" role)" != "server" ]; then
    die "$MON_ROOT 已经是「$(json_get "$current_json" role)」安装目录。服务端请安装到另一个目录（--install-root /opt/meerkat）。"
  fi
  if [ "$current_state" = "ok" ]; then
    # 已安装：走升级
    source "$pkg/lib/setup-server.sh"
    upgrade_server "$pkg"
    exit 0
  fi
  if [ -n "$current_state" ] && [ "$current_state" != "uninstalled" ]; then
    c_warn "检测到上一次未完成的安装（$MON_ROOT），按已保存的参数继续。如需从头开始，请删除 $MON_ROOT/config/installed.json。"
    # 续装：沿用已保存参数
    MON_SERVER_ADDRESS=$(printf '%s' "$(json_get "$current_json" serverAddresses)" | python3 -c 'import sys,json; print(",".join(json.load(sys.stdin)))')
    MON_CONSOLE_PORT=$(json_get "$current_json" consolePort); MON_GRPC_PORT=$(json_get "$current_json" grpcPort)
    MON_WEB_PORT=$(json_get "$current_json" webPort); MON_INFLUX_PORT=$(json_get "$current_json" influxPort)
    MON_ADMIN_API_PORT=$(json_get "$current_json" adminApiPort); MON_PG_PORT=$(json_get "$current_json" pgPort)
    MON_PG_MODE=$(json_get "$current_json" pgMode); MON_PG_DATABASE=$(json_get "$current_json" pgDatabase)
    MON_PG_USER=$(json_get "$current_json" pgUser); MON_INFLUX_ORG=$(json_get "$current_json" influxOrg)
    MON_INFLUX_BUCKET=$(json_get "$current_json" influxBucket); MON_TIME_ZONE=$(json_get "$current_json" timeZone)
    [ -n "$MON_ADMIN_PASSWORD" ] || MON_WITH_LOCAL_AGENT=0
  elif [ -n "$current_state" ] && [ "$current_state" = "uninstalled" ]; then
    c_note "检测到之前卸载时保留下来的配置与数据（$MON_ROOT）：在它们的基础上重新安装，证书、密钥与数据都沿用。"
  fi

  local ver; ver=$(json_get "$pkg/release.json" version)
  # 默认值 / 兜底
  MON_CONSOLE_PORT=${MON_CONSOLE_PORT:-8088}; MON_GRPC_PORT=${MON_GRPC_PORT:-9500}
  MON_WEB_PORT=${MON_WEB_PORT:-8090}; MON_INFLUX_PORT=${MON_INFLUX_PORT:-8086}
  MON_ADMIN_API_PORT=${MON_ADMIN_API_PORT:-18080}; MON_PG_PORT=${MON_PG_PORT:-5432}
  MON_PG_MODE=${MON_PG_MODE:-auto}; MON_PG_DATABASE=${MON_PG_DATABASE:-meerkat}
  MON_PG_USER=${MON_PG_USER:-meerkat}; MON_INFLUX_ORG=${MON_INFLUX_ORG:-hkc}
  MON_INFLUX_BUCKET=${MON_INFLUX_BUCKET:-bucket}; MON_INFLUX_RETENTION=${MON_INFLUX_RETENTION:-0}
  MON_TIME_ZONE=${MON_TIME_ZONE:-Asia/Shanghai}
  if [ -z "$MON_SERVER_ADDRESS" ]; then
    local auto_ip; auto_ip=$(primary_ipv4)
    [ -n "$auto_ip" ] || die "无法自动探测本机 IP，请用 --server-address 指定 Agent 访问中心所用的地址。"
    MON_SERVER_ADDRESS="$auto_ip"
    MON_AUTO_ADDRESS=1
  fi
  mkdir -p "$MON_ROOT/config"
  json_put "$(state_file)" "{
    'role': 'server', 'version': '$ver', 'installState': 'installing',
    'root': '$MON_ROOT', 'namePrefix': '$MON_PREFIX',
    'components': ['influxdb', 'collector', 'webserver', 'console'],
    'serverAddresses': $(printf '%s' "$MON_SERVER_ADDRESS" | python3 -c 'import sys,json; print(json.dumps([p.strip() for p in sys.argv[1].replace(",", " ").split() if p.strip()]))' "$MON_SERVER_ADDRESS"),
    'consolePort': $MON_CONSOLE_PORT, 'grpcPort': $MON_GRPC_PORT, 'webPort': $MON_WEB_PORT,
    'influxPort': $MON_INFLUX_PORT, 'adminApiPort': $MON_ADMIN_API_PORT,
    'pgMode': 'auto', 'pgHost': '127.0.0.1', 'pgPort': $MON_PG_PORT,
    'pgDatabase': '$MON_PG_DATABASE', 'pgUser': '$MON_PG_USER',
    'influxOrg': '$MON_INFLUX_ORG', 'influxBucket': '$MON_INFLUX_BUCKET',
    'influxRetentionDays': $MON_INFLUX_RETENTION, 'timeZone': '$MON_TIME_ZONE',
    'firewall': $([ "${MON_NO_FIREWALL:-0}" = "1" ] && echo False || echo True),
    'localAgent': False, 'telegrafService': 'telegraf'
  }"
  # 端口唯一性
  python3 - "$MON_CONSOLE_PORT" "$MON_GRPC_PORT" "$MON_WEB_PORT" "$MON_INFLUX_PORT" "$MON_ADMIN_API_PORT" <<'PY' || die "端口参数重复。请为控制台、gRPC、Web API、InfluxDB、管理 API 指定互不相同的端口。"
import sys
ports = [int(x) for x in sys.argv[1:]]
assert len(set(ports)) == len(ports) and all(1 <= p <= 65535 for p in ports)
PY
  # PostgreSQL 模式
  local mode; mode=$(resolve_pg_mode "$MON_PG_MODE")
  local comps_json="['influxdb', 'collector', 'webserver', 'console']"
  [ "$mode" != "none" ] && comps_json="['postgresql', 'influxdb', 'collector', 'webserver', 'console']"
  json_put "$(state_file)" "{'pgMode': '$mode', 'components': $comps_json}"
  # 端口占用检查（本安装自身的除外）
  local p
  for p in "$MON_CONSOLE_PORT" "$MON_GRPC_PORT" "$MON_WEB_PORT" "$MON_INFLUX_PORT" "$MON_ADMIN_API_PORT"; do
    if port_listening "$p"; then die "端口 $p 已被其它程序占用（$(ss -lntpH "sport = :$p" 2>/dev/null | head -1)）。请先停掉它，或换一个端口参数后重试。"; fi
  done
  [ "$mode" = "existing" ] && [ "$MON_PG_PORT" = "5432" ] && [ "$MON_PG_MODE" = "auto" ] && c_note "检测到本机已有 PostgreSQL（5432），将复用它（--pg-mode existing）。"

  local plan="Meerkat Monitor 服务端安装计划
  安装目录      $MON_ROOT
  版本          $ver
  PostgreSQL    $( [ "$mode" = "existing" ] && echo "复用现有实例 127.0.0.1:$MON_PG_PORT，库名 $MON_PG_DATABASE，账号 $MON_PG_USER" || echo "apt 安装发行版 PostgreSQL（127.0.0.1:$MON_PG_PORT），库 $MON_PG_DATABASE" )
  InfluxDB      127.0.0.1:$MON_INFLUX_PORT   org=$MON_INFLUX_ORG bucket=$MON_INFLUX_BUCKET 保留 $( [ "$MON_INFLUX_RETENTION" -gt 0 ] 2>/dev/null && echo "$MON_INFLUX_RETENTION 天" || echo "永久" )
  Collector     gRPC :$MON_GRPC_PORT   管理 API 127.0.0.1:$MON_ADMIN_API_PORT
  Web API       127.0.0.1:$MON_WEB_PORT
  控制台        http://<本机IP>:$MON_CONSOLE_PORT/
  中心地址      $MON_SERVER_ADDRESS（写入服务端证书 SAN，Agent 用它连接中心）
  本机 Agent    $( [ "${MON_WITH_LOCAL_AGENT:-0}" = "1" ] && echo "安装（把服务端自己也作为被监控主机）" || echo "不安装" )
  防火墙        $( [ "${MON_NO_FIREWALL:-0}" = "1" ] && echo "不改动" || echo "ufw 启用时放行 TCP $MON_CONSOLE_PORT 与 $MON_GRPC_PORT" )"
  [ "${MON_AUTO_ADDRESS:-0}" = "1" ] && plan="$plan
  提示：未指定 --server-address，自动使用了本机首个 IPv4。"
  confirm "$plan" || die "已取消。"

  # ---- 开始安装（控制台站点依赖发行版 nginx）
  if ! service_exists nginx; then
    c_step "安装 nginx（发行版包）"
    apt_install nginx || die "nginx 安装失败。请手动 apt 安装 nginx 后重试。"
    systemctl enable --now nginx >/dev/null 2>&1 || true
  fi
  mkdir -p "$MON_ROOT"/{config,data,logs,backup,bundle}
  chmod 700 "$MON_ROOT/config" "$MON_ROOT/backup" "$MON_ROOT/bundle"
  local log="$MON_ROOT/logs/install-$(date +%Y%m%d-%H%M%S).log"
  exec > >(tee -a "$log") 2>&1
  echo "安装日志：$log"
  local first_install=1
  [ -f "$MON_ROOT/config/secrets/env-webserver" ] && first_install=0

  # 程序文件
  publish_payload "$pkg"
  MON_PKG_DIR="$MON_ROOT"
  protect_config
  json_put "$(state_file)" "{'installState': 'installing'}"

  # PostgreSQL
  init_pg
  # 密钥
  local jwt secret_key bootstrap=""
  jwt=$(ensure_secret env-webserver.json WEBSERVER_JWT_SECRET 64)
  secret_set env-webserver.json "{'WEBSERVER_JWT_SECRET': '$jwt'}"
  secret_key=$(ensure_secret env-webserver.json WEBSERVER_SECRET_KEY 32)
  secret_set env-webserver.json "{'WEBSERVER_SECRET_KEY': '$secret_key'}"
  # P0-3：webserver↔collector 管理 API 共用令牌（同机也强制鉴权；重装沿用已有值）
  admin_token=$(ensure_secret env-collector.json MONITOR_COLLECTOR_ADMIN_TOKEN 48)
  secret_set env-collector.json "{'MONITOR_COLLECTOR_ADMIN_TOKEN': '$admin_token'}"
  secret_set env-webserver.json "{'MONITOR_COLLECTOR_ADMIN_TOKEN': '$admin_token'}"
  if [ -n "$MON_ADMIN_PASSWORD" ]; then
    bootstrap="$MON_ADMIN_PASSWORD"
  elif [ "$first_install" = "1" ]; then
    bootstrap=$(new_token 12)
  elif grep -q '^WEBSERVER_ADMIN_PASSWORD=' "$MON_ROOT/config/secrets/env-webserver" 2>/dev/null; then
    bootstrap=$(grep '^WEBSERVER_ADMIN_PASSWORD=' "$MON_ROOT/config/secrets/env-webserver" | cut -d= -f2)
  fi
  if [ -n "$bootstrap" ]; then
    [ ${#bootstrap} -ge 6 ] || die "--admin-password 长度不能少于 6 位。"
    grep -v '^WEBSERVER_ADMIN_PASSWORD=' "$MON_ROOT/config/secrets/env-webserver" > /tmp/mon-env.$$ 2>/dev/null || true
    echo "WEBSERVER_ADMIN_PASSWORD=$bootstrap" >> /tmp/mon-env.$$
    mv /tmp/mon-env.$$ "$MON_ROOT/config/secrets/env-webserver"
    echo "admin / $bootstrap" > "$MON_ROOT/config/INITIAL-ADMIN-PASSWORD.txt"
    chmod 600 "$MON_ROOT/config/INITIAL-ADMIN-PASSWORD.txt"
  fi
  protect_config

  write_units
  render_server_configs
  ensure_firewall
  init_influx
  init_certs

  # 启动并等待就绪
  if [ -n "$bootstrap" ]; then
    # 确保注入的初始密码生效：webserver 已在跑则重启
    systemctl restart "${MON_PREFIX}meerkat-webserver" 2>/dev/null || true
  fi
  start_component influxdb 120 || install_failed
  start_component collector 90 || install_failed
  start_component webserver 120 || install_failed
  start_component console 60 || install_failed
  # 初始密码只在首次启动时注入，此后移除
  sed -i '/^WEBSERVER_ADMIN_PASSWORD=/d' "$MON_ROOT/config/secrets/env-webserver" 2>/dev/null
  systemctl daemon-reload
  protect_config

  if [ "${MON_WITH_LOCAL_AGENT:-0}" = "1" ] && [ "$(json_get "$current_json" localAgent 2>/dev/null)" != "1" ]; then
    MON_SAVED_PKG_DIR="$MON_PKG_DIR"
    AGENT_INTO_SERVER=1
    # shellcheck disable=SC1091
    source "$MON_ROOT/app/lib/setup-agent.sh"
    install_agent_core
  fi

  json_put "$(state_file)" "{'installState': 'ok', 'updatedAt': '$(date -Is)'}"
  third_party_versions
  MON_BOOTSTRAP_PASSWORD_SHOWN="$bootstrap"
  new_agent_bundle linux >/dev/null
  ls "$MON_ROOT/app/agent-windows/"monitor-agent-*-win-x64.zip >/dev/null 2>&1 && new_agent_bundle windows >/dev/null
  rm -rf "$MON_ROOT/bundle"/staging-*
  show_summary
}


third_party_versions() {
  local iv; iv=$("$MON_ROOT/app/influxdb/influxd" version 2>/dev/null | head -1 | grep -o 'v[0-9][0-9A-Za-z.\-]*' | head -1)
  local nv; nv=$(nginx -v 2>&1 | grep -o '[0-9][0-9.]*' | head -1)
  local pv; pv=$(pg_admin_sql "SHOW server_version;" 2>/dev/null | head -1)
  json_put "$(state_file)" "{'thirdParty': {'influxdb': '${iv#v}', 'nginx': '$nv', 'postgresql': '$pv'}}"
}
