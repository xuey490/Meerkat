## 产品概述

在现有监控运维平台中新增「远程桌面」能力：运维人员从服务器列表对目标主机发起远程会话，在浏览器内直接操作远程桌面；所有会话被完整录像、可随时回放；每一次连接都被记录为可检索的审计条目。原有 SSH 相关功能保持现状完全不变，两者在数据、接口、页面、配置四个层面相互独立。

## 核心功能

- **远程连接管理**：从服务器列表对主机发起远程桌面会话，支持 Windows 主机的 RDP 与通用主机的 VNC 两类协议；连接地址、端口、账号、密码沿用现有主机连接配置，密码保持加密存储、永不下发前端。
- **浏览器内操作**：远程桌面在页面内渲染，支持鼠标键盘输入、剪贴板互通、分辨率自适应与全屏；顶部提供返回、重新连接、断开连接等操作。
- **会话录像（即用户所说的「快照」）**：每段会话完整录制为可回放的指令流文件，体积小；按会话归档，可在审计页面回放整段操作过程（播放、暂停、进度拖动、倍速）。
- **会话级操作记录**：记录每次连接的主机、协议、操作人、登录账号、客户端来源地址、开始时间、持续时长、结束原因与结果状态；网关不可用、握手失败等异常同样留痕，且不产生永久处于「进行中」的僵尸记录。
- **远程会话审计页**：独立的会话列表页，支持按协议、操作人、主机与时间范围筛选；支持从列表直接回放录像；录像文件按保留策略自动清理。
- **连接状态反馈**：连接中、已连接、已断开、失败在界面上有明确标识；失败时展示具体原因而不是空白画面。
- **端口整理**：把占用 8080 的采集服务改为可配置的 18080，并顺带修正 webserver 容器编排里过时的端口映射。

## 边界与约束

- 本次范围只含 RDP 与 VNC，不含 uniterm 中其他协议能力。
- 不引入需要额外运行时的重型组件（不部署 Java 应用服务与独立数据库）。
- 方案必须同时适配当前 Windows 开发机与将来的 Linux 生产环境，通过配置切换而不是改代码。
- 现有 SSH 终端、SFTP、命令审计、录像回放模块列为冻结范围，全程零改动。
- 工作区中的旧副本目录完全忽略，不读、不改、不纳入任何范围。

## 技术栈选择

沿用项目既有栈，不引入新的语言或框架：

| 层次 | 选型 | 说明 |
| --- | --- | --- |
| 后端 | Go 1.26 + Gin + GORM | 现有 `webserver` 模块，`gorilla/websocket` 已在使用 |
| 协议网关 | guacd（Apache Guacamole 服务端守护进程） | 只部署这一个 C 守护进程，监听 4822 |
| 网关载体（开发） | **WSL2 Ubuntu-24.04**（实测已就绪） | `apt install guacd` 即可，无需 Docker |
| 网关载体（生产） | Linux 容器或系统包 | 同一套配置语义，不改代码 |
| 前端 | Vue 3 + TypeScript + Element Plus | 现有 `web` 模块，保持视觉体系一致 |
| 远程桌面渲染 | `guacamole-common-js` | Apache-2.0，浏览器内收发 Guacamole 协议并渲染到 canvas |
| 数据库 | PostgreSQL（现有监控库） | 复用并扩展 `rdp_sessions` 表 |


**明确不引入**：guacamole-client（Java/Tomcat/MySQL）、guacamole-auth-* 系列、FreeRDP、IronRDP/WASM。

## 方案论证

### 为什么 uniterm 的 RDP 无法移植

uniterm 是 Wails v3 桌面应用，其 RDP 通过 go-ole 调用 COM 拉起 Windows 系统 ActiveX 控件 `mstscax.dll`，再用 ATL 把控件实例化成 Win32 子窗口叠加到 WebView 之上——**像素根本不经过浏览器**。文件头是 `//go:build windows`，非 Windows 平台直接返回「RDP is only supported on Windows」。这套实现无法移植到浏览器架构，且全仓搜索 `guac/freerdp/ironrdp/rdesktop` 为 0 命中。

