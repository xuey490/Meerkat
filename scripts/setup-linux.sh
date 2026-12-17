#!/usr/bin/env bash
# Install or reuse dependencies and build the monitor stack on Linux. No Docker.
# Already-installed PostgreSQL / InfluxDB / Telegraf are skipped.
# InfluxDB is never started here (use scripts/linux/server/start.sh).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
SKIP_INSTALL="${SKIP_INSTALL:-0}"
GO_VERSION="${GO_VERSION:-1.27.1}"
GO_INSTALL_DIR="${GO_INSTALL_DIR:-/usr/local/go}"

step() { printf '\n==> %s\n' "$*"; }
skip() { printf '[跳过] %s — %s\n' "$1" "$2"; }
need() { printf '[需要] %s — %s\n' "$1" "$2"; }
have() { command -v "$1" >/dev/null 2>&1; }

confirm_install() {
  local name="$1" ans
  while true; do
    read -rp "是否安装 ${name}? [Y/n]: " ans
    case "${ans:-Y}" in
      [Yy]|[Yy][Ee][Ss]|"") return 0 ;;
      [Nn]|[Nn][Oo]) return 1 ;;
      *) echo "  提示: 请输入 Y 或 N" ;;
    esac
  done
}

port_up() {
  local port="$1"
  if have ss; then
    ss -lnt 2>/dev/null | grep -qE "[:.]${port}[[:space:]]"
    return $?
  fi
  if have netstat; then
    netstat -lnt 2>/dev/null | grep -qE "[:.]${port}[[:space:]]"
    return $?
  fi
  return 1
}

show_port() {
  local port="$1" label="$2"
  if port_up "$port"; then
    printf '  端口 %-5s %s  已监听\n' "$port" "$label"
    return 0
  fi
  printf '  端口 %-5s %s  未监听\n' "$port" "$label"
  return 1
}

svc_exists() {
  have systemctl || return 1
  systemctl list-unit-files --type=service --no-legend 2>/dev/null | awk '{print $1}' | grep -qx "$1.service"
}

svc_active() {
  have systemctl || return 1
  systemctl is-active --quiet "$1" 2>/dev/null
}

pkg_install() {
  [ "$SKIP_INSTALL" = "1" ] && { skip "$*" "SKIP_INSTALL=1"; return 0; }
  if have apt-get; then
    sudo apt-get update
    sudo DEBIAN_FRONTEND=noninteractive apt-get install -y "$@"
  elif have dnf; then
    sudo dnf install -y "$@"
  elif have yum; then
    sudo yum install -y "$@"
  else
    need "$*" "没有 apt/dnf/yum"
    return 1
  fi
}

