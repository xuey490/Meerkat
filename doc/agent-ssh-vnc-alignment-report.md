# OpsMini 免 SSH 控制台原理分析与 Meerkat Agent 对齐评估报告

> Kubernetes 补充：Linux/Windows 接入机均可复用现有 hostctl exec；Linux 采用 Agent 优先、只读传输失败才 SSH 降级，
> Windows 经编码 PowerShell 执行本机 kubectl，不使用 Linux shell/SSH 降级。
> 集群变更结果未知时不重试，kubeadm 剧本仍限 Linux。原有 SSH/VNC/终端通道顺序保持不变。
> 具体部署与节点运维见 [Kubernetes 运维说明](k8s-operations.md)。

> 日期：2026-12-15  
> 范围：`opsmini-main` 代码分析、`192.168.1.18` 现场核验、Meerkat（`client/` + `server/` + `webserver/` + `web/`）现状评估与改造建议。  
> **实施状态（2026-12-15）**：P1（Linux Agent 本机 pty/exec 控制流 + webserver SSH 优先/Agent 降级终端）与 P2（进程/服务/文件/账户查询同一路由策略）已落地并通过静态验证；VNC 保持现状未改动。详见 §9。
> 结论先行：**OpsMini 根本没有使用 SSH**，它的「SSH 控制台」是面板进程在本机直接拉起 pty 的 Web 终端；我方 `monitor-agent` 在 Linux 上已经以 root 运行且已有 mTLS 长连接，**具备对齐条件**；VNC 建议**保持现有连接与控制不变**，Agent 侧仅作为后续可选的「TCP 隧道 / 临时 x11vnc」增强，不重写 RFB 服务端。

---

## 0. 结论摘要

| 问题                                         | 结论                                                                                                                                                                                                                           |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 为什么部署 OpsMini 没给 SSH 账号密码，登录后却能开「SSH 控制台」？ | 因为它不是 SSH 客户端。`install.sh` 把 OpsMini 注册为 **root 运行的 systemd 服务**；Web 登录用的是面板自己的账号 `opsmini`（随机初始密码写在 `.init_passwd`，JWT 鉴权），控制台通过 `creack/pty` 在**本机** `exec /bin/bash`。                                                     |
| 为什么能看到进程、服务、文件、账户？                         | 这些页面全部由 OpsMini 进程**直接读本机** `/proc`、`systemctl`、本地文件系统、`/etc/passwd` 等，不经过 SSH、不经过任何远程代理。                                                                                                                                    |
| 我方 agent 能否对齐？                             | **能，Linux 上可行性很高**。我方 `monitor-agent` 由安装脚本注册的 systemd 单元同样以 root 运行（现场已确认），并且已有 mTLS gRPC 长连接可复用；缺的是「本机 pty/exec 能力 + 控制通道 + webserver 侧路由」。                                                                                |
| 部署完 Linux 后能否直接获得「SSH 控制权」？                | **可以做到等价体验（免配置账号密码的 root 终端）**，但协议上不是 SSH，而是 Agent 控制通道 + 本机 pty。**路由原则：已配置并启用 SSH 的资产仍走 SSH（SSH 优先）；没有 SSH 配置时才降级为 Agent 本机 pty**。若必须使用真正的 SSH 协议（scp/端口转发等），需另走「Agent 隧道到本机 sshd」，且仍受系统账号约束。                               |
| VNC 能否也自动获取？                               | **分场景**：已有 VNC 服务（如 192.168.1.18 的 TigerVNC :2/5902）→ 现有 webserver native VNC 已可直连；Agent 可做隧道/托管临时 x11vnc 来免手填凭据，但需要 X11 桌面会话；**无桌面的 headless Linux 无法 VNC**；Wayland 复杂；Windows 保持现有 VNC/RDP。建议**保留现有 VNC 连接与控制**，VNC 增强放二期。 |



---

## 1. 现场核验（192.168.1.18）

通过 SSH 只读检查，结果如下：

