# aiOPS 与 OpsMini 移植总览（可行性 · 移植评估 · 落地状态）

> 整理日期：2026-12-15（含变更管理模块核验与修订）｜ 范围：Meerkat 监控平台（`client/` + `server/` + `webserver/` + `web/`）
> 本文由 `aiops-feasibility-report.md`、`opsmini-porting-report.md`、`opsmini-porting-implementation.md` 三份文档合并而成（旧文件已删除）。
> 状态列**按当日代码扫描逐条核验**；核验发现的四处「声明与代码不符」已于 2026-12-13 批次全部修复（§11-A）。
> **2026-12-15 修订（一）**：新增 §5.11 变更管理（变更感知）对齐核验——OpsMini 变更模块的列表页、详情页与「变更产生的原因」（6 个采集源 + 规则复核理由）已与我方逐项对照。
> **2026-12-15 修订（二）**：§5.11.7 列出的 P0–P2 缺口（G1–G12）已全部修复并完成静态验证（三端 `go build`、`go vet`、`go test`、`vue-tsc --noEmit` 通过）；本文已按完成情况重新打上 ✅ 标记，残余限制见 §5.11.9 / §10。

**状态图例**

| 标记 | 含义 |
| --- | --- |
| ✅ | **已实现 / 已迁移**（绿色）：代码已落地并通过静态检查；端到端行为未验证 |
| 🟡 | 部分实现：主体已落地，但该行点名的能力有未做或刻意取舍的（缺口列写明） |
| ⚪ | 未实现 / 规划中 |
| ⏸ | 暂缓 |
| ⛔ | 不做（不适用 / 不需要） |

> 核验环境是 Windows：只编译了 `//go:build windows` 变体；带 `!windows` 标签的 Linux 实现（基线 47 项、ufw/firewalld/iptables 防火墙、auth.log 解析、Linux 威胁扫描、Linux FIM 路径）**只做了源码核对，未编译、未运行**，上线 Linux 前需另行验证。

---

## 0. 一页结论

README 既定计划是「接入大模型对告警进行分析处理，形成报告」。aiOPS 的目标分三层，OpsMini 移植是其中「自动化层」与「分析层」的加速器。

### 0.1 aiOPS 三层目标

| 层 | 目标 | 状态 | 说明 |
| --- | --- | --- | --- |
| 辅助层 | 运维人员在终端/远程桌面旁唤起 AI 助手，读屏问答、生成并执行命令 | ✅ | SSH 问答/代理 + VNC 截图/操作（P1–P2） |
| 分析层 | 告警/指标自动分析，形成诊断报告，推送给运维人员 | ✅ | 手动「AI 分析」、告警触发自动分析（dedup 限流）、结论落库 `sa_ai_reports`、追问与历史回看（P3） |
| 自动化层 | MCP 工具生态 + 受审批的自动处置 | 🟡 | MCP 双向 ✅、分级授权 ✅；受审批处置只能在交互会话里由人发起，无人值守按设计只读 |

### 0.2 OpsMini 功能移植结论（评估建议 → 当前状态）

| # | 功能 | 移植建议 | 原估时 | 状态 | 落点 / 备注 |
| --- | --- | --- | --- | --- | --- |
| 1 | 双向 MCP（Server + Client） | 移植，两条腿走 | 7–11 人日 | ✅ | `webserver/internal/ai/mcp/server.go`、`internal/ai/mcpserver.go`、`internal/ai/mcpclient.go`；对账定时器已启用、请求头加密落库、外部工具白名单语义（§5.4、§5.5） |
| 2 | 分级授权 L0–L3 + 高危确认 | 移植 | 4–6 人日 | ✅ | `internal/ai/{guard,policy,approvals}.go`、`internal/ai/agent/agent.go`；HITL 断点续跑刻意不做（§5.10） |
| 3 | 主机安全检测（含 Windows 套件） | 移植，分两阶段 | 13–20 人日 | ✅ | `internal/security/`、`internal/securitysvc/`、`client/internal/security/`；Agent 侧为精简版（§5.6、§5.7） |
| 4 | 定时 AI 巡检任务 | 移植 | 3–4 人日 | ✅ | `internal/job/`、`internal/ai/unattended.go`；连败自动停用已修复生效（§11-A1）、无人值守已挂 L3 护栏（§11-A2） |
| 5 | 单文件 HTML 体检报告 | 移植 + 增强 | 4–5 人日 | 🟡 | 基础版 + SVG 图标 + 多机安全概览附录 + 会话导出 ✅（`internal/ai/report/`、`internal/ai/export.go`）；JS 图表增强未做（§5.2） |
| 6 | Prometheus `/metrics`（vendored windows_exporter） | 暂缓 | — | ⏸ | 已有 Telegraf 全套采集，重复建设 |
| 7 | gRPC 多机纳管 | 不需要 | — | ⛔ | 自有 mTLS gRPC 通道已存在且更完整 |
| 8 | Docker 管理 | 不适用 | — | ⛔ | R10 红线禁 Docker |
| 9 | 变更管理（变更感知：6 采集源 + 规则复核 + 时间轴 + 前后窗口 + 快照回滚 + 忽略规则） | 移植（原评估「远期观察」） | — | ✅ | `webserver/internal/change/`、`api/v1/change.go`、`client/internal/perception/`、`web/src/views/monitor/change/`；列表/详情、6 源采集、复核权重与理由、哈希链、时间轴、攻击链并入、**本机快照 + 远端回滚**、**忽略规则下发与生效**、**同期信号**、**攻击链标题/分析状态/忽略此类变更**已全部对齐（G1–G12 已修复，§5.11.7） |
| 10 | 自主 Agent 事件中心（sentinel） | 已有事件中心，按需融合 | — | ✅ | 平台既有 `internal/eventcenter` 已承接变更信号（family=change 硬降级 shadow + 拒绝写类工具）；已补 **单一口径复核**、**事件详情「相关变更」区块**、`/monitor/change/related?incidentId=`、`change_history` / `change_diff` 只读 AI 工具、`RunRequest.RelatedChanges` 证据注入（§5.11） |
| 11 | 免配置 Agent 控制台（SSH 优先 / 无 SSH 配置降级 Agent 本机 pty） | 移植 | — | ✅ | `collector.proto` `HostControl.Session`；`client/internal/hostctl`（Linux pty/exec/fs）；`server/internal/collector/hostctl.go` + `api/control.go`；`webserver/internal/remote/{agentctl,agentterm}.go` + `RunCommand`/`SFTP*` 路由；VNC 保持现状；详见 `doc/agent-ssh-vnc-alignment-report.md` §9 |

### 0.3 分期路线图 P1–P7

| 阶段 | 内容 | 状态 | 缺口 |
| --- | --- | --- | --- |
| P1 | 服务商管理 + LLM 协议层 + 助手设置 | ✅ | — |
| P2 | 终端 AI 助手面板（SSH 问答/代理 + VNC 截图/操作）+ 审批 | ✅ | — |
| P3 | 告警智能分析报告 | ✅ | 可选项未做：带 `terminal_exec` 验证的「深度分析」开关、按告警汇总的专用日报表（§5.8） |
| P4 | MCP Server | ✅ | — |
| P5 | MCP Client + 外部工具生态 | ✅ | 仅 Streamable HTTP，无 stdio |
| P6 | RDP 远程桌面 AI 面板 | ⏸ | guacd 无截图通路，需评估录像帧解析 |
| P7 | `terminal_exec_many` 批量执行、SFTP 工具（`sftp_list/read/write/remove`） | ⚪ | 未做 |
| P8 | 变更管理（OpsMini change 模块：6 源采集 → 事实层 → 复核 → 列表/详情/时间轴/窗口对比/攻击链并入/忽略规则/采集设置/快照回滚） | ✅ | 主体与 P0–P2 缺口全部落地（§5.11）；残余限制见 §5.11.9 |

### 0.4 移植批次交付状态

| 批次 | 内容 | 状态 | 关键文件 / 缺口 |
| --- | --- | --- | --- |
| 1a | 分级授权 L0–L3 + L3 护栏 + 按工具策略 + 审批留痕（HITL） | ✅ | `webserver/internal/ai/guard/guard.go`、`policy/policy.go`、`approvals.go`、`agent/agent.go`；面板自保护覆盖报告/备份/上传目录集合（§11-A4 已修复） |
| 1b | 单文件 HTML 报告 + 归档/打开/下载 | ✅ | `internal/ai/report/{html,markdown}.go`、`internal/ai/reporting.go`、`api/v1/ai.go`（`/ai/reports/*`）；内联 SVG 图标 |
| 1c | `sa_job` 新增 AI 巡检任务类型 + 无人值守降级 + 连败自动停用 | ✅ | `internal/job/{model,service}.go`、`internal/ai/unattended.go`、`internal/app/porting.go`；连败计数（§11-A1）与 L3 护栏（§11-A2）已修复 |
| 2a | MCP Server（`/mcp` 端点，Bearer Token，默认只发只读工具） | ✅ | `internal/ai/mcp/server.go`、`internal/ai/mcpserver.go`、`api/router/router.go` |
| 2b | MCP Client（`mcp__<服务>__<工具>`，2 分钟对账） | ✅ | `internal/ai/mcpclient.go`、`sa_ai_mcp_servers` 表；对账定时器（§11-A3）与请求头加密已落地 |
| 3a | 主机安全中心（基线/登录/防火墙/FIM/威胁/评分，Linux+Windows） | ✅ | `internal/security/`（16 文件纯检查包）、`internal/securitysvc/`、`api/v1/security.go` |
| 3b | 多机体检（proto 扩展 + Agent 检查运行器 + Collector 下发/入库） | ✅ | `server/api/proto/collector/v1/collector.proto`、`server/internal/collector/{collector,security}.go`、`server/internal/state/securityscan.go`、`client/internal/security/`、`client/internal/transport/grpc.go` |
| P3 补齐 | 告警 AI 分析：自动触发 + 限流 + 报告落库 + 追问 + 新只读工具 | ✅ | `internal/ai/alert_analysis.go`、`internal/ai/export.go`、`internal/resourcealert/service.go`、`internal/app/porting.go` |
| 4（P8） | 变更管理：事实层 + 6 源采集 + 复核 + 列表/详情 + 时间轴 + 窗口对比 + 攻击链并入 + 采集设置下发 + 本机快照/远端回滚 + 忽略规则生效 + 同期信号 + AI/事件中心融合 | ✅ | `webserver/internal/change/`、`api/v1/change.go`、`app/change_wire.go`、`client/internal/perception/`、`server/internal/collector/{change_settings,change_restore}.go`、`web/src/views/monitor/change/`、`008_change_menu_seed.sql`；G1–G12 修复记录见 §5.11.7 |
| 前端 | 安全中心页 / MCP 管理页 / AI 工具权限页 / 计划任务表单扩展 / 告警分析弹窗 | ✅ | `web/src/views/security/`、`web/src/views/ai/{mcp,permissions}/`、`web/src/views/monitor/job/`、`web/src/views/monitor/alert/components/AlertAiAnalysisDialog.vue` |
| 菜单 | AI 中心 + MCP 管理 / 工具权限；新增安全中心目录与按钮权限 | ✅ | `internal/app/sql/005_porting_menu_seed.sql`（幂等） |

**零新增第三方依赖**：MCP 是手写 JSON-RPC 而非官方 SDK（`webserver/go.mod` 无 `modelcontextprotocol/*`），Agent 检查用已有的 `golang.org/x/sys`；未新增端口（`/mcp` 挂在面板端口 8090），未引入 CGO。

### 0.5 核验发现的缺陷 → 本批已全部修复

| 编号 | 原声明 | 原实际问题 | 修复方式 |
| --- | --- | --- | --- |
| A1 | AI 巡检连续失败 3 次自动停用 | cron 触发时失败计数用的是任务注册时的快照，每次失败只写回 1 | `internal/job/service.go` `bookkeepAgentRun` 改为从库里读当前 `fail_count` 再累加 |
| A2 | L3 硬禁止先于一切检查与审批 | 无人值守巡检的 `agent.Config` 未设 `Guard` | `internal/ai/unattended.go` 挂载 `guard.NewGuard(s.chatDataDirs)`，与交互会话、对外 MCP 端点同源 |
| A3 | MCP Client 每 2 分钟对账 | `StartMCPReconciler` 全仓库无调用点 | `cmd/webserver/main.go` 启动 `RunMCPReconciler`；`Reload` 对配置未变的连接也重拉工具清单（远端新增/下线工具可被同步） |
| A4 | 面板自保护（数据目录） | 护栏只注入了 `reports_dir` | 护栏改为目录集合（报告归档 / 备份 / 上传，`ChatDeps.DataDirs`），匹配改为路径组件级（`mydata` 之类不再误伤，删除父目录同样命中） |

详情见 §11-A。

---

## 1. aiOPS 可行性（原《可行性报告》）

### 1.1 数据源（全部是平台既有数据，无需新建采集）

| 数据 | 位置 | aiOPS 用途 |
| --- | --- | --- |
| 资产/心跳 | `agents` 表（monitorDB） | 目标选择、资产画像 |
| 时序指标 | InfluxDB（cpu/mem/disk/net/system/docker 等，白名单校验） | 异常检测、趋势解释、根因佐证 |
| 告警规则/告警/事件 | `alert_rules` / `alerts`（含 attribution 快照）/ `alert_events` | 告警分析与报告的核心输入 |
| SSH 命令审计 | `ssh_commands`（命令流）+ asciinema 录像 | 事后追溯、AI 回放理解 |
| 高危命令规则 | `dangerous_commands` | AI 执行的硬防线（已复用） |
| 计划任务 | `sa_job` / `sa_job_log` | 巡检结果落地、定期报告触发 |
| 远程桌面会话 | `rdp_sessions` + guac/native 录像 | VNC 场景的 AI 上下文（截图） |

### 1.2 基础设施（全部复用，零新增中间件）

- Web 框架 Gin + JWT + 自研权限 slug（`RequirePerm`），RBAC 菜单种子 SQL 幂等。
- SSE：服务端 `internal/eventhub` + `api/v1/monitor.go` 端点先例；AI 对话是「一次运行一条流」（`api/v1/ai.go` 的 `StreamChatRun`）。
- WebSocket（gorilla）：SSH/RDP/VNC 终端；首帧会话号下发（终端页绑定 AI 面板）。
- 密钥加密：`internal/remote/crypto.go` AES-256-GCM（与 remote 凭据同源派生），LLM API Key 与外部 MCP 请求头均加密落库。
- PostgreSQL 双句柄（webDB / monitorDB）+ GORM AutoMigrate。

### 1.3 底座能力盘点（P1–P2 批次 + 平台既有）

| 能力 | 位置 | 状态 | 说明 |
| --- | --- | --- | --- |
| LLM 协议层 | `webserver/internal/ai/llm/`（移植自 Motty，纯标准库） | ✅ | OpenAI Chat Completions / Responses + Anthropic Messages；SSE 流式、代理、停滞看门狗、XML/DSML 工具调用兼容、密钥清洗、token 用量统计；单测通过 |
| 服务商管理 | `webserver/internal/ai/service.go`、`catalog.go` + `api/v1/ai.go` | ✅ | 10 个预设（Claude / OpenAI / Gemini / DeepSeek / Kimi / Qwen / Zhipu / MiniMax / Ollama + 自定义，见 `web/src/constants/ai-presets.ts`）；API Key 加密、模型目录动态拉取/手动添加、连通测试、助手设置 |
| ReAct Agent 循环 | `webserver/internal/ai/agent/` | ✅ | 步数上限、历史裁剪、结果钳制、脱敏 redact |
| 命令风险分级 | `webserver/internal/ai/risk/` | ✅ | 命令词法分析 → Low/Medium/High/Critical + 理由 |
| 审批门 | `webserver/internal/ai/gate/` | ✅ | chat=只读，agent=分级审批，Critical 永不自动 |
| 命令执行捕获 | `webserver/internal/ai/capture/`、`shellkind/` | ✅ | 命令包装注入可见 pty，探针抓输出/退出码，用户实时可见 |
| 读屏 | `webserver/internal/remote/scrollback.go` | ✅ | 会话级纯文本环形缓冲（ANSI 剥离，500 行） |
| 终端 AI 面板 | `web/src/views/ai/chat/components/AiPanelDrawer.vue` | ✅ | SSH/VNC 双形态：目标选择器、问答/代理切换、建议提示词、工具卡片、审批卡片、SSE 流式渲染、对话历史（含 HTML 导出） |
| VNC 截图/操作 | `webserver/internal/remote/vncnative/`（`ai.go`/`serve.go`/`frame.go`） | ✅ | 帧缓冲 → PNG 给视觉模型；点击/输入注入 |
| 计划任务 | `webserver/internal/job/` | ✅ | robfig/cron/v3，`sa_job`/`sa_job_log`，动态增删 |
| 告警两层 | `server/internal/evaluator/`、`webserver/internal/resourcealert/` | ✅ | 离线评估器 + 资源阈值规则（Influx Flux 查询）；fired/recovered 事件回调 |
| 远程终端 / 桌面 | `webserver/internal/remote/` | ✅ | SSH over WebSocket + xterm + asciinema 审计回放；RDP/VNC（Guacamole + 原生 RFB） |
| 危险命令硬拦截 | `webserver/api/v1/dangerous_command.go` | ✅ | 规则表已接入 AI 门控的 `HardBlock` |
| 多机通道 | `client/` + `server/` | ✅ | mTLS gRPC 双向流，Telegraf → Agent → Collector |