install_telegraf() {
  local arch pkg_url tmpdir telegraf_ver="1.40.1"

  if have apt-get; then
    step "安装 Telegraf（官方 apt 源）"
    local keyfile="/tmp/influxdata-archive.key"
    curl -fsSL https://repos.influxdata.com/influxdata-archive.key -o "$keyfile"
    if gpg --show-keys --with-fingerprint --with-colons "$keyfile" 2>&1 | grep -q '^fpr:\+\+24C975CBA61A024EE1B631787C3D57159FC2F927:$'; then
      gpg --dearmor < "$keyfile" | sudo tee /etc/apt/trusted.gpg.d/influxdata-archive.gpg > /dev/null
    fi
    rm -f "$keyfile"
    echo 'deb [signed-by=/etc/apt/trusted.gpg.d/influxdata-archive.gpg] https://repos.influxdata.com/debian stable main' | sudo tee /etc/apt/sources.list.d/influxdata.list >/dev/null
    sudo apt-get update
    sudo DEBIAN_FRONTEND=noninteractive apt-get install -y telegraf || return 1
    return 0
  fi

  if have yum || have dnf; then
    step "安装 Telegraf（官方 yum 源）"
    cat <<EOF | sudo tee /etc/yum.repos.d/influxdata.repo >/dev/null
[influxdata]
name = InfluxData Repository - Stable
baseurl = https://repos.influxdata.com/stable/\$basearch/main
enabled = 1
gpgcheck = 1
gpgkey = https://repos.influxdata.com/influxdata-archive.key
EOF
    if have dnf; then
      sudo dnf install -y telegraf || return 1
    else
      sudo yum install -y telegraf || return 1
    fi
    return 0
  fi

  # 无包管理器时按架构下载二进制包
  case "$(uname -m)" in
    x86_64|amd64) arch="amd64" ;;
    aarch64|arm64) arch="arm64" ;;
    i386|i686)     arch="i386" ;;
    *) need "Telegraf" "不支持的架构: $(uname -m)"; return 1 ;;
  esac

  step "安装 Telegraf ${telegraf_ver} 二进制 (${arch})"
  pkg_url="https://dl.influxdata.com/telegraf/releases/telegraf-${telegraf_ver}_linux_${arch}.tar.gz"
  tmpdir="$(mktemp -d)"
  trap 'rm -rf "$tmpdir"' RETURN
  curl -fsSL "$pkg_url" -o "$tmpdir/telegraf.tar.gz"
  tar -xzf "$tmpdir/telegraf.tar.gz" -C "$tmpdir"

  local tgbin
  tgbin="$(find "$tmpdir" -name telegraf -type f | head -1)"
  if [ -z "$tgbin" ]; then
    need "Telegraf" "解压后未找到 telegraf 二进制"
    return 1
  fi

  sudo install -Dm755 "$tgbin" /usr/local/bin/telegraf

  local svcfile
  svcfile="$(find "$tmpdir" -name telegraf.service -type f | head -1)"
  if [ -n "$svcfile" ] && have systemctl; then
    sudo install -Dm644 "$svcfile" /etc/systemd/system/telegraf.service
    sudo systemctl daemon-reload
  fi
}

machine_goarch() {
  case "$(uname -m)" in
    x86_64|amd64) echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *) return 1 ;;
  esac
}

dist_osarch() {
  case "$(machine_goarch)" in
    amd64) echo linux-amd64 ;;
    arm64) echo linux-arm64 ;;
    *) echo "linux-amd64" ;;
  esac
}

# dist_goarch 从目录名反解 GOARCH（linux-amd64 → amd64）。
#
# 为什么要从目录名反解而不是直接用 machine_goarch：目录名是「目标平台」的唯一真源
# （可以由 MONITOR_DIST_ARCH 显式覆盖），两者必须一致，否则会出现
# 「产物放在 linux-arm64 目录、内容却是 amd64」这种错配。
dist_goarch() {
  case "${1:-$(dist_osarch)}" in
    *arm64*) echo arm64 ;;
    *) echo amd64 ;;
  esac
}

# verify_elf 校验构建产物确实是 Linux ELF 可执行文件。
#
# 这条检查是本脚本最重要的一行：脚本可以在 Windows 的 Git Bash 里执行，
# 而 `go build` 默认跟随**宿主**平台。不显式设 GOOS 时，产出的是 Windows PE 文件，
# 却被写进 dist/linux-amd64/ 目录——文件名没有 .exe、大小也正常，肉眼完全看不出问题，
# 直到拷到 Linux 上 systemd 报 `status=203/EXEC` + `Exec format error` 才暴露，
# 而那时已经浪费了一轮部署。宁可在构建阶段直接失败。
#
# 参数 Parameters:
#   - file (string): 待校验的产物路径。
#   - label (string): 用于报错的产物名。
verify_elf() {
  local file="$1" label="$2"
  # 目标架构必须优先取 MONITOR_DIST_ARCH：它才是「这次要打成什么包」的真源，
  # 而 dist_osarch 只反映**当前宿主**的 CPU。两者在交叉编译时可能不一致，
  # 若这里用宿主架构判断，会把正确的 arm64 产物误判成「架构不符」。
  local target_arch
  target_arch="$(dist_goarch "${MONITOR_DIST_ARCH:-}")"
  [ -f "$file" ] || { echo "[FAIL] $label 未生成：$file" >&2; return 1; }
  # ELF 魔数：7f 45 4c 46（"\x7fELF"）。
  local magic
  magic=$(od -A n -t x1 -N 4 "$file" 2>/dev/null | tr -d ' \n')
  if [ "$magic" != "7f454c46" ]; then
    echo "[FAIL] $label 不是 Linux ELF 可执行文件（魔数 $magic，期望 7f454c46）。" >&2
    echo "       常见原因：在 Windows 上直接 go build 而未设置 GOOS=linux，产出的是 PE 文件。" >&2
    echo "       修复：GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ...（本脚本已自动设置）。" >&2
    return 1
  fi
  # ELF e_machine 字段（偏移 18，2 字节小端）：0x3E=x86-64，0xB7=AArch64。
  local machine
  machine=$(od -A n -t x1 -j 18 -N 2 "$file" 2>/dev/null | tr -d ' \n')
  case "$machine" in
    3e00) [ "$target_arch" = "amd64" ] || { echo "[FAIL] $label 是 amd64 产物，但目标是 $target_arch。" >&2; return 1; } ;;
    b700) [ "$target_arch" = "arm64" ] || { echo "[FAIL] $label 是 arm64 产物，但目标是 $target_arch。" >&2; return 1; } ;;
    *) echo "[WARN] $label 的 e_machine=$machine 未识别（期望 3e00=amd64 / b700=arm64）。" >&2 ;;
  esac
  return 0
}