| 项目           | 实测结果                                                                                                                                                                             |
| ------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 系统           | Ubuntu 20.04.3 LTS (Focal)，内核 5.15                                                                                                                                               |
| OpsMini      | `/data/opsmini/opsmini -config /data/opsmini/config.yaml`，**root 运行**，监听 `0.0.0.0:8888`，systemd 单元 `opsmini.service` 的 `[Service]` 段**没有 `User=`**                               |
| OpsMini 初始密码 | `/data/opsmini/.init_passwd`（600），且 `opsmini.service` 里留有 `Environment=OPSMINI_INIT_PASSWORD=...`（见 §6 安全提醒）                                                                     |
| 我方 Agent     | `/opt/meerkat-agent/app/agent/monitor-agent --config /opt/meerkat-agent/config/agent/agent.yaml`，**root 运行**，监听 `127.0.0.1:9510`，systemd 单元 `meerkat-agent.service` 同样没有 `User=` |
| VNC          | `/usr/bin/Xtigervnc :2 ... -rfbauth /root/.vnc/passwd -rfbport 5902 -SecurityTypes VncAuth,TLSVnc`，监听 `0.0.0.0:5902`，桌面会话为 `xfce4-session`；**未安装 x11vnc**                        |
| SSH          | `sshd` 监听 `0.0.0.0:22`（这是系统自带 SSH，与 OpsMini 控制台无关）                                                                                                                               |

> 关键观察：同一台机器上 OpsMini 与我方 `monitor-agent` **都以 root 运行**。OpsMini 能做的事，我方 Agent 在权限上已经具备基础，只差代码能力与通道。

---

## 2. OpsMini「免 SSH」原理（代码级证据）

### 2.1 安装即 root 常驻服务

`opsmini-main/install/install.sh`：

- 第 97 行强制要求 root 执行安装；
- `install_systemd()` 写入 `/etc/systemd/system/opsmini.service`：
  ```ini
  [Service]
  Type=simple
  WorkingDirectory=/data/opsmini
  ExecStart=/data/opsmini/opsmini -config /data/opsmini/config.yaml
  Restart=on-failure
  RestartSec=5
  Environment=OPSMINI_INIT_PASSWORD=...
  ```
  **没有 `User=`**，systemd 默认以 root 运行整个面板进程。

### 2.2 登录账号是「面板账号」，不是 Linux/SSH 账号

`internal/pkg/store/store.go` `seedAdmin()`：

- 首次启动创建 `username=opsmini`、`role=admin` 的**数据库用户**；
- 密码优先取 `OPSMINI_INIT_PASSWORD`，否则随机生成 16 位强密码，写入 `<数据目录>/.init_passwd`（0600）；
- 登录接口在 `internal/service/auth.go`：bcrypt 校验密码 → 签发面板 JWT。

所以「登录」验证的是面板数据库里的 `opsmini` 用户，和系统账号、sshd 没有任何关系。

### 2.3 「SSH 控制台」实际是本机 pty

`internal/api/v1/terminal.go` `Serve()`（`GET /api/v1/terminal?token=xxx`）：

1. 校验面板 JWT 与 `terminal.use` 权限；
2. 升级 WebSocket；
3. 调用 `conpty.Start(ctx, shell, conpty.ShellEnv(shell), 120, 32)` 启动**本机 shell**；
4. 双向转发 WebSocket ↔ pty。

Linux 实现 `internal/platform/conpty/conpty_unix.go`：

```go
cmd := exec.Command(shell)
cmd.Env = env
f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
```

- 用的是 `github.com/creack/pty`，**没有 `ssh.Dial`、没有 SSH 客户端**；
- `shellEnv()` 特意补齐 `HOME/USER/LOGNAME/SHELL/TERM/LANG`，因为 systemd 服务没有登录会话环境变量；
- 面板进程是 root，所以 pty 里就是 root shell。

