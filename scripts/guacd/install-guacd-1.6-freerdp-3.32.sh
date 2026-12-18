#!/usr/bin/env bash
#
# Idempotent native installer for:
#   - FreeRDP 3.32.1
#   - Apache Guacamole Server / guacd 1.6.0
#
# Supported systems: Debian / Ubuntu with systemd.
#
# Usage:
#   sudo bash install-guacd-1.6-freerdp-3.32.sh
#   sudo PORT=4822 BIND_ADDRESS=0.0.0.0 \
#     RECORD_DIR=/opt/monitor/guac-recordings \
#     bash install-guacd-1.6-freerdp-3.32.sh
#
# Re-running is safe. A component is skipped only after its version, libraries,
# and protocol plugins pass validation.

set -Eeuo pipefail

FREERDP_VERSION="${FREERDP_VERSION:-3.32.1}"
GUAC_VERSION="${GUAC_VERSION:-1.6.0}"
PREFIX="${PREFIX:-/usr/local}"
SOURCE_DIR="${SOURCE_DIR:-/usr/local/src}"
PORT="${PORT:-4822}"
BIND_ADDRESS="${BIND_ADDRESS:-0.0.0.0}"
RECORD_DIR="${RECORD_DIR:-/opt/monitor/guac-recordings}"

FREERDP_ARCHIVE="freerdp-${FREERDP_VERSION}.tar.gz"
FREERDP_BASE_URL="https://pub.freerdp.com/releases"
GUAC_ARCHIVE="guacamole-server-${GUAC_VERSION}.tar.gz"
GUAC_PRIMARY_URL="https://downloads.apache.org/guacamole/${GUAC_VERSION}/source"
GUAC_ARCHIVE_URL="https://archive.apache.org/dist/guacamole/${GUAC_VERSION}/source"

export PATH="${PREFIX}/sbin:${PREFIX}/bin:${PATH}"
export PKG_CONFIG_PATH="${PREFIX}/lib/pkgconfig:${PREFIX}/lib64/pkgconfig:${PREFIX}/lib/x86_64-linux-gnu/pkgconfig:${PKG_CONFIG_PATH:-}"
export LD_LIBRARY_PATH="${PREFIX}/lib:${PREFIX}/lib64:${PREFIX}/lib/x86_64-linux-gnu:${LD_LIBRARY_PATH:-}"

log() {
    printf '\n[%s] %s\n' "$(date '+%H:%M:%S')" "$*"
}

die() {
    printf 'ERROR: %s\n' "$*" >&2
    exit 1
}

on_error() {
    local code=$?
    printf '\nInstallation failed at line %s (exit %s).\n' "${BASH_LINENO[0]}" "$code" >&2
    if command -v systemctl >/dev/null 2>&1; then
        journalctl -u guacd -n 30 --no-pager 2>/dev/null || true
    fi
    exit "$code"
}
trap on_error ERR

require_root() {
    [ "$(id -u)" -eq 0 ] || die 'Run this script as root (sudo bash ...).'
    command -v apt-get >/dev/null 2>&1 ||
        die 'Only Debian/Ubuntu (apt-get) is currently supported.'
    command -v systemctl >/dev/null 2>&1 ||
        die 'systemd is required.'
}

version_ge() {
    dpkg --compare-versions "$1" ge "$2"
}

download_verified() {
    local url=$1
    local checksum_url=$2
    local output=$3
    local checksum_file="${output}.sha256"
    local expected actual

    if ! curl --fail --location --retry 4 --retry-delay 2 \
        --connect-timeout 15 -o "$output" "$url"; then
        return 1
    fi
    if ! curl --fail --location --retry 4 --retry-delay 2 \
        --connect-timeout 15 -o "$checksum_file" "$checksum_url"; then
        return 1
    fi

    expected=$(grep -Eo '[[:xdigit:]]{64}' "$checksum_file" | head -n 1 | tr 'A-F' 'a-f')
    if [ -z "$expected" ]; then
        printf 'No SHA-256 value found in %s\n' "$checksum_url" >&2
        return 1
    fi
    actual=$(sha256sum "$output" | awk '{print $1}')
    if [ "$actual" != "$expected" ]; then
        printf 'SHA-256 mismatch for %s: expected %s, got %s\n' \
            "$(basename "$output")" "$expected" "$actual" >&2
        return 1
    fi
    printf 'Verified SHA-256: %s\n' "$actual"
}