它唯一可借鉴的资产是 VNC 链路：前端的 RFC 解码库 + 后端约 168 行的 Go 裸字节「WebSocket 到 TCP」透传代理（不含任何 RFB 解析）。这种「协议解析放前端、后端只透传字节」的形态正是本方案要复用的。它的 RDP/VNC 侧没有录像、没有快照落盘、没有键鼠审计，因此录像与审计必须全新实现。

**结论**：uniterm 的 RDP 零可借鉴，VNC 代理思路可借鉴；Guacamole 是 web 架构下唯一成熟且许可证友好的 RDP/VNC 方案。

### 为什么只部署 guacd 而不部署 guacamole-client

| 对比项 | guacd + guacamole-client | guacd + 自研代理前端（选用） |
| --- | --- | --- |
| 组件 | C 守护 + Java/Tomcat + MySQL | 仅 1 个 C 守护 |
| 端口 | 需要 8080，而本机 8080 已被 collector 占用 | 只用 4822，无冲突 |
| 界面 | 官方 UI，工具栏与状态不可控 | 完全可控，与现有管理台一致 |
| 录像参数 | 需在 Java 侧配置 | 由服务端注入，客户端无法关闭 |
| 录像回放 | 官方 UI 无回放 | 复用同一份客户端库回放 |
| 凭据暴露 | 密码需下发给浏览器 | 密码留在服务端，由代理层注入 |


### guacd 在 Windows 上的部署结论

| 方式 | 可行性 | 说明 |
| --- | --- | --- |
| Windows 原生直装 | 不可行 | 官方不提供 Windows 二进制；依赖 FreeRDP、libvncclient、libcairo、libssh2、libtelnet 等 Unix 库 |
| **WSL2（选用）** | **可行，已实测就绪** | WSL 2.7.3.0 / 内核 6.6.114.1 / Ubuntu-24.04，官方仓库自带 guacd |
| Docker Desktop | 可行（备选） | 官方镜像 guacamole/guacd，但需额外常驻 Docker，本方案不依赖 |


### WSL2 特有的三个技术要点（不处理会直接卡住）

1. **guacd 必须绑 `0.0.0.0`**：WSL2 的 localhost 转发不会转发监听在 `127.0.0.1` 的端口，而 guacd 默认只绑 `127.0.0.1`。必须用 `guacd -b 0.0.0.0 -l 4822` 启动，否则 Windows 侧永远连不上 4822。
2. **用 systemd 让 guacd 常驻**：WSL 发行版在无进程时会自动关闭。Ubuntu-24.04 支持 systemd，用 `systemctl enable --now guacd` 保持运行。
3. **录像目录走 `/mnt/c/...`**：guacd 侧写 `/mnt/c/monitor/guac-recordings`，webserver 侧读 `C:\monitor\guac-recordings`，两者是同一物理目录，比 Docker 卷挂载更直接。录像是指令流（每秒几十 KB），drvfs 性能完全够用。
4. **apt 源需换国内镜像**：实测 `wsl --list --online` 访问境外源超时，`apt update` 大概率也慢，部署脚本必须包含换源步骤。

## 实施方案

### 整体策略

浏览器与后端之间建立一条 WebSocket 通道，后端代理把它桥接到 guacd 的 TCP 连接，由 guacd 完成 RDP/VNC 协议栈。代理层在握手阶段做协议感知处理，握手完成后退化为纯字节中继。

```mermaid
flowchart LR
  B["浏览器 guacamole-common-js"] -->|"WSS 二进制帧"| P["webserver Go WS 代理"]
  P -->|"握手注入凭据与录像参数后透传"| G["guacd 4822 (WSL2)"]
  G -->|"RDP 3389 / VNC 5900"| T["目标主机"]
  G -->|"写入 .guac 录像文件"| R["/mnt/c/monitor/guac-recordings"]
  R -->|"只读访问 (C:\monitor\guac-recordings)"| P
  P -->|"会话开始/结束落库"| D["PostgreSQL rdp_sessions"]
```