全仓搜索也印证：`golang.org/x/crypto/ssh` 只出现在 `internal/backup/sftp.go`（备份到远端 SFTP 目标用），与 Web 终端无关。

### 2.4 进程 / 服务 / 文件 / 账户从哪来

`internal/router/router.go`（约 758–768、941–949 行）注册的 `/system/*`、`/files/*` 接口，对应：

- `internal/service/system.go`：直接读本机 `/proc`、`systemctl`、`/etc/passwd`、`ss` 等；
- `internal/service/file.go`：`NewFileService("/")`，直接操作本机根文件系统；
- 权限由面板 RBAC slug（`system.process`、`file.view`、`file.write` 等）控制，**全部不经过 SSH**。

### 2.5 附带结论：OpsMini 在 Linux 上也没有图形终端

`internal/platform/screen/screen_other.go`：非 Windows 下 `capture()` 直接返回 `sys.ErrUnsupported`。OpsMini 的「图形终端」是 Windows-only 的 GDI 采屏 + 输入注入，Linux 并不支持。也就是说，**「Linux 下自动拿到 VNC」并不是 OpsMini 已有的能力**，我方不需要以此为目标。

---

## 3. 我方现状与差距

### 3.1 现有链路

```mermaid
flowchart LR
  TG["Telegraf"] -->|"127.0.0.1:9510"| AG["monitor-agent<br/>mTLS gRPC 客户端"]
  AG -->|"mTLS gRPC 双向流 :9500"| CO["Collector"]
  CO --> PG[(PostgreSQL)]
  CO --> IF[(InfluxDB)]
  WS["webserver :8090"] -->|"collector admin HTTPS :18080<br/>安全扫描/变更设置/回滚"| CO
  WEB["浏览器"] -->|"WS + 一次性 ticket"| WS
  WS -->|"SSH 直连 :22（remote_endpoints 凭据）"| T1["目标主机 sshd"]
  WS -->|"native RFB 直连 :5900/5902"| T2["目标主机 VNC Server"]
```

关键代码事实：

| 能力                | 现状                                                                      | 代码位置                                                                                                  |
| ----------------- | ----------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| Agent 运行身份（Linux） | 安装脚本生成的 systemd 单元**无 `User=`，root 运行**（与 192.168.1.18 实测一致）            | `setup/linux/lib/common.sh` `write_unit()`、`setup/linux/lib/setup-agent.sh` `write_agent_unit()`      |
| Agent 通道          | 单条 mTLS gRPC 双向流，只承载注册/心跳/指标/事件/安全结果/感知/回滚结果                            | `client/internal/transport/grpc.go`、`server/api/proto/collector/v1/collector.proto`                   |
| Agent 远程执行能力      | **无 pty、无交互 shell、无通用 exec 通道**（仅有少量本机检查用 `exec.Command`）               | `client/internal/`                                                                                    |
| Web 终端            | webserver 用 `x/crypto/ssh` 拨号目标机，凭据来自 `remote_endpoints`（AES-GCM 加密）    | `webserver/internal/remote/sshterm.go` `OpenTerminal()`、`webserver/api/v1/remote.go` `SSHWebSocket()` |
| 进程/服务/文件/账户       | 全部通过 SSH 执行命令或 SFTP 获取                                                  | `webserver/internal/remote/process.go`、`servicelist.go`、`sftp.go`                                     |
| VNC               | 默认 `guac.vnc_mode: native`，webserver 内置 RFB 客户端直连目标机 VNC；RDP/guacd 模式保留 | `webserver/internal/remote/vncproxy.go`、`vncnative/`、`webserver/configs/webserver.yaml`               |
| 审计/AI             | SSH 会话录像（asciinema）、命令捕获、AI 读屏/执行、VNC 截图/操作已成型                          | `webserver/internal/remote/recorder.go`、`scrollback.go`、`internal/ai/`                                |

### 3.2 差距清单