download_guac_verified() {
    local output=$1
    if download_verified \
        "${GUAC_PRIMARY_URL}/${GUAC_ARCHIVE}" \
        "${GUAC_PRIMARY_URL}/${GUAC_ARCHIVE}.sha256" \
        "$output"; then
        return
    fi

    log 'Primary Apache mirror unavailable; retrying the Apache archive'
    if ! download_verified \
        "${GUAC_ARCHIVE_URL}/${GUAC_ARCHIVE}" \
        "${GUAC_ARCHIVE_URL}/${GUAC_ARCHIVE}.sha256" \
        "$output"; then
        die 'Unable to download and verify Guacamole Server from Apache mirrors.'
    fi
}

freerdp_installed_version() {
    pkg-config --modversion freerdp3 2>/dev/null || true
}

find_rdp_plugin() {
    find "${PREFIX}/lib" "${PREFIX}/lib64" \
        -maxdepth 3 -type f -name 'libguac-client-rdp.so*' \
        -print -quit 2>/dev/null || true
}

find_vnc_plugin() {
    find "${PREFIX}/lib" "${PREFIX}/lib64" \
        -maxdepth 3 -type f -name 'libguac-client-vnc.so*' \
        -print -quit 2>/dev/null || true
}

guacd_binary() {
    if [ -x "${PREFIX}/sbin/guacd" ]; then
        printf '%s\n' "${PREFIX}/sbin/guacd"
    else
        command -v guacd 2>/dev/null || true
    fi
}

guacd_installed_version() {
    local binary
    binary=$(guacd_binary)
    [ -n "$binary" ] || return 0
    "$binary" -v 2>&1 |
        grep -Eo '[0-9]+\.[0-9]+\.[0-9]+' |
        head -n 1 || true
}

freerdp_is_valid() {
    local version
    version=$(freerdp_installed_version)
    [ -n "$version" ] || return 1
    version_ge "$version" "$FREERDP_VERSION" || return 1
    ldconfig -p 2>/dev/null | grep -q 'libfreerdp3\.so' || return 1
}

guacd_is_valid() {
    local version rdp_plugin vnc_plugin
    version=$(guacd_installed_version)
    [ -n "$version" ] || return 1
    version_ge "$version" "$GUAC_VERSION" || return 1

    rdp_plugin=$(find_rdp_plugin)
    vnc_plugin=$(find_vnc_plugin)
    [ -n "$rdp_plugin" ] && [ -n "$vnc_plugin" ] || return 1
    ldd "$rdp_plugin" 2>/dev/null | grep -q 'libfreerdp3\.so' || return 1
}

install_dependencies() {
    log 'Installing build dependencies'
    export DEBIAN_FRONTEND=noninteractive
    apt-get update
    apt-get install -y --no-install-recommends \
        build-essential autoconf automake cmake ninja-build libtool-bin \
        pkg-config curl ca-certificates tar gzip python3 \
        libcairo2-dev libjpeg-dev libpng-dev uuid-dev \
        libavcodec-dev libavformat-dev libavutil-dev libswscale-dev \
        libpango1.0-dev libssh2-1-dev libssl-dev \
        libtelnet-dev libvncserver-dev libwebsockets-dev \
        libpulse-dev libvorbis-dev libwebp-dev \
        libx11-dev libxext-dev libxinerama-dev libxcursor-dev \
        libxdamage-dev libxfixes-dev libxkbfile-dev libxrandr-dev \
        libxi-dev libxrender-dev libxv-dev libxtst-dev \
        libwayland-dev libcups2-dev libusb-1.0-0-dev \
        libpcsclite-dev libasound2-dev libkrb5-dev \
        libpam0g-dev libsystemd-dev libudev-dev libdbus-1-dev
}

