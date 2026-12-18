#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Meerkat Monitor 一键部署（Linux）公共函数库。
# 由 install.sh / monitor.sh 以 source 方式加载，自身不执行任何动作。
#
# 约定（与 Windows 版一致，进程托管换成 systemd）：
#   - 配置一律渲染为绝对路径（正斜杠），与工作目录无关；
#   - 密钥不写进配置文件：systemd 通过 EnvironmentFile 注入；
#   - 受管进程 = systemd 单元（崩溃自动重启、开机自启）；
#   - 第三方组件用发行版包（postgresql / nginx / telegraf / influxd 二进制随包）。
#
# 本文件必须是 UTF-8（无 BOM）、LF 行尾——bash 对 BOM 与 CRLF 都敏感。
# ---------------------------------------------------------------------------

MON_UTF_ALPHABET="ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz23456789"
MON_PKG_DIR="${MON_PKG_DIR:-}"   # 由 install.sh / monitor.sh 设置（加载本库不覆盖已有值）
MON_ROOT="${MON_ROOT:-}"
MON_PREFIX="${MON_PREFIX:-}"

# ---------------------------------------------------------------- 输出
c_step()  { printf '\n\033[36m==> %s\033[0m\n' "$*"; }
c_ok()    { printf '\033[32m[OK ] %s\033[0m\n' "$*"; }
c_note()  { printf '\033[90m[INFO] %s\033[0m\n' "$*"; }
c_warn()  { printf '\033[33m[WARN] %s\033[0m\n' "$*"; }
c_bad()   { printf '\033[31m[FAIL] %s\033[0m\n' "$*"; }
die()     { c_bad "$*"; exit 1; }

# confirm "说明" —— YES=1 时直接通过；否则读入 y/n。返回 0=继续
confirm() {
  [ "${MON_YES:-0}" = "1" ] && return 0
  printf '\n\033[1m%s\033[0m\n' "$*"
  printf '确认无误并继续？输入 Y 继续，其它任意键取消: '
  local a; read -r a
  case "$a" in Y|y|yes|YES) return 0 ;; *) return 1 ;; esac
}

# need_cmd curl —— 缺少命令时报错退出
need_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "缺少命令 $1。请先安装（如 apt-get install -y $2）后重试。"
}

require_root() {
  [ "$(id -u)" = "0" ] || die "需要 root 权限：请用 sudo 运行本脚本。"
}

# ---------------------------------------------------------------- 文本 / 模板
read_file() { cat "$1"; }

# render_template <模板> <输出> [KEY=VALUE ...]
# 用 python3 做 {{Key}} 替换：值里含斜杠、引号、& 等特殊字符都安全。
# 模板里有未提供的占位符时报错（避免把占位符写进配置）。
render_template() {
  local tmpl="$1" out="$2"; shift 2
  python3 - "$tmpl" "$out" "$@" <<'PY'
import sys
tmpl_path, out_path = sys.argv[1], sys.argv[2]
pairs = {}
for kv in sys.argv[3:]:
    k, _, v = kv.partition("=")
    pairs[k] = v
text = open(tmpl_path, encoding="utf-8").read()
import re
missing = sorted(set(re.findall(r"\{\{([A-Za-z0-9_]+)\}\}", text)) - set(pairs))
if missing:
    print("模板占位符缺少取值: " + ", ".join("{{%s}}" % m for m in missing), file=sys.stderr)
    sys.exit(1)
def sub(m):
    return pairs[m.group(1)]
open(out_path, "w", encoding="utf-8", newline="\n").write(
    re.sub(r"\{\{([A-Za-z0-9_]+)\}\}", sub, text))
PY
  [ $? -eq 0 ] || die "渲染模板失败: $tmpl"
}

# ---------------------------------------------------------------- 随机值 / ID
new_token() { LC_ALL=C tr -dc "$MON_UTF_ALPHABET" </dev/urandom | head -c "${1:-32}"; }