| 差距                | 说明                                                                                                                    |
| ----------------- | --------------------------------------------------------------------------------------------------------------------- |
| G1 控制通道           | Collector 与 Agent 之间没有交互式控制流，现有流是遥测主链路且单写者、发送队列仅 16，不能直接塞终端字节                                                         |
| G2 Agent 本机执行器    | `monitor-agent` 没有 pty/exec 会话管理                                                                                      |
| G3 webserver 传输抽象 | `SSHWebSocket`、`RunCommand`、SFTP 等强绑定 SSH 凭据；无「Agent 通道」分支                                                            |
| G4 能力发现与入口        | Agent 未上报「支持控制台」能力；前端无免配置入口，仍要求先填 `remote_endpoints`                                                                  |
| G5 审计/权限复用        | 新通道需接入现有 `ssh_sessions`/`ssh_commands`/录像/RBAC/危险命令拦截，避免旁路                                                            |
| G6 安装单元不一致        | `client/packaging/monitor-agent.service` 写的是 `User=monitor-agent` + 严格沙箱，而 `setup/linux` 实际生成的单元是 root 无沙箱；文档/交付需统一口径 |

> 注：G6 与对齐直接相关——**当前 Linux 安装方式天然是 root**，这既是能对齐 OpsMini 的前提，也意味着一旦开放 Agent 控制台就是 root 级远程 shell，安全设计必须前置。

---

## 4. Linux「免 SSH 控制权」对齐方案

### 4.1 目标定义

部署完 `monitor-agent` 后，运维在平台点开该 Linux 主机的「SSH 控制台」：

- 不需要预先在 `remote_endpoints` 填 SSH 账号/密码/私钥；
- webserver 经 Collector 通知该主机 Agent，Agent 在本机启动 pty（root shell）；
- 浏览器 xterm 体验、录像、命令审计、AI 助手能力与现有 SSH 终端完全一致；
- 进程/服务/文件/账户等页面同样遵&#x5FAA;**「SSH 配置优先，无 SSH 配置则降级 Agent 通道」**&#x7684;路由策略。

### 4.2 为什么不能直接复用现有遥测流

`ServerMessage`/`AgentMessage` 的 `Connect` 流目前满足：

- Collector 侧单写者 `sendCh` 缓冲只有 16，队列满会**终止 Agent 会话**（`collector.go`）；
- Agent 侧主循环单协程 `stream.Send`，心跳/指标/终端数据混在一起会出现队头阻塞；
- 违反架构不变式 R5 的精神：交互式大流量不能影响心跳与指标上报。

因此**推荐新增独立控制流**，而不是往现有 `Connect` 流里加终端字段。

### 4.3 推荐架构

```mermaid
flowchart LR
  B["浏览器 xterm / 文件页 / 进程页"] -->|"REST 票据 + WS"| WS["webserver"]
  WS -->|"内部 WebSocket（共享密钥 / 仅内网）<br/>或 gRPC 控制客户端"| CO["Collector :9500"]
  CO -->|"独立 mTLS gRPC 双向流<br/>HostControl.Session"| AG["monitor-agent（root）"]
  AG -->|"creack/pty<br/>exec /bin/bash、/bin/sh"| SH["本机 shell / 命令"]
  AG -->|"本机文件 / proc / systemd / passwd"| OS["Linux 主机"]
```

要点：

1. **新增 gRPC 服务（同端口 9500、同 mTLS 证书）**：
   ```proto
   service HostControl {
     rpc Session(stream ControlMessage) returns (stream ControlMessage);
   }
   ```
   或独立 `ControlService`。Agent 启动后建立（或按需建立）这条流；与遥测 `Connect` 流物理隔离，互不阻塞。
2. **Collector 侧会话路由**：
   - 维护 `agentID -> controlStream` 注册表，Agent 身份以 mTLS 证书/注册信息为准，不信任消息体自报；
   - 提供内部桥接端点（复用现有 `:18080` 管理 API 加 WebSocket，或新增内部 gRPC 客户端）供 webserver 打开/转发控制帧；
   - `:18080` 目前无 RBAC、仅内网，新增桥接需加共享密钥/仅本机监听，不对外暴露；不新增对外端口（符合 AGENT.md §4）。
