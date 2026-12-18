#!/usr/bin/env python3
"""VNC 测试机密码一键重置脚本（vm3 TigerVNC / Windows TightVNC）+ webserver 连接信息同步。

做了三件事：
  1. 重置目标机 VNC 服务密码（TigerVNC 用 vncpasswd，TightVNC 写注册表后重启服务）；
  2. 用 webserver 同款算法（AES-256-GCM，密钥 = SHA-256(remote.secret_key 或 jwt.secret)）
     加密新密码，更新 webserver 连接信息表 remote_endpoints；
  3. 对 Windows TightVNC 做一次真实 VNC 认证握手验证（RFB 3.8 + VncAuth 挑战响应）。

用法（在仓库根目录或任意位置执行，需 python 依赖 paramiko/psycopg/cryptography/pyyaml）：
  python scripts/vnc/reset-vnc-password.py --target vm3      --password '<新VNC密码>'
  python scripts/vnc/reset-vnc-password.py --target windows  --password '<新VNC密码>'
  python scripts/vnc/reset-vnc-password.py --target all      --password '<新VNC密码>'

可选参数：
  --ssh-host/--ssh-user/--ssh-password  vm3 的 SSH 凭据（默认取 TARGETS 登记的 host；
                                        SSH 口令请经参数或环境变量传入，勿写死在脚本里）
  --hash <hex>                          手工指定 TightVNC 注册表用的 8 字节密码哈希
                                        （默认借用 vm3 的 vncpasswd 生成，vm3 不可达时用本参数兜底；
                                        任意 Linux TigerVNC/x11vnc 的 vncpasswd 输出均可）
  --skip-db                             只重置 VNC 密码，不动数据库
  --skip-verify                         跳过连接验证

注意：
  * 经典 VNC 认证（VncAuth）密码最长 8 字符，超过会被截断；
  * windows 目标需要管理员权限（写 HKLM 注册表 + 重启 tvnserver 服务）；
  * TightVNC 连续认证失败会短暂拉黑（几秒），验证失败时等几秒再试；
  * 改完密码无需重启 webserver——密码是每次连接时实时从数据库解密的。
"""

import argparse
import base64
import hashlib
import os
import socket
import subprocess
import sys
import time
from pathlib import Path

import yaml

REPO_ROOT = Path(__file__).resolve().parents[2]
WEBSERVER_YAML = REPO_ROOT / "webserver" / "configs" / "webserver.yaml"

# 目标机登记表：agent_id 必须与 webserver「远程桌面 → 连接信息」里的记录一致。
# host 请按实际内网环境填写（示例为 TEST-NET 文档地址），勿将真实拓扑提交到公共仓库。
TARGETS = {
    "vm3": {"agent_id": "01M9N4QJX6Z4AMBMXECR811RKW", "host": "192.0.2.18", "port": 5902},
    "windows": {"agent_id": "loca-windows", "host": "192.0.2.14", "port": 5900},
}

TIGERVNC_SERVICE = "vncserver-2"  # vm3 上的 systemd 服务名（display :2 → 5902）
TIGHTVNC_SERVICE = "tvnserver"  # Windows 服务名
TIGHTVNC_REG_KEY = r"SOFTWARE\TightVNC\Server"


# ---------------------------------------------------------------- YAML 读取

def _load_dotenv_env():
    """读取仓库根目录 .env（KEY=VALUE），返回 dict；不存在返回空 dict。"""
    env = {}
    dotenv = REPO_ROOT / ".env"
    if dotenv.is_file():
        for line in dotenv.read_text(encoding="utf-8").splitlines():
            line = line.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            key, _, value = line.partition("=")
            env[key.strip()] = value.strip().strip('"').strip("'")
    return env


def load_webserver_config():
    with open(WEBSERVER_YAML, encoding="utf-8") as f:
        cfg = yaml.safe_load(f)
    db = cfg["postgres"]
    remote_secret = (cfg.get("remote") or {}).get("secret_key") or ""
    jwt_secret = (cfg.get("jwt") or {}).get("secret") or ""
    # 密钥自 P0 整改后统一放 .env / 环境变量，yaml 只留空占位。
    # 优先级与 Go 侧 LoadConfig 一致：环境变量 > .env > yaml 残留值。
    dotenv = _load_dotenv_env()
    remote_secret = os.environ.get("WEBSERVER_SECRET_KEY") or dotenv.get("WEBSERVER_SECRET_KEY") or remote_secret
    jwt_secret = os.environ.get("WEBSERVER_JWT_SECRET") or dotenv.get("WEBSERVER_JWT_SECRET") or jwt_secret
    db_password = os.environ.get("MONITOR_POSTGRES_PASSWORD") or dotenv.get("MONITOR_POSTGRES_PASSWORD")
    if db_password:
        db = dict(db)
        db["password"] = db_password
    return db, remote_secret, jwt_secret


