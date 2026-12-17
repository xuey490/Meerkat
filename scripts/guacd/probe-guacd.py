#!/usr/bin/env python3
"""guacd 握手探测脚本（运维排查用）。

用途：在不启动 webserver 的前提下，独立验证 guacd 是否响应 Guacamole 协议的
握手第一步。它回答的问题是「guacd 本身是否工作正常」，与我们的 Go 代理无关：

  正常：收到 args 指令，形如 4.args,8.hostname,...;
  异常：无应答（插件加载失败、guacd 未就绪、端口被别的服务占用）

在 WSL 内执行：
    python3 /mnt/c/monitor/scripts/guacd/probe-guacd.py
    python3 /mnt/c/monitor/scripts/guacd/probe-guacd.py rdp vnc
"""

import socket
import sys

# HOST / PORT guacd 的监听地址。
HOST = "127.0.0.1"
PORT = 4822


def probe(protocol: str) -> bool:
    """对指定协议发一次 select，打印 guacd 的应答。

    参数 Parameters:
      - protocol (str): rdp / vnc 等协议名。

    返回 Returns:
      - ok (bool): 收到应答返回 True。
    """
    print(f"--- protocol={protocol} ---")
    try:
        sock = socket.create_connection((HOST, PORT), timeout=5)
    except OSError as exc:
        print(f"  连接失败: {exc}")
        return False

    # Guacamole 指令：每个字段是「字节长度.内容」，整条以分号结尾。
    instruction = f"6.select,{len(protocol)}.{protocol};"
    print(f"  发送: {instruction}")
    try:
        sock.sendall(instruction.encode())
    except OSError as exc:
        print(f"  发送失败: {exc}")
        sock.close()
        return False

    sock.settimeout(4)
    try:
        data = sock.recv(4096)
    except socket.timeout:
        print("  无应答（超时 4s）：guacd 未回复 args")
        sock.close()
        return False
    except OSError as exc:
        print(f"  读取失败: {exc}")
        sock.close()
        return False

    sock.close()
    if not data:
        print("  连接被对端关闭（收到 EOF，无数据）")
        return False
    print(f"  收到 {len(data)} 字节: {data[:400]!r}")
    return True


def main() -> int:
    """按命令行参数依次探测；全部成功返回 0。"""
    protocols = sys.argv[1:] or ["rdp", "vnc"]
    ok_count = sum(1 for protocol in protocols if probe(protocol))
    print(f"=== 成功 {ok_count}/{len(protocols)} ===")
    return 0 if ok_count == len(protocols) else 1


if __name__ == "__main__":
    sys.exit(main())