3. **控制帧设计（建议 protobuf，字段只增不复用）**：  
   |  |  |  |  
   | --- | --- | --- |
   - `open{session_id, kind=pty|exec|tcp, shell, cols, rows}` / `opened{pid, user}`；
   - `data{session_id, bytes}`（二进制）、`resize{cols, rows}`、`close{reason}`、`exit{code}`；
   - 一次性命令：`exec{command, timeout}` → `exec_result{stdout, stderr, exit_code}`；
   - 文件/主机事实：`fs_list / fs_read / fs_write / fs_rename / fs_delete`、`proc_list / service_list / service_op / user_list`（也可先用 `exec` 执行现有命令，降低一期成本）。
4. **Agent 侧实现（Linux 优先）**：
   - 新包 `client/internal/control/`（或 `hostctl`）：会话管理器（`map[sessionID]*session` + 互斥锁）、`creack/pty` 启动 shell、环境变量补齐（`HOME/USER/LOGNAME/SHELL/TERM=xterm-256color/LANG=C.UTF-8`，参考 OpsMini `shellEnv`）；
   - 断开即杀进程组、空闲超时、最大并发会话数、单帧大小上限、写缓冲背压；
   - `control.enabled` 配置开关、可选 `run_as`（默认跟随服务身份 root，与 OpsMini 对齐；高安全场景可降权到指定用户）；
   - Windows 可后续用 ConPTY 对齐，本期不做或只做占位能力上报。
5. **webserver 侧接入（最小侵入）**：
   - 在 `remote.Service` 增加「终端传输」抽象：现有 `sshterm.go` 走 SSH；新增 `agentterm.go` 走 Collector 控制通道；两者输出统一到现有 `Terminal`（或接口），复用 `Recorder`、`CommandCapture`、`Scrollback`、`ssh_sessions` / `ssh_commands`；
   - **路由策略（明确）：SSH 配置优先，缺失才降级 Agent 本机 pty。**
     - 该资产存在「已启用」的 SSH endpoint → 一律走现有 SSH 链路（`sshterm.go`），保持既有账号、权限与行为不变；SSH 连接失败如实报错，不静默切换到 root pty；
     - 没有 SSH endpoint（或未启用）→ 若 Agent 在线、上报 `control` 能力且 OS=linux，自动降级为 Agent 本机 pty（root shell），前端只多一个「Agent 终端 / 免配置」标识，不要求用户先填 SSH 凭据；
     - 两者都不可用 → 返回明确提示（未配置 SSH 且 Agent 不支持/不在线）。
   - `RunCommand`、进程/服务详情、SFTP 等：给 `remote.Service` 加**同一套传输选择**：有启用的 SSH 配置走现有 SSH/SFTP；没有则走 Agent 的 `exec` / `fs_*` RPC。前端无感，无需为两套通道做分支；
   - 权限继续用 `monitor:ssh:connect` 等既有 slug（或新增 `monitor:agent:console` 菜单种子）；会话落 `ssh_sessions`（username 可记 `root(agent)`），录像/命令审计/AI 工具自动复用。
6. **能力上报**：
   - `Register` 增加字段（如 `capabilities` 或 `control_version`，新 field number），Agent 上报 `["pty","exec","fs"]`；Collector 落库 `agents` 或内存映射，webserver 据此显示入口。旧 Agent 不填时按不支持处理。


### 4.4 安全设计（必须同步落地）

开放 root 终端等于把主机最高权限暴露给平台，需守住以下红线：