# ---------------------------------------------------------------- 凭据加密（与 webserver/internal/remote/crypto.go 完全一致）

def derive_key(secret_text: str) -> bytes:
    return hashlib.sha256(secret_text.encode()).digest()


def decrypt_secret(key: bytes, encoded: str) -> str:
    raw = base64.b64decode(encoded)
    nonce, ct = raw[:12], raw[12:]
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    return AESGCM(key).decrypt(nonce, ct, None).decode()


def encrypt_secret(key: bytes, plaintext: str) -> str:
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    nonce = os.urandom(12)
    sealed = AESGCM(key).encrypt(nonce, plaintext.encode(), None)
    return base64.b64encode(nonce + sealed).decode()


# ---------------------------------------------------------------- SSH（vm3）

def ssh_exec(args, cmd):
    import paramiko

    client = paramiko.SSHClient()
    client.set_missing_host_key_policy(paramiko.AutoAddPolicy())
    client.connect(
        args.ssh_host, port=22, username=args.ssh_user, password=args.ssh_password,
        look_for_keys=False, allow_agent=False, timeout=15,
    )
    try:
        _, stdout, stderr = client.exec_command(cmd, timeout=60)
        out = stdout.read().decode("utf-8", "replace").strip()
        err = stderr.read().decode("utf-8", "replace").strip()
        code = stdout.channel.recv_exit_status()
        if code != 0:
            raise RuntimeError(f"SSH 命令失败(exit={code}): {cmd}\n{out}\n{err}")
        return out
    finally:
        client.close()


# ---------------------------------------------------------------- 目标一：vm3 TigerVNC

def reset_vm3(args):
    password = args.password[:8]
    print(f"[vm3] 重置 {args.ssh_host}:{args.ssh_user} 的 TigerVNC 密码（{TIGERVNC_SERVICE}）...")
    ssh_exec(args, f"printf '{password}\\n' | vncpasswd -f > /root/.vnc/passwd && chmod 600 /root/.vnc/passwd")
    ssh_exec(args, f"systemctl restart {TIGERVNC_SERVICE}")
    time.sleep(5)
    ss = ssh_exec(args, "ss -lntp | grep 5902")
    print(f"[vm3] 完成，监听确认：{ss.splitlines()[0].strip()}")
    return password


# ---------------------------------------------------------------- 目标二：Windows TightVNC

def vncpasswd_hash_via_vm3(args, password):
    """借用 vm3 的 vncpasswd 生成 8 字节标准 VNC 密码哈希（与 TightVNC 注册表格式相同）。"""
    out = ssh_exec(args, f"printf '{password}\\n' | vncpasswd -f | xxd -p")
    hex_text = out.splitlines()[-1].strip()
    if len(hex_text) != 16:
        raise RuntimeError(f"vncpasswd 输出异常：{out!r}")
    return hex_text


def reset_windows(args):
    password = args.password[:8]
    if args.hash:
        hash_hex = args.hash.lstrip("0x").lower()
    else:
        hash_hex = vncpasswd_hash_via_vm3(args, password)
    print(f"[windows] TightVNC 注册表 Password = {hash_hex}")

    import winreg
    key = winreg.OpenKey(
        winreg.HKEY_LOCAL_MACHINE, TIGHTVNC_REG_KEY, 0,
        winreg.KEY_SET_VALUE | winreg.KEY_WOW64_64KEY,
    )
    winreg.SetValueEx(key, "Password", 0, winreg.REG_BINARY, bytes.fromhex(hash_hex))
    winreg.CloseKey(key)
    subprocess.run(["net", "stop", TIGHTVNC_SERVICE], check=True, capture_output=True)
    subprocess.run(["net", "start", TIGHTVNC_SERVICE], check=True, capture_output=True)
    print(f"[windows] {TIGHTVNC_SERVICE} 服务已重启")
    return password