### 关键设计决策

**1. 握手期协议感知，稳态期纯字节中继**

Guacamole 协议是「长度前缀 + 逗号分隔字段 + 分号结尾」的文本指令流。代理只在握手阶段解析指令：

- 客户端方向：转发 `select`、`size`、`audio`、`image`；遇到 `connect` 指令时，用服务端权威参数覆盖同名字段（hostname/port/username/password 全部取自数据库解密的连接配置），并追加录像参数，再把重写后的指令发给 guacd。
- 网关方向：只解析到 `ready` 或 `error`，用于判定握手结果与失败原因。
- 收到 `ready` 后立即切换为原始字节双向透传，不再解析。

这一步是必要的性能决策：RDP 画面流由海量 `blob`/`img` 指令组成，若全程解析会给每一帧带来无谓的分配与拷贝开销。同时它解决了另外两件事：密码永远不进入浏览器（前端只发送空占位，由服务端注入），以及录像无法被客户端关闭（参数由服务端强制注入，审计不可篡改）。

**2. 用一次性票据承载 WS 鉴权**

复用现有 `TicketStore` 一次性票据机制（30 秒有效、取用即焚、`Ticket` 含 `AgentID/Operator/Protocol`）。浏览器先调用受鉴权的 REST 接口取票据，再以 `?ticket=` 建立 WS，服务端在升级时消费。只新增 `ProtocolVNC` 常量与签发方法，不改动现有 `Issue`/`Consume` 的签名与行为。

**3. 双录像目录配置，抹平开发与生产的路径差异**

guacd 写盘用的是它自己文件系统的路径（`/mnt/c/monitor/guac-recordings`），webserver 读盘用的是它自己进程视角的路径（`C:\monitor\guac-recordings`）。因此配置拆成两个字段：

- `guac.recording_dir_in_guacd`：传给 guacd 的路径。
- `guac.local_recording_dir`：webserver 读取录像的基准目录。

开发机上两者指向同一物理目录；生产上按环境各自配置。代码层只认这两个配置项，因此迁移到 Linux 不需要改任何代码。

**4. 会话记录归属与收尾保证**

会话行在 WS 建立成功时创建（此时才拿得到客户端地址），状态置为进行中；握手失败置为失败并记录原因；正常或异常断开都在 `defer` 中完成收尾，写入结束时间、时长、字节数、断开原因与录像路径。任何路径都不允许留下永久处于进行中的僵尸行；同时在服务启动时做一次对账，把上次进程遗留的进行中会话标记为「服务重启中断」。这是对现有实现「只写开始行、不跟踪结束」缺陷的明确修正。

**5. 录像文件与保留策略**

录像由 guacd 直接写盘（不经过 Go 进程，零额外开销），文件名使用服务端生成的会话标识避免冲突。录像下载接口按会话记录中的相对路径解析为绝对路径，并做目录穿越校验（与现有 SSH 录像回放接口同一做法）。新增一个定时任务按保留天数清理过期录像，复用现有任务框架注册机制。

**6. 表结构扩展而非重命名**

保留 `rdp_sessions` 物理表名，只新增列（协议类型、客户端地址、断开原因、字节数、时长、录像路径），通过协议列区分 RDP 与 VNC。重命名表会让 GORM 自动迁移新建一张空表、旧数据成为孤儿；新增列则风险可控。

必须注意：新增的值类型字段在老数据行上是 NULL，直接读取会报 `converting NULL to string is unsupported` 导致整表查询失败（该坑在之前的告警模块改造中已真实踩过）。因此所有新增值类型字段必须带安全默认值，并在迁移中显式把存量行的 NULL 回填（用 `IS NULL` 条件的幂等写法）。