- **认证**：Agent 控制流只走现有 mTLS（R2），Collector 不接受明文/无证控制流；Agent 不新增监听端口（R4）。
- **授权**：webserver 侧必须登录 + RBAC + 一次性 ticket（复用 `TicketStore`），并记操作人、来源 IP；建议独立权限点，默认仅管理员/授权角色可见。
- **审计与拦截**：所有会话录像 + 命令流落库；AI 的 `terminal_exec` 继续经过风险分级、审批门、L3 硬禁止与 `dangerous_commands` 硬拦截。
- **Agent 侧护栏**：`control.enabled` 开关、最大会话数、空闲超时、命令超时、断连清理；可配置 `run_as` 降权；禁止把控制端口暴露到网络。
- **不复制 OpsMini 的密码做法**：现场发现 `opsmini.service` 明文带 `OPSMINI_INIT_PASSWORD`，本机任意用户可通过 `systemctl cat` 读取，属于应避免的模式；我方安装脚本不要把初始密码/密钥写进 0644 的 unit 文件（用 0600 EnvironmentFile 或首次生成后清除）。
- **文档同步**：按 AGENT.md §6 改 proto 两端重新生成；§7 新增配置项默认值+示例+文档；§4 端口表确认无新增端口；§14 同步 README 与子 README。

### 4.5 工作量粗估

| 阶段 | 内容 | 粗估 |
| --- | --- | --- |
| P1（核心） | proto 控制服务 + Collector 路由/桥接 + Agent pty/exec + webserver Agent 终端 + 录像/审计/权限 + 前端入口 | 5–8 人日 |
| P2（主机事实） | 进程/服务/文件/账户页面走 Agent 通道（exec + fs RPC） | 3–5 人日 |
| P3（可选 VNC） | 通用 TCP 隧道 + X11 临时 x11vnc 托管 | 3–5 人日 |
| 测试/文档 | 单测、race、跨平台构建、README/AGENT.md 更新 | 2–3 人日 |

---

## 5. VNC 能力评估

### 5.1 现有 VNC 链路（保持不动）

- 默认 `guac.vnc_mode: "native"`：webserver 内置 RFB 客户端（`webserver/internal/remote/vncproxy.go` + `vncnative/`）**直连目标机 VNC Server**，支持 RealVNC RA2、录像 `.guac`、审计、AI 截图/点击；
- 另一条 `guacd` 模式用于 RDP 或兼容旧配置；
- 现场 192.168.1.18 的 TigerVNC `:2` 监听 `0.0.0.0:5902`（VncAuth），现有 VNC 连接/控制可直接工作（连接信息填 `192.168.1.18:5902` + 已有 VNC 密码即可）。

**结论：现有 VNC 功能不受本改造影响，建议完全保留。**

### 5.2 Agent 能不能「自动获取 VNC」？

分场景判断：

| 场景 | 能否免配置 VNC | 说明 |
| --- | --- | --- |
| 目标机已有 VNC 服务（如 192.168.1.18 的 TigerVNC） | 🟡 可隧道，不一定免密 | Agent 可把本机 `127.0.0.1:5902` 通过控制流做 TCP 隧道给 webserver，消除 5900 端口暴露/NAT 问题；但 VNC 认证仍需密码（可继续用 `remote_endpoints` 保存，或由 root Agent 读取/重置本地 VNC 凭据，需谨慎） |
| X11 桌面但没装 VNC 服务 | 🟡 可临时拉起 | Agent（root）可在已有 `DISPLAY` 上启动仅监听回环的 `x11vnc -localhost -passwd <一次性随机密码>`，webserver 经隧道连接并自动注入密码；前提：主机已装 `x11vnc` 且有 X11 桌面会话（192.168.1.18 当前未装 x11vnc） |
| Headless 无桌面 Linux | ⛔ 不能 | 没有帧缓冲/桌面可看；只能提供终端。强行装 XFCE+VNC 属于改变主机用途，不应自动做 |
| Wayland 桌面 | ⛔ 不建议一期做 | x11vnc 无法抓取 Wayland；需 wayvnc / gnome-remote-desktop 等，认证与权限模型不同 |
| Windows 目标 | ✅ 保持现有 | 现有 TightVNC + native RFB / RDP 已可用；Agent 以 SYSTEM 运行在 Session 0，GDI 采屏存在会话隔离问题，不重复造轮子 |