build_freerdp() {
    local archive="${SOURCE_DIR}/${FREERDP_ARCHIVE}"
    local source="${SOURCE_DIR}/freerdp-${FREERDP_VERSION}"
    local installed

    if freerdp_is_valid; then
        installed=$(freerdp_installed_version)
        log "FreeRDP ${installed} is already valid; skipping build"
        return
    fi

    log "Building FreeRDP ${FREERDP_VERSION}"
    mkdir -p "$SOURCE_DIR"
    if ! download_verified \
        "${FREERDP_BASE_URL}/${FREERDP_ARCHIVE}" \
        "${FREERDP_BASE_URL}/${FREERDP_ARCHIVE}.sha256" \
        "$archive"; then
        die 'Unable to download and verify FreeRDP.'
    fi

    rm -rf "$source" "${SOURCE_DIR}/FreeRDP-${FREERDP_VERSION}"
    tar -xzf "$archive" -C "$SOURCE_DIR"
    if [ ! -f "${source}/CMakeLists.txt" ] &&
        [ -f "${SOURCE_DIR}/FreeRDP-${FREERDP_VERSION}/CMakeLists.txt" ]; then
        source="${SOURCE_DIR}/FreeRDP-${FREERDP_VERSION}"
    fi
    [ -f "${source}/CMakeLists.txt" ] ||
        die "Unexpected FreeRDP archive layout: ${source}/CMakeLists.txt missing"

    cmake -S "$source" -B "${source}/build" -GNinja \
        -DCMAKE_BUILD_TYPE=Release \
        -DCMAKE_INSTALL_PREFIX="$PREFIX" \
        -DCMAKE_INSTALL_LIBDIR=lib \
        -DWITH_SERVER=OFF \
        -DWITH_SHADOW=OFF \
        -DWITH_PROXY=OFF \
        -DWITH_SAMPLE=OFF \
        -DWITH_MANPAGES=OFF \
        -DWITH_X11=OFF \
        -DWITH_WAYLAND=OFF
    cmake --build "${source}/build" --parallel "$(nproc)"
    cmake --install "${source}/build"
    ldconfig

    freerdp_is_valid ||
        die 'FreeRDP post-install validation failed (version or libfreerdp3.so missing).'
    log "FreeRDP $(freerdp_installed_version) validated"
}

build_guacd() {
    local archive="${SOURCE_DIR}/${GUAC_ARCHIVE}"
    local source="${SOURCE_DIR}/guacamole-server-${GUAC_VERSION}"
    local configure_log="${SOURCE_DIR}/guacamole-server-${GUAC_VERSION}.configure.log"
    local installed

    if guacd_is_valid; then
        installed=$(guacd_installed_version)
        log "guacd ${installed} is already linked to FreeRDP 3; skipping build"
        return
    fi

    log "Building Apache Guacamole Server ${GUAC_VERSION}"
    mkdir -p "$SOURCE_DIR"
    download_guac_verified "$archive"

    rm -rf "$source"
    tar -xzf "$archive" -C "$SOURCE_DIR"
    [ -x "${source}/configure" ] ||
        die "Unexpected Guacamole archive layout: ${source}/configure missing"

    (
        cd "$source"
        ./configure \
            --prefix="$PREFIX" \
            --with-systemd-dir=/etc/systemd/system |
            tee "$configure_log"
    )

    grep -Eq 'freerdp[.[:space:]]+yes.*3' "$configure_log" ||
        die "Guacamole configure did not detect FreeRDP 3. See $configure_log"
    grep -Eq 'RDP[.[:space:]]+yes' "$configure_log" ||
        die "Guacamole configure did not enable RDP. See $configure_log"
    grep -Eq 'VNC[.[:space:]]+yes' "$configure_log" ||
        die "Guacamole configure did not enable VNC. See $configure_log"

    make -C "$source" -j"$(nproc)"
    make -C "$source" install
    ldconfig

    guacd_is_valid ||
        die 'guacd post-install validation failed (version, plugins, or FreeRDP 3 linkage).'
    log "guacd $(guacd_installed_version) and RDP/VNC plugins validated"
}