**7. 端口整理（前置独立任务）**

全工作区检索确认：唯一真实占用 8080 的是 `server/cmd/collector/main.go:72` 的硬编码 `Addr: ":8080"`，其配置结构 `server/internal/config/config.go` 只有 `GRPCAddress`、没有 HTTP 地址字段。因此改法不是硬换常量，而是仿照 `grpc_address` 补一个 `http_address` 配置项，默认 `:18080`。同时 `webserver/docker-compose.yml:32` 的 `ports: ["8080:8080"]` 与实际监听 8090 不符，一并修正。

## 实施要点

**性能**

- 握手期解析、稳态期零解析。
- 双向转发使用固定大小的缓冲与原始字节读写接口，避免每帧分配。
- WS 读写缓冲按远程桌面帧大小上调（远大于 SSH 终端的 4096 默认值），减少大帧分片与拷贝。
- 录像由 guacd 异步写盘，不占用 webserver 的 CPU 与内存。

**日志与可观测性**

- 会话开始与结束时各记一条结构化日志，字段为：主机标识、协议、操作人、客户端地址、时长、上下行字节数、断开原因、录像路径。
- 绝不记录密码、票据明文与录像内容。
- 网关拨号失败、握手失败单独记警告，带上 guacd 返回的错误指令内容，便于定位。

**影响面控制**

- 冻结清单（全程零改动，并作为验收条件）：`internal/remote/sshterm.go`、`internal/remote/recorder.go`、`web/src/views/monitor/terminal/index.vue`、`web/src/views/monitor/audit/index.vue`，以及 `configs/webserver.yaml` 的 `remote:` 配置段。
- 票据机制只允许新增函数与常量，不得修改现有函数签名与行为，并在验证环节回归 SSH 终端。
- 旧配置段移除：`guacamole.enabled` 当前为 `false`，该功能从未真实上线，因此移除 `base_url/username/password/data_source` 四个仅服务 Java 客户端的字段是安全的，同时自然消除 8080 端口冲突。
- 不改动 `remote_endpoints` 表结构与 SSH 相关的任何表。

## 架构设计

本次改造集中在后端远程运维模块与前端两个页面，不触碰监控、告警、任务等既有链路。

### 组件职责

- **配置层**：新增 `guac:` 配置段，承载网关地址、双录像目录、录像开关、超时与保留天数。
- **协议层（新增）**：Guacamole 指令编解码、握手流程、连接参数注入。
- **代理层（新增）**：WS 升级、票据鉴权、到 guacd 的 TCP 桥接、握手后中继、字节计数、会话生命周期落库。
- **存储层**：会话表扩展与安全迁移；录像路径解析、下载与保留清理。
- **接口层**：票据签发接口、WS 端点、会话列表接口、录像下载接口。
- **前端查看器**：远程桌面渲染、工具栏、状态反馈。
- **前端审计页**：会话列表、筛选、录像回放。

```mermaid
flowchart TB
  subgraph FE["前端 web"]
    V["远程桌面查看器 rdp/index.vue"]
    A["远程会话审计页 remote-session/index.vue"]
  end
  subgraph BE["后端 webserver"]
    API["api/v1/remote.go"]
    PROXY["guacproxy.go WS 代理与会话生命周期"]
    PROTO["guacproto.go 指令编解码"]
    CLIENT["guacd.go guacd 连接与握手"]
    REC["recording.go 录像路径与清理"]
    SVC["service.go 票据与会话查询"]
    MDL["model.go 会话模型"]
  end
  V -->|"票据 + WS 二进制"| API
  A -->|"列表 / 回放"| API
  API --> SVC
  API --> PROXY
  PROXY --> PROTO
  PROXY --> CLIENT
  PROXY --> MDL
  REC --> MDL
  CLIENT -->|"TCP 4822"| GUACD["guacd (WSL2)"]
  REC -->|"只读录像文件"| FILES["共享录像目录"]
```

### 目录结构