go_version_string() {
  local gocmd="${1:-go}"
  "$gocmd" version 2>/dev/null | awk '{print $3}' | sed 's/^go//' || true
}

go_version_ok() {
  local gocmd="${1:-go}" v
  v="$(go_version_string "$gocmd")"
  [ -n "$v" ] || return 1
  [ "$(printf '%s\n' "$GO_VERSION" "$v" | sort -V | tail -1)" = "$v" ]
}

ensure_go() {
  if [ -x "$GO_INSTALL_DIR/bin/go" ] && go_version_ok "$GO_INSTALL_DIR/bin/go"; then
    export GOROOT="$GO_INSTALL_DIR"
    export PATH="$GO_INSTALL_DIR/bin:$PATH"
    skip "Go" "$("$GO_INSTALL_DIR/bin/go" version)"
    return 0
  fi
  if have go && go_version_ok go; then
    skip "Go" "$(go version)（已 >= go$GO_VERSION，未写入 $GO_INSTALL_DIR）"
    return 0
  fi
  if [ "$SKIP_INSTALL" = "1" ]; then
    need "Go" "需要 go$GO_VERSION+；去掉 SKIP_INSTALL=1 或从 https://go.dev/dl/ 安装"
    return 1
  fi
  confirm_install "Go $GO_VERSION" || { skip "Go" "用户选择跳过"; return 0; }
  local arch tarball url tmp
  arch="$(machine_goarch)" || { need "Go" "不支持的 CPU: $(uname -m)"; return 1; }
  tarball="go${GO_VERSION}.linux-${arch}.tar.gz"
  url="https://go.dev/dl/${tarball}"
  step "安装 Go $GO_VERSION ($arch) → $GO_INSTALL_DIR"
  pkg_install curl ca-certificates tar || true
  have curl || { need "curl" "安装 Go 需要 curl"; return 1; }
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' RETURN
  curl -fsSL "$url" -o "$tmp/$tarball"
  sudo rm -rf "$GO_INSTALL_DIR"
  sudo tar -C /usr/local -xzf "$tmp/$tarball"
  export GOROOT="$GO_INSTALL_DIR"
  export PATH="$GO_INSTALL_DIR/bin:$PATH"
  go version
}

install_go_shell_path() {
  local go_profile="/etc/profile.d/monitor-go.sh"
  if ! have sudo; then
    need "Go PATH" "无 sudo，请手动: export PATH=$GO_INSTALL_DIR/bin:\$PATH"
    return 0
  fi
  sudo tee "$go_profile" >/dev/null <<EOF
# Go toolchain (monitor setup-linux.sh)
export GOROOT="${GO_INSTALL_DIR}"
case ":\${PATH}:" in
  *:"${GO_INSTALL_DIR}/bin":*) ;;
  *) export PATH="${GO_INSTALL_DIR}/bin:\${PATH}" ;;
esac
EOF
  sudo chmod 644 "$go_profile"
  # 非 login 的交互 bash（面板终端等）不会读 /etc/profile，需从 bash.bashrc 引入
  if [ -f /etc/bash.bashrc ] && ! sudo grep -q 'profile.d/monitor-go.sh' /etc/bash.bashrc 2>/dev/null; then
    sudo tee -a /etc/bash.bashrc >/dev/null <<'BASHRC'