# gen_agent_id —— 生成与 Windows 版同格式的 ULID（48 位毫秒时间戳 + 80 位随机，Crockford Base32）。
gen_agent_id() {
  python3 - <<'PY'
import time, os, secrets
ENC = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
ts = int(time.time() * 1000) & ((1 << 48) - 1)
ent = int.from_bytes(secrets.token_bytes(10), "big")
def enc(value: int, bits: int, chars: int) -> str:
    out = []
    lead = bits - 5 * (chars - 1)
    out.append(ENC[(value >> (5 * (chars - 1))) & ((1 << lead) - 1)])
    for i in range(chars - 1):
        out.append(ENC[(value >> (5 * (chars - 2 - i))) & 31])
    return "".join(out)
print(enc(ts, 48, 10) + enc(ent, 80, 16))
PY
}

valid_agent_id() { echo "${1:-}" | grep -qE '^[A-Za-z0-9_-]{1,64}$'; }

# ---------------------------------------------------------------- YAML / TOML 标量
# yaml_get <文件> <键> [缩进]；找不到输出空串（退出码 1）。
yaml_get() {
  local f="$1" key="$2" indent="${3:-}"
  [ -f "$f" ] || return 1
  python3 - "$f" "$key" "$indent" <<'PY'
import sys, re
path, key, indent = sys.argv[1], sys.argv[2], sys.argv[3]
pat = re.compile(r"^" + re.escape(indent) + re.escape(key) + r":\s*(.*)$")
for line in open(path, encoding="utf-8"):
    m = pat.match(line.rstrip("\n"))
    if not m:
        continue
    v = m.group(1).strip()
    if v.startswith('"'):
        end = v.find('"', 1)
        if end > 0:
            print(v[1:end].replace('\\"', '"').replace("\\\\", "\\"))
            sys.exit(0)
    h = v.find(" #")
    if h >= 0:
        v = v[:h].strip()
    if len(v) >= 2 and v.startswith("'") and v.endswith("'"):
        print(v[1:-1])
        sys.exit(0)
    print(v)
    sys.exit(0)
sys.exit(1)
PY
}

# yaml_set <文件> <键> <值> [缩进] —— 原地改写 "key: value" 行；不存在则追加。
yaml_set() {
  local f="$1" key="$2" val="$3" indent="${4:-}"
  python3 - "$f" "$key" "$val" "$indent" <<'PY'
import sys, re, os
path, key, val, indent = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
q = '"' + val.replace("\\", "\\\\").replace('"', '\\"') + '"'
pat = re.compile(r"^" + re.escape(indent) + re.escape(key) + r":")
lines = open(path, encoding="utf-8").read().split("\n") if os.path.exists(path) else []
for i, line in enumerate(lines):
    if pat.match(line):
        lines[i] = indent + key + ": " + q
        break
else:
    lines = [l for l in lines] + [indent + key + ": " + q]
open(path, "w", encoding="utf-8", newline="\n").write("\n".join(lines))
PY
}

# ---------------------------------------------------------------- JSON（python3）
# json_put <文件> <python 字典表达式>；文件不存在则创建为该字典。
# 例：json_put a.json "{'a': {'b': 1}}"
json_put() {
  local f="$1" expr="$2"
  mkdir -p "$(dirname "$f")"
  python3 - "$f" "$expr" <<'PY'
import sys, json, os
path, expr = sys.argv[1], sys.argv[2]
data = eval(expr, {}, {})
if os.path.exists(path):
    with open(path, encoding="utf-8") as fh:
        try:
            old = json.load(fh)
            if isinstance(old, dict) and isinstance(data, dict):
                def deep_merge(a, b):
                    for k, v in b.items():
                        if isinstance(v, dict) and isinstance(a.get(k), dict):
                            deep_merge(a[k], v)
                        else:
                            a[k] = v
                    return a
                data = deep_merge(old, data)
        except Exception:
            pass
with open(path, "w", encoding="utf-8", newline="\n") as fh:
    json.dump(data, fh, ensure_ascii=False, indent=2, sort_keys=True)
    fh.write("\n")
PY
  [ $? -eq 0 ] || die "写入 JSON 失败: $f"
}