```
webserver/
├── configs/
│   └── webserver.yaml                    # [MODIFY] 删除 guacamole 段，新增 guac 段：
│                                         #   enabled、address、recording_enabled、
│                                         #   recording_dir_in_guacd、local_recording_dir、
│                                         #   connect_timeout_seconds、idle_timeout_seconds、
│                                         #   retention_days；每项都要有中文注释说明
│                                         #   guacd 侧路径与本地路径的区别
├── docker-compose.yml                    # [MODIFY] 过时端口映射 8080 修正为 8090
├── internal/app/
│   ├── config.go                         # [MODIFY] Guacamole 结构改为 Guac，同步 yaml tag 与
│   │                                     #   默认值归一化；删除 base_url/账号/data_source；新增
│   │                                     #   录像目录与超时的默认值（参照 remote 段写法）
│   ├── app.go                            # [MODIFY] 装配改为注入新的 guacd 客户端；新增本地录像
│   │                                     #   目录的创建与绝对化；启动时调用会话对账
│   └── sql/002_menu_seed.sql             # [MODIFY] 追加「远程会话」菜单行与 VNC 连接按钮权限，
│                                         #   沿用文件内幂等插入写法与 localtimestamp
├── internal/remote/
│   ├── guacproto.go                      # [NEW] Guacamole 指令编解码与握手。实现长度前缀字段
│   │                                     #   的读/写、分号结尾指令解析、握手状态机
│   │                                     #   （select/args/size/connect/ready/error），以及 connect
│   │                                     #   指令的参数覆盖与录像参数注入。必须对长度前缀设上限，
│   │                                     #   防止畸形输入导致超大内存分配
│   ├── guacd.go                          # [NEW] guacd 连接管理。按配置拨号（带超时）、执行握手、
│   │                                     #   握手完成后切换到原始字节中继。对外只暴露
│   │                                     #   「已建立/失败原因/字节计数」的小接口，不向上层泄漏协议细节
│   ├── guacproxy.go                      # [NEW] WS 代理与会话生命周期。WS 升级（二进制帧、放大的
│   │                                     #   读写缓冲）、票据消费与协议校验、连接配置加载与解密、
│   │                                     #   会话行创建、双向转发与字节统计、空闲超时、defer 收尾落库；
│   │                                     #   提供启动对账函数，把遗留 active 会话标记为服务重启中断
│   ├── recording.go                      # [NEW] 录像支撑。生成服务端安全的录像文件名、由相对路径
│   │                                     #   解析绝对路径（含目录穿越校验）、流式读取供下载、
│   │                                     #   按保留天数清理过期文件
│   ├── guacamole.go                      # [DELETE] 移除仅服务 Java 客户端的 REST 客户端
│   ├── model.go                          # [MODIFY] 扩展会话模型：新增协议类型、客户端地址、断开原因、
│   │                                     #   上下行字节、录像路径；新增 ProtocolVNC 常量。所有新增
│   │                                     #   值类型字段带安全默认值，字符串字段允许为空
│   ├── service.go                        # [MODIFY] 新增票据签发方法与远程会话查询/详情方法；
│   │                                     #   移除旧的 RDP 令牌签发逻辑；Migrate 中追加 NULL 回填
│   └── ticket.go                         # [谨慎] 仅在必要时新增导出能力与 ProtocolVNC 常量，
│                                         #   不得改动现有函数签名
├── api/v1/
│   └── remote.go                         # [MODIFY] 改造 RDP 令牌接口为通用票据接口（出参为票据、
│                                         #   WS 地址与连接参数，不含密码）；新增 WS 端点、远程会话
│                                         #   列表、录像下载三个 handler
├── api/router/
│   └── router.go                         # [MODIFY] 注册新的 WS 路径（与 SSH 的 WS 同层，位于需登录组
│                                         #   之外，靠票据鉴权）
└── internal/job/
    └── service.go                        # [MODIFY] 注册录像保留清理任务到 taskRegistry

server/                                   # 端口整理（独立前置任务）
├── cmd/collector/main.go                 # [MODIFY] 硬编码 :8080 改为读配置项
├── internal/config/config.go             # [MODIFY] Config 新增 HTTPAddress 字段与默认 :18080
├── configs/server.local.yaml             # [MODIFY] 新增 http_address: ":18080"
└── README.md / README_ZH.md              # [MODIFY] 同步默认端口说明

doc/
├── windows-local-startup.md              # [MODIFY] 端口表 8080 改为 18080
└── one-by-one-run.md                     # [MODIFY] 管理 HTTPS 端口说明同步

web/
├── package.json                          # [MODIFY] 引入 guacamole-common-js；若 npm 包版本不可用，
│                                         #   则改为把官方单文件内置到 src/vendor 并说明
├── src/vendor/guacamole-common.js        # [NEW] guacamole-common-js 的本地副本（条件创建）
├── src/views/monitor/rdp/index.vue       # [MODIFY] 由 iframe 重写为真正的查看器：初始化
│                                         #   Guacamole 客户端与 WS 通道、渲染到容器、工具栏、
│                                         #   状态与错误反馈、断线遮罩、卸载时释放连接
├── src/views/monitor/remote-session/
│   └── index.vue                         # [NEW] 远程会话审计页：筛选栏、会话表格、录像回放弹层
├── src/views/monitor/agent/index.vue     # [MODIFY] 连接入口改造：按主机操作系统与协议提供
│                                         #   RDP 与 VNC 两个按钮，跳转到新查看器
├── src/api/monitor/index.ts              # [MODIFY] 新增票据、远程会话列表、录像下载三个接口封装
├── src/api/monitor/types.ts              # [MODIFY] 新增票据响应、会话记录、列表查询类型
└── src/router/index.ts                   # [MODIFY] 新增远程会话审计页路由（隐藏菜单，由后端下发）

scripts/
└── guacd/
    ├── deploy-guacd.ps1                  # [NEW] Windows 开发机：启动 WSL、换 apt 国内源、安装并
    │                                     #   配置 guacd（绑 0.0.0.0）、systemd 常驻、录像目录
    │                                     #   映射、连通性自检
    └── deploy-guacd.sh                   # [NEW] Linux 生产：同一套语义的部署脚本
```