# monitor setup-linux.sh — Go PATH for interactive shells
[ -f /etc/profile.d/monitor-go.sh ] && . /etc/profile.d/monitor-go.sh
BASHRC
  fi
  skip "Go PATH" "已写入 $go_profile（login shell）及 /etc/bash.bashrc（交互 shell）"
}

apply_go_path() {
  if [ -f /etc/profile.d/monitor-go.sh ]; then
    # shellcheck source=/etc/profile.d/monitor-go.sh
    . /etc/profile.d/monitor-go.sh
  else
    export GOROOT="$GO_INSTALL_DIR"
    export PATH="$GO_INSTALL_DIR/bin:$PATH"
  fi
}

grep_export_line() {
  local key="$1" file="$2"
  [ -f "$file" ] || return 0
  grep -E "^export ${key}=" "$file" 2>/dev/null | head -1 || true
}

write_monitor_env() {
  local env_repo="$ROOT/scripts/linux/monitor.env"
  local env_system="/etc/monitor/monitor.env"
  local src old_token old_admin old_jwt old_pg dist_arch
  local influx_line admin_line jwt_line pg_line

  src="$env_system"
  [ -f "$src" ] || src="$env_repo"
  old_token="$(grep_export_line MONITOR_INFLUX_TOKEN "$src")"
  old_admin="$(grep_export_line WEBSERVER_ADMIN_PASSWORD "$src")"
  old_jwt="$(grep_export_line WEBSERVER_JWT_SECRET "$src")"
  old_pg="$(grep_export_line MONITOR_POSTGRES_PASSWORD "$src")"

  dist_arch="$(dist_osarch)"
  influx_line="${old_token:-# export MONITOR_INFLUX_TOKEN=\"\"}"
  admin_line="${old_admin:-# export WEBSERVER_ADMIN_PASSWORD=\"\"}"
  jwt_line="${old_jwt:-# export WEBSERVER_JWT_SECRET=\"\"}"
  pg_line="${old_pg:-# export MONITOR_POSTGRES_PASSWORD=\"\"}"

  mkdir -p "$(dirname "$env_repo")"
  cat >"$env_repo" <<EOF
# Monitor 环境变量 — 由 scripts/setup-linux.sh 生成
# 用法: set -a && source "$env_repo" && set +a

export MONITOR_ROOT="$ROOT"
export GOROOT="$GO_INSTALL_DIR"
export PATH="$GO_INSTALL_DIR/bin:\$PATH"
export CGO_ENABLED=0
export MONITOR_DIST_ARCH="$dist_arch"

# InfluxDB 初始化后填写 write token：
$influx_line

# Web 控制台：
$admin_line
$jwt_line

# 可选：
$pg_line
EOF

  if have sudo; then
    sudo mkdir -p /etc/monitor
    sudo cp "$env_repo" "$env_system"
    sudo chmod 644 "$env_system"
    sudo tee /etc/profile.d/monitor-env.sh >/dev/null <<'PROFILE'
# 需要登录 shell 自动加载时: export MONITOR_ENV_AUTO=1
if [ -f /etc/monitor/monitor.env ] && [ -n "${MONITOR_ENV_AUTO:-}" ]; then
  set -a
  # shellcheck source=/etc/monitor/monitor.env
  . /etc/monitor/monitor.env
  set +a
fi
PROFILE
    sudo chmod 644 /etc/profile.d/monitor-env.sh
    skip "环境变量" "已写入 $env_system（及仓库内 $env_repo）"
  else
    need "环境变量" "无 sudo，仅写入 $env_repo"
  fi
}

source_monitor_env() {
  local f="$ROOT/scripts/linux/monitor.env"
  [ -f /etc/monitor/monitor.env ] && f="/etc/monitor/monitor.env"
  [ -f "$f" ] || return 0
  set -a
  # shellcheck source=/dev/null
  . "$f"
  set +a
}

step "仓库 $ROOT"
step "检测本机端口"
show_port 5432 "PostgreSQL" && pg_up=1 || pg_up=0
show_port 8086 "InfluxDB" && influx_up=1 || influx_up=0
show_port 9500 "Collector gRPC" || true
show_port 8090 "webserver" || true
show_port 9510 "Agent Telegraf 接收" || true