# json_get <文件> <点分路径>；缺省输出空串。
json_get() {
  local f="$1" path="$2"
  [ -f "$f" ] || return 0
  python3 - "$f" "$path" <<'PY'
import sys, json
path = sys.argv[2]
try:
    node = json.load(open(sys.argv[1], encoding="utf-8"))
except Exception:
    sys.exit(0)
for part in [p for p in path.split(".") if p]:
    if isinstance(node, dict):
        node = node.get(part)
    elif isinstance(node, list):
        try:
            node = node[int(part)]
        except Exception:
            node = None
    else:
        node = None
    if node is None:
        sys.exit(0)
if isinstance(node, bool):
    print("true" if node else "false")
elif isinstance(node, list):
    print(json.dumps(node, ensure_ascii=False))
else:
    print(node)
PY
}

# ---------------------------------------------------------------- 哈希 / 配置渲染策略
sha256_text() { printf '%s' "$1" | sha256sum | cut -d' ' -f1; }
sha256_file() { [ -f "$1" ] && sha256sum "$1" | cut -d' ' -f1 || return 1; }

# write_rendered_config <输出> <已渲染文本> <Key>
# 策略与 Windows 版一致：不存在→写入；未被手工改→覆盖；改过→保留并另存 <文件>.new。
write_rendered_config() {
  local out="$1" text="$2" key="$3"
  local rec="$MON_ROOT/config/rendered.json"
  local new_hash; new_hash=$(sha256_text "$text")
  local cur; cur=$(sha256_file "$out" 2>/dev/null || true)
  local old; old=$(json_get "$rec" "$key")
  if [ -z "$cur" ]; then
    mkdir -p "$(dirname "$out")"
    printf '%s' "$text" > "$out"
    json_put "$rec" "{'$key': '$new_hash'}"
  elif [ -n "$old" ] && [ "$cur" = "$old" ]; then
    if [ "$cur" != "$new_hash" ]; then printf '%s' "$text" > "$out"; fi
    json_put "$rec" "{'$key': '$new_hash'}"
  elif grep -q "由一键部署脚本" "$out" 2>/dev/null; then
    # 没有哈希记录但文件是我们生成的（重装时 config 里的记录被清过）：直接采用新模板
    printf '%s' "$text" > "$out"
    json_put "$rec" "{'$key': '$new_hash'}"
  else
    if [ "$cur" != "$new_hash" ]; then
      printf '%s' "$text" > "$out.new"
      c_warn "$key 被手工修改过，已保留；新版本的模板另存为 $out.new，请对照合并"
    fi
  fi
}


# ---------------------------------------------------------------- 依赖安装（Agent / 服务端共用）
apt_install() {
  if command -v apt-get >/dev/null 2>&1; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get update -qq >/dev/null 2>&1 || true
    apt-get install -y "$@" >/dev/null || return 1
  else
    return 1
  fi
}