### 1.4 可行性结论与依据

**结论：可行。**

1. **协议层零依赖**：Motty 的 llm 包纯标准库，已整体移植并通过单测——不引入 OpenAI/Anthropic SDK 的供应链与版本负担；任何 OpenAI 兼容厂商与 Claude 皆可接入，内网可指向自建网关（vLLM/One-API）。
2. **数据就绪**：告警含 attribution 快照与 dedup，时序库白名单查询接口成熟；分析层不需要新采集链路。
3. **安全模型可守**：命令不直接落 shell，而是经过「risk 分级 → 策略放行/人工审批 → 平台高危规则硬拦截 → capture 包装执行 → `ssh_commands` 审计 + 录像」五道工序，每一步可独立回退。
4. **交互模式已被验证**：终端旁的问答/代理双模式与 Motty 桌面端一致，学习成本低。

**主要风险**（对策见 §8）：模型幻觉导致的错误命令、API 成本、审批疲劳。

### 1.5 评估时的缺口 → 现状

评估报告（实现之前）对 Meerkat 的缺口判定，以及截至本文整理时的状态：

| 评估时的缺口 | 现状 |
| --- | --- |
| 无 MCP（全仓库无 SDK、无 `/mcp` 路由、无 `internal/ai/mcp/` 包；可行性报告把 P4/P5 列为路线图） | ✅ 批次 2a/2b 已落地（§5.4、§5.5） |
| 无主机安全检测 | ✅ 批次 3a/3b（§5.6、§5.7） |
| 无报告生成 | ✅ 批次 1b + P3 落库（§5.2、§5.8） |
| 无无人值守语义 | ✅ 批次 1c（§5.3） |
| AI 工具只有 7 个且无风险等级标注 | ✅ 现为 13 个内置工具 + 外部 MCP 工具动态注册，均带风险等级（§5.1） |
| 审批门无持久化（无 HITL 落库续跑） | 🟡 审批已落库留痕；重启后不续跑（决策记录，§5.10） |
| 无 `/metrics` | ⏸ 暂缓（§9） |

---

## 2. OpsMini 全景（移植源分析，原《评估报告》§1）

单机运维面板，Go 1.27 + Gin + GORM + SQLite，前端 go:embed，`internal/` 约 5.8 万行 Go。核心模块分布：

| 模块 | 代码量 | 内容 |
| --- | --- | --- |
| `internal/aiagent/` | 7,614 行 | 自研 ReAct 内核（`loop.go` 926 行）+ 工具注册表 + L3 护栏 + HITL 人工确认 + MCP 双向 + 会话记忆 |
| `internal/aiagent/tools/` | 2,744 行 | 41 个内置工具（官网宣传 29+，代码实际 41） |
| `internal/llm/` | 1,989 行 | OpenAI 兼容 / Anthropic / Azure / Gemini 四种线协议，流式 tool_calls |
| `internal/service/` 安全套件 | ~3,743 行 | 评分 / 基线 / 登录安全 / 防火墙 / FIM / 威胁检测，Linux+Windows 双套 |
| `internal/service/cron.go` 等 | — | robfig/cron/v3，任务第四类型 `kind=agent` |
| `internal/aiagent/{report,reporthtml,markdown}.go` | ~1,000 行 | 单文件 HTML 报告渲染三件套 |
| `third_party/windows_exporter/` | vendor 树 | windows_exporter 0.32.1 原样内嵌（go.mod replace），`/metrics` 与 Grafana 面板兼容 |
| `internal/agent/` | 3,318 行 | gRPC 出站客户端（被 OpsAnt 纳管；仓库内无服务端） |

### 2.1 AI Agent 内核要点

- **工具即普通 struct**：`Tool{Name, Schema(JSON Schema), Risk(L0–L3), Perm, Preview, Execute, Source}`，Schema 与 MCP inputSchema 同构——这是它能「白送」MCP Server 的原因。
- **41 工具分三档**：L0 只读 19 个、L1 低危写 14 个、L2 高危写 8 个。
- **执行流水线**：RBAC 过滤 → preview/爆炸半径 → L3 硬禁止扫描（最先执行）→ 写预算/影子模式 → 策略判定（直接执行 / 挂起等确认 / 无人值守直接拒绝）。
- **HITL**：待确认记录落库（10 分钟 TTL），批准后从数据库恢复完整消息序列续跑，同轮后续调用补「未执行」结果。
- **诊断提示词**：无人值守运行强制四段输出（问题环节 / 证据 / 推断(置信度) / 下一步与证据缺口），并执行**事后验证**（`safety/postverify.go`）。

### 2.2 分级授权（L0–L3）

| 等级 | 定义 | 行为 | OpsMini 代码位置 |
| --- | --- | --- | --- |
| L0 | 只读 | 免确认自主执行 | `types.go` `RiskReadonly` |
| L1 | 低危写 | 默认需确认，管理员可按工具放开 | `guard.go` `PolicyFor()` |
| L2 | 高危写 | 每次必须人工批准，不可放开 | 同上 + `hitl.go` |
| L3 | 禁止 | 执行前拦截，批准也不执行 | `guard.go` 14 条正则 + 面板自保护 |

L3 模式清单：`rm -rf /`（含关键目录）、`mkfs`、`dd of=/dev/sd*`、重定向覆盖块设备、关机重启、`chmod -R 777 /`、fork 炸弹、清空 iptables/nft、覆盖 `/etc/passwd|shadow|sudoers`、清历史、`rmmod`、`kill -9 1`，外加面板自保护两条（禁删数据目录、禁封面板端口）。

### 2.3 双向 MCP

- SDK：官方 `github.com/modelcontextprotocol/go-sdk v1.8.0`。
- **Client**（`mcpclient.go`，387 行）：DB 存配置，stdio + Streamable HTTP 双传输，自定义请求头；工具以 `mcp__<服务>__<工具>` 注册进共享 Registry，风险由 `readOnlyHint` 推导；每 2 分钟对账，改配置不重启。
- **Server**（`mcpserver.go`，190 行）：`/mcp` 端点（Streamable HTTP，stateless），Bearer Token 独立鉴权，默认只发布 L0/L1 工具，L3 对远程调用同样生效，全程审计（操作者记 `mcp-client`）。

### 2.4 主机安全（评分 + 五模块，Linux/Windows 双套）

评分模型：**基线 40 + 登录 20 + 防火墙 15 + FIM 15 + 威胁 10 = 100**；≥90 优秀 / ≥75 良好 / ≥60 一般 / <60 危险。单项扣到 0 为止，输入相同分数必同（可复现、可对比）。

| 模块 | Linux | Windows |
| --- | --- | --- |
| 基线 | 14 项（权重 32）+ 25 项 CIS 风格扩展（`baseline_extra.go`） | 独立 8 项：UAC、SMBv1、防火墙三配置文件、RDP NLA、Defender 实时防护、自动更新、Guest 账户、管理员组人数——全部走注册表 + PowerShell JSON，刻意不用 `net accounts`/`netsh` 等本地化输出命令 |
| 登录安全 | tail 5000 行 auth.log/secure，暴破=同账户失败≥5 | 事件日志 4624/4625（`Get-WinEvent`→XML），只统计人类登录类型，异常=Administrator 远程登录 |
| 防火墙 | ufw/firewalld/iptables 自动识别，启用前先放行面板端口+SSH 22 | `Get-NetFirewallRule` 读 + `netsh advfirewall` 写，规则带 `OpsMini-` 前缀只删自己建的，启用前先放行 3389 |
| FIM | 8 个系统关键文件 SHA256，60 秒轮询，变更后基线自动前移 | hosts/win.ini/PowerShell profile/System32\Tasks XML 前 80 个/启动目录 |
| 威胁检测 | 挖矿关键词 11 个 + `/tmp`/`/dev/shm` 可执行进程 + 可疑 crontab/rc.local/systemd | Run/RunOnce 注册表键 + mimikatz/nc 等 9 个进程名 + Defender 被禁用；5 分钟一轮，按 kind+name 去重 |

另有 `security_report.go` 合规报告（HTML）。

### 2.5 定时 AI 任务 + 报告

- 「Agent 任务」是计划任务的第四种类型（`kind=agent`），调度/启停/失败告警复用现成机制；连续失败 3 次自动停用；默认超时 600 秒、步数上限 12。
- **无人值守降级**：`Unattended=true` 时命中「需确认」的工具直接拒绝，拒绝原因回灌给模型，记入 `skipped_tools`，出现在报告与通知里。
- **报告**：单文件 HTML——样式内联、无脚本、无外部依赖、无图片，先整体转义再套 Markdown 行内规则 + 严格 CSP。头部 meta chips，正文四段分析，附录每次工具调用一行。`.html` + `.md` 双格式归档，提供打开(inline)/下载(attachment) 端点。**没有图标、没有 JS 图表。**

---

## 3. 移植评估的决策要点（原《评估报告》§3–§6）

评估报告给出的方案要点保留如下，作为各落地项的「设计基线」；实现结果与偏差在 §5 逐项对照。

| 项 | 评估方案 | 落地结果 |
| --- | --- | --- |
| MCP Server | 移植 motty 手写版（零依赖，每个调用过审批门） | ✅ 见 §5.4 |
| MCP Client | 参考 opsmini 模式用官方 SDK（需按 AGENT.md §9 记录新增依赖理由） | ✅ 实际改为手写，零新增依赖（§5.5） |
| 分级授权 | guard/HITL 语义嫁接到现有 `gate` + `risk`；Windows 另配 L3 规则 | ✅ 见 §5.1 |
| 主机安全 | 阶段 1 中心自检 → 阶段 2 下沉 monitor-agent（proto 走 AGENT.md §6 流程，只增不改号） | ✅ 见 §5.6、§5.7 |
| 定时 AI 巡检 | 扩展 `sa_job` + 无人值守 Runner + 连败停用 | ✅ 见 §5.3 |
| 单文件 HTML 报告 | 三件套整体移植 + 图标/图表增强 | 🟡 见 §5.2（图标已做，图表未做） |

原评估的落地顺序为「批次1 AI 闭环（约 2 周）→ 批次2 MCP（约 2 周）→ 批次3 主机安全（约 3 周）」，单人合计约 6–7 周；三个批次的实际交付状态见 §0.4。

---

## 4. 架构适配与红线核对（原《评估报告》§5）

| 关注点 | 结论 |
| --- | --- |
| CGO（R9） | ✅ 未引入：MCP 手写、`x/sys/windows/registry`、robfig/cron 均纯 Go |
| Docker（R10） | ✅ 不涉及 |
| 监控模块红线 | 评估结论为「不动 `monitor.go` 与 `views/monitor/*`」。后端 `webserver/api/v1/monitor.go` 的修改时间仍是 10-12，未随本批次改动；前端在 `web/src/views/monitor/job/index.vue`（AI 巡检任务表单）和 `web/src/views/monitor/alert/`（「AI 分析」入口与分析弹窗）有**增量改动**——`webserver/docs/architecture.md` §6 把 `web/src/views/monitor/*` 列为「行为不变、修改需格外谨慎」，是否触及红线请仓库负责人复核 |
| 数据职责（R8） | ✅ 安全结果、AI 会话与分析报告存 PostgreSQL；报告 HTML 文件落盘 `reports_dir` |
| proto 变更（AGENT.md §6） | ✅ 两端重生成、只增字段不改号、旧 Agent 零值容忍 |
| 新增第三方依赖（AGENT.md §9） | ✅ 零新增，不触发架构评审 |
| Windows 优先 | ✅ 安全套件带 `//go:build windows` 变体 |
| L3 规则的 OS 适配 | ✅ Linux + Windows 规则并集 |

---

## 5. 落地详情（设计 → 实现 → 偏差）

### 5.1 分级授权 L0–L3 + 高危确认（批次 1a）

执行流水线（`webserver/internal/ai/agent/agent.go` 的 `executeTool`）：未知工具检查 → **L3 护栏**（先于一切，三个入口——交互会话 / 无人值守巡检 / 对外 MCP 端点——均已挂载） → 分级策略（deny 拒绝；人工覆盖的 confirm 与外部 MCP 白名单默认在无人值守时拒绝、交互时强制审批；按固有风险推导的 confirm 不强制审批，交给门控按 `ai.auto_up_to` 阈值与具体命令分级判定） → 门控（命令风险分级 + 平台高危硬拦截 + 审批卡片 + 上帝模式） → 执行 → 结果限长/脱敏。拒绝以文本回给模型，不中断运行。

| 设计要点 | 实际实现 | 状态 | 缺口 |
| --- | --- | --- | --- |
| 工具加 `Risk` 字段 | `tools.Spec.Risk`：`readonly` / `low_write` / `high_write`；未标注按 `Kind` 推导（read→L0，exec→L2） | ✅ | — |
| 外部工具白名单语义 | `tools.Spec.External`：外部 MCP 工具即使只读，未显式设为 auto 前默认需确认（决策来源标记 `external`） | ✅ | — |
| L3 护栏（Linux 14 条正则 + Windows 另配一组） | `guard/guard.go` 内置 **16 组规则**：rm-root、rm-wildcard-root、mkfs、dd-disk、redirect-disk、power、chmod-root、fork-bomb、flush-firewall、overwrite-auth、history-wipe、kill-init、kernel-module + Windows 的 win-disk-wipe、win-recursive-delete、win-boot；大小写不敏感，递归扫描调用参数里的全部字符串 | ✅ | — |
| 复用危险命令规则表作数据源 | 未复用：护栏是独立规则表；平台高危命令表仍经门控 `HardBlock` 二次拦截，两套规则并存 | 🟡 | 两套规则需分别维护（决策记录） |
| 面板自保护（禁删数据目录、禁封面板端口） | `scanPanelBreach`：破坏性动词 + 任一平台数据目录（报告归档 / 备份 / 上传）按路径组件匹配即拒，删除父目录同样命中；「禁封面板端口」由防火墙模块的防锁死承担 | ✅ | — |
| 按工具策略（免确认/需确认/禁用） | `policy/policy.go`：deny、confirm、auto 覆盖均直接生效（auto 含 L2，执行前仍过 L3 护栏与门控的 Critical / 硬拦截）；无覆盖时 L0 自动、L1/L2 按风险需确认（交互式助手再由门控按 `ai.auto_up_to` 阈值与命令分级判定是否自动放行）；存 `sa_ai_settings` 键 `ai.tool_policy` | ✅ | — |
| 无需确认直接执行阈值 / 上帝模式 | `gate/gate.go`：`AutoUpTo` 风险阈值 + `BaseLevel`（工具固有等级）/ `ForceConfirm` / `ForceAuto`；`ai.auto_up_to = god` 为上帝模式，跳过一切人工确认（人工覆盖 confirm、外部 MCP 白名单默认均免确认），Critical 命令、L3 护栏与平台高危硬拦截仍生效；探测 / 运维工具的预组装命令经 `Spec.CommandOf` 进入门控做 Critical 兜底与审计，危险路径 / 敏感文件 / 1 号进程在组装前拒绝 | ✅ | — |
| HITL 持久化（落库、10 分钟 TTL） | `approvals.go`：`sa_ai_approvals` 记录 pending → approved / rejected / expired，含操作人；每分钟 `SweepApprovals` 标记过期；「AI 工具权限」页可回查 | ✅ | — |
| 批准后恢复消息序列续跑 | 未做：运行重启/页面刷新后中断的运行不续跑，未决记录标记过期 | ⚪ | 需消息序列全量落库与恢复定位，量级过大，刻意不做 |
| 工具权限页 | `web/src/views/ai/permissions/index.vue`：每工具一行（风险 / 当前策略 / 生效动作 / 来源），策略可选 auto / confirm / deny | ✅ | — |
| 事后验证（postverify） | 未做 | ⚪ | 评估建议「先随分级授权引入」，实际未实现 |