pg_installed=0
if have psql || have postgres || have pg_ctl || svc_exists postgresql || svc_exists postgresql-16 || [ "$pg_up" = 1 ]; then
  pg_installed=1
fi

influx_running=0
if pgrep -x influxd >/dev/null 2>&1 || svc_active influxdb || svc_active influxdb2; then
  influx_running=1
fi
influx_installed=0
if have influxd || svc_exists influxdb || svc_exists influxdb2 || [ "$influx_up" = 1 ] || [ "$influx_running" = 1 ]; then
  influx_installed=1
fi

telegraf_running=0
if pgrep -x telegraf >/dev/null 2>&1 || svc_active telegraf; then
  telegraf_running=1
fi
telegraf_installed=0
if have telegraf || svc_exists telegraf || [ "$telegraf_running" = 1 ]; then
  telegraf_installed=1
fi

printf '\n  PostgreSQL  安装=%s  端口5432=%s\n' "$pg_installed" "$pg_up"
printf '  InfluxDB    安装=%s  端口8086=%s  进程/服务=%s\n' "$influx_installed" "$influx_up" "$influx_running"
printf '  Telegraf    安装=%s  进程运行=%s\n' "$telegraf_installed" "$telegraf_running"

step "Go"
ensure_go || true
install_go_shell_path
apply_go_path
write_monitor_env
source_monitor_env
have go && go version

if ! have protoc; then
  if confirm_install "protoc"; then
    step "安装 protoc"
    pkg_install protobuf-compiler || true
  fi
fi
have protoc && protoc --version

step "PostgreSQL"
if [ "$pg_up" = 1 ]; then
  skip "PostgreSQL" "端口 5432 已在监听，不安装也不重启"
elif [ "$pg_installed" = 1 ]; then
  skip "PostgreSQL 安装" "本机已安装"
  if have systemctl; then
    sudo systemctl start postgresql 2>/dev/null || sudo systemctl start postgresql-16 2>/dev/null || true
  fi
  sleep 1
  if port_up 5432; then skip "PostgreSQL" "端口 5432 现已监听"
  else need "PostgreSQL" "已安装但 5432 仍未监听"
  fi
else
  if confirm_install "PostgreSQL"; then
    pkg_install postgresql postgresql-contrib || true
    if have systemctl; then
      sudo systemctl enable --now postgresql 2>/dev/null || sudo systemctl enable --now postgresql-16 || true
    fi
  fi
  need "PostgreSQL" "确认用户/库可用。开发常用 postgres 用户、库 postgres"
fi

step "InfluxDB"
# Do not start influxd here; server/start.sh owns :8086 (systemd or nohup).
if [ "$influx_up" = 1 ] || [ "$influx_running" = 1 ]; then
  skip "InfluxDB" "端口 8086 或 influxd 已在运行（token 异常时可先 stop 再 server/start.sh）"
elif [ "$influx_installed" = 1 ]; then
  skip "InfluxDB 安装" "本机已有 influxd；用 scripts/linux/server/start.sh 启动"
  if have systemctl && { svc_active influxdb || svc_active influxdb2; }; then
    need "InfluxDB" "systemd 服务已在跑；server/start.sh 会尝试拉起 :8086"
  fi
else
  if [ "$SKIP_INSTALL" = "1" ]; then
    skip "InfluxDB" "SKIP_INSTALL=1"
  elif have apt-get; then
    if confirm_install "InfluxDB"; then
      step "安装 InfluxDB 2（官方源，非 Docker）"
      curl -fsSL https://repos.influxdata.com/influxdata-archive.key | sudo gpg --dearmor -o /usr/share/keyrings/influxdata-archive.gpg
      echo "deb [signed-by=/usr/share/keyrings/influxdata-archive.gpg] https://repos.influxdata.com/debian stable main" | sudo tee /etc/apt/sources.list.d/influxdata.list
      sudo apt-get update
      sudo DEBIAN_FRONTEND=noninteractive apt-get install -y influxdb2 || true
      sudo systemctl enable influxdb 2>/dev/null || sudo systemctl enable influxdb2 2>/dev/null || true
    fi
    need "InfluxDB" "已安装未启动；初始化与启动见 scripts/linux/server/start.sh"
  else
    need "InfluxDB" "按 https://docs.influxdata.com/influxdb/v2/install/ 安装 influxd，再用 server/start.sh 启动 :8086"
  fi