# ensure_base_deps —— python3 / curl / tar / openssl 是脚本自身依赖
ensure_base_deps() {
  local miss=()
  for c in python3 curl tar openssl sha256sum ss; do
    command -v "$c" >/dev/null 2>&1 || miss+=("$c")
  done
  if [ ${#miss[@]} -gt 0 ]; then
    c_step "安装基础依赖：${miss[*]}"
    apt_install python3 curl tar openssl iproute2 || die "基础依赖安装失败（${miss[*]}），请手动安装后重试。"
  fi
}

# ---------------------------------------------------------------- 网络 / 探测
port_listening() {  # port_listening <端口> → 0/1
  ss -lntH "sport = :$1" 2>/dev/null | grep -q . 
}
tcp_connect() {  # tcp_connect <host> <端口> [超时秒]
  timeout "${3:-3}" bash -c "</dev/tcp/$1/$2" 2>/dev/null
}
wait_port() {  # wait_port <端口> <超时秒>
  local deadline=$((SECONDS + $2))
  while [ $SECONDS -lt $deadline ]; do
    port_listening "$1" && return 0
    sleep 0.7
  done
  return 1
}
# http_probe <url> [method] [body] [content-type] [extra-header]
# 输出 "状态码<TAB>正文"；失败时状态码为 000。
http_probe() {
  local url="$1" method="${2:-GET}" body="${3:-}" ctype="${4:-}" extra="${5:-}"
  local tf="/tmp/mon-probe-out.$$.tmp"
  local args=(-s -o "$tf" -w '%{http_code}' --max-time 8 -X "$method")
  [ -n "$body" ] && args+=(-H "Content-Type: ${ctype:-application/json}" --data-binary "$body")
  [ -n "$extra" ] && args+=(-H "$extra")
  local code; code=$(curl "${args[@]}" "$url" 2>/dev/null || true)
  local body_out; body_out=""
  [ -f "$tf" ] && body_out=$(cat "$tf")
  rm -f "$tf"
  printf '%s	%s' "${code:-000}" "$body_out"
}
# body 可能是多行：取首行截 code，其余（含后续行）作为 body
probe_code() { http_probe "$@" | head -n 1 | cut -f1; }
probe_body() { http_probe "$@" | sed '1s/^[^	]*	//'; }

primary_ipv4() {
  hostname -I 2>/dev/null | tr ' ' '\n' | grep -E '^([0-9]{1,3}\.){3}[0-9]{1,3}$' |
    grep -v -E '^(127\.|169\.254\.)' | head -1
}

# cert_info <pem> → "notAfter=... SAN=DNS:...,IP:..."
cert_info() {
  openssl x509 -in "$1" -noout -enddate -ext subjectAltName 2>/dev/null | tr '\n' ' ' |
    sed 's/  */ /g'
}
cert_days_left() {
  local end; end=$(openssl x509 -in "$1" -noout -enddate 2>/dev/null | cut -d= -f2)
  [ -n "$end" ] || { echo -9999; return; }
  echo $(( ($(date -d "$end" +%s) - $(date +%s)) / 86400 ))
}

# ---------------------------------------------------------------- 目录 / 权限
ensure_dirs() { mkdir -p "$@"; }
protect_config() {
  # 配置 / 密钥 / 证书仅 root 可读（服务也以 root 运行，与 Windows 版 SYSTEM 等价）
  chmod 700 "$MON_ROOT/config" 2>/dev/null || true
  for d in "$MON_ROOT/config/secrets" "$MON_ROOT/config/certs" "$MON_ROOT/config/agent"; do
    [ -d "$d" ] && chmod 700 "$d"
  done
  find "$MON_ROOT/config/secrets" -type f -exec chmod 600 {} \; 2>/dev/null || true
}

write_unit() {  # write_unit <名称> <描述> <WorkingDirectory> <EnvironmentFile|-> <ExecStart> [After]
  local name="$1" desc="$2" wd="$3" envfile="$4" execstart="$5" after="${6:-}"
  mkdir -p /var/log/meerkat
  local envline=""
  [ "$envfile" != "-" ] && envline="EnvironmentFile=-$envfile"
  local afterline="After=network-online.target"
  [ -n "$after" ] && afterline="After=network-online.target $after"
  cat > "/etc/systemd/system/$name.service" <<UNIT
[Unit]
Description=$desc
$afterline
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=$wd
$envline
ExecStart=$execstart
Restart=on-failure
RestartSec=5
TimeoutStopSec=25
KillSignal=SIGINT
LimitNOFILE=65535
StandardOutput=append:/var/log/meerkat/$name.log
StandardError=inherit

[Install]
WantedBy=multi-user.target
UNIT
}

# ---------------------------------------------------------------- 状态文件
state_file() { echo "$MON_ROOT/config/installed.json"; }
state_set() { save_state_field "$1" "$2"; }
save_state_field() {  # save_state_field <点分路径> <值>；值带单引号时调用方需自行转义
  json_put "$(state_file)" "{'$1': '$2'}"
}
state_get() { json_get "$(state_file)" "$1"; }
state_ok() { [ "$(state_get installState)" = "ok" ]; }

# verify_package <包目录> <期望角色> —— 逐个核对 release.json 登记的大小与 SHA256
verify_package() {
  local pkg="$1" want="$2"
  local rel="$pkg/release.json"
  [ -f "$rel" ] || die "在 $pkg 里找不到 release.json。

本脚本必须从「解压后的发布包目录」里运行，不能直接对 zip / tar.gz 运行。
生成发布包：在源码仓库执行  powershell -ExecutionPolicy Bypass -File .\\setup\\build-release.ps1"
  local role; role=$(json_get "$rel" role)
  [ "$role" = "$want" ] || die "目录 $pkg 是「$role」包，这里需要「$want」包。"
  [ "${MON_SKIP_VERIFY:-0}" = "1" ] && { c_warn "已跳过发布包完整性校验"; return 0; }
  c_step "校验发布包完整性"
  python3 - "$pkg" "$rel" <<'PY' || die "发布包完整性校验未通过：请重新拷贝 / 解压。"
import sys, os, hashlib, json
pkg, rel = sys.argv[1], sys.argv[2]
d = json.load(open(rel, encoding="utf-8"))
files = d.get("files") or []
if not files:
    print("release.json 没有登记任何文件"); sys.exit(1)
bad = miss = 0
for e in files:
    p = os.path.join(pkg, e["path"].replace("/", os.sep))
    if not os.path.isfile(p):
        print("  缺少: " + e["path"]); miss += 1; continue
    if os.path.getsize(p) != int(e["size"]):
        print("  大小不符: " + e["path"]); bad += 1; continue
    h = hashlib.sha256(open(p, "rb").read()).hexdigest()
    if h != e["sha256"]:
        print("  SHA256 不符: " + e["path"]); bad += 1
if miss or bad:
    print("  共缺少 %d 个、损坏 %d 个" % (miss, bad)); sys.exit(1)
print("[OK ] 发布包完整（版本 %s，%d 个文件）" % (d.get("version", "?"), len(files)))
PY
}

# ---------------------------------------------------------------- 版本比较
version_cmp() {  # version_cmp <a> <b> → -1/0/1
  python3 - "$1" "$2" <<'PY'
import sys
def parts(v):
    return [int(p) for p in re.findall(r"\d+", v)] if (re := __import__("re")) else []
a, b = parts(sys.argv[1]), parts(sys.argv[2])
n = max(len(a), len(b))
a += [0] * (n - len(a)); b += [0] * (n - len(b))
print("-1" if a < b else ("1" if a > b else "0"))
PY
}

# ---------------------------------------------------------------- 服务名 / 单元
unit_name() {  # unit_name <组件> → systemd 单元名
  local comp="$1"
  case "$comp" in
    influxdb)  echo "${MON_PREFIX}meerkat-influxdb" ;;
    collector) echo "${MON_PREFIX}meerkat-collector" ;;
    webserver) echo "${MON_PREFIX}meerkat-webserver" ;;
    agent)     echo "${MON_PREFIX}meerkat-agent" ;;
    console)   echo "nginx" ;;
    telegraf)  echo "telegraf" ;;
    postgresql) echo "postgresql" ;;
    *) echo "" ;;
  esac
}

service_active() { systemctl is-active --quiet "$1" 2>/dev/null; }
#service_exists() { local n="${1%.service}"; systemctl list-unit-files --type=service --no-legend 2>/dev/null | awk '{print $1}' | grep -qx "$n.service"; }
service_exists() { systemctl cat "$1" >/dev/null 2>&1; }
# 或 systemctl show -p LoadState --value "$1" | grep -qv not-found
svc_enable_and_start() { systemctl daemon-reload; systemctl enable --now "$1" 2>/dev/null || systemctl restart "$1"; }