**内置工具与风险等级（共 31 个 = 平台级 6 + 会话级 7 + 目标机探测/运维 18，另有外部 MCP 工具动态注册）**

| 工具 | 挂载范围 | 等级 | 说明 |
| --- | --- | --- | --- |
| `list_agents` | 平台 | L0 | 列出全部纳管主机（id、主机名、在线状态、IP、OS） |
| `host_resources` | 平台 / SSH 会话 | L0 | 读时序库 CPU / 内存 / 磁盘 / 负载 |
| `query_metrics` | 平台 | L0 | 按测量类别（cpu/mem/disk/net/system/docker 等）+ 时间窗 + 字段过滤查时序点 |
| `query_services` | 平台 | L0 | 列出主机的服务/端口探测状态（名称/状态/延迟/最后错误） |
| `query_alerts` | 平台 | L0 | 查活动 / 历史告警 |
| `security_status` | 平台 | L0 | 中心本机安全评分摘要 |
| `agents_security` | 平台 | L0 | 全部纳管主机的基线摘要 |
| `list_sessions` | SSH / VNC 会话 | L0 | 列出 AI 可见会话 |
| `terminal_read` | SSH 会话 | L0 | 读终端可见内容 / 回滚 |
| `terminal_exec` | SSH 会话 | L2 | 在可见终端执行一条命令 |
| `terminal_send` | SSH 会话 | L2 | 向终端发送原始输入 |
| `desktop_screenshot` | VNC 会话 | L0 | 远程桌面截图 |
| `desktop_act` | VNC 会话 | L2 | 点击 / 输入 / 按键 |
| `sys_overview` | SSH 会话 | L0 | 目标机一次总览：主机名 / 内核 / 运行时间与负载 / 内存 / 根分区 / 登录用户 / 进程数（移植自 OpsMini） |
| `list_processes` | SSH 会话 | L0 | 按内存 / CPU 排序列出目标机进程 Top N |
| `list_ports` | SSH 会话 | L0 | 列出目标机监听端口与进程（ss/netstat） |
| `list_disks` | SSH 会话 | L0 | 列出目标机真实分区与使用率（过滤伪文件系统） |
| `list_network` | SSH 会话 | L0 | 列出目标机网卡与内核路由表 |
| `list_services` | SSH 会话 | L0 | 列出 systemd 服务状态（running / failed 过滤） |
| `dir_usage` | SSH 会话 | L0 | 目录总大小 + 占用最大的子项排行（du） |
| `read_file` | SSH 会话 | L0 | 读目标机文本文件开头（限长） |
| `search_logs` | SSH 会话 | L0 | 在目标机日志尾部按固定字符串搜关键词 |
| `clean_temp` | SSH 会话 | L1 | 清理 /tmp 与 /var/tmp 超过 N 天的文件 |
| `truncate_log` | SSH 会话 | L1 | 备份后把日志截断到最后 N 行（保持 inode） |
| `freeze_process` | SSH 会话 | L1 | SIGSTOP 冻结进程（可恢复） |
| `resume_process` | SSH 会话 | L1 | SIGCONT 恢复冻结进程 |
| `kill_process` | SSH 会话 | L2 | 向进程发 SIGTERM / SIGKILL |
| `write_file` | SSH 会话 | L2 | 写目标机文件（覆盖 / 追加，先备份，base64 传输杜绝注入） |
| `delete_path` | SSH 会话 | L2 | 删除目标机路径（先展示体积；危险路径由 L3 护栏拦截） |
| `compress_dir` | SSH 会话 | L2 | 目录压缩为 tar.gz 备份 |
| `modify_sshd` | SSH 会话 | L2 | 修改 sshd_config 单项（先备份 + sshd -t 校验） |
| `mcp__<服务>__<工具>` | 外部 MCP | 只读注解 → L0，否则 L1；均默认需确认 | 见 §5.5 |

目标机探测 / 运维工具的实现要点（`internal/ai/tools/probe.go` + `internal/ai/chat_tools_probe.go`）：
命令由服务端按结构化参数**预组装**（路径 / 关键词 / PID / sshd 取值全部做字符集校验，杜绝参数注入——这是只读类能以 L0 免确认开放的前提）；写文件内容经 base64 传输；全部面向 POSIX 目标机，在用户的可见终端以 capture 包装执行（操作过程用户全程可见），PowerShell / 网络设备会话明确报错。系统提示词已引导模型：排障优先用只读探测工具，变更操作用对应的专用工具而不是 `terminal_exec` 拼命令。

### 5.2 单文件 HTML 报告（批次 1b + 增强）

| 设计要点 | 实际实现 | 状态 | 缺口 |
| --- | --- | --- | --- |
| 渲染三件套整体移植 | `internal/ai/report/markdown.go`（先整体 HTML 转义再套行内规则，498 行）、`report/html.go`（自包含 CSS，244 行）、`internal/ai/reporting.go`（Markdown 组装 + 归档） | ✅ | — |
| 自包含：样式内联、无脚本、无外部依赖、无图片 | 头部 meta chips（状态 / 步数 / 工具调用 / 耗时 / 被拒绝清单 / 生成时间），正文结论 + 逐工具调用附录 | ✅ | — |
| 增强：内联 SVG 图标集 | `report/html.go`：品牌盾标 + 状态徽章图标（对勾 / 叉号 / 感叹号），`currentColor` 继承配色，不破坏自包含 | ✅ | — |
| 增强：多机汇总 | 巡检报告自动追加「纳管主机安全基线概览」附录（`AgentsSecurityText`：全平台得分 + 逐主机得分与未通过项） | ✅ | — |
| 增强：数据源扩展（`query_metrics` 趋势段落） | `query_metrics` 工具已建（§5.1），模型可在巡检中拉真实曲线数据写趋势分析 | ✅ | — |
| 增强：AI 会话导出 | `GET /api/v1/ai/chat/export?session=`（复用报告三件套渲染单文件 HTML）；「对话历史 → 消息明细」页有「导出 HTML」按钮 | ✅ | — |
| 打开(inline) / 下载(attachment) 端点 + 严格 CSP | `GET /api/v1/ai/reports/view`、`/download`；响应头 `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'; img-src data:`、`X-Content-Type-Options: nosniff`、`Content-Disposition`；路径穿越双重校验 | ✅ | — |
| `?token=` 查询串鉴权 | 未做：沿用平台 JWT（前端以 blob 拉取后新窗口打开 / 触发下载） | ⚪ | — |
| 增强：图表（内联 SVG/CSS 图表，或内嵌 echarts） | 未做，报告仍无图表 | ⚪ | — |
| `.html` + `.md` 归档到 `<reports_dir>/<任务名>/` | ✅ 成败都归档（「跑坏了也要留下证据」） | ✅ | — |

### 5.3 定时 AI 巡检任务（批次 1c）

| 设计要点 | 实际实现 | 状态 | 缺口 |
| --- | --- | --- | --- |
| `sa_job` 增加 AI 任务类型 | 复用既有字段：`invoke_target = aiAgentTask`；新增列 `agent_prompt`、`agent_max_steps`（默认 12）、`agent_timeout_seconds`（默认 600，上限 3600）、`fail_count`、`last_report`、`last_status`、`last_run_at`、`skipped_tools`（AutoMigrate 幂等） | ✅ | — |
| 内置 5 个预设提示词 | 计划任务表单提供 5 个预设（主机综合 / 安全专项 / 磁盘容量 / 服务健康 / 告警异常复盘），下拉预览 + 一键填入 | ✅ | — |
| `notify` 字段（失败通知） | 未做：自动停用原因写入 `remark`，无主动通知 | ⚪ | — |
| 无人值守 Runner：命中「需确认」直接拒绝并回灌模型，记入 `skipped_tools` | `internal/ai/unattended.go`：`Unattended=true` + 审批回调恒拒绝；拒绝文案回给模型继续推理；系统提示词强制四段式结论 | ✅ | — |
| 无人值守挂载 L3 护栏 | `agentCfg.Guard = guard.NewGuard(s.chatDataDirs)`（本批修复） | ✅ | — |
| 连败 3 次自动停用、保存复位计数、默认超时 600 秒 | `bookkeepAgentRun` 以库中当前计数为基数累加（本批修复，cron 路径可正常触发自动停用）；`UpdateJob` 置 `fail_count = 0` | ✅ | — |
| 工具集 | 平台只读工具 + 外部 MCP 工具；终端类工具依赖活跃会话，巡检不可用（刻意：无人值守不开 shell） | ✅ | — |
| 工具调用留痕进报告附录 | `ToolCallRecord` 逐次记录工具 / 参数 / 结果 / 是否被拒 | ✅ | — |

### 5.4 MCP Server（批次 2a）

| 设计要点 | 实际实现 | 状态 | 缺口 |
| --- | --- | --- | --- |
| 移植 motty 手写版 | 只移植了 `server.go`（577 行）：单端点、Bearer Token、会话表、批次、协议版本协商；`stdio.go` / `bridge.go` 未移植 | ✅ | stdio 未做 |
| 端点 | `POST` / `DELETE /mcp`，挂在面板端口 8090 | ✅ | 原设计路径是 `/api/v1/ai/mcp`，实际为 `/mcp` |
| 独立 Bearer Token，不走 JWT | 32 字节 base64url 随机令牌（≥24 位可打印 ASCII），SHA-256 后常量时间比较；首次开启自动生成，可重置 | ✅ | — |
| 会话 `Mcp-Session-Id`、批量 ≤16、协议版本协商 | 支持 2025-06-18 / 2025-03-26 / 2024-11-05；会话表上限 128（LRU）；请求体 ≤1 MiB；单次调用超时 5 分钟 | ✅ | — |
| 回环 + Origin 校验 | 未做 | ⚪ | — |
| 发布只读查询工具 | 实际发布平台级只读工具（`list_agents` / `host_resources` / `query_metrics` / `query_services` / `query_alerts` / `security_status` / `agents_security`）+ 外部 MCP 只读工具 | ✅ | — |
| 默认只发布 L0/L1；L2 需显式开关；L3 永远拦截 | 更严格：**默认只发布只读工具（L0）**，「允许高危」开启后才发布非只读工具；L3 护栏 + 分级策略对远程调用同样生效 | ✅ | — |
| MCP 侧审批走平台通知，未审批超时拒绝 | 无审批通道：策略为 confirm 的调用直接拒绝（除非开启「允许高危」） | 🟡 | — |
| 审计操作者记 `mcp-client` | 以 `slog.Info` 记日志，未写库 | 🟡 | — |
| 设置页：开关、令牌管理、一键复制客户端配置 | 「AI 中心 → MCP 管理」 | ✅ | — |

### 5.5 MCP Client（批次 2b）

| 设计要点 | 实际实现 | 状态 | 缺口 |
| --- | --- | --- | --- |
| 官方 Go SDK | **手写 Streamable HTTP 客户端**（JSON-RPC 2.0，与 motty Server 同源），零新增第三方依赖 | ✅ | 方案变更，已记录 |
| stdio + Streamable HTTP 双传输 | 仅 Streamable HTTP | 🟡 | stdio 暂缓（无消费入口） |
| 注册表 `sa_ai_mcp_servers` | 表含 `name` / `url` / `headers_cipher` / `has_headers` / `timeout_seconds` / `enabled` / `remark`；无 transport / command 字段 | ✅ | — |
| 自定义请求头（含 Bearer），env 加密 | 请求头以 JSON 数组配置；**AES-256-GCM 加密落库**（`headers_cipher`，与服务商 API Key 同源密钥），接口只回 `hasHeaders`，编辑留空保持不变 | ✅ | 凭据密钥未配置时保存会报错（与服务商 Key 语义一致） |
| 命名 `mcp__<服务>__<工具>`，风险由 `readOnlyHint` 推导 | 服务名 / 工具名清洗为 `[A-Za-z0-9_-]`；只读 → L0，否则 → L1；描述加 `[MCP:<服务>]` 前缀 | ✅ | — |
| 白名单语义（待强化 ③） | 外部工具统一 `External` 标记：默认需确认，「AI 工具权限」显式设为 auto 才进入自动执行清单 | ✅ | — |
| 每 2 分钟对账 | `StartMCPReconciler` 随 webserver 启动（本批修复）；对配置未变的连接也重拉工具清单 | ✅ | — |
| 改配置不重启（保存即重连） | 增 / 改 / 删后异步 `Reload`；启动时加载一次 | ✅ | — |
| 连接失败原因落到状态接口 | `lastErr` → `GET /api/v1/ai/mcp/status`，页面「连接状态」弹窗可见 | ✅ | — |
| 进共享工具注册表，按标注走门控 | 并入交互会话、无人值守巡检与对外 MCP Server 的工具目录；可在「AI 工具权限」逐工具设 auto / confirm / deny | ✅ | — |

### 5.6 主机安全 — 中心自检（批次 3a）

| 设计要点 | 实际实现 | 状态 | 缺口 |
| --- | --- | --- | --- |
| 安全套件移植为纯检查包 | `webserver/internal/security/`（16 文件）：平台差异只在 `//go:build windows` / `!windows` 文件；仅标准库 + `x/sys`；包内不做数据库读写 | ✅ | Linux 变体未在本机编译 |
| 评分模型 40 / 20 / 15 / 15 / 10 = 100，四级评级 | `security/score.go` `ComputeScore`；pass 全权重、warn 半权重、fail 记 0 | ✅ | — |
| 三态 pass / warn / fail，按 `scan_id` 分批留历史 | `sec_baseline_results`，每批一个 `scan_id`，可对比 | ✅ | — |
| 基线体检 | Linux **47 项**（`baseline_unix.go`）/ Windows **8 项**（UAC、SMBv1、防火墙、RDP NLA、Defender、自动更新、Guest、管理员组人数；注册表 + PowerShell JSON，中文 Windows 不误判） | ✅ | — |
| 登录安全 | Linux：tail 5000 行 auth.log / secure，暴破=同账户失败≥5；Windows：`Get-WinEvent` 4624 / 4625，异常=Administrator 远程登录 | ✅ | — |
| 防火墙 | Linux：ufw / firewalld / iptables；Windows：`Get-NetFirewallRule` 读 + `netsh advfirewall` 写。**启用前自动放行面板端口与 22 / 3389 防锁死**；面板创建的规则带 `MonitorWeb-` 前缀，只有这类可从页面删除；写操作需 `security:firewall` 权限 + 管理员/提权 | ✅ | — |
| 文件完整性（FIM） | 60 秒 SHA256 轮询；Linux 8 个系统文件，Windows 监控 hosts / win.ini / PowerShell profile / 计划任务 XML（前 80 个）/ 启动目录；变更后基线自动前移（一次变更一条告警）；可手动重建 | ✅ | — |
| 威胁检测 | 5 分钟一轮；Linux 挖矿关键词 + `/tmp`、`/dev/shm` 可执行进程 + 可疑 crontab / rc.local / systemd；Windows Run / RunOnce 注册表键（-enc / iex / certutil / mshta）+ mimikatz 等进程 + Defender 状态；台账去重、消失自动结案、人工标记处理 | ✅ | — |
| 持久化 + 后台循环 + API | `internal/securitysvc/`、`api/v1/security.go`；后台循环 FIM 60s / 威胁 5m / 安全总览快照 30m；页面读快照，「立即体检」强制重算 | ✅ | — |
| AI 工具 `security_status`（L0） | ✅，另加 `agents_security`（L0） | ✅ | — |
| 安全中心页 | `web/src/views/security/index.vue`：安全态势（总分 + 五模块摘要）+ 六个页签 | ✅ | — |
| 合规报告（HTML，`security_report.go`） | 未移植 | ⚪ | 不在移植范围 |

### 5.7 主机安全 — 多机体检（批次 3b）