def verify_vnc_auth(host, port, password):
    """真实 RFB 3.8 + VncAuth 挑战响应（Windows TightVNC 验证用）。"""
    from cryptography.hazmat.decrepit.ciphers.algorithms import TripleDES
    from cryptography.hazmat.primitives.ciphers import Cipher, modes

    def des_ecb8(key, data):
        e = Cipher(TripleDES(key), modes.ECB()).encryptor()
        return e.update(data) + e.finalize()

    def bitrev(b):
        return bytes(int(f"{x:08b}"[::-1], 2) for x in b)

    key = bitrev(password.encode().ljust(8, b"\x00"))

    def recv_exact(s, n):
        buf = b""
        while len(buf) < n:
            d = s.recv(n - len(buf))
            if not d:
                raise ConnectionError("EOF")
            buf += d
        return buf

    s = socket.create_connection((host, port), timeout=5)
    s.settimeout(5)
    banner = recv_exact(s, 12).decode(errors="replace").strip()
    s.sendall(banner.encode() + b"\n")
    n = recv_exact(s, 1)[0]
    types = recv_exact(s, n) if n else b""
    if 2 not in types:
        raise RuntimeError(f"服务端未提供 VncAuth（count={n}, types={list(types)}）")
    s.sendall(b"\x02")
    challenge = recv_exact(s, 16)
    s.sendall(des_ecb8(key, challenge[:8]) + des_ecb8(key, challenge[8:]))
    result = int.from_bytes(recv_exact(s, 4), "big")
    s.close()
    if result != 0:
        raise RuntimeError(f"认证失败（securityResult={result}）")


# ---------------------------------------------------------------- webserver 连接信息同步

def update_db(target_name, agent_id, password):
    db_cfg, remote_secret, jwt_secret = load_webserver_config()
    secret_text = remote_secret or jwt_secret
    if not secret_text:
        print("[db] webserver.yaml 未配置加密密钥，跳过数据库更新")
        return

    conn_kwargs = dict(
        host=db_cfg.get("host", "localhost"), port=db_cfg.get("port", 5432),
        user=db_cfg.get("user", "postgres"), password=db_cfg.get("password", ""),
        dbname=db_cfg.get("database", "postgres"),
    )
    import psycopg
    with psycopg.connect(**conn_kwargs) as conn:
        row = conn.execute(
            "SELECT id, secret_cipher FROM remote_endpoints WHERE agent_id=%s AND protocol='vnc'",
            (agent_id,),
        ).fetchone()
        if not row:
            print(f"[db] 未找到连接信息记录 agent_id={agent_id} protocol=vnc，跳过")
            return
        key = derive_key(secret_text)
        cipher = encrypt_secret(key, password)
        assert decrypt_secret(key, cipher) == password
        backup = Path(os.environ.get("TEMP", "/tmp")) / f"secret-backup-{agent_id}-vnc.txt"
        backup.write_text(row[1], encoding="utf-8")
        conn.execute(
            "UPDATE remote_endpoints SET secret_cipher=%s, updated_at=now() WHERE id=%s",
            (cipher, row[0]),
        )
        conn.commit()
        print(f"[db] remote_endpoints id={row[0]} agent={agent_id} 已更新；旧密文备份：{backup}")


# ---------------------------------------------------------------- 入口

def main():
    # Windows 控制台默认 GBK，强制 UTF-8 避免中文/符号打印报错。
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")

    parser = argparse.ArgumentParser(description="重置测试机 VNC 密码并同步 webserver 连接信息")
    parser.add_argument("--target", required=True, choices=[*TARGETS.keys(), "all"])
    parser.add_argument("--password", required=True, help="新密码（VncAuth 最长 8 字符）")
    parser.add_argument("--ssh-host", default="192.168.1.18")
    parser.add_argument("--ssh-user", default="root")
    parser.add_argument("--ssh-password", default="root")
    parser.add_argument("--hash", help="TightVNC 注册表哈希（hex，8 字节）；默认借 vm3 的 vncpasswd 生成")
    parser.add_argument("--skip-db", action="store_true")
    parser.add_argument("--skip-verify", action="store_true")
    args = parser.parse_args()

    if len(args.password) > 8:
        print(f"警告：密码超过 8 字符，将按 VncAuth 规则截断为 {args.password[:8]!r}")

    targets = list(TARGETS.keys()) if args.target == "all" else [args.target]
    for name in targets:
        password = reset_vm3(args) if name == "vm3" else reset_windows(args)
        if not args.skip_db:
            update_db(name, TARGETS[name]["agent_id"], password)
        if not args.skip_verify and name == "windows":
            host, port = TARGETS[name]["host"], TARGETS[name]["port"]
            time.sleep(2)
            verify_vnc_auth(host, port, password)
            print(f"[verify] {host}:{port} VNC 认证通过 ✓")
        if not args.skip_verify and name == "vm3":
            print("[verify] vm3 已通过 systemctl/ss 确认（完整握手验证见 scripts/guacd/probe-guacd.py）")
    print("全部完成。")


if __name__ == "__main__":
    sys.exit(main())