### 5.3 推荐策略

1. **一期不做 VNC 改造**：保留 `native VNC`（及 guacd 模式）现有连接、控制、录像、审计、AI 面板，零回归风险。
2. **二期可选增强**：在控制协议里加 `kind=tcp` 隧道帧（仅允许连接目标机回环地址 + 端口白名单），让 webserver 的 native RFB 客户端通过隧道拨号；对 X11 主机可由 Agent 临时拉起回环 `x11vnc` 并生成一次性密码，实现「选主机即可看桌面」；不实现 Agent 内置 RFB 服务端。
3. **不追求「无桌面也 VNC」**：headless Linux 用 Agent 终端即可；产品上明确提示「未检测到图形桌面」。

---

## 6. 风险与注意事项

1. **权限放大**：免密 root 终端等于平台侧拿到主机 root；一旦 webserver/Collector 被攻破影响面大。必须沿用 mTLS + RBAC + 一次性票据 + 全量审计 + AI 审批/硬拦截，并建议支持 Agent 侧 `control.enabled=false` 关闭。
2. **单流混用风险**：不要把 pty 数据塞进现有遥测 `Connect` 流（队列 16、单写者、会拖垮心跳/指标）；务必独立控制流。
3. **安装单元不一致**：`client/packaging/monitor-agent.service`（`User=monitor-agent` + `ProtectSystem=strict`）与 `setup/linux` 实际 root 单元不一致。若未来收紧为降权运行，Agent 控制台默认只能拿到 `monitor-agent` 用户 shell，无法对齐 OpsMini 的 root 体验——需要明确产品选择：对齐 OpsMini 就保持 root（或显式配置 `run_as`/sudo），并在文档写清。
4. **现场凭据卫生**：`opsmini.service` 中明文 `OPSMINI_INIT_PASSWORD` 已可被本机用户读取；我方实现不要复制该模式，同时建议用户清理该环境变量（`opsmini` 已初始化后可从 unit 移除）。
5. **VNC 免密边界**：VNC 协议本身需要认证；「免手填」只能靠 Agent 临时拉起带一次性密码的 VNC 或读取本地已有凭据，前者依赖 X11 桌面且要安装 `x11vnc`，不要承诺 headless 可用。
6. **协议兼容**：新增 proto 字段/服务必须只增不改；旧 Agent 不支持控制流时 webserver 回退到现有 SSH endpoint 或提示未配置。

---

## 7. 建议的落地顺序

1. **先做 P1**：独立 `HostControl` 流 + Linux Agent pty + webserver 终端传输选择（**有 SSH 配置走 SSH，无 SSH 配置降级 Agent pty**），录像/审计/AI 自动复用，实现「部署完 Linux Agent 即可免配置打开 root 终端」。
2. **再做 P2**：把进程/服务/文件/账户查询从「必须 SSH」扩展为**同一路由策略**——有 SSH 配置继续走 SSH，没有则走 Agent 通道（`exec` / `fs_*` RPC），这样新部署主机无需再配 SSH 凭据即可完成 OpsMini 等价运维，同时不影响已配置 SSH 的存量主机。
3. **VNC 保持现状**；如后续确需「免手填 VNC」，再做 P3 的 TCP 隧道 + X11 x11vnc 托管，并只对检测到 X11 桌面的主机开放。
4. **同步文档**：更新 `AGENT.md`（§4/§6/§7/§14）、`README.md`、`client/README.md`、`webserver/README.md`、`doc/aiops-opsmini-porting.md`。

---

## 8. 本次分析涉及的主要文件