| 设计要点 | 实际实现 | 状态 | 缺口 |
| --- | --- | --- | --- |
| proto 两个 oneof 各加 `SecurityScanRequest` / `SecurityScanResult`，只增不改号，两端重生成 | `ServerMessage.security_scan_request = 6`、`AgentMessage.security_scan_result = 5`（scan_id / agent_id / ok / error / kind / score / payload_json）；两端 pb 均已重生成 | ✅ | — |
| 检查运行器放 `client/internal/security/`，Agent 只采集上报 | `security.Run(agentID, scanID, kind)` 支持 `baseline` / `threat`，产出自包含 JSON；`transport/grpc.go` 用 `scanWorker` 协程执行，不阻塞指标上报 | ✅ | — |
| Linux Agent 用 14+25 项；Windows 8 项 + 威胁 / FIM 变体 | 精简副本：Windows 8 项基线 + 威胁扫描；Linux **9 项**基线 + 威胁扫描 | 🟡 | 无 FIM / 登录 / 防火墙；`client` 与 `webserver` 是独立 module，无法共享 internal 包，按最小可用裁剪（决策记录） |
| 中心落 PG、评分、渲染页面 | Collector 写 `sec_agent_scans`（同 agent + scan + kind 幂等）；webserver 读快照展示逐主机得分、未通过项与全平台均分 | ✅ | — |
| 下发通道 | `POST /api/v1/security/agents/:agentId/scan` → `collector.admin_url` → Collector `POST /api/v1/agents/{id}/security-scan` → gRPC 流下发；在途守卫防重复下发（10 分钟超期放行） | ✅ | — |
| Collector 流注册表 + 单写者发送队列 | `streams map[string]chan` + 单写者 goroutine（gRPC 流不允许并发 Send） | ✅ | — |
| 防火墙写操作不下放 | Agent 侧没有任何写操作 | ✅ | — |
| 多机威胁台账合并 | Agent 的威胁结果已入库（`kind = threat`），页面只展示基线 | ⚪ | 后续版本完善 |

### 5.8 告警智能分析（P3，原《可行性报告》§4）

| 设计要点 | 实际实现 | 状态 | 缺口 |
| --- | --- | --- | --- |
| 触发 A：告警触发自动分析（同一 dedup_key 未闭合前不重复） | `resourcealert.Service.SetOnAlertEvent`：fired（新告警周期首次触发）时自动发起分析；app 装配层按 dedup_key 限流（`sync.Map` 记账，recovered 解除，发起失败允许下次重试） | ✅ | — |
| 触发 B：手动触发（告警列表「AI 分析」按钮） | 告警中心列表与详情抽屉都有「AI 分析」；弹窗优先回显最近一次持久化报告，无历史时自动发起新分析 | ✅ | — |
| 触发 C：定时巡检日报 | 由 AI 巡检任务覆盖（预设「告警异常复盘」+ 每日 HTML 报告归档） | 🟡 | 不是按告警汇总落 `sa_ai_reports` 的专用日报 |
| 分析管线：只读工具 + 可选 `terminal_exec` 验证 | 分析本体仍是带上下文的一次性问答（无工具）；但模型侧已有 `query_metrics` / `query_services` / `query_alerts` 只读工具可用于巡检类任务 | 🟡 | `terminal_exec` 深度分析开关未做（可选项） |
| 报告落库 `sa_ai_reports` | ✅（id / alert_id / agent_id / metric_key / severity / source / summary / model / tokens_in / tokens_out / created_at）；`GET /api/v1/ai/analysis-reports?alertId=` 查询 | ✅ | — |
| 前端：详情抽屉内嵌报告 + 「追问」 | 分析弹窗载入最近报告（标注来源/模型/时间），「重新分析」流式生成；追问输入框 → `POST /api/v1/ai/alert-analysis/followup`（带会话历史，问答模式） | ✅ | 无独立报告列表页（按告警查询已覆盖） |

原估时约 6–9 人日；主体已在本批交付。

### 5.9 其余路线图项

| 项 | 状态 | 说明 |
| --- | --- | --- |
| P6 RDP 远程桌面 AI 面板 | ⏸ | guacd 协议不暴露任意帧抓取；`DesktopScreenshot` 只对原生 VNC 会话可用 |
| P7 `terminal_exec_many` 批量执行 | ⚪ | 未做 |
| P7 SFTP 工具（`sftp_list/read/write/remove`） | ⚪ | 未做 |

### 5.10 决策记录（与评估报告的偏离）

| 项 | 评估原案 | 实际实现 | 原因 |
| --- | --- | --- | --- |
| MCP Client | 官方 Go SDK | 手写 Streamable HTTP 客户端（与 motty Server 同源 JSON-RPC 层） | 零新增第三方依赖，免架构评审；stdio 传输暂缓（无消费入口） |
| MCP Server 传输 | motty `server.go` + `stdio.go` | 只移植 `server.go` | stdio / bridge 无消费入口 |
| MCP 端点路径 | `/api/v1/ai/mcp` | `/mcp`（面板端口 8090） | 端点独立于 JWT 路由组挂载，只认 Bearer Token |
| MCP Server 发布范围 | 默认发布 L0/L1；发布 `terminal_read` / `terminal_exec` | 默认只发 L0；终端类工具不对外发布 | 外部客户端无法呈现审批弹窗；终端工具依赖活跃会话 |
| HITL 续跑 | 落库后可断点续跑 | 落库留痕 + 过期清扫；重启后中断不续跑 | 续跑需要消息序列全量落库与恢复定位，量级过大；留痕 + 审计已满足审批可追溯 |
| Agent 侧检查 | 复用全套检查 | 精简副本（Windows 8 项基线 + 威胁；Linux 9 项基线 + 威胁） | `client` 与 `webserver` 是独立 module，无法共享 internal 包；跨模块复制按最小可用裁剪 |
| 交互会话工具集 | 仅会话级工具 | 终端 / 桌面会话也合并 `list_agents` / `query_alerts` 等平台只读工具 | 提升 AI 排障能力（自然延伸，无风险） |
| L3 规则数据源 | 复用危险命令规则表 | 护栏独立规则 + 危险命令表经门控二次拦截 | 两者语义不同：护栏扫任意工具参数（含路径/配置写入），危险命令表只管终端命令 |
| OpsMini 工具集 | 41 个内置工具 | 移植 18 个目标机工具 + 13 个平台 / 会话工具；docker_*（R10 红线）、list_websites / list_databases / list_cron_jobs / cron_write（OpsMini 面板数据模型）、search_skills / install_skill（SkillHub）、remember / change_history / change_diff（记忆与 sentinel）、firewall_rule / block_ip / unblock_ip（远程防火墙写）、quarantine / snapshot 系列（隔离与快照体系）、exec_command（已有 terminal_exec 同语义）未移植 | 平台形态不同：OpsMini 是单机面板，本平台是「中心 + Agent」，目标机工具经 SSH 会话执行 |
| 监控详情页 | —（OpsMini 样式参考） | 服务器详情页改为 OpsMini 风格：基本数据 2×4 + 使用率三卡 + 统计四卡（进程总数 / 磁盘吞吐量 / 监听端口 / 网络即时速率；快照数据 30 秒刷新）+ 系统资源时序（1h/24h/7d）；仅改视图层，`/api/v1/monitor/*` 接口未动 | 用户指定；`views/monitor/*` 属「修改需格外谨慎」区域，数据口径未变 |

### 5.11 变更管理（变更感知，批次 4 / P8）

> 对照对象：OpsMini `internal/change/`（26 文件 / 4511 行）、`internal/api/v1/change.go`（589 行）、`web/index.html` 的 `changes` 页（列表 + 详情 + 忽略规则 + 采集设置）与 `internal/aiagent/tools/readonly_change.go`。
> 我方落点：`client/internal/perception/`（Agent 侧六源采集 + 本机快照 + 回滚执行）、`webserver/internal/change/`（中心事实层）、`webserver/api/v1/change.go`、`webserver/internal/app/change_wire.go`、`server/internal/collector/{change_settings,change_restore}.go`、`web/src/views/monitor/change/`、`webserver/internal/app/sql/008_change_menu_seed.sql`。
> 架构适配：OpsMini 是单机面板（Watcher 在面板进程内、快照与回滚在本机）；我方是「中心 + 多 Agent」，因此拆成 **Agent 采集上报 → Collector 队列 → webserver 摄入/复核/事实层**，表全部带 `agent_id`、哈希链**按 Agent 分链**；采集设置经 proto `ChangeSettings` 由中心下发；快照保存在 **Agent 本机**，中心只存索引，回滚经 `ChangeRestoreRequest` 下发由 Agent 执行并回传结果。
> **状态：G1–G12 全部修复（2026-12-15）**，以下各表已按完成情况重新标记。

#### 5.11.1 OpsMini 模块基线（设计不变量与关键口径）

- **三条不变量**：① 变更是事实不是判断（采集器只记录 what/when/from→to）；② 变更永不触发动作（信号 `family=change, severity=info`，触发层强制 shadow、`MaxWrites=0`、`AutoTools=nil`、拒绝写类工具）；③ 内容不可信（先脱敏后 diff，正文默认不进 Agent 提示词）。
- **6 个采集源**：file（fsnotify 实时 200ms 防抖 + 5m 周期，`/etc`、`/usr/local/etc`，2MB 上限）、package（dpkg/dnf 日志 30s tail + 包清单 30m 静默基线）、service（`systemctl list-units` 60s）、account（passwd/group/sudoers/sudoers.d + shadow/gshadow，30s）、firewall（iptables-save/nft/ufw/firewalld，5m）、cron（crontab/cron.d/spool + `systemctl list-timers`，1m）。
- **规则复核权重（`review.go` 实际代码）**：敏感路径 +0.45、重要配置 +0.20、噪音路径 −0.10、无操作者 +0.25、操作者推断 +0.10、公网 IP +0.30、root SSH +0.15、包管理器 −0.35、非工作时段 +0.15、周末 +0.05、1h 内反复改 +0.15、30m 内高危事件 +0.35、该操作者首次改敏感对象 +0.10；阈值 `suspicious ≥ 0.55`、`unclear ≥ 0.30`。
- **关联与攻击链**：`Related`（事件前 30m、minScore 0.3、最多 8 条、分层 1.0/0.9/0.8/0.7/0.6/0.4）；`ChainStage` 只在 `verdict=suspicious` 时返回 `persistence`（account/cron 恒是，config 需命中持久化路径）；变更只并入已有 execution/c2 的攻击链、永不新建。
- **列表/详情能力**：列表（类型/判定/关键词/时间过滤、复核与事件状态、攻击链摘要、时间轴、采集健康度含链校验与源存活）；详情（元信息、复核理由与「等待分析/分析中/已分析」、攻击链区块与跳转、影响对比 5 指标 + **同期信号**、diff、忽略此类变更、回滚）；关联变更在**事件详情**展示并注入 Agent 证据；忽略规则（glob `**`、生效于 Agent 文件源）；快照与回滚（变更前快照本机保存、回滚前 pre-restore 二次保护）。

#### 5.11.2 功能对齐矩阵（修复后）

| 能力 | OpsMini | 我方现状 | 状态 | 说明 |
| --- | --- | --- | --- | --- |
| 变更事实表 + 哈希链 | 6 张表、单机单链、锚点、Purge、VerifyChain | 8 张 `change_*` 表、按 agent 分链、锚点/配额/Purge/VerifyChain；`ChainHash` 输入集合一致 | ✅ | 多机分链是结构性适配 |
| 列表页骨架 | 采集状态卡 + 时间轴 + 类型/判定筛选 + 表格 + 分页 + 忽略规则/刷新 | 同结构 + 主机筛选/列、关键词搜索 | ✅ | 见 §5.11.5 |
| 采集状态卡 | 链完整/异常常驻徽标 + 已校验条数 + 用量 + 6 源真实运行态 | `Stats` 返回 `chain`（VerifyChain）常驻徽标；`Health` 读取 Agent 心跳 `change_sources_json` 真实源存活（未知时回退「近 24h 有事件」） | ✅ | G11 已修复 |
| 详情页骨架 | 元信息 + 复核理由 + 攻击链区块 + 影响对比 + diff + 忽略此类变更 + 回滚 | 概要/描述 + 复核理由（含分析状态与提示语）+ 攻击链区块（标题/阶段/事件数/跳转）+ 影响对比（5 指标 + 同期信号 + 10m 窗口）+ 带行号 diff + 忽略此类变更 + 回滚 + 完整性 | ✅ | G1/G6/G7/G8 已修复 |
| 规则复核权重/阈值 | 13 项权重 + 双阈值 + 纯函数 `ScoreChange` | 权重、阈值、理由文案逐项一致；对象键为原始路径、firewall/cron 归因 unknown；事件中心复用同一复核结论 | ✅ | G3/G4/G5 已修复，单测锁定（`review_alignment_test.go`） |
| 6 个采集源 | file/pkg/service/account/firewall/cron + 语义标签 + 操作者归因 | 六源 + fsnotify + 独立开关/周期 + 中心热更新 + 语义标签 + 噪音后缀过滤 + 包日志按行事件；Windows 六源补齐 | ✅ | G10 已修复，见 §5.11.3 |
| 快照与回滚 | 变更前快照本机保存（敏感文件跳过）；回滚写回本机并留 pre-restore 快照 | Agent 文件源保存本机快照（未脱敏文件）并随证据上报 `snapshotId`；中心存索引；回滚经 Collector → `ChangeRestoreRequest` → Agent 写回（pre-restore 二次快照 + 路径一致/硬黑名单校验）并回传结果 | ✅ | G1 已修复；单测覆盖 save/load/restore/越界拒绝 |
| 忽略规则 | CRUD + 生效于 Agent 文件源；返回硬屏蔽提示 | CRUD + 硬黑名单校验；规则随 `ChangeSettings.ignore_patterns` 下发 Agent 文件源过滤，中心摄入兜底过滤；`ListIgnore` 返回 `{list, blocked}` | ✅ | G2 已修复 |
| 采集设置 | 本地 settings + `Reload()`；含 sources/watch_dirs/exclude_globs/realtime | 中心 `change_settings` + proto `ChangeSettings` 下发 + Agent `UpdateOptions` 热更新；前端补 realtime 开关；保存接口同步返回 `pushed/failed` | ✅ | G12 已修复 |
| 时间轴 | 按桶 + `by_kind` + `suspicious` + 3 样本 | 同语义（多 agent 过滤）；前端按类型堆叠 + 可疑 | ✅ | — |
| 关联变更 `Related` | 按 incident 查前 30m 相关变更；事件详情展示 + 注入 Agent 证据 | `Store.Related` + 新增 `RelatedForIncident`（1.0/0.9/0.8/0.7/0.6/0.4 分层）、`/monitor/change/related?incidentId=`、事件详情「相关变更」区块、`RunRequest.RelatedChanges` 注入 Brief（仅元数据） | ✅ | G9 已修复；自主 AI Runner 尚未接入（§5.11.9） |
| 攻击链并入 | `ChangeStage` + `attachChange` | 同条件（suspicious 持久化变更、链上有 execution/c2、1h 窗口、亲和度 ≥0.45） | ✅ | — |
| 变更信号硬降级 | family=change 强制 shadow / MaxWrites=0 / 拒绝写工具 / MaxSteps≤8 | `eventcenter/engine.go` 同款硬编码降级 + 显式拒绝写工具 | ✅ | — |
| 事件中心/AI 工具融合 | `change_history`、`change_diff`（L0，正文加不可信边界）、分析注入相关变更 Brief | 两个 L0 工具已注册（`internal/ai/change_tools.go`）；事件详情相关变更区块；`RunRequest.RelatedChanges` 已注入 | ✅ | G9 已修复 |
| 脱敏与硬黑名单 | 先脱敏后 diff；密钥打码 + 提示注入中和；硬黑名单不可解除 | 密钥打码 + 注入中和（`<filtered>`、`filtered_text`、计数）；服务端摄入二次脱敏；单文件监视分支补 `IsBlocked` 校验；默认监视移除硬屏蔽路径 | ✅ | G10-d/f 已修复 |
| 菜单与权限 | `/changes*` 权限 `sentinel.view` / `settings.edit` | 菜单 112 + 按钮 1121/1122，`monitor:change:{view,act,config}` | ✅ | 路由前缀 `/api/v1/monitor/change/*`（命名空间适配） |

#### 5.11.3 变更产生的原因：6 个采集源逐项对照（修复后）