fi

step "Telegraf"
if [ "$telegraf_running" = 1 ]; then
  skip "Telegraf" "进程或服务已在运行，不安装也不重复启动"
elif [ "$telegraf_installed" = 1 ]; then
  skip "Telegraf 安装" "本机已有 telegraf（采集应在 Agent 起来后再启动）"
else
  if confirm_install "Telegraf"; then
    if install_telegraf; then
      # 官方 deb/rpm 的 postinst 会自动 `systemctl enable --now telegraf`，跑的是默认配置
      # /etc/telegraf/telegraf.conf：既没有 run-linux.sh 注入的 MONITOR_* 环境变量
      # （global_tags 与 buffer_directory 都依赖它们），也不带 --non-strict-env-handling。
      # 这里立即停用并禁止开机自启，真正的启动交给 scripts/linux/agent/start.sh。
      if have systemctl && systemctl list-unit-files --type=service --no-legend 2>/dev/null | awk '{print $1}' | grep -qx 'telegraf.service'; then
        sudo systemctl disable --now telegraf >/dev/null 2>&1 || true
        step "Telegraf 默认服务已停用（改用 Telegraf/telegraf-linux.conf，由 scripts/linux/agent/start.sh 启动）"
      fi
    else
      need "Telegraf" "安装失败，请手动从 https://portal.influxdata.com/downloads/ 安装"
    fi
  fi
fi

step "编译"
source_monitor_env
: "${CGO_ENABLED:=0}"
: "${MONITOR_DIST_ARCH:=$(dist_osarch)}"
export CGO_ENABLED
mkdir -p "$ROOT/dist/$MONITOR_DIST_ARCH"
# 必须显式指定目标平台，不能靠宿主默认值：本脚本可以在 Windows 的 Git Bash 里跑，
# 那样 `go build` 会产出 Windows PE 文件（MZ 头）却被写进 dist/linux-amd64/，
# 拷到 Linux 上才在 systemd 里报 `Exec format error`。CGO_ENABLED=0 是硬约束（AGENT.md R9）。
BUILD_GOOS=linux
BUILD_GOARCH="$(dist_goarch "$MONITOR_DIST_ARCH")"
export GOOS="$BUILD_GOOS" GOARCH="$BUILD_GOARCH"
step "目标平台：${BUILD_GOOS}/${BUILD_GOARCH}（产物目录 dist/$MONITOR_DIST_ARCH）"
( cd "$ROOT/client" && go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/$MONITOR_DIST_ARCH/monitor-agent" ./cmd/monitor-agent )
( cd "$ROOT/server" && go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/$MONITOR_DIST_ARCH/collector" ./cmd/collector )
( cd "$ROOT/webserver" && go build -trimpath -ldflags "-s -w" -o "$ROOT/dist/$MONITOR_DIST_ARCH/webserver" ./cmd/webserver )
# 构建后自检：格式不对立即失败，不要把「跑不起来」留到部署现场。
for bin in monitor-agent collector webserver; do
  verify_elf "$ROOT/dist/$MONITOR_DIST_ARCH/$bin" "$bin" || exit 1
done
step "产物格式校验通过（ELF ${BUILD_GOARCH}）"

step "端口复查"
show_port 5432 "PostgreSQL" || true
show_port 8086 "InfluxDB" || true

echo
echo "完成。二进制在 dist/${MONITOR_DIST_ARCH:-$(dist_osarch)}/"
echo "Go: 新开终端或执行  source /etc/profile.d/monitor-go.sh  后 go version 应可用"
echo "Monitor: set -a && source /etc/monitor/monitor.env && set +a"
echo "1. ./scripts/linux/server/start.sh   (PG + Influx + Collector + webserver；不含 pnpm dev)"
echo "2. InfluxDB 首次 :8086 初始化 org=hkc bucket=bucket，在 monitor.env 中设置 MONITOR_INFLUX_TOKEN"
echo "3. ./scripts/linux/agent/start.sh"