## 关键代码结构

Guacamole 指令编解码是整个方案的地基，其接口契约需要精确约定；其余模块只需理解「握手期解析、稳态期透传」这一条边界。

```
// writeInstruction 按 Guacamole 协议写出一条指令：每个字段为「十进制长度,内容」，整条以分号结尾。
func writeInstruction(w io.Writer, opcode string, args ...string) error

// readInstruction 读出一条指令，返回 opcode 与参数列表。
// 必须对长度前缀设上限，防止畸形输入导致超大内存分配。
func readInstruction(r *bufio.Reader) (opcode string, args []string, err error)

// relay 在握手完成后接管连接：双向原始字节中继，返回上下行字节数与断开原因。
func (c *GuacdConn) relay(client net.Conn, inbox <-chan []byte) (bytesIn, bytesOut int64, reason string)
```

会话模型扩展后的字段（保留 `rdp_sessions` 表名，仅新增列，均带安全默认值并在迁移中回填 NULL）：

```
Protocol      string // rdp / vnc，用于区分两类协议
ClientIP      string // 操作人来源地址
CloseReason   string // 断开原因（正常 / 错误信息 / 服务重启中断）
RecordingPath string // 录像相对路径（.guac）
BytesIn       int64  // 客户端上行字节
BytesOut      int64  // 客户端下行字节
DurationSec   int64  // 持续时长（冗余存储，便于列表排序与筛选）
```

## 设计定位

本次涉及两个页面的界面工作：远程桌面查看器（由 43 行的 iframe 重写为完整客户端），以及新增的远程会话审计页。两者都复用现有管理台的视觉体系与 Element Plus 组件（项目既有栈），不引入新的设计语言，保证与监控中心其他页面观感一致。