| 采集源 | OpsMini 触发方式 / 周期 / 对象键 | 我方实现（`client/internal/perception/`） | 状态 | 差异说明 |
| --- | --- | --- | --- | --- |
| 配置文件 file | fsnotify 200ms 防抖（目录上限 300 / 深度 4）+ 5m；`/etc`、`/usr/local/etc`；先脱敏后 LCS diff（64KB）；跳过编辑器噪音后缀；变更前快照；标签 = 路径段 + `port:` / `domain:`；actor=SSH 会话推断或 unknown | 同款实时 + 周期、内容级 diff、默认排除 6 项、2MB 上限；**噪音后缀过滤**、**`labelsForFile` 标签**、**本机快照 + snapshotId**、**watch 深度≤4/数量≤300**、单文件分支补 `IsBlocked`；diff 正文 48KB + 证据 64KB 安全裁剪（合法 JSON） | ✅ | 额外监视 `/var/spool/cron/crontabs`；`/root/.ssh/` 按硬黑名单不再列入默认监视 |
| 软件包 package | dpkg/dnf 日志 30s 增量 tail，**每条日志一行事件**（动作/版本、标签 `[pkg, action]`、日志时间、actor=package_manager/dpkg\|dnf）；包清单 30m 静默基线 | `pkglog` 30s 增量读（游标本地 `pkglog_offset.json`），**按行产出事件**（含动作/版本、标签、日志时间、包管理器 actor）；`packages` 清单 30m 静默基线 | ✅ | 中心 `change_offsets` 表保留未用 |
| 服务 service | `systemctl list-units` 60s；状态 `ACTIVE/SUB`；对象键去掉 `.service`；标签 `[服务名]`；actor=system/systemd/confirmed；低噪过滤 | 60s；`list-units` + `list-unit-files` + `systemctl show`（抓原地重启）；**对象键去掉 `.service`**；标签服务名；actor=system/systemd/high | ✅ | 比 OpsMini 多「重启检测」与未加载单元补全（更强） |
| 账号 account | passwd/group/sudoers/sudoers.d + shadow/gshadow（占位符）；对象键原始路径；标签 `[account, 文件名, sudo, nopasswd, group:x]`；actor=unknown | 读取 passwd/group/sudoers/sudoers.d 脱敏全文；shadow/gshadow 用 `size:mtime` 元数据（可检测变化）；**对象键原始路径**；标签 `account`/文件名/`sudo`/`nopasswd`/`group:x`；actor=unknown | ✅ | shadow 元数据检测优于 OpsMini 占位符（OpsMini 实际检测不到 shadow 变化） |
| 防火墙 firewall | 四工具按序取首个有输出，5m；去计数器/注释后存规则文本；对象键=tool；标签 `[firewall, tool, rule_added, rule_removed]`；actor=unknown/tool/unknown | 同序四工具；`cleanLines`；对象键=tool；**标签 firewall/tool/rule_added/rule_removed**；**actor=unknown/How=tool/unknown**；默认 1m | ✅ | 轮询 1m 比 OpsMini 5m 更实时（可配置） |
| 定时任务 cron | crontab/cron.d/spool 1m + `systemctl list-timers`（`timerIdentity`，键 `systemd-timers`）；cron 文件键=原始路径；标签 `[cron, suspicious_command?, every_minute?, job_added?]`；新增正文前缀「新增任务：」；actor=unknown | 同范围 + cron.hourly/daily/weekly/monthly 目录清单；**cron 文件键原始路径**；`systemd-timers` 同款 `timerIdentity`；标签 `cron`/`suspicious_command`/`every_minute`/`job_added`；新增正文前缀「新增任务：」；**actor=unknown** | ✅ | — |

**结论（「变更产生的原因是否一致」）**：**现已一致**——采集源种类/周期/标签/对象键/默认操作者归因均与 OpsMini 对齐，复核权重表与理由文案逐项一致，且事件中心不再另起一套复核。典型用例（已用单测锁定，见 `webserver/internal/change/review_alignment_test.go`）：

| 变更 | OpsMini 评分与理由 | 我方当前评分与理由 | 状态 |
| --- | --- | --- | --- |
| `systemd-timers`（cron） | 0.25 · 正常 ·「无法确认操作者」 | 0.25 · 正常 ·「无法确认操作者」 | ✅ |
| `/etc/crontab` 被改（cron） | 0.70 · 可疑 ·「高危路径 + 无法确认操作者」 | 0.70 · 可疑 ·「高危路径 + 无法确认操作者」 | ✅ |
| `/etc/passwd` 被改（account） | 0.70 · 可疑 ·「高危路径 + 无法确认操作者」 | 0.70 · 可疑 ·「高危路径 + 无法确认操作者」 | ✅ |
| 防火墙规则变更（firewall） | 0.25 · 正常 ·「无法确认操作者」 | 0.25 · 正常 ·「无法确认操作者」 | ✅ |
| `/etc/cups/subscriptions.conf`（config） | 0.25 · 正常 ·「无法确认操作者」 | 列表与事件中心同口径 0.25 正常（单一复核引擎） | ✅ |

#### 5.11.4 复核理由与评分口径（已统一）

1. **权重/阈值/理由文案一致**：`webserver/internal/change/review.go` 与 OpsMini `internal/change/review.go` 的 13 项权重、双阈值、sensitive/medium/noisy 路径清单、理由文本逐项一致。
2. **对象键统一为原始路径（G3 ✅）**：account/cron 不再带 `account:` / `cron:` 前缀，敏感路径权重正常命中。
3. **默认操作者归因对齐（G4 ✅）**：firewall/cron → `unknown`；service → `system`；package → `package_manager`；account → `unknown`；config → 活跃 SSH 会话推断或 unknown。
4. **单一复核引擎（G5 ✅）**：事件中心队列拉干先调用 `ChangeSink`（`change.Service.Ingest`）落库并复核，直接复用 `change/review.go` 的 verdict/score/reasons 决定是否升 high 并合并进证据；`eventcenter/review.go` 仅保留兜底路径，同样调用 `change.ScoreChange`，旧权重表/旧路径表已删除。

#### 5.11.5 列表页对照（截图 #2，修复后）

**已对齐**：采集状态卡（**链完整/异常常驻徽标 + 已校验条数** + 记录数/用量 + 六源状态 + 安全提示）、24h/72h/168h 时间轴、类型/判定筛选、表格列（时间/类型/对象/变化/操作者/判定/操作）、**操作者「推测」标签**、判定徽标 + 评分、**分析状态文案（等待分析/分析中/已分析）**、**「已并入攻击链」可点击跳转攻击链**、「分析」与「详情」分离、忽略规则/刷新、分页；多 Agent 额外支持主机筛选/主机列与关键词搜索。

| # | 原缺口 | 现状 | 状态 |
| --- | --- | --- | --- |
| 1 | 采集状态-链健康 | `Stats` 返回 `VerifyChain`，卡片常驻「变更链完整/异常」徽标 + 已校验条数 | ✅ |
| 2 | 采集状态-源存活 | Agent 心跳上报 `change_sources_json`，`Health.running/runningKnown` 真实展示运行中/未运行，旧 Agent 回退「近期无变更」 | ✅ |
| 3 | 用量口径 | 总条数 + `diffBytes + snapshotBytes`（保留多快照维度） | ✅ |
| 4 | 判定列状态与攻击链 | 分析状态文案 + 攻击链标签可点跳转（带 `campaignId` 定位并打开攻击链详情） | ✅ |
| 5 | 操作者 | 列表对 `confidence=inferred` 显示「推测」标签 | ✅ |
| 6 | 时间轴图 | 按类型堆叠 + 可疑（信息更细，保留） | ✅ |

#### 5.11.6 详情页对照（截图 #1，修复后）

**已对齐**：元信息、复核卡（判定 + 评分 + **分析状态** + 逐条理由 + 分析入口 + **规则复核提示语**）、**攻击链区块**（「已并入攻击链」+ 攻击链标题 + 阶段中文名 + 事件数 + 说明 + **查看攻击链**）、**影响对比**（前 10m / 后 10m、5 指标含 `系统负载(1m)` 原始 load1、**同期信号：前 N → 后 M + 前 5 条摘要**、未劣化但新增信号的理由）、**带行号 diff**、关联变更、**忽略此类变更**（预填父目录 `/*` 并打开新增弹窗）、回滚（`RESTORE` 二次确认，**远端 Agent 执行**）、完整性卡（链哈希）。

| # | 原缺口 | 现状 | 状态 |
| --- | --- | --- | --- |
| 1 | 同期信号 | `WindowResult.Signals`（前后计数 + 前 5 条）+「指标未见劣化，但变更后新增了信号…」理由 | ✅ |
| 2 | 窗口与指标口径 | 默认 10m/10m；负载改回原始 `load1`（标签「系统负载(1m)」）；表格 + 同期信号区块 | ✅ |
| 3 | 攻击链区块 | 返回 `incidentState` 与 `campaign`（标题/严重级/阶段/事件数）；前端显示标题/阶段/事件数并可跳转 | ✅ |
| 4 | 分析状态 | 评分旁显示「等待分析 / 分析中 / 已分析」 | ✅ |
| 5 | 忽略此类变更 | 底部按钮预填父目录 `/*` 打开忽略规则新增弹窗 | ✅ |
| 6 | 复核提示语 | 已补「规则复核只看变更的形态…变更本身永远不会被自动修改」 | ✅ |
| 7 | diff 行号 | 已显示行号 | ✅ |
| 8 | 回滚 | Agent 本机快照 + 远端回滚链路打通（见 G1） | ✅ |

#### 5.11.7 缺口与风险清单（G1–G12 已全部修复 ✅）

| 编号 | 原级别 | 缺口 / 问题 | 修复内容 | 状态 |
| --- | --- | --- | --- | --- |
| G1 | P0 | 回滚快照链路未打通 | Agent 新增本机快照存储（`perception/snapshot.go`，未脱敏文件才存、单日/总量配额、30 天清理、pre-restore 二次保护）；文件源变更前保存快照并在证据带 `snapshotId/snapshotSize`；中心摄入存快照索引；回滚经 Collector `POST /api/v1/agents/{id}/change-restore` → `ServerMessage.change_restore_request` → Agent 写回 → `AgentMessage.change_restore_result` 同步回执；API 校验 confirm/类型/硬黑名单；单测 `TestSnapshotSaveLoadRestore` | ✅ |
| G2 | P0 | 忽略规则仅存库不生效 | `ChangeSettings.ignore_patterns` 下发 Agent 文件源 `isIgnored` 过滤（scan/watch/hash）；中心 `Ingest` 兜底过滤并跳过事件发布；增删规则后异步重推设置；`ListIgnore` 返回 `{list, blocked}`，前端展示硬屏蔽说明 | ✅ |
| G3 | P0 | 对象键带类型前缀导致复核/关联偏差 | 账号/cron 对象键改为原始绝对路径（`/etc/passwd`、`/etc/crontab`）；`fieldOf` 兼容 Windows 盘符冒号；单测 `TestScoreChangeObjectKeysAligned` 锁定 0.70/0.25 分值与理由 | ✅ |
| G4 | P1 | firewall/cron 默认归因偏差 | `defaultActorFor(kind,key)`：firewall=unknown/How=tool、cron=unknown、service=system、package=package_manager、account=unknown；单测锁定理由「无法确认操作者」 | ✅ |
| G5 | P1 | 双重复核引擎口径分裂 | `eventcenter/review.go` 重写为仅调用 `change.ScoreChange` 的兜底；正常链路 `ChangeSink` 返回变更模块复核结论，队列据此升 high 并合并证据；旧权重/旧路径表删除 | ✅ |
| G6 | P1 | 窗口对比缺同期信号且口径不同 | `WindowResult.Signals`（前/后信号计数 + 前 5 条摘要）+ 新增信号理由；默认窗口 10m；负载改原始 `load1`（标签「系统负载(1m)」）；前端展示窗口时长与同期信号 | ✅ |
| G7 | P1 | 攻击链/分析状态信息缺失 | API 列表/详情返回 `incidentState`（status/summary/mode/policyName/campaignId）与 `campaign`（title/severity/stageCount/incidentCount/stages）；前端列表/详情显示状态文案、攻击链标题与「查看攻击链」跳转 | ✅ |
| G8 | P2 | 详情缺「忽略此类变更」快捷入口 | 详情抽屉底部按钮（预填父目录 `/*`）→ 列表页打开忽略面板并自动弹出新增框（每次打开仅预填一次） | ✅ |
| G9 | P1 | 事件中心 / AI 融合缺口 | 新增 `change_history` / `change_diff` L0 只读工具（正文加 `<<<CHANGE_DIFF_BEGIN source=untrusted>>>` 边界）；`/monitor/change/related?incidentId=` 接口 + 事件详情「相关变更」区块；`Engine.RelatedChanges` 钩子把 Brief 注入 `RunRequest.RelatedChanges`（仅元数据） | ✅ |
| G10 | P2 | 采集侧细节差异与风险 | a) 补 `labelsForFile` 与各源基础/动作标签；b) 文件源跳过编辑器/包管理器噪音后缀；c) diff 正文上限 48KB + 证据 64KB 安全裁剪（二分裁剪 body 保证合法 JSON，Collector 上限同步 64KB）；d) 单文件监视分支补 `IsBlocked`，默认监视移除 `/root/.ssh/*`；e) 实时监听深度≤4/目录≤300；f) 客户端注入中和（`<filtered>`/`filtered_text`）+ 服务端摄入二次脱敏；g) pkglog 按行事件（动作/版本标签、日志时间、dpkg/dnf actor）；h) 服务对象键去 `.service` 后缀 | ✅ |
| G11 | P2 | 采集状态口径 | Agent 心跳新增 `change_sources_json`（六源启用/运行状态），Collector 落 `agents.change_sources_json`；`Health` 返回 `running/runningKnown`；`Stats` 返回 `chain` 常驻徽标 | ✅ |
| G12 | P2 | 采集设置面板缺 realtime 开关与下发反馈 | 面板补「实时监听」开关；`SaveSettings` 同步下发并返回 `{pushed, failed}`，前端按结果提示成功/部分失败/无在线主机 | ✅ |
| G13 | 说明 | 多 Agent 适配差异（非缺口） | 路由 `/api/v1/monitor/change/*`、权限 `monitor:change:{view,act,config}`、事件 ID 复合主键带 `agentId`、按平台全局默认、按 Agent 分链、proto 下发 | ✅（保留） |

#### 5.11.8 本轮验证记录

- **编译**：`server` `go build ./...`；`client` `GOOS=linux` 与 `GOOS=windows` 双端 `go build ./...`；`webserver` `go build ./...`；前端 `npx vue-tsc --noEmit` —— 全部通过。
- **静态检查**：`server` / `webserver` 相关包 `go vet` 通过；改动 Go 文件 `gofmt` 已格式化。
- **单测**：`webserver` 的 `internal/change`、`internal/eventcenter`、`internal/ai/...`；`client` 的 `internal/perception` —— 全部通过（`-count=1`）。新增用例：`review_alignment_test.go`（对象键/归因/分值/理由）、`snapshot_test.go`（快照保存/加载/回滚/pre-restore/越界与硬黑名单拒绝、pkglog 解析、文件标签、噪音与忽略过滤）。
- **协议**：`collector.proto` 新增 `ChangeSettings.ignore_patterns=8`、`Heartbeat.change_sources_json=33`、`AgentMessage.change_restore_result=7`、`ServerMessage.change_restore_request=8` 与 `ChangeRestoreRequest/Result`，已用 `protoc` 重新生成并同步 `server/` 与 `client/collector/v1/`。

#### 5.11.9 残余限制（非阻塞）

1. **端到端未实机冒烟**：快照回滚、忽略规则下发、源存活心跳已通过单测与编译，但尚未在 Linux 目标机跑通全链路；需 **Collector / Agent / webserver 同版本升级**（proto 为只增字段，旧端可容忍未知字段但新功能需新端）。
2. **自主 AI Runner 未接入**：`RunRequest.RelatedChanges` 已注入，但事件中心默认 `ManualRunner` 不消费；待接入自主 AI Runner 后自动进入分析提示词。
3. **账号类无快照**：与 OpsMini 一致，仅配置文件保存变更前快照；账号类回滚按钮不会出现。
4. **中心 `change_offsets` 表保留未用**：包管理日志游标在 Agent 本地 `pkglog_offset.json`（多 Agent 架构更自然）。

## 6. 使用说明

### 6.1 AI 巡检任务（定时自动出巡检报告）

1. 「AI 中心 → AI 服务商」配置默认服务商与模型。
2. 「监控中心 → 计划任务」新建任务，任务类型选 **AI 巡检任务**：从 5 个预设提示词（主机综合 / 安全专项 / 磁盘容量 / 服务健康 / 告警异常复盘）预览并填入，或自己撰写；设置 cron、最大步数与超时。
3. 运行规则：
   - 无人值守时**需人工确认的操作一律拒绝**并回灌模型（拒绝清单进报告与任务记录）；L3 危险模式先于策略直接拦截；
   - 步数 / 超时上限防失控；**连续失败 3 次自动停用**，页面保存任务即复位计数；
   - 每次运行产出单文件 HTML + Markdown 报告（`<reports_dir>/<任务名>/`），任务列表「打开 / 下载」直接查看；报告含执行摘要、任务指令、结论、逐工具调用附录与纳管主机安全基线概览。
