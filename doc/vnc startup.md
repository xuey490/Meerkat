这是 vm3 上 VNC **服务端**的问题（TigerVNC 的 Xtigervnc 起不来），跟项目代码无关，但会直接卡住你的 VNC 链路。这个报错最常见的两个原因：**xstartup 执行完就退出（没有常驻桌面进程）** 或 **残留锁文件**。按顺序排查：

## 1. 先看日志（它会说真话）

```bash
tail -40 '/root/.vnc/vm3-virtual-machine:1.log'
```

典型错误对照：

| 日志特征 | 原因 |
| --- | --- |
| `Session startup via '/root/.vnc/xstartup' cleanly exited too early` | xstartup 里没有 `exec` 一个**常驻**桌面/窗口管理器，脚本跑完就退，Xtigervnc 判定会话死了 |
| `Cannot establish any listening sockets` / `Lock file` | `:1` 的残留锁没清 |
| `Could not init font path element` | 一般**无害**，别被它带偏 |

## 2. 最常见修复：给 xstartup 一个常驻桌面

`chmod 755` 只解决了执行权限，**内容不对照样退**。Ubuntu 24.04 + TigerVNC 推荐配 XFCE：

```bash
sudo apt install -y xfce4 xfce4-goodies dbus-x11

cat > ~/.vnc/xstartup <<'EOF'
#!/bin/sh
unset SESSION_MANAGER
unset DBUS_SESSION_BUS_ADDRESS
exec startxfce4
EOF
chmod +x ~/.vnc/xstartup
```

关键是 `exec startxfce4` 必须是**前台常驻进程**——如果你装的是 GNOME 就写 `exec gnome-session`，但 GNOME 在 VNC 下问题较多，XFCE 最省心。

## 3. 清残留锁再启动

```bash
vncserver -kill :1 2>/dev/null
rm -f /tmp/.X1-lock /tmp/.X11-unix/X1 ~/.vnc/*:1.pid
vncserver :1
```

成功标志：`ss -lntp | grep 5901` 能看到 Xtigervnc 监听。

## 4. 两个和项目配置直接相关的提醒

**端口**：`vncserver :1` 监听的是 **5901**（display 号 + 5900），不是 5900。所以服务器列表「连接信息」里这台机器的 **VNC 端口要填 5901**。

**地址**：guacd 就在 vm3 上，VNC server 也在 vm3 上——所以 VNC 的连接地址填 **`127.0.0.1`** 就行（guacd 连本机的 5901），**不需要**把 5901 对外网开放，还更安全。TigerVNC 新版默认 `-localhost yes` 只监听回环，正好符合这个拓扑，别去关它。

把 `tail -40` 那个日志的输出贴给我，如果上面两步没解决，日志里会给出确切原因。