## 设计风格

沿用管理台既有的「克制、信息密度高、状态可读」取向：浅灰背景、白色卡片、细边框与轻微阴影；远程桌面画布区使用纯黑底色以突出画面；状态用色谨慎，仅在连接状态、危险操作与错误反馈上使用强调色。动效只做必要的过渡（画布加载淡入、状态徽标切换、按钮 hover），不引入花哨动画。

## 页面规划

### 一、远程桌面查看器（改造现有页面）

**区块 1 - 顶部工具栏**
左侧为返回按钮与主机标识，协议以标签形式跟在后面。右侧依次为连接状态徽标（连接中/已连接/已断开/失败，用不同颜色区分）、本次会话已连接时长（等宽字体，每秒刷新）、重新连接、全屏切换、断开连接按钮。断开连接使用危险色文本按钮，与 SSH 终端页语义保持一致。

**区块 2 - 远程桌面画布区**
占满剩余空间，纯黑背景；画布等比缩放并居中，窗口尺寸变化时自动重算；鼠标进入后接管指针，并提示「按 Esc 释放鼠标」；连接建立前叠加半透明加载遮罩与进度文案。

**区块 3 - 状态与错误反馈**
握手失败、网关不可用时，在画布区中央显示错误卡片，包含具体失败原因（来自后端返回）与「重试」按钮；会话被服务端主动关闭时给出可读提示而非静默黑屏。

**区块 4 - 会话信息浮层**
左下角常驻一个轻量信息条，显示本次会话的开始时间、客户端来源地址与录像状态（录制中/已关闭），让操作人明确知晓自己在被记录。

### 二、远程会话审计页（新增）

**区块 1 - 筛选栏**
协议（全部/RDP/VNC）、操作人、主机标识、时间范围四个筛选项，配「查询」「重置」按钮；默认按开始时间倒序。

**区块 2 - 会话列表**
表格列为：主机标识、协议、操作人、客户端地址、开始时间、持续时长、状态、断开原因、录像。状态用标签着色（进行中为进行色，已结束为中性色，失败为危险色）；录像列在有录像时显示「回放」按钮，无录像时显示占位符。

**区块 3 - 录像回放弹层**
占屏较大比例的抽屉或对话框，内部上方为回放画布，下方为时间轴控件（播放/暂停、进度拖动、倍速、已播放/总时长）；加载中显示骨架态，录像文件缺失时显示友好提示。

**区块 4 - 空态与分页**
无数据时展示空态说明文案；列表底部提供分页，与现有页面一致。

## Agent Extensions

### SubAgent

- **code-explorer**
- Purpose: 改造前定位并核对所有需要修改的落点（配置结构、装配点、路由注册、表模型、接口封装、前端入口），特别是在移除旧 REST 客户端与改造票据接口时需要穷举全部引用点；验证阶段审计「SSH 冻结清单」是否真的零改动。
- Expected outcome: 产出带绝对路径与行号的精确改动清单；验证阶段给出冻结清单内文件未被修改的事实性证据，以及全仓无遗留 `guacamole-client` 相关引用的结论。

### Skill

- **lsp-code-analysis**
- Purpose: 在重构票据签发、移除旧 REST 客户端、扩展会话模型时做引用与影响面分析，避免遗漏调用点或误伤 SSH 链路。
- Expected outcome: 确认每个被改动符号（`IssueRDPToken`、`RDPSession`、`Ticket`、`Guacamole` 配置结构）的全部引用位置，给出「改动仅新增、未破坏既有调用」的结论。

- **playwright-cli**
- Purpose: 端到端验证远程桌面查看器与录像回放页的真实交互（连接状态流转、断开连接、回放播放），并在失败时抓取浏览器控制台报错。
- Expected outcome: 两个页面的关键路径截图与控制台输出，确认无脚本错误、状态与预期一致。