4. 报告安全：先转义后渲染（日志内容不可能变成脚本）+ 响应严格 CSP。

### 6.2 MCP 双向

- **对外发布（Server）**：「AI 中心 → MCP 管理」开启端点（默认关闭）。首次开启自动生成 Bearer Token；**默认只发布只读工具**（`list_agents` / `host_resources` / `query_metrics` / `query_services` / `query_alerts` / `security_status` / `agents_security` + 外部只读工具）；显式开启「允许高危」后才发布非只读工具（外部客户端无法弹审批框，风险自担）。端点 `http://<webserver>:8090/mcp`，Claude Desktop / Cursor 配置：

  ```json
  { "mcpServers": { "meerkat": { "type": "http", "url": "http://<host>:8090/mcp",
      "headers": { "Authorization": "Bearer <令牌>" } } } }
  ```

- **接入外部（Client）**：同页管理外部 MCP 服务（Streamable HTTP + 自定义请求头），工具以 `mcp__<服务>__<工具>` 出现在工具清单。行为要点：
  - **白名单语义**：新接入的外部工具（含只读）默认需确认；在「AI 中心 → AI 工具权限」里把它设为「免确认」才进入自动执行清单；
  - 请求头加密落库，页面不回显明文，编辑留空保持不变；
  - 后台**每 2 分钟对账**：连接失败的服务自动重试，远端新增/下线的工具自动同步；
  - 连接失败原因在「连接状态」弹窗可见。

命令行接入示例：

```bash
claude mcp add --transport http meerkat http://<host>:8090/mcp --header "Authorization: Bearer <令牌>"
```

典型场景：接入内部 CMDB / 工单系统 / Knowledge Base 的 MCP 服务，让助手能查资产台账、提工单。

### 6.3 分级授权

- 「AI 中心 → AI 工具权限」：每个工具一行（风险 / 当前策略 / 生效动作 / 来源），策略可设 auto（免确认）/ confirm（需确认）/ deny（禁用）；L2（高危写，如 `terminal_exec`）**不可设为免确认**；外部 MCP 工具默认「外部默认（需确认）」，设为 auto 即加入白名单。
- L3 硬禁止先于一切检查与审批（交互会话 / 无人值守巡检 / 对外 MCP 端点三处同源）：`rm -rf /`、`mkfs`、`dd`、关机重启、fork 炸弹、清空防火墙、覆盖认证文件、清历史、kill 1、`diskpart clean`、`Remove-Item C:\`、`bcdedit` 等 Linux + Windows 危险模式 + 面板自保护（报告归档 / 备份 / 上传目录）。
- 审批全程落库（`sa_ai_approvals`，10 分钟过期），批准 / 拒绝含操作人，同页「审批留痕」可回查。

### 6.4 主机安全中心（新菜单「安全中心」）

- **安全态势**：总分 100（基线 40 + 登录 20 + 防火墙 15 + FIM 15 + 威胁 10），五模块摘要，一键体检。
- **基线体检**：Linux 47 项 / Windows 8 项；按批次落库可对比。
- **登录安全**：Linux 认证日志 tail / Windows 事件日志 4624 / 4625；暴破 = 同账户失败 ≥5。
- **防火墙**：ufw / firewalld / iptables / Windows netsh；启用前自动放行面板端口与 22 / 3389 防锁死；面板创建的规则才可从页面删除；写操作需 `security:firewall` 权限 + 管理员 / 提权。
- **文件完整性**：60 秒 SHA256 轮询；变更后基线自动前移（一次变更一条告警）。
- **威胁检测**：5 分钟一轮；台账去重、消失自动结案、人工标记处理。
- **多机体检**：`configs/webserver.yaml` 配 `collector.admin_url` 后，可在页面向在线 Agent 下发扫描（webserver → Collector 管理口 → gRPC 流下发 → Agent 本机检查 → 回传入 `sec_agent_scans`）。Agent 侧是精简版（Windows 8 项基线 / 威胁扫描；Linux 9 项基线 / 威胁扫描）。
- AI 巡检可直接引用安全评分（`security_status` / `agents_security`），报告自动附多机概览。

### 6.5 告警 AI 分析（P3）

- **手动**：告警中心列表 / 详情抽屉点「AI 分析」——弹窗先回显最近一次持久化分析（标注来源 / 模型 / 时间），无历史时自动发起新分析；「重新分析」随时可重跑。
- **自动**：资源告警首次触发（fired）时后台自动分析一次；同一告警未闭合（指标回落 recovered）前不重复分析，闭合后再次触发会重新分析。需要先配置默认服务商与模型。
- **追问**：分析完成后在弹窗底部输入框继续提问（带该告警的完整对话历史），模型以只读问答模式回答。
- **报告留存**：每次分析结论落库 `sa_ai_reports`（含来源 manual/auto 与 token 用量），按告警可回查。

---

## 7. 配置、数据与协议变更

### 7.1 配置（`webserver/configs/webserver.yaml`）

```yaml
reports_dir: "data/reports"            # AI 报告归档目录（默认值，可不填）
collector:
  admin_url: "https://127.0.0.1:18080" # Collector 管理 HTTPS 基地址；留空禁用远程扫描通道
  insecure_tls: true                   # Collector 为自签证书；仅限中心到本机/内网管理面
  timeout_seconds: 10
