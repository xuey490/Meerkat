# VNC 测试机密码重置

一键重置测试机 VNC 密码，并同步 webserver「远程桌面 → 连接信息」里存的密码
（`remote_endpoints.secret_cipher`，AES-256-GCM，与 `webserver/internal/remote/crypto.go` 同款算法）。

## 用法

```bash
# vm3（TigerVNC display :2，端口 5902）
python scripts/vnc/reset-vnc-password.py --target vm3 --password 123456

# 本机 Windows（TightVNC，端口 5900）——需要管理员终端
python scripts/vnc/reset-vnc-password.py --target windows --password 123456

# 两台一起
python scripts/vnc/reset-vnc-password.py --target all --password 123456
```

可选参数：

| 参数 | 说明 |
| --- | --- |
| `--ssh-host/--ssh-user/--ssh-password` | vm3 的 SSH 凭据，默认 `192.168.1.18` / `root` / `root` |
| `--hash <hex>` | 手工指定 TightVNC 注册表用的 8 字节哈希（默认借 vm3 的 `vncpasswd -f` 生成；vm3 不可达时，用任意 Linux 机器的 `printf 'xxx' \| vncpasswd -f \| xxd -p` 生成后传入） |
| `--skip-db` | 只重置 VNC 服务密码，不动数据库 |
| `--skip-verify` | 跳过认证验证 |

## 注意

- 经典 VNC 认证（VncAuth）**密码最长 8 字符**，超长会被截断。
- `windows` 目标需要**管理员权限**（写 `HKLM\SOFTWARE\TightVNC\Server\Password` + 重启 `tvnserver` 服务）。
- TightVNC 连续认证失败会短暂拉黑连接（几秒）；验证失败等几秒再试。
- 改完密码**无需重启 webserver**——密码每次连接时实时从数据库解密。
- vm3 的 VNC 服务是 systemd 的 `vncserver-2`（display `:2` → 端口 5902），改密码后脚本会自动重启该服务。

## 依赖

`paramiko`、`psycopg`、`cryptography`、`pyyaml`、`xxd`（vm3 上，Ubuntu 自带）。

## 排查工具

- guacd 握手探测：`python3 scripts/guacd/probe-guacd.py vnc`（在 guacd 所在机执行）
- 更多排障对照：`README.md` 12.6