configure_service() {
    local binary unit_dir override
    binary=$(guacd_binary)
    [ -x "$binary" ] || die 'guacd binary not found after installation.'

    getent group guacd >/dev/null 2>&1 || groupadd --system guacd
    id guacd >/dev/null 2>&1 ||
        useradd --system --gid guacd --home-dir /var/lib/guacd \
            --create-home --shell /usr/sbin/nologin guacd

    install -d -o guacd -g guacd -m 0750 /var/lib/guacd
    install -d -o guacd -g guacd -m 0750 "$RECORD_DIR"

    if ! systemctl cat guacd.service >/dev/null 2>&1; then
        cat >/etc/systemd/system/guacd.service <<EOF
[Unit]
Description=Apache Guacamole Proxy Daemon
After=network.target

[Service]
Type=simple
ExecStart=${binary} -f -b ${BIND_ADDRESS} -l ${PORT}
Restart=on-failure
User=guacd
Group=guacd

[Install]
WantedBy=multi-user.target
EOF
    fi

    unit_dir=/etc/systemd/system/guacd.service.d
    override="${unit_dir}/99-monitor-modern.conf"
    mkdir -p "$unit_dir"
    # FreeRDP 做 NLA/TLS（CredSSP）时要在 $HOME/.config/freerdp 建证书库；guacd 以
    # guacd 用户运行时其 home 常常不可写（默认 /usr/sbin 或 /nonexistent），会导致
    # 开启 NLA 的 Windows 目标机连接报 guacd 769。固定给一个可写 HOME。
    install -d -o guacd -g guacd -m 0750 /var/lib/guacd
    cat >"$override" <<EOF
[Service]
Type=simple
PIDFile=
ExecStart=
ExecStart=${binary} -f -b ${BIND_ADDRESS} -l ${PORT}
User=guacd
Group=guacd
Environment=HOME=/var/lib/guacd
Restart=on-failure
EOF

    systemctl daemon-reload
    systemctl enable guacd.service >/dev/null
    systemctl restart guacd.service
}

wait_for_port() {
    local i
    for i in $(seq 1 20); do
        if ss -lnt | awk -v port=":${PORT}" '$4 ~ port "$" { found=1 } END { exit !found }'; then
            return
        fi
        sleep 1
    done
    systemctl status guacd.service --no-pager || true
    die "guacd did not listen on port ${PORT} within 20 seconds."
}

probe_protocols() {
    log 'Probing guacd RDP and VNC plugins'
    python3 - "$BIND_ADDRESS" "$PORT" <<'PY'
import socket
import sys

host = sys.argv[1]
if host in ("0.0.0.0", "::"):
    host = "127.0.0.1"
port = int(sys.argv[2])

def instruction(opcode, *args):
    fields = (opcode,) + args
    return (",".join(f"{len(value.encode())}.{value}" for value in fields) + ";").encode()

def probe(protocol):
    with socket.create_connection((host, port), timeout=5) as sock:
        sock.sendall(instruction("select", protocol))
        data = sock.recv(65536)
    if b".args," not in data and not data.startswith(b"4.args"):
        raise RuntimeError(f"{protocol}: expected args instruction, received {data[:160]!r}")
    print(f"  {protocol}: OK ({len(data)} bytes)")

for name in ("rdp", "vnc"):
    probe(name)
PY
}

final_checks() {
    local binary version rdp_plugin
    binary=$(guacd_binary)
    version=$(guacd_installed_version)
    rdp_plugin=$(find_rdp_plugin)

    [ -x "$binary" ] || die 'Final check: guacd binary missing.'
    version_ge "$version" "$GUAC_VERSION" ||
        die "Final check: guacd version $version is older than $GUAC_VERSION."
    freerdp_is_valid || die 'Final check: FreeRDP 3 validation failed.'
    [ -n "$rdp_plugin" ] || die 'Final check: RDP plugin missing.'
    ldd "$rdp_plugin" | grep -q 'libfreerdp3\.so' ||
        die 'Final check: RDP plugin is not linked to FreeRDP 3.'
    systemctl is-active --quiet guacd.service ||
        die 'Final check: guacd service is not active.'
    systemctl is-enabled --quiet guacd.service ||
        die 'Final check: guacd service is not enabled.'
    wait_for_port
    probe_protocols

    mkdir -p "${PREFIX}/share"
    cat >"${PREFIX}/share/monitor-guacd-versions" <<EOF
FreeRDP=${FREERDP_VERSION}
GuacamoleServer=${GUAC_VERSION}
InstalledAt=$(date --iso-8601=seconds)
EOF

    log 'Installation complete'
    printf '  guacd binary : %s\n' "$binary"
    printf '  guacd version: %s\n' "$version"
    printf '  FreeRDP      : %s\n' "$(freerdp_installed_version)"
    printf '  RDP plugin   : %s\n' "$rdp_plugin"
    printf '  Listen       : %s:%s\n' "$BIND_ADDRESS" "$PORT"
    printf '  Record dir   : %s\n' "$RECORD_DIR"
}

main() {
    require_root
    if freerdp_is_valid && guacd_is_valid; then
        log "FreeRDP $(freerdp_installed_version) and guacd $(guacd_installed_version) are already valid; skipping downloads and builds"
    else
        install_dependencies
        build_freerdp
        build_guacd
    fi
    configure_service
    wait_for_port
    final_checks
}

main "$@"