```

> 端口以 Collector 的 `http_address` 为准：生产默认 `:8080`（`README.md` §11），本机开发配置为 `:18080`（`server/configs/server.local.yaml`，因开发机 8080 被占用）。

### 7.2 助手设置键（`sa_ai_settings`）

| 键 | 默认 | 说明 |
| --- | --- | --- |
| `ai.default_provider` / `ai.default_model` | 空 | 默认服务商与模型 |
| `ai.auto_up_to` | `low` | 免确认直接执行的风险上限（low / medium / high / god）；`god` = 上帝模式：跳过一切人工确认（含人工覆盖 confirm 与外部 MCP 白名单），Critical 仍拦截，仅对交互式助手生效 |
| `ai.max_steps` | `30` | 一次代理运行最多调用工具的次数 |
| `ai.context_lines` | `60` | 问答模式随问题发送的终端行数 |
| `ai.redact` | `on` | 发送给模型前遮蔽密码 / 密钥 / 令牌 |
| `ai.keep_history` | `on` | 对话保存到数据库 |
| `ai.tool_policy` | 空 | 按工具的分级授权覆盖表（JSON） |
| `mcp.enabled` | `off` | 对外 MCP Server 开关 |
| `mcp.token` | 空 | 对外 MCP 的 Bearer Token |
| `mcp.allow_high_risk` | `off` | 是否对 MCP 开放非只读工具 |

### 7.3 数据表

| 库 | 表 | 变更 |
| --- | --- | --- |
| 权限库（webDB） | `sa_ai_providers`、`sa_ai_models`、`sa_ai_settings`、`sa_ai_chat_messages` | P1–P2 既有 |
| 权限库 | `sa_ai_approvals` | 审批留痕 |
| 权限库 | `sa_ai_mcp_servers` | 外部 MCP 注册表（本批 `headers_json` → `headers_cipher` + `has_headers`，请求头加密落库） |
| 权限库 | `sa_ai_reports` | **本批新增**：告警 AI 分析报告（来源 / 结论 / 模型 / token 用量） |
| 权限库 | `sa_system_menu` | 由 `005_porting_menu_seed.sql` 补充菜单 / 按钮权限（幂等） |
| 监控库（monitorDB） | `sa_job` | 新增列 `agent_prompt` / `agent_max_steps` / `agent_timeout_seconds` / `fail_count` / `last_report` / `last_status` / `last_run_at` / `skipped_tools`（AutoMigrate 幂等） |
| 监控库 | `sec_baseline_results`、`sec_fim_baselines`、`sec_fim_changes`、`sec_threat_findings`、`sec_agent_scans` | 安全中心五表 |
| 监控库（monitorDB） | `change_events`、`change_diffs`、`change_offsets`、`change_chain_meta`、`change_reviews`、`change_ignore`、`change_snapshots`、`change_settings` | **变更管理八表**（AutoMigrate 幂等；`change_events` 复合主键 `(agent_id, id)`，按 agent 分链；`change_offsets` 中心侧暂未使用，Agent 用本地游标文件） |

> 菜单种子只对新生效：老角色需在「角色管理」勾选新菜单 / 按钮权限后才可见。

### 7.4 协议（`server/api/proto/collector/v1/collector.proto`）

- `ServerMessage.security_scan_request = 6`（下发扫描指令：scan_id + kinds）；
- `AgentMessage.security_scan_result = 5`（回传结果：scan_id / agent_id / ok / error / kind / score / payload_json）。

只增字段不改号：旧 Collector 忽略未知字段，旧 Agent 忽略新下行字段，向后兼容。Collector 新增流注册表 + 单写者发送队列。

变更管理新增（只增字段不改号，两端 pb 已重生成）：
- v1.7：`message ChangeSettings` + `ServerMessage.change_settings = 7`（revision / watch_dirs / exclude_globs / realtime / scan_interval_seconds / max_file_bytes / disabled_sources）；
- v1.8（G1/G2/G11）：`ChangeSettings.ignore_patterns = 8`、`Heartbeat.change_sources_json = 33`、`AgentMessage.change_restore_result = 7`、`ServerMessage.change_restore_request = 8`、`message ChangeRestoreRequest` / `ChangeRestoreResult`。

### 7.5 接口清单（AI/安全相关）

| 接口 | 权限 | 说明 |
| --- | --- | --- |
| `POST`、`DELETE` `/mcp` | Bearer Token（不走 JWT） | 对外 MCP 端点，未启用时恒 403 |
| `GET /api/v1/ai/tools`、`PUT /api/v1/ai/tools/policy` | `ai:provider:list` / `ai:settings:update` | 工具权限视图与策略保存 |
| `GET /api/v1/ai/approvals` | `ai:provider:list` | 审批留痕 |
| `GET` / `PUT /api/v1/ai/mcp-server` | `ai:mcp:manage` | 对外端点开关 / 令牌 / 允许高危 |
| `GET` / `POST /api/v1/ai/mcp`、`PUT` / `DELETE /api/v1/ai/mcp/:id`、`GET /api/v1/ai/mcp/status` | `ai:mcp:manage` | 外部 MCP 服务 CRUD 与连接状态（请求头明文不下发） |
| `GET /api/v1/ai/reports`、`/view`、`/download` | `ai:provider:list` | 巡检报告列表 / 打开 / 下载 |
| `POST /api/v1/ai/alert-analysis` | `ai:provider:list` | 告警 AI 分析（手动） |
| `POST /api/v1/ai/alert-analysis/followup` | `ai:provider:list` | **本批新增**：告警分析追问（带会话历史） |
| `GET /api/v1/ai/analysis-reports?alertId=` | `ai:provider:list` | **本批新增**：某告警的历史分析报告 |
| `GET /api/v1/ai/chat/export?session=` | `ai:provider:list` | **本批新增**：AI 会话历史导出（单文件 HTML） |
| `/api/v1/security/*` | 读接口登录即可；写操作按 `security:scan` / `security:firewall` / `security:fim` / `security:threat` 拆分 | 安全中心 |
| `POST /api/v1/agents/{id}/security-scan`（Collector 管理口） | 自签 HTTPS | 向在线 Agent 下发扫描 |
| `GET /api/v1/monitor/change/events`、`/events/:id`、`/events/:id/related`、`/events/:id/window` | `monitor:change:view` | 变更列表（附复核理由/攻击链标签/事件关联）/ 详情 / 关联变更 / 前后窗口对比 |
| `POST /api/v1/monitor/change/events/:id/restore` | `monitor:change:act` | 回滚变更（要求 `confirm="RESTORE"`；当前无快照生成，见 §5.11.7 G1） |
| `GET /api/v1/monitor/change/stats`、`/timeline`、`/verify`、`/health` | `monitor:change:view` | 统计与采集健康度 / 时间轴 / 哈希链校验 / 六源健康度 |
| `GET /api/v1/monitor/change/ignore`、`POST /ignore`、`DELETE /ignore/:id` | 读 `monitor:change:view`；写 `monitor:change:config` | 忽略规则 CRUD（当前仅存库，未生效，见 §5.11.7 G2） |
| `GET` / `PUT /api/v1/monitor/change/settings` | 读 `monitor:change:view`；写 `monitor:change:config` | 采集设置读取 / 保存（保存后异步经 Collector 下发 `ChangeSettings`） |
| `POST /api/v1/agents/{id}/change-settings`（Collector 管理口） | 自签 HTTPS | 向在线 Agent 下发变更采集设置（幂等，按 revision 覆盖） |

---

## 8. 安全设计（原《可行性报告》§6）

| 层 | 机制 | 状态 |
| --- | --- | --- |
| 身份 | 所有 AI API 在 JWT + `ai:*` 权限 slug 之下 | ✅ |
| 密钥 | API Key 与外部 MCP 请求头 AES-256-GCM 加密落库，接口只回 `hasKey` / `hasHeaders`；错误体密钥清洗（llm 包） | ✅ |
| 命令分级 | risk 包词法分析（Low / Medium / High / Critical + 理由） | ✅ |
| 审批 | 代理模式超限动作推送审批卡片，拒绝 / 超时即拒；Critical 永不自动（上帝模式同样拦截）；落库留痕 10 分钟过期 | ✅ |
| 硬拦截 | AI 命令统一过平台 `CheckDangerousCommand`，命中直接拒绝 | ✅ |
| 审计 | AI 命令经 `WriteInput` 注入，自动进 `ssh_commands` 审计与 asciinema 录像 | ✅ |
| 脱敏 | `ai.redact` 开启时，工具结果发送给模型前遮蔽密钥类字符串 | ✅ |
| 分级授权 | L0–L3 工具风险 + 按工具策略 + L3 护栏（三入口同源） | ✅ |
| 白名单 | 外部 MCP 工具默认需确认，显式 auto 才放行（原「待强化 ③」已落地） | ✅ |
| 待强化 ①：审批疲劳对策（定期回顾「自动执行清单」） | — | ⚪ |
| 待强化 ②：token 成本看板 | `sa_ai_reports` 已记录单次分析用量；聚合看板未做 | ⚪ |

---

## 9. 不做 / 暂缓项（原《评估报告》§4）

| 项 | 状态 | 理由 |
| --- | --- | --- |
| vendored windows_exporter `/metrics` | ⏸ | 已有 Telegraf 全套采集，指标出口重复；vendor 树会把 `prometheus/client_golang` 依赖树拉进 webserver，且 MI/WMI 会话初始化重。除非将来要给存量 Grafana 面板 / 告警规则复用，再考虑只做 node_exporter 风格的轻量文本导出 |
| gRPC 多机纳管 | ⛔ | 自有通道（mTLS 双向流 + 积压 + 限速补传）比 opsmini（insecure、仅出站注册）更强，方向不需要它 |
| Docker 管理 | ⛔ | R10 红线：本仓库不使用 Docker |
| sentinel 自主 Agent / 变更感知 | ✅ | 变更管理已按批次 4 全部落地（§5.11，原「远期观察」已过期）；AI 融合（`change_history` / `change_diff` 工具、相关变更注入 `RunRequest.RelatedChanges`、事件详情相关变更区块）已补齐；平台自主 AI Runner 尚未接入（默认 `ManualRunner`），属事件中心独立议题 |
| 插件系统 / 备份恢复 / 应用商店 | ⛔ | 与平台定位（监控平台）正交 |

---

## 10. 已知限制（随代码保留的原记录）

来自可行性报告（P1–P2 批次）：

1. **shell 探测**：命令包装按探针识别 POSIX / PowerShell；探测失败回落 POSIX（Motty 同语义）。cmd.exe / fish / nushell 目标机不支持包装执行（会明确报错，不静默失败）。
2. **读屏近似性**：滚动缓冲是纯文本近似视图（ANSI 剥离，不解析全屏光标语义），vim/top 等全屏程序的内容以追加文本呈现——足够语言模型理解状态线索，但不是逐格还原。
3. **RDP 无截图**：guacd 协议不暴露任意帧抓取，只有 VNC（自研 RFB 客户端）才有截图；RDP 场景 AI 面板暂缓（P6）。
4. **VNC AI 仅覆盖 native 模式**：guacd 承载的 VNC 不注册 AI 句柄。
5. **历史上下文**：对话历史取最近 20 条纯文本消息，工具调用明细不跨运行重放。
6. **组合键**：VNC `desktop_act` 的组合键（如 Ctrl+Alt+Del）一期简化处理，完整修饰键序列留待后续。

来自实现说明（移植批次）：

7. 无人值守巡检的工具集是平台只读工具 + 外部 MCP 工具；终端类工具依赖活跃会话，巡检任务不可用（刻意：无人值守不该开 shell）。
8. 防火墙 / FIM / 威胁的后台循环只覆盖中心本机；多机威胁台账合并留待后续（当前多机结果可查 payload 明细）。
9. Windows 防火墙规则枚举依赖 PowerShell（60 条上限）；`netsh` 输出在非 UTF-8 代码页下的报错文案可能乱码（不影响判定）。
10. 菜单种子幂等，老角色需在「角色管理」勾选新菜单 / 按钮权限后才可见。

来自变更管理模块（批次 4 / P8，G1–G12 已修复；残余限制如下）：

11. **端到端未实机冒烟**：本机快照 + 远端回滚、忽略规则下发、采集源存活心跳已通过单测/编译，但尚未在 Linux 目标机做端到端演练（需 Agent 与 Collector 同版本升级：proto 新增 `ChangeRestoreRequest/Result`、`Heartbeat.change_sources_json`、`ChangeSettings.ignore_patterns`）。
12. **自主 AI Runner 未接入**：事件分析的相关变更已注入 `RunRequest.RelatedChanges`，但平台事件中心默认 `ManualRunner` 不消费该字段；待接入自主 AI Runner 后即可生效。
13. **中心 `change_offsets` 表保留未用**：包管理日志读取游标仍在 Agent 本地 `state/perception/pkglog_offset.json`（多 Agent 架构下更自然，不影响功能）。
14. **账号类变更无快照**：与 OpsMini 一致，变更前快照仅覆盖配置文件（account 类只记录不产快照），因此账号类回滚入口不会出现；回滚支持类型仍为 config/account，但实际有快照的是 config。
15. **实机采集依赖**：Agent 需 root 权限读取 crontab / sudoers / dpkg 日志；`/root/.ssh/` 属硬黑名单，按策略不再列入默认监视清单。

---

## 11. 核验发现

### A. 文档声明与代码行为不符 → 本批已修复

| 编号 | 原声明 | 原实际问题 | 修复（位置） | 验证 |
| --- | --- | --- | --- | --- |
| A1 | AI 巡检连续失败 3 次自动停用 | `schedule()` 闭包捕获注册时的任务快照，每次失败只把 `fail_count` 写回 1，连败阈值永远到不了 | `internal/job/service.go` `bookkeepAgentRun` 先从库读当前计数再累加；`go test ./internal/job/...` 通过 | ✅ |
| A2 | L3 硬禁止先于一切检查与审批 | 无人值守巡检的 `agent.Config` 未设 `Guard`，该路径不扫描 | `internal/ai/unattended.go` 挂载 `guard.NewGuard(s.chatDataDirs)`，与交互会话 / MCP 端点同源 | ✅ |
| A3 | MCP Client 每 2 分钟对账 | `StartMCPReconciler` 无调用点；`Reload` 跳过配置未变的连接 | `cmd/webserver/main.go` 启动 `RunMCPReconciler`；`internal/ai/mcpclient.go` `Reload` 对保留连接重拉工具清单 | ✅ |
| A4 | 面板自保护（数据目录） | 护栏只收到 `reports_dir`；子串匹配会误伤 `mydata` 类路径 | `internal/ai/guard/guard.go` 改为目录集合（报告 / 备份 / 上传）+ 路径组件匹配（父目录删除同命中）；`internal/app/porting.go` `platformDataDirs` 注入；单测覆盖相对路径、误伤与父目录用例 | ✅ |

### B. 文档口径与代码不一致（本文已更正）

| 项 | 原文 | 实际 |
| --- | --- | --- |
| AI 工具数量 | 可行性报告「7 个」；实现说明对外只列 4 个平台工具 | 13 个内置工具（会话级 7 + 平台级 6，`host_resources` 两处同名注册）+ 外部 MCP 工具 |
| L3 规则 | 评估报告「14 条正则」 | 16 组规则（13 组通用 / Linux + 3 组 Windows）+ 面板自保护 |
| 服务商预设 | 可行性报告「16 类预设（10 类 HTTP 服务商）」 | 10 个预设（9 家服务商 + 自定义）；CLI 类服务商未引入 |
| `sa_job` 字段 | 评估报告列了 `notify` | 无 `notify`；任务类型用 `invoke_target = aiAgentTask` 而非 `kind = agent` |
| MCP 端点 | 两份报告均为 `/api/v1/ai/mcp` | `/mcp` |
| Collector 管理口 | 实现说明写 `:8080` | 本机配置与 `server/README_ZH.md` 为 `:18080`，生产默认 `:8080` |
| P3 状态 | 评估报告称可行性报告「当时移植范围是 P1–P3」 | 可行性报告记录的是 P1–P2 完成、P3 下一批；P3 现已主体交付（§5.8） |
| 报告 / 安全落点 | 评估报告规划 `internal/report/` + `api/v1/report.go` | 实际在 `internal/ai/report/`，端点在 `api/v1/ai.go`；安全在 `internal/security/` + `internal/securitysvc/` |
| Agent 侧评分 | 实现说明「评分公式与中心一致」 | 得分公式一致；但 payload 里的 `grade` 用百分制阈值套在 40 分制基线分上（恒为「危险」，中心未使用该字段）；warn 半权重在奇数权重下按整数截断，与中心的 2 倍放大算法有舍入差 |

### C. 仓库规范待办（`AGENT.md` §14 文档维护）

按规范，下列改动应同步到对应文档，目前均未检到相关内容：

| 改动 | 应更新 |
| --- | --- |
| proto 新增 `security_scan_request` / `security_scan_result` | `README.md`（协议说明）、`server/README_ZH.md`、`AGENT.md` §6 |
| `/mcp` 端点、`/api/v1/security/*`、`/api/v1/ai/*` 新接口 | `webserver/README.md` §5 |
| `reports_dir`、`collector.admin_url` 等配置 | `README.md` §13、`AGENT.md` §7 |
| `sec_*` 表、`sa_ai_*` 新表、`sa_job` 新列 | 数据表说明 |

---

## 12. 验证方式

本批（2026-12-13 第二批修复与完善）实际执行：

| 项 | 结果 |
| --- | --- |
| `go build ./...`（webserver） | ✅ |
| `go vet ./...`（webserver / client / server） | ✅ 三模块全部通过 |
| `go test ./...`（webserver 全量） | ✅ 全部通过；`gate`、`mcp`、`policy`、`tools`、`job` 等包没有测试文件 |
| 护栏面板自保护单测（相对路径 / 误伤 / 父目录用例） | ✅ `internal/ai/guard` |
| `gofmt -l` | ✅ 无输出 |
| `vue-tsc --noEmit`（`web/`） | ✅ 通过（含详情页改版 / AI 面板建议词 / 新组件） |
| Linux 变体（`!windows`） | ⚪ 未编译、未运行 |
| 目标机探测工具 | ⚪ 静态验证通过；真实 Linux 主机上的执行（capture 包装、参数校验、审批摘要）待人工冒烟 |
| 端到端冒烟 | ⚪ 未执行，待人工：配置服务商 → 拉模型 → 连通测试 → SSH 终端问答 / 代理模式 → VNC 截图问答 → 新建 AI 巡检任务（预设提示词）看报告 → 触发一条告警看自动分析 → 分析弹窗追问 → 安全中心体检 → 开启 MCP 端点用外部客户端连接 → 接入一个外部 MCP 服务验证对账与白名单确认 |

---

## 13. 附：关键代码索引

**OpsMini（移植源，`opsmini-main/`）**

- 内核：`internal/aiagent/{loop,types,registry,guard,hitl,memory,events}.go`
- 工具：`internal/aiagent/tools/{deps,helpers,readonly_sys,readonly_ops,readonly_change,write,respond,memory}.go`
- MCP：`internal/aiagent/{mcpclient,mcpserver}.go`（官方 SDK v1.8.0）
- 安全：`internal/service/{security,security_report,baseline,baseline_extra,baseline_platform_windows,loginsecurity_*,firewall*,fim*,threat*,securitymonitor}.go`
- 定时任务：`internal/model/cronjob.go`、`internal/service/{cron,agenttask}.go`、`internal/router/aiagent.go`（scheduledRunner）
- 报告：`internal/aiagent/{report,reporthtml,markdown}.go`、`internal/api/v1/aiagent.go`
- 变更管理：`internal/change/{model,config,watch,store,snapshot,diff,sanitize,review,correlate,chain,timeline,window,glob,helpers}.go`、`internal/change/source_{file,pkg,service,account,firewall,cron}.go`、`internal/api/v1/change.go`、`web/index.html`（`page==='changes'` 列表/详情/忽略/设置）、`internal/aiagent/tools/readonly_change.go`（`change_history` / `change_diff`）、`internal/router/sentinel.go`（相关变更注入证据）、`internal/sentinel/campaign.go`（`attachChange`）
- 架构文档：`opsmini-docs/docs/zh/architecture/{ai-agent,host-security}.md`

**Motty（MCP Server 与 LLM 层移植源，`motty-main/`）**

- `internal/ai/mcp/{server,stdio,bridge,progress}.go`（本仓库只移植了 `server.go`；Web 形态确定只走 HTTP MCP，不移植 stdio/bridge/progress）
- `internal/workbench/ai_hub.go`（访问级别 / 动态切换 / 会话保持 / 降级取消）、`ai_mcp_config.go`（客户端配置模板）、`agent_host_scope_test.go`（按主机范围授权，参考语义）

**Meerkat（我方落点，均在 `webserver/` 下，除非另注）**

| 域 | 位置 |
| --- | --- |
| AI 核心 | `internal/ai/{agent,gate,guard,policy,risk,capture,shellkind,tools,mcp,report}/`、`internal/ai/{chat,chat_tools,unattended,reporting,approvals,mcpserver,mcpclient,alert_analysis,export}.go` |
| AI 接口 | `api/v1/{ai,ai_mcp}.go`、`api/router/router.go`（`/mcp`） |
| 计划任务 | `internal/job/` |
| 告警分析挂点 | `internal/resourcealert/service.go`（`SetOnAlertEvent`） |
| 主机安全（中心） | `internal/security/`、`internal/securitysvc/`、`api/v1/security.go` |
| 装配 | `internal/app/{app,porting}.go`、`internal/app/sql/005_porting_menu_seed.sql`、`cmd/webserver/main.go` |
| 主机安全（多机） | `client/internal/security/`、`client/internal/transport/grpc.go`、`client/collector/v1/collector.pb.go`；`server/internal/collector/{collector,security}.go`、`server/internal/state/securityscan.go`、`server/internal/api/http.go` |
| 协议 | `server/api/proto/collector/v1/collector.proto` |
| 前端 | `web/src/views/security/`、`web/src/views/ai/{provider,mcp,permissions,chat}/`、`web/src/views/monitor/job/`、`web/src/views/monitor/alert/components/AlertAiAnalysisDialog.vue`、`web/src/api/ai/{chat-stream,types}.ts`、`web/src/constants/ai-presets.ts` |
| 变更管理（中心事实层） | `internal/change/{model,config,store,snapshot,diff,sanitize,glob,review,correlate,timeline,window,ingest,service}.go`、`api/v1/change.go`、`internal/app/change_wire.go`、`internal/app/sql/008_change_menu_seed.sql` |
| 变更管理（Agent 采集） | `client/internal/perception/{perception,worker,collect_files,collect_files_windows,diff,sanitize,exclude,watch_linux,watch_windows,sources_linux,sources_extra_linux,sources_windows,labels,pkglog_parse,snapshot,actor_linux,authwatch_linux,netwatch_linux}.go`、`client/internal/transport/grpc.go`（`applyChangeSettings` / `restoreWorker` / 心跳源状态） |
| 变更管理（Collector/协议） | `server/internal/collector/{change_settings,change_restore,collector,perception}.go`、`server/internal/api/http.go`、`server/api/proto/collector/v1/collector.proto`（`ChangeSettings` / `ChangeRestoreRequest`）、`server/internal/state/{perception,store}.go` |
| 变更管理（前端） | `web/src/views/monitor/change/index.vue`、`components/{ChangeDetailDrawer,ChangeIgnorePanel}.vue`、`web/src/api/change/{index,types}.ts` |
| 变更管理（事件中心/AI 挂点） | `internal/eventcenter/{queue,service,engine,campaign,review}.go`（`ChangeSink` 单一口径复核、family=change 硬降级、`attachChange`、`RelatedChanges`）、`internal/ai/change_tools.go`（`change_history` / `change_diff`） |

---

## 14. 待办

按优先级：

1. **端到端冒烟**（§12 清单，由使用者在真实环境执行）。
2. **按 `AGENT.md` §14 同步文档**（§11-C：README / server README / webserver README / AGENT.md 的 proto、接口、配置、数据表说明）。
3. **在 Linux 上编译并验证 `!windows` 变体**（安全套件、Agent 检查运行器）。
4. **P3 可选项**：带 `terminal_exec` 验证的「深度分析」开关、按告警汇总落 `sa_ai_reports` 的专用日报。
5. **报告增强**：内联 SVG/CSS 图表（安全分环形图、指标 sparkline）。
6. **安全中心延伸**：多机威胁台账合并、Agent 侧 FIM / 登录检查、合规报告。
7. **分级授权延伸**：HITL 断点续跑、事后验证（postverify）、`dangerous_commands` 与 L3 护栏规则统一数据源。
8. **其余路线图**：P6 RDP AI 面板、P7 批量执行与 SFTP 工具、审批疲劳对策（自动执行清单回顾）、token 成本看板。
9. **变更管理 G1–G12 已全部修复（✅，§5.11.7）**；后续仅需：
   - 实机端到端冒烟（Collector/Agent/webserver 同版本升级后验证：文件变更 → 快照索引 → 回滚、忽略规则下发、心跳源状态、窗口同期信号）；
   - 自主 AI Runner 接入后消费 `RunRequest.RelatedChanges`；
   - 同步修正 `doc/change-module-porting-plan.md` 中「六源全部对齐 / 快照回滚已落地」等表述，并以 §5.11 为准。

---

## 15. MCP 治理对齐（2026-12-18，向 Motty HTTP 侧靠近）

Web 形态只保留 HTTP MCP（不引入 stdio / bridge / 独立回环端口），在 HTTP 侧补齐以下能力：

| 能力 | 落点 | 说明 |
| --- | --- | --- |
| 三档访问级别 `observe / ask / allow-all` | `internal/ai/settings.go`、`mcpserver.go` | 替代旧 `allow_high_risk` 布尔开关；旧库仅存该值且为 on 时自动映射为 `allow-all` |
| 级别切换保留会话 | `mcpserver.go`、`internal/ai/mcp/server.go` | 仅令牌变化才重建 Server 实例；访问级别通过动态 Catalog/Dispatch 原地下发，`Mcp-Session-Id` 不断；降低级别时取消已放行的在途调用（含等待审批） |
| 询问级别 Web 审批 | `mcpapprovals.go`、`api/v1/ai_mcp.go`、`internal/ai/mcpapprovals.go` | 落 `sa_ai_approvals`（`run_id` 以 `mcp:` 开头），在「AI 中心 → MCP 管理」页批准/拒绝，10 分钟超时自动拒绝 |
| 调用审计 | `mcpaudit.go`、`sa_ai_mcp_calls` | 每次 `tools/call`（含被护栏/策略/主机范围/未知工具拒绝）记录级别、风险、决策、参数摘要、耗时、会话、IP、错误原因；MCP 管理页可筛选查看 |
| 主机授权范围 | `mcphostscope.go`、`sa_ai_mcp_host_grants` | `all / none / selected`；按 `agentId` 过滤平台工具的查询结果并拒绝越权参数；受限时禁用 `agents_security` 全平台汇总；不约束内部 AI 助手 |
| Host/Origin 防护 | `mcpserver.go`、`internal/ai/mcp/server.go` | 可选 `mcp.allowed_hosts` / `mcp.allowed_origins`；鉴权前校验，浏览器 Origin 需命中白名单/同源/回环 |
| HTTP 客户端配置模板 | `web/src/views/ai/mcp/index.vue` | 按客户端生成 Claude Code / Claude Desktop·Cursor / VS Code / Windsurf / Codex / CodeBuddy / Cherry / OpenCode 配置，预览隐藏令牌、复制含真实令牌；支持 `mcp.public_url` |
| 结果能力 | `internal/ai/mcp/server.go` | `tools/call` 支持 `image` content 与 `structuredContent`（工具返回合法 JSON 对象/数组时自动附带） |
| Web 同源入口 | `web/vite.config.ts`、`setup/server/templates/nginx.conf.tmpl`、`setup/linux/templates/nginx-linux.conf.tmpl` | 增加 `/mcp` 反代（关闭 buffering、长超时），客户端配置示例同源可用 |

### 15.1 Motty 内置 MCP 工具移植矩阵（2026-12-18 第二批）

Motty 的内置工具（`motty-main/internal/ai/tools/*.go`）已在平台工具注册表（`webserver/internal/ai/mcp_tools.go`、`mcp_notes.go`、`mcp_runtime.go`、`mcp_notes.go`）中按 Web 监控平台语义移植：

| Motty 工具 | 平台实现 | 说明 |
| --- | --- | --- |
| `list_sessions` / `list_hosts` | ✅ | 活跃 SSH/VNC 会话与纳管 Agent 清单（受主机授权范围约束） |
| `host_query` | ✅ | 查询纳管主机目录（hosts/groups/read） |
| `host_edit` | ✅（平台适配） | 维护纳管主机远程连接配置（create/update/delete；凭据加密落库；不支持增删主机/分组） |
| `host_resources` | ✅（已有） | 平台时序库资源摘要（agentId + minutes） |
| `host_activity` | ✅ | 查询 `sa_ai_mcp_calls` 外部 MCP 调用审计（按目标主机过滤） |
| `terminal_read` / `terminal_exec` / `terminal_send` | ✅ | 活跃 SSH 终端读屏/输入/可见终端执行；`terminal_exec` 也支持 agent_id 走主机命令通道 |
| `terminal_exec_many` | ✅ | 2-8 台主机并行执行同一命令 |
| `terminal_start` / `terminal_poll` / `terminal_stop` | ✅（平台适配） | 内存作业管理器：异步执行、轮询输出、标记取消（远端命令可能继续运行） |
| `tool_output_read` | ✅ | 保留输出分页读取（10 分钟过期） |
| `sftp_list` / `sftp_read` / `sftp_write` / `sftp_remove` | ✅ | 平台 SFTP/Agent 文件通道 |
| `sftp_stat` / `sftp_checksum` | ✅ | 列父目录取元信息；流式哈希校验（拒绝符号链接） |
| `sftp_upload` / `sftp_download` / `transfer_status` / `transfer_cancel` | ✅（受限） | 本机路径必须位于 `mcp.transfer_roots` 白名单；支持 fail/replace；resume 与递归暂不支持 |
| `desktop_screenshot` / `desktop_act` | ✅（仅 native VNC） | 截图支持千分比区域裁剪；动作支持 click/move/type/key/wait（drag/scroll/修饰键暂不支持） |
| `note_query` / `note_edit` | ✅ | 平台笔记库 `sa_ai_notes` / `sa_ai_note_folders`（search/read/tags/folders/hosts/host_groups；create/update/replace/folder_*） |
| `rzsz_upload` / `rzsz_download` / `rzsz_status` | ❌ 不移植 | ZMODEM 依赖交互式终端原始字节流；Web 平台统一使用 SFTP 工具替代 |
| `sftp_upload_selected` / `request_agent_mode` | ❌ 不移植 | 仅 Motty 桌面端 UI 内部/问答模式专用，不属于对外 MCP 目录 |

新增配置项：`mcp.transfer_roots`（本地传输目录白名单，MCP 管理页「Host / Origin 防护」卡片可配置）。新增审计表列 `sa_ai_mcp_calls.target`（自动迁移）。

---

## 16. 事件中心自主 Runner 与捕捉率对齐（2026-12-22，向 OpsMini sentinel/trigger 全面对齐）

> 背景：多机架构下事件中心「有延迟、有漏采」，且缺少 OpsMini 的每事件 AI 报告。经逐源比对，六源变更/auth/net/proc/log/webshell 采集与中心管线参数（Bus 去重 30min、聚合 10min）本已一致；真正差距是 security 家族无生产者、knownFamilies 缺口、多跳传输延迟、自主 AI Runner 缺失。

### 16.1 捕捉率与延迟（P0）

| 项 | 落点 | 说明 |
| --- | --- | --- |
| security 信号生产者（中心本机） | `securitysvc` `Options.OnSignal` 回调 + `app.go` 装配 | FIM 变更（`security.fim.<path>`，critical 文件升 high）与威胁新发现（`security.threat.<kind>.<name>`，仅新增/重新激活触发）接入事件中心（对齐 OpsMini SecurityMonitor → sentinel 接线） |
| security 信号生产者（Agent 侧） | `eventcenter.pollAgentScans` | 按水位轮询 `sec_agent_scans`（kind=threat）payload 里的 findings 转信号；首次轮询锚定当前最大 id |
| knownFamilies 补齐 | `engine.go` | 补 `change`、`file.integrity`（自定义策略可命中） |
| webshell-respond 默认策略 | `engine.go defaultPolicies` | assist + AutoTools `[quarantine_file,freeze_process,block_ip]`，Cooldown 3600（对齐 OpsMini） |
| 默认策略补 Verify/MaxTokens | `defaultPolicies` | auth/proc/log-growth 补 OpsMini 同款断言文本；全策略补 MaxTokens（80k–150k） |
| Bus 丢弃收敛 | `bus.go` | 缓冲 256→1024；满时短暂阻塞重试（8×250ms）再计数丢弃 |
| 队列截断丢弃修复 | `server/internal/state/perception.go` | >500 行分块循环写入（原先静默截断=永久丢失） |
| 延迟收敛 | `queue.go` 5s→2s、`service.go` pollSources 60s→15s（首跑 3s）、client 感知上报 tick 10s→5s、`filewatch_linux.go` 60s→20s | 全部对齐 OpsMini 的秒级感知 |

### 16.2 自主 AI Runner + 每事件报告（P1）

| 项 | 落点 | 说明 |
| --- | --- | --- |
| Runner 实现 | `internal/ai/event_runner.go` `RunEventIncident` | shadow=ModeAsk 全只读；assist=AutoTools 自动 + confirm 动作挂起（落 `sa_ai_approvals` pending、取消运行、事件转 awaiting_approval）；auto=白名单自动。写预算（MaxWrites）与 token 预算运行时记账，超限取消 |
| 响应工具（8 个） | `registerEventResponseTools` | quarantine_file / restore_quarantine / freeze_process / resume_process / block_ip / unblock_ip / truncate_log / snapshot_path，均为 L1 低危写；经 `app/event_runner_wire.go` 闭包调用事件中心 Do* 方法（复用动作审计与急停检查） |
| 装配适配 | `app/event_runner_wire.go` `aiEventRunner` | engine.Runner ⇄ ai.Service 双向映射；`setupEventCenter` 调 `SetRunner` 接入 |
| 报告归档 | `ArchiveReport("自主处置/<title>")` | 复用单文件 HTML 三件套；`Incident.ReportRel`、`Run.Tokens/ReportRel` 新列（AutoMigrate） |
| 急停联动 | `Engine.Paused` 钩子 | 急停期间自动运行强制降级 shadow（对齐 OpsMini kill-switch） |
| API | `GET/POST /eventcenter/incidents/:id/report`、`POST .../shadow-review`、`GET /eventcenter/shadow-report`、`GET/PUT /eventcenter/token-budget` | 报告元信息/手动生成（manual 只读分析，运行记 `policy_name=manual`）/影子复核/token 配额 |
| 前端 | `IncidentsTab.vue`「报告」按钮 + `IncidentDetailDialog.vue`「AI 报告」区块 | 有 reportRel 显示查看/下载（fetch-blob），无报告可一键生成；显示影子复核结论 |

### 16.3 次级对齐（P2）

| 项 | 落点 | 说明 |
| --- | --- | --- |
| Verify 断言引擎 | `eventcenter/verify.go` | no_new_signal（查信号）/ process_absent / disk_usage_lt（SSH exec）；断言失败重试一次（半超时 ≥60s，prompt 注明勿重复已完成动作）；仍失败→事件 failed + 自动回滚可逆动作（隔离→还原、封禁→解封、冻结→恢复；NoAutoRollback 跳过） |
| NoModel 语义 | `RunResult.NoModel` | 未配置 AI 服务商不算失败：事件回 open 并给配置指引，不进熔断计数 |
| shadow-review | `eventcenter/shadow.go` | 30 分钟周期 + 手动端点；would_help（同族信号仍在增长）/ unnecessary（运行后 60 分钟无同族信号）/ unknown；`ec_shadow_reviews` 表；`ShadowReport` 列表接口 |
| token 配额 | `eventcenter/budget.go` | `ec_token_daily_limit` 设置键 + 今日用量聚合（SUM(ec_runs.tokens)）；Runner 启动前检查，超限 skipped；策略 `MaxTokens` 列为单次上限（默认 200000，OpsMini 同款） |
| 审批过期清扫 | `service.go sweepSuspensions` | 2 分钟周期：挂起事件的审批记录 rejected/expired → 事件转 skipped、挂起运行闭环（人工处置出口不受影响） |

### 16.4 决策记录与不做项

| 项 | 决策 |
| --- | --- |
| assist 审批深度 | 挂起 + 人工处置出口（不做断点续跑——沿用 §5.10 刻意不做的既有决策）；挂起时落审批留痕，管理员在事件详情用现成处置按钮闭环 |
| 报告打开方式 | 沿用 JWT + fetch-blob（不引入 `?token=` 查询串鉴权面） |
| Windows 日志暴涨/登录 tail | 不做（OpsMini Windows 侧同样禁用；我方 Windows authwatch 反而更强） |
| gRPC lockstep 改造 | 本批不动（感知与指标 1:1 交替已保底；协议行为改动风险大，需专项） |

### 16.5 验证记录（2026-12-22）

- `go build ./...` + `go vet ./...`：webserver / server / client（GOOS=linux 与 windows）全部通过。
- 新增单测全部通过：`eventcenter/verify_test.go`（断言解析/参数清洗/IP 提取/knownFamilies）、`ai/event_runner_test.go`（报告任务名清洗/prompt 组装/写动作判定/AllowList 注册）。
- 前端 `pnpm type-check` 通过；改动文件 ESLint 干净（存量 2 个 error 在未触碰的 terminal/dangerous-command 页面）。
- 依赖 PostgreSQL 的存量测试因本机无测试 DSN（`WEBSERVER_TEST_PG_DSN`）失败，与本批无关。
- 需重启生效：webserver（全部 P0/P1/P2 中心侧）、collector（队列分批写入）、monitor-agent（上报 tick 与 filewatch 间隔，需 Agent 升级）。
- 端到端冒烟（用户执行）：触发告警/变更 → 事件中心出现事件 → 自动生成报告 → 列表「报告」按钮与详情「AI 报告」区块可打开 → 手动生成/影子复核/token 配额。

### 16.6 事件 ↔ 变更联动与攻击链展示对齐（2026-12-22 第二批）

> 对照截图逐项核对后补齐：opsmini 事件详情的「相关变更（最近 30 分钟）」区块与变更模块抽屉互通、攻击链「覆盖环节」chips 带来源场景小标、策略页 token 额度与影子有效率卡片。

| 项 | 落点 | 说明 |
| --- | --- | --- |
| 相关变更区块（前端缺失补齐） | `IncidentDetailDialog.vue` | `relatedChanges` 此前只加载未渲染；补「相关变更（最近 30 分钟）（N）」区块：时间 / 类型徽标 / 对象 +增-删 · 相关性 / 「详情」按钮 → **复用变更模块 `ChangeDetailDrawer`**（复核理由 / diff / 回滚 / 已并入攻击链）；底部注明「这些只是时间上接近的变更，不等于原因」 |
| 攻击链环节来源小标 | 后端 `CampaignSources`（query.go）+ 列表/详情/事件详情三个接口返回 `sources` | 对齐 OpsMini：`sources[campaignId][stage] = families` 由成员事件动态派生（变更成员 → persistence，其余按 stageOfFamily），不落库；前端环节 chips 渲染「持久化·变更」「外联控制·网络外联」 |
| 事件详情攻击链区块 | `IncidentDetailDialog.vue` | 环节 chips（带小标）+ 置信度徽标 + 叙述（含「覆盖 N 环节、M 事件，置信度 X」） |
| 攻击链 tab | `CampaignsTab.vue` | 提示文案换为 opsmini 完整版（说明持久化并入规则）；子行改共享指标摘要（前 3 + 余数）；「覆盖环节」列改 chips（带来源小标）；操作列改「查看事件」；链详情弹窗补 chips + 置信度 |
| 策略页 token 额度 | `PoliciesTab.vue` | 「每日 token 额度」输入 + 「今日已用 N」实时值（token-budget 接口），保存与降噪同卡 |
| 策略页影子有效率 | `PoliciesTab.vue` + `ShadowStats7d`（shadow.go） | 「影子有效率（近 7 天）」卡片：would_help / unnecessary / unknown 计数 chips + 刷新 + 判定口径说明；shadow-report 接口附带 `stats` |

验证：webserver `go build`/`go vet`/`go test ./internal/eventcenter/` 通过；前端 `vue-tsc --noEmit` 通过、改动文件 ESLint 干净。

### 16.7 自主 Runner 工具全量对齐 + 策略触发修复（2026-12-22 第三批）

> 对照 OpsMini 策略编辑器（工具 chips / Token 上限 / 验证断言说明）与事件处置报告逐项核对后的补齐。

| 项 | 落点 | 说明 |
| --- | --- | --- |
| **策略不触发根因修复** | `eventcenter/service.go Run()` | 启动顺序 bug：`Run()` 无条件 `Engine.Runner = ManualRunner{}`，把装配层已挂的 AI Runner 覆盖掉，所有触发都得到「Runner 未接入」。改为仅 `Runner == nil` 时落默认值 |
| 响应工具补 `restore_snapshot` | `ai/event_runner.go` + `app/event_runner_wire.go` | 响应工具凑齐 OpsMini 全套 10 个；快照语义改为文件级备份（`cp -p` 到 `/var/tmp/meerkat-snap/` + `.orig` 旁路记录原路径），`restore_snapshot{archive}` 校验归档必须位于快照目录下、回读原路径二次校验后 `cp` 回写 |
| **只读探测工具 9 个新移植** | `registerEventReadTools` | `sys_overview / list_processes / list_ports / list_services / list_disks / list_network / dir_usage / read_file / search_logs`：OpsMini 直读本机，我方改为「参数字符集白名单清洗 → 服务端预组装只读命令 → 事件中心 SSH/Agent 执行通道下发」；此前策略 AllowTools 里引用的这些工具名在 Runner 中并不存在（未注册），模型调用只会得到「工具未注册」 |
| 验证断言补齐至 5 种 | `eventcenter/verify.go` | 补 `port_listen`（ss 检查端口监听）、`service_active`（systemctl is-active）；`no_new_signal` 排除本事件自身信号（对齐 OpsMini：本事件的信号是触发原因不是回归） |
| 默认策略对齐 | `engine.go defaultPolicies` | readTools 补 `dir_usage`（与 OpsMini 9 工具一致）；webshell-respond AllowTools 补 `restore_quarantine` / `restore_snapshot` |
| **策略编辑器升级** | `PoliciesTab.vue` | 允许/拒绝/免确认工具从 JSON 文本框改为**可点击 chips**（19 个工具 = 只读 9 + 响应 10，带悬浮说明与读写区分色）；补 **Token 上限** 输入与**验证断言**输入（含五种类型示例与字段说明）、处置剧本/工具语义说明 |

**升级注意**：`SeedDefaults` 按名跳过已存在的策略（尊重用户修改），因此**升级前已播种的默认策略不会自动获得新工具**（如 dir_usage / restore_snapshot）。在策略页对旧策略点「编辑 → 保存」即可刷新工具清单；或删除旧默认策略后重启重新播种。

验证：`go build ./...` / `go vet ./...` 通过；`internal/ai` 新增 5 组单测（路径清洗/关键词清洗/shQuote/探测工具白名单/快照工具注册）全部通过；前端 `vue-tsc --noEmit` 通过。