- OpsMini：`install/install.sh`、`cmd/agent/main.go`、`internal/pkg/store/store.go`、`internal/service/auth.go`、`internal/api/v1/terminal.go`、`internal/api/v1/graphic.go`、`internal/platform/conpty/conpty_unix.go`、`internal/platform/screen/screen_other.go`、`internal/router/router.go`、`internal/service/system.go`、`internal/service/file.go`
- Meerkat：`server/api/proto/collector/v1/collector.proto`、`server/internal/collector/collector.go`、`client/internal/transport/grpc.go`、`setup/linux/lib/common.sh`、`setup/linux/lib/setup-agent.sh`、`client/packaging/monitor-agent.service`、`webserver/api/v1/remote.go`、`webserver/internal/remote/{sshterm,service,process,servicelist,sftp,vncproxy,model}.go`、`webserver/configs/webserver.yaml`、`webserver/internal/ai/tools/tools.go`

---

## 9. 实施状态（2026-12-15，P1/P2 已落地）

| 阶段 | 状态 | 落地内容 |
| --- | --- | --- |
| P1 | ✅ 已完成 | `collector.proto` 新增 `HostControl.Session` 与 `ControlMessage` 及 `Register.capabilities`；`client/internal/hostctl` 实现 Linux 本机 pty（`/dev/ptmx` + `x/sys/unix`，无新增第三方依赖）、exec、fs；`client/internal/transport/hostctl.go` 独立控制流（断线退避重连）；Collector `internal/collector/hostctl.go` 控制流注册/路由/请求等待；Collector 管理 API `internal/api/control.go` 提供 status/stream/exec/fs 桥接与 `admin_token`/回环保护；webserver `internal/remote/agentctl.go` + `agentterm.go` + `Terminal` 扩展，`SSHWebSocket` 路由为 **SSH 配置优先、无配置降级 Agent pty**；录像、命令审计、AI 读屏/执行、危险命令拦截全部复用现有链路 |
| P2 | ✅ 已完成 | `remote.Service.RunCommand` 与 `SFTP*`（list/read/write/rename/remove/upload/download）统一路由：有启用 SSH 配置走 SSH/SFTP，否则走 Agent `exec`/`fs`；进程、服务、端口、时钟、服务详情/日志、SFTP 页面无需前端改动即可在无 SSH 配置的 Linux 主机使用 |
| VNC | ⏸ 保持现状 | `guac.vnc_mode: native` / guacd 链路未改动；VNC 仍按 `remote_endpoints` 的 VNC 配置连接与控制 |
| 文档/配置 | ✅ 已同步 | `AGENT.md`、`README.md`、`client/README.md`、`webserver/README.md`、`server/README_ZH.md`、`client/configs/agent.example.yaml`、`setup/agent/templates/agent.yaml.tmpl`、`setup/server/templates/{collector,webserver}.yaml.tmpl`、`webserver/configs/webserver.yaml`、`server/configs/server.local.example.yaml` |

### 9.1 关键约束与已知限制

- **路由规则**：`HasEnabledSSHEndpoint` 为真 → 一律 SSH（含连接失败如实报错）；SSH 配置存在但被停用 → 仍按「已停用」拒绝，不降级；仅当没有 SSH 配置且 Agent 控制流在线时降级 Agent。
- **安全**：控制流复用 mTLS；webserver 到 Collector 的 `:18080` 控制桥接在 `admin_token` 为空时仅允许回环访问，跨机必须配置相同 token；会话权限、一次性票据、审计、AI 门控全部沿用现有机制。
- **限制**：Agent 文件单次读/写/上传上限 24MB（超出返回明确错误）；Windows Agent 暂不提供本机 pty；VNC 未改动；`webserver/internal/eventcenter/executor.go` 的事件自动处置仍直接使用 SSH 凭据（不在本次 P1/P2 范围）。
- **验证**：三端 `go build`/`go vet`/`go test`（含新增 `hostctl`、`agentctl`、`control` 测试）通过，Linux 交叉编译 `GOOS=linux go build ./...` 通过，前端 `pnpm type-check` 通过；按仓库约定未重启服务、未做端到端手工验证。
