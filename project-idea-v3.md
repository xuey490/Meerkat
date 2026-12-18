# 服务器集群实时监控系统完整开发方案

## 1. 项目目标

建设一套面向公司内部服务器的统一监控平台，第一阶段覆盖：

```text
192.168.1.1 ~ 192.168.1.99
```

中心服务器：

```text
192.168.1.100
```

每台服务器安装一个轻量级 `monitor-agent`，负责：

* Agent 身份注册
* 与中心服务器建立长连接
* 心跳
* Telegraf 管理
* 服务状态检测
* 配置同步
* Agent 自身状态
* 指标转发
* 本地故障缓存
* 自动重连
* 版本升级

Telegraf 负责：

* CPU
* Memory
* Load
* Disk
* Filesystem
* Inode
* Network
* Redis
* MySQL
* RabbitMQ/MQ
* HTTP
* TCP
* Process
* Docker
* 其他后续需要的指标

Telegraf 是 Go 编写的单二进制、插件驱动 Agent，官方提供大量系统、数据库、消息队列、网络等 Input Plugin，并支持 Output、Processor、Aggregator、Buffer 等完整数据管道。([InfluxData Documentation][1])

中心服务器：

* Go Collector
* gRPC
* Protobuf
* InfluxDB
* Redis
* PostgreSQL
* Web API
* WebSocket
* Alert Engine
* Vue3 Dashboard

---

# 2. 总体架构

```text
                                  192.168.1.100
┌────────────────────────────────────────────────────────────────────┐
│                         Monitor Server                             │
│                                                                    │
│  ┌────────────────┐             ┌──────────────────────────────┐  │
│  │ Vue3 Dashboard │◄──WS/SSE────│ Go Monitor API              │  │
│  └────────────────┘             │ REST API                     │  │
│                                 └──────────────┬───────────────┘  │
│                                                │                  │
│             ┌──────────────────────────────────┼───────────────┐  │
│             │                                  │               │  │
│             ▼                                  ▼               ▼  │
│      ┌─────────────┐                    ┌────────────┐  ┌───────┐│
│      │ Go Collector│                    │ PostgreSQL │  │ Redis ││
│      │ gRPC :9500 │                    │            │  │       ││
│      └──────┬──────┘                    └────────────┘  └───────┘│
│             │                                                     │
│             ▼                                                     │
│      ┌─────────────────────┐                                     │
│      │       InfluxDB      │                                     │
│      │     Time Series     │                                     │
│      └─────────────────────┘                                     │
│                                                                    │
│      ┌─────────────────────┐                                     │
│      │    Alert Engine     │                                     │
│      └─────────────────────┘                                     │
└───────────────────────────────┬────────────────────────────────────┘
                                │
                         gRPC + TLS/mTLS
                                │
          ┌─────────────────────┼─────────────────────┐
          │                     │                     │
          ▼                     ▼                     ▼
┌──────────────────┐  ┌──────────────────┐  ┌──────────────────┐
│ 192.168.1.1      │  │ 192.168.1.2      │  │ 192.168.1.99     │
│                  │  │                  │  │                  │
│ monitor-agent    │  │ monitor-agent    │  │ monitor-agent    │
│       │          │  │       │          │  │       │          │
│       ▼          │  │       ▼          │  │       ▼          │
│    Telegraf      │  │    Telegraf      │  │    Telegraf      │
│       │          │  │       │          │  │       │          │
│ CPU/MEM/DISK     │  │ CPU/MEM/DISK     │  │ CPU/MEM/DISK     │
│ Redis/MySQL/MQ   │  │ Redis/MySQL/MQ   │  │ Redis/MySQL/MQ   │
│ HTTP/Network     │  │ HTTP/Network     │  │ HTTP/Network     │
└──────────────────┘  └──────────────────┘  └──────────────────┘
```

---

# 3. 客户端组成

每台被监控服务器安装两个程序：

```text
/usr/local/bin/monitor-agent
/usr/bin/telegraf
```

Windows 则：

```text
C:\Program Files\client\monitor-agent.exe
C:\Program Files\Telegraf\telegraf.exe
```

两个组件职责明确分离。

---

# 4. monitor-agent

使用：

```text
Go
```

负责：

```text
Agent Registration
Heartbeat
gRPC Connection
Config Sync
Telegraf Management
Service Status
Agent Health
Version Management
Reconnect
Local Control
```

目录：

```text
monitor-agent/
├── cmd/
│   └── agent/
│       └── main.go
│
├── internal/
│   ├── agent/
│   ├── heartbeat/
│   ├── grpc/
│   ├── config/
│   ├── telegraf/
│   ├── service/
│   ├── buffer/
│   ├── upgrade/
│   └── system/
│
├── proto/
│   └── monitor.proto
│
├── configs/
│   └── agent.yaml
│
└── scripts/
    ├── install.sh
    └── uninstall.sh
```

---

# 5. Telegraf

Telegraf 不重新开发，直接使用官方发行版。

主要 Input Plugin：

```text
inputs.cpu
inputs.mem
inputs.system
inputs.load
inputs.disk
inputs.diskio
inputs.net
inputs.netstat
inputs.swap
inputs.processes
inputs.process
inputs.kernel
inputs.kernel_vmstat
inputs.systemd_units
inputs.procstat
```

服务：

```text
inputs.redis
inputs.mysql
inputs.rabbitmq
inputs.http_response
inputs.http
inputs.tcp_listener
inputs.ping
```

后续：

```text
inputs.docker
inputs.nginx
inputs.apache
inputs.elasticsearch
inputs.mongodb
inputs.postgresql
inputs.kafka_consumer
...
```

Telegraf 官方插件体系已经覆盖操作系统、数据库、消息队列、网络服务等大量来源，因此优先复用插件而不是自己实现采集器。([InfluxData Documentation][2])

---

# 6. Telegraf 与 Go Agent 的关系

第一版采用：

```text
Telegraf
    │
    │ HTTP / Influx Line Protocol
    ▼
monitor-agent
    │
    │ gRPC
    ▼
Monitor Server
    │
    ▼
InfluxDB
```

Telegraf 可以通过 `outputs.http` 将指标发送到 HTTP Endpoint，也支持 InfluxDB Line Protocol 等多种序列化方式。([InfluxData Documentation][3])

推荐：

```text
127.0.0.1:9510
```

例如：

```toml
[[outputs.http]]
  urls = ["http://127.0.0.1:9510/telegraf"]
  method = "POST"
  data_format = "influx"
```

这样：

```text
Telegraf
    ↓
localhost HTTP
    ↓
Go Agent
    ↓
解析 Influx Line Protocol
    ↓
Metrics Batch
    ↓
gRPC
```

第一版不要开发 Telegraf 自定义 Output Plugin。

---

# 7. 为什么不让 Telegraf 直接写 InfluxDB

生产环境保留：

```text
Telegraf
 ↓
Go Agent
 ↓
gRPC
 ↓
Server
 ↓
InfluxDB
```

而不是：

```text
Telegraf
 ↓
InfluxDB
```

原因是 `monitor-agent` 需要统一承担：

```text
身份
认证
心跳
连接管理
配置
版本
缓存
状态
控制
```

以后可以统一管理几百、几千台 Agent。

---

# 8. 客户端通信协议

主协议：

```text
gRPC
```

编码：

```text
Protocol Buffers
```

传输：

```text
HTTP/2
TLS 1.2+
```

生产环境：

```text
mTLS
```

连接：

```text
Agent → Server
```

服务器：

```text
192.168.1.100:9500
```

---

# 9. gRPC Streaming

采用双向 Streaming：

```protobuf
service MonitorService {
    rpc Connect(stream AgentMessage)
        returns (stream ServerMessage);
}
```

连接建立：

```text
Agent
  │
  │ Connect()
  ▼
Server
  │
  │ stream
  │
  ├───────────────►
  │
  ◄───────────────
```

Agent → Server：

```text
Register
Heartbeat
Metrics
ServiceStatus
Event
AgentStatus
```

Server → Agent：

```text
ConfigUpdate
ConfigReload
Ping
Upgrade
RestartTelegraf
Command
```

---

# 10. Protobuf 消息

核心：

```protobuf
message AgentMessage {
    oneof payload {
        RegisterRequest register = 1;
        Heartbeat heartbeat = 2;
        MetricBatch metrics = 3;
        ServiceStatus service_status = 4;
        AgentStatus agent_status = 5;
        Event event = 6;
    }
}
```

服务端：

```protobuf
message ServerMessage {
    oneof payload {
        RegisterResponse register = 1;
        ConfigUpdate config = 2;
        UpgradeCommand upgrade = 3;
        RestartCommand restart = 4;
        Ping ping = 5;
    }
}
```

---

# 11. Agent 注册

Agent 第一次启动：

```text
Agent
 ↓
Register
 ↓
Server
```

包含：

```text
agent_id
hostname
ip
mac
os
arch
kernel
agent_version
telegraf_version
```

Agent ID 不使用 IP。

采用：

```text
UUID / ULID
```

例如：

```text
agent_id = 01JXXXX...
```

IP、hostname 可以改变，Agent ID 保持不变。

---

# 12. Heartbeat

Heartbeat 独立于 Telegraf。

默认：

```text
5 秒
```

消息：

```protobuf
message Heartbeat {
    string agent_id = 1;
    int64 timestamp = 2;
    uint64 sequence = 3;
    string agent_version = 4;
    string telegraf_version = 5;
}
```

例如：

```text
1001
1002
1003
1004
```

服务器可以发现序列号跳跃。

---

# 13. Agent 在线状态

Redis 保存：

```text
agent:{id}:status
```

例如：

```json
{
    "status": "ONLINE",
    "last_seen": 1790000000,
    "agent_version": "1.0.0",
    "telegraf_version": "1.38.x"
}
```

状态：

```text
ONLINE
SUSPECT
OFFLINE
```

规则：

```text
Heartbeat = 5s

10s 无 heartbeat
    ↓
SUSPECT

15s 无 heartbeat
    ↓
OFFLINE
```

---

# 14. gRPC 断开检测

正常情况下：

```text
Agent
   │
   │ persistent stream
   │
   ▼
Server
```

如果 Agent：

```text
kill
shutdown
network down
```

gRPC Stream 会断开。

服务端立即得到连接失败/stream close。

gRPC keepalive 可以检测 HTTP/2 transport 是否仍可用，但不替代应用层 heartbeat；官方也特别提醒不要把 keepalive 配置得过于激进。([GitHub][4])

推荐：

```text
Application Heartbeat: 5s

gRPC Keepalive:
60~120s

Keepalive timeout:
10~20s
```

---

# 15. 网络抖动处理

不能：

```text
gRPC断开
↓
立即 OFFLINE
```

否则网络抖动会造成：

```text
ONLINE
OFFLINE
ONLINE
OFFLINE
```

采用：

```text
ONLINE
  ↓
SUSPECT
  ↓
OFFLINE
```

恢复：

```text
OFFLINE
  ↓
收到 Heartbeat
  ↓
ONLINE
```

---

# 16. Metrics 采集周期

第一版：

| 指标         |  周期 |
| ---------- | --: |
| CPU        | 10s |
| Memory     | 10s |
| Load       | 10s |
| Network    | 10s |
| Redis      | 10s |
| MySQL      | 10s |
| RabbitMQ   | 10s |
| HTTP       | 10s |
| Disk       | 30s |
| Disk IO    | 10s |
| Filesystem | 30s |
| Inode      | 30s |
| Process    | 30s |
| Heartbeat  |  5s |

Telegraf 支持全局采集 interval，也允许单独给 Input Plugin 设置 interval。([InfluxData Documentation][5])

---

# 17. Telegraf 批量发送

不要：

```text
每采集一个指标
↓
发送一次
```

而是：

```text
Collect
 ↓
Batch
 ↓
Flush
```

建议初始：

```toml
[agent]
  interval = "10s"
  flush_interval = "10s"
  collection_jitter = "2s"
  flush_jitter = "2s"

  metric_batch_size = 500
  metric_buffer_limit = 5000
```

Telegraf Output Plugin 原生支持 batch、flush、buffer；失败时会保留指标并在后续 flush 时重试。([InfluxData Documentation][3])

---

# 18. 避免 100 台服务器同时发送

每台服务器增加：

```text
collection_jitter
flush_jitter
```

例如：

```text
server01 → 10.3s
server02 → 11.2s
server03 → 10.8s
server04 → 12.0s
```

不要全部：

```text
10:00:00
10:00:10
10:00:20
```

Telegraf 原生支持 jitter，专门用于避免大量 Agent 同时采集/刷新形成尖峰。([GitHub][6])

---

# 19. Telegraf 本地缓存

启用：

```toml
[agent]
  buffer_strategy = "disk"
```

并指定：

```text
/var/lib/telegraf/
```

这样：

```text
Server 192.168.1.100
        ↓
       DOWN
        ↓
Telegraf继续采集
        ↓
本地 WAL / buffer
        ↓
Server恢复
        ↓
自动补发
```

Telegraf 官方支持 disk buffer；目标不可达时指标会进入 output buffer，恢复后继续发送。([InfluxData Documentation][7])

同时限制：

```text
buffer directory
```

避免磁盘无限增长，并让 Agent 监控自身 buffer 使用量。

---

# 20. Metrics 与 Heartbeat 分离

这是正式架构要求：

```text
Heartbeat
    ↓
实时存活

Metrics
    ↓
历史数据
```

不要把：

```text
Telegraf Metrics
```

当成：

```text
Agent Heartbeat
```

因为：

```text
MySQL Plugin 卡住
```

不能导致：

```text
服务器 OFFLINE
```

应该显示：

```text
Server       ONLINE
Agent        ONLINE
Telegraf     WARNING
MySQL        CRITICAL
```

---

# 21. InfluxDB

采用：

```text
InfluxDB
```

作为 Metrics TSDB。

职责：

```text
CPU历史
Memory历史
Disk历史
Network历史
Redis历史
MySQL历史
MQ历史
HTTP历史
```

---

# 22. InfluxDB 数据模型

采用：

```text
measurement
tags
fields
timestamp
```

例如 CPU：

```text
cpu,
agent_id=xxx,
hostname=web01,
role=web
usage_user=12.5,
usage_system=4.1,
usage_idle=83.4
```

Memory：

```text
mem,
agent_id=xxx,
hostname=web01,
role=web
used_percent=62.5,
available=123456789
```

Disk：

```text
disk,
agent_id=xxx,
hostname=web01,
path=/,
fstype=ext4
used_percent=72.3
```

---

# 23. Tag 设计

推荐公共 Tags：

```text
agent_id
hostname
ip
os
arch
environment
datacenter
role
```

服务类：

```text
service
instance
port
```

磁盘：

```text
device
path
fstype
```

网络：

```text
interface
```

不要把 CPU、Memory、Disk 数值放进 Tag。

---

# 24. PostgreSQL

PostgreSQL 不保存高频 Metrics。

只保存业务数据：

```text
agents
servers
services
agent_configs
telegraf_configs
alert_rules
alert_channels
alert_history
users
roles
permissions
audit_logs
```

例如：

```text
agents
---------
id
agent_id
hostname
ip
mac
os
arch
agent_version
telegraf_version
status
last_seen
created_at
updated_at
```

---

# 25. Redis

Redis 负责实时状态：

```text
agent:{id}:status
agent:{id}:heartbeat
agent:{id}:services
agent:{id}:metrics:latest
```

例如：

```json
{
    "status": "ONLINE",
    "cpu": 32.5,
    "memory": 61.2,
    "disk": 72.8,
    "last_seen": 1790000000
}
```

Redis 不承担长期历史数据。

---

# 26. Go Collector

服务器端核心进程：

```text
monitor-server
```

模块：

```text
cmd/
 └── server/

internal/
 ├── grpc/
 ├── agent/
 ├── heartbeat/
 ├── metrics/
 ├── influxdb/
 ├── redis/
 ├── postgres/
 ├── alert/
 ├── websocket/
 ├── api/
 ├── config/
 └── event/
```

---

# 27. 服务端端口

建议：

```text
9500  gRPC Agent Gateway

8080  REST API

8081  WebSocket

8082  Internal Health
```

基础设施：

```text
8086  InfluxDB
6379  Redis
5432  PostgreSQL
```

前端通过 Nginx：

```text
443
 ├── /api/* → 8080
 ├── /ws/*  → 8081
 └── /*     → Vue3
```

---

# 28. Web Dashboard

技术栈：

```text
Vue 3
TypeScript
Vite
Element Plus
ECharts
Axios
WebSocket
```

首页：

```text
┌───────────────────────────────────────────────┐
│ Server Monitor                                │
├───────────────────────────────────────────────┤
│                                               │
│ 🟢 Online     86                              │
│ 🟡 Warning     8                              │
│ 🔴 Critical    3                              │
│ ⚫ Offline     3                              │
│                                               │
├───────────────────────────────────────────────┤
│ Server    CPU    MEM    DISK   Redis MySQL MQ │
│                                               │
│ web01     32%    51%     63%    🟢    🟢   🟢 │
│ web02     83%    62%     71%    🟢    🟢   🟢 │
│ db01      41%    88%     91%    🟢    🔴   🟢 │
│ mq01      34%    61%     72%    🟢    🟢   🔴 │
└───────────────────────────────────────────────┘
```

---

# 29. WebSocket

WebSocket 不用于 Agent。

只用于：

```text
Server
   ↓
Browser
```

例如 Server 收到：

```text
agent-001 OFFLINE
```

立即：

```text
Redis
 ↓
WebSocket
 ↓
所有 Dashboard
```

浏览器无需轮询。

---

# 30. REST API

例如：

```text
GET /api/agents
GET /api/agents/:id
GET /api/agents/:id/status
GET /api/agents/:id/services
GET /api/agents/:id/config

GET /api/metrics
GET /api/metrics/cpu
GET /api/metrics/memory
GET /api/metrics/disk

GET /api/alerts
POST /api/alerts/rules
PUT /api/agents/:id/config
POST /api/agents/:id/restart-telegraf
POST /api/agents/:id/upgrade
```

---

# 31. 服务检测

除了 Telegraf 的 Metrics 外，服务状态独立建模：

```text
Redis
MySQL
RabbitMQ
HTTP
TCP
```

状态：

```text
UP
DOWN
WARNING
UNKNOWN
```

例如：

```text
Redis
TCP        UP
PING       UP
Latency    0.5ms
```

MySQL：

```text
TCP          UP
Connect      UP
SELECT 1     UP
Latency      1.2ms
```

HTTP：

```text
DNS          UP
TCP          UP
TLS          UP
HTTP         UP
Status       200
Latency      82ms
```

---

# 32. HTTP 监控

配置：

```yaml
http:
  - name: company-api
    url: https://api.example.com/health
    method: GET
    timeout: 3s
    expected_status: 200

  - name: company-web
    url: https://www.example.com
    method: GET
    timeout: 5s
    expected_status: 200
```

监控：

```text
DNS
TCP
TLS
HTTP Status
Latency
Body Match
```

---

# 33. Redis 监控

Telegraf 优先：

```text
inputs.redis
```

基础：

```text
connected_clients
used_memory
used_memory_peak
blocked_clients
instantaneous_ops_per_sec
keyspace_hits
keyspace_misses
```

同时：

```text
PING
latency
```

---

# 34. MySQL 监控

优先：

```text
inputs.mysql
```

关注：

```text
Threads_connected
Threads_running
Questions
Slow_queries
Aborted_connects
Innodb_buffer_pool_reads
Innodb_buffer_pool_read_requests
```

另外独立：

```text
SELECT 1
```

判断数据库是否真正可用。

---

# 35. RabbitMQ / MQ

优先 Telegraf 对应 Input Plugin。

监控：

```text
connections
channels
queues
messages
messages_ready
messages_unacknowledged
consumer_count
```

独立状态：

```text
TCP
AMQP
Management API
```

---

# 36. 告警引擎

告警规则不要写死在 Agent。

Server：

```text
Metric
 ↓
Rule Engine
 ↓
Alert
```

例如：

```yaml
rule:
  metric: cpu_usage
  operator: ">"
  warning: 80
  critical: 95
  duration: 60s
```

意味着：

```text
CPU > 80%
持续 60 秒
→ WARNING
```

而不是：

```text
CPU瞬间81%
→ 告警
```

---

# 37. 磁盘规则

默认：

```text
< 80%       OK
80~90%      WARNING
90~95%      CRITICAL
> 95%       EMERGENCY
```

另外监控：

```text
inode
IOPS
IO latency
IO wait
```

---

# 38. 内存规则

例如：

```text
< 80%       OK
80~90%      WARNING
90~95%      CRITICAL
> 95%       EMERGENCY
```

同时：

```text
swap usage
memory available
```

不能只看 `used_percent`。

---

# 39. CPU 规则

```text
< 80%       OK
80~90%      WARNING
90~95%      CRITICAL
> 95%       EMERGENCY
```

同时：

```text
load1
load5
load15
iowait
steal
```

---

# 40. 告警恢复

必须支持：

```text
FIRING
RESOLVED
```

例如：

```text
CPU > 95%
    ↓
FIRING

CPU < 80%
    ↓
RESOLVED
```

不要每次采集都重复发送告警。

---

# 41. 告警去重

唯一键：

```text
agent_id
rule_id
target
```

例如：

```text
server01 + cpu_high
```

第一次：

```text
FIRING
```

之后：

```text
不重复创建
```

恢复：

```text
RESOLVED
```

---

# 42. 告警通知

第一版：

```text
Email
Webhook
企业微信
钉钉
Slack
```

通过统一：

```text
NotificationChannel
```

接口。

---

# 43. Agent 自身监控

Agent 自己也必须产生：

```text
agent_cpu
agent_memory
agent_uptime
agent_version
telegraf_status
telegraf_restart_count
buffer_size
buffer_usage
grpc_connection
last_metrics_time
```

例如：

```text
Server ONLINE
Agent ONLINE
Telegraf DOWN
```

Dashboard 必须能够直接看到。

---

# 44. Agent 自动重启 Telegraf

Agent 检查：

```text
Telegraf process
```

如果：

```text
DOWN
```

可以：

```text
restart telegraf
```

但是必须记录：

```text
event:
TELEGRAF_RESTART
reason:
PROCESS_NOT_FOUND
```

---

# 45. 配置中心

Server 保存：

```text
agent_config
telegraf_config
```

Agent 启动：

```text
Register
 ↓
GetConfig
 ↓
写入本地
 ↓
启动/Reload Telegraf
```

配置更新：

```text
Server
 ↓
ConfigUpdate
 ↓
Agent
 ↓
写配置
 ↓
验证
 ↓
Reload Telegraf
```

---

# 46. Telegraf 配置安全

不要直接让前端上传任意：

```text
telegraf.conf
```

应该 Server 保存结构化配置：

```json
{
    "inputs": {
        "cpu": true,
        "mem": true,
        "disk": true,
        "redis": true,
        "mysql": true
    }
}
```

Agent 生成：

```text
telegraf.conf
```

这样可以避免配置中心被用于注入任意命令。

Telegraf 本身支持 TOML 配置、环境变量和 secret store，因此敏感凭据也不应直接硬编码到普通配置文件。([InfluxData Documentation][5])

---

# 47. 数据流

正常：

```text
CPU
 ↓
Telegraf
 ↓
localhost
 ↓
Go Agent
 ↓
gRPC
 ↓
Go Collector
 ↓
InfluxDB
```

实时状态：

```text
Go Agent
 ↓
Heartbeat
 ↓
gRPC
 ↓
Redis
 ↓
WebSocket
 ↓
Vue
```

服务状态：

```text
Telegraf / Go Agent
 ↓
ServiceStatus
 ↓
Redis + InfluxDB
```

---

# 48. 断网时

客户端：

```text
Telegraf
 ↓
Disk Buffer
```

Go Agent：

```text
gRPC disconnected
 ↓
Reconnect
 ↓
1s
2s
4s
8s
16s
30s
```

加入随机 jitter。

Heartbeat：

```text
停止发送
```

Server：

```text
10s
SUSPECT

15s
OFFLINE
```

---

# 49. Server 宕机时

客户端：

```text
Agent
 ↓
gRPC失败
 ↓
自动重连
```

Telegraf：

```text
继续采集
 ↓
Disk Buffer
```

Server恢复：

```text
Agent reconnect
 ↓
Heartbeat
 ↓
Metrics
 ↓
补发历史数据
```

Telegraf 的 output buffer 和 retry 机制正适合这种场景。([InfluxData Documentation][3])

---

# 50. Server 大规模恢复时

不能：

```text
Server恢复
↓
100台 Agent 同时 reconnect
↓
100台同时上传 backlog
```

需要：

```text
Reconnect Jitter
Upload Rate Limit
Batch Limit
```

例如：

```text
Reconnect:
1s + random(0~2s)

Backlog:
每秒最多 N batches
```

避免 InfluxDB 被恢复流量冲垮。

---

# 51. Agent 安全

推荐：

```text
TLS 1.2+
mTLS
```

每台 Agent：

```text
agent_id
client certificate
private key
```

Server：

```text
CA
server certificate
```

验证：

```text
Agent certificate
       ↓
CA
       ↓
Agent identity
```

---

# 52. Server 只开放必要端口

服务器：

```text
9500  gRPC
443   Dashboard/API
```

内部：

```text
8086 InfluxDB
6379 Redis
5432 PostgreSQL
```

数据库端口：

```text
禁止客户端直接访问
```

只有：

```text
Go Monitor Server
```

可以访问。

---

# 53. Go 技术栈

### Agent

```text
Go 1.25+
gRPC-Go
protobuf
google.golang.org/protobuf
zap
cobra
viper / koanf
```

系统：

```text
gopsutil
```

仅用于 Agent 自身少量系统信息，不重复实现 Telegraf 已覆盖的 Metrics。

### Server

```text
Go
gRPC-Go
protobuf
chi / Gin / Fiber / net/http
pgx
go-redis
InfluxDB Go Client
zap
```

---

# 54. Telegraf 开源组件

核心：

```text
Telegraf
```

输入：

```text
cpu
mem
disk
diskio
net
system
load
redis
mysql
rabbitmq
http_response
ping
```

输出：

```text
outputs.http
```

或者根据部署方案直接：

```text
outputs.influxdb_v2
```

Telegraf 官方插件目录目前提供大量 Input/Output/Processor 等插件，并且 HTTP Output 支持批量序列化。([InfluxData Documentation][3])

---

# 55. 数据存储技术栈

```text
InfluxDB
```

Metrics：

```text
CPU
Memory
Disk
Network
Redis
MySQL
MQ
HTTP
```

```text
PostgreSQL
```

Metadata：

```text
Server
Agent
Service
Config
Alert
User
Audit
```

```text
Redis
```

Realtime：

```text
last_seen
online_status
latest_status
WebSocket cache
distributed lock
```

---

# 56. 不引入 Kafka/NATS

第一版：

```text
Agent
 ↓
gRPC
 ↓
Collector
 ↓
InfluxDB
```

足够。

100 台服务器：

```text
完全没有必要
```

引入：

```text
Kafka
NATS
RabbitMQ
```

第一版反而增加维护成本。

当未来达到：

```text
1000+
5000+
10000+
```

再考虑：

```text
Agent
 ↓
Collector Cluster
 ↓
NATS/Kafka
 ↓
InfluxDB
```

---

# 57. 第一阶段部署

192.168.1.100：

```text
Docker Compose
```

服务：

```text
monitor-server
postgres
redis
influxdb
nginx
```

Grafana：

```text
可选
```

如果自己做 Vue Dashboard，可以暂时不部署 Grafana。

---

# 58. 第二阶段

增加：

```text
Grafana
```

用途：

```text
长期趋势
复杂查询
运维人员临时分析
```

自己的 Vue：

```text
实时设备状态
资产管理
Agent 管理
配置管理
告警
```

形成：

```text
Vue Dashboard
     +
Grafana
```

---

# 59. Agent Linux 部署

```text
/usr/local/bin/monitor-agent
/etc/monitor-agent/agent.yaml
/var/lib/monitor-agent/
/var/log/monitor-agent/

/usr/bin/telegraf
/etc/telegraf/
/var/lib/telegraf/
```

systemd：

```text
monitor-agent.service
telegraf.service
```

---

# 60. Agent Windows 部署

```text
C:\Program Files\Monitor\
    monitor-agent.exe

C:\Program Files\Telegraf\
    telegraf.exe

C:\ProgramData\Monitor\
    config

C:\ProgramData\Telegraf\
    buffer
```

注册：

```text
Windows Service
```

---

# 61. Agent 安装流程

```text
安装脚本
    ↓
生成 Agent ID
    ↓
生成密钥/证书
    ↓
写 agent.yaml
    ↓
安装 Telegraf
    ↓
生成 telegraf.conf
    ↓
启动 Telegraf
    ↓
启动 monitor-agent
    ↓
Register
    ↓
Server审批/自动注册
    ↓
ONLINE
```

---

# 62. Agent 升级

Server：

```text
Agent Version
```

例如：

```text
server01  1.0.0
server02  1.0.0
server03  1.1.0
```

升级：

```text
Server
 ↓
UpgradeCommand
 ↓
Agent
 ↓
download
 ↓
SHA256 verify
 ↓
backup old binary
 ↓
replace
 ↓
restart
 ↓
report new version
```

升级失败：

```text
rollback
```

---

# 63. Server 项目目录

```text
monitor-server/
├── cmd/
│   └── server/
│       └── main.go
│
├── api/
│   └── openapi/
│
├── proto/
│   └── monitor.proto
│
├── internal/
│   ├── grpc/
│   ├── api/
│   ├── agent/
│   ├── heartbeat/
│   ├── metrics/
│   ├── influx/
│   ├── redis/
│   ├── postgres/
│   ├── alert/
│   ├── websocket/
│   ├── config/
│   ├── upgrade/
│   └── event/
│
├── migrations/
│
├── configs/
│
├── deploy/
│   ├── docker-compose.yml
│   ├── nginx.conf
│   └── systemd/
│
└── web/
    └── dashboard/
```

---

# 64. 监控系统内部状态模型

服务器：

```text
UNKNOWN
ONLINE
SUSPECT
OFFLINE
MAINTENANCE
```

服务：

```text
UNKNOWN
UP
WARNING
DOWN
```

告警：

```text
PENDING
FIRING
RESOLVED
SUPPRESSED
```

---

# 65. 维护模式

非常重要。

例如：

```text
db01
```

正在：

```text
升级 MySQL
```

设置：

```text
MAINTENANCE
```

这期间：

```text
MySQL DOWN
Disk IO 高
CPU 高
```

不要产生告警。

维护结束：

```text
MAINTENANCE
 ↓
ONLINE
```

恢复正常告警。

---

# 66. Dashboard 首页核心数据

顶部：

```text
Total Servers
Online
Warning
Critical
Offline
Maintenance
```

服务器表：

```text
Hostname
IP
Status
CPU
Memory
Disk
Network
Redis
MySQL
MQ
Agent
Telegraf
Last Seen
```

点击服务器：

```text
实时状态
CPU曲线
Memory曲线
Disk曲线
Network曲线
服务状态
告警
事件
Agent信息
Telegraf信息
```

---

# 67. 服务器详情页面

```text
server01
192.168.1.1

ONLINE

CPU
┌─────────────────────────┐
│      /\    /\           │
│  /\ /  \__/  \          │
└─────────────────────────┘

Memory
┌─────────────────────────┐
│       ______            │
│  ____/      \____       │
└─────────────────────────┘
```

下面：

```text
Redis       🟢
MySQL       🟢
RabbitMQ    🟢
HTTP API    🟢
Telegraf    🟢
Agent       🟢
```

---

# 68. 项目版本规划

## V1.0

实现：

```text
Go Agent
Telegraf
gRPC
Heartbeat
InfluxDB
Redis
PostgreSQL
Vue3
WebSocket
CPU
Memory
Disk
Network
Redis
MySQL
HTTP
```

---

## V1.1

增加：

```text
RabbitMQ
Process
Docker
Alert
Email
Webhook
维护模式
```

---

## V1.2

增加：

```text
配置中心
Telegraf远程配置
Agent自动升级
批量操作
```

---

## V2.0

增加：

```text
日志
Grafana
多数据中心
Agent分组
权限
审计
Collector集群
```

---

# 69. 最终协议栈

```text
┌─────────────────────────────┐
│ Browser                     │
│ Vue3 + WebSocket + REST     │
└──────────────┬──────────────┘
               │ HTTPS/WSS
               ▼
┌─────────────────────────────┐
│ Go Monitor Server           │
│ REST + WebSocket + gRPC     │
└──────────────┬──────────────┘
               │
               │ gRPC / HTTP2
               │ Protobuf
               │ TLS / mTLS
               ▼
┌─────────────────────────────┐
│ Go Monitor Agent            │
└──────────────┬──────────────┘
               │
               │ HTTP
               │ Influx Line Protocol
               ▼
┌─────────────────────────────┐
│ Telegraf                    │
│ TOML                        │
│ Input / Processor / Output  │
└─────────────────────────────┘
```

数据存储：

```text
Metrics
   ↓
InfluxDB

Realtime State
   ↓
Redis

Metadata
   ↓
PostgreSQL
```

---

# 70. 最终技术栈清单

| 层                | 技术                              |
| ---------------- | ------------------------------- |
| Agent            | Go                              |
| Metrics Agent    | Telegraf                        |
| Agent RPC        | gRPC                            |
| RPC Encoding     | Protobuf                        |
| RPC Transport    | HTTP/2                          |
| Security         | TLS/mTLS                        |
| Metrics          | InfluxDB                        |
| Realtime State   | Redis                           |
| Metadata         | PostgreSQL                      |
| REST API         | Go                              |
| Browser realtime | WebSocket                       |
| Frontend         | Vue 3                           |
| UI               | Element Plus                    |
| Charts           | ECharts                         |
| Reverse Proxy    | Nginx                           |
| Linux Service    | systemd                         |
| Windows Service  | Windows Service                 |
| Container        | Docker Compose                  |
| Logging          | zap                             |
| System Info      | gopsutil                        |
| Metrics Buffer   | Telegraf Disk Buffer            |
| Monitoring       | InfluxDB/Grafana                |
| Serialization    | Protobuf / Influx Line Protocol |
| Configuration    | TOML + YAML                     |
| Authentication   | mTLS + Agent ID                 |
| Alert            | Go Alert Engine                 |
| Notification     | Email/Webhook/企业微信/钉钉等          |

---

# 71. 最终生产数据流

### 指标

```text
CPU
 ↓
Telegraf
 ↓
Influx Line Protocol
 ↓
Go Agent
 ↓
gRPC
 ↓
Go Collector
 ↓
InfluxDB
```

### 心跳

```text
Go Agent
 ↓
5s
 ↓
gRPC Stream
 ↓
Server
 ↓
Redis
 ↓
WebSocket
 ↓
Dashboard
```

### 宕机

```text
Agent
 ↓
gRPC断开
 ↓
SUSPECT
 ↓
Heartbeat超时
 ↓
OFFLINE
 ↓
Redis
 ↓
Alert Engine
 ↓
Webhook/Email/企业微信
 ↓
Dashboard
```

### Server 短暂故障

```text
Telegraf
 ↓
Disk Buffer
 ↓
Server恢复
 ↓
Retry
 ↓
InfluxDB
```

### Agent 自动重连

```text
gRPC断开
 ↓
1s
 ↓
2s
 ↓
4s
 ↓
8s
 ↓
16s
 ↓
30s
 ↓
Connected
```

---

# 72. 第一版最终参数

直接按下面落地：

```text
Agent
──────────────────────────────
Heartbeat                 5s
gRPC                      长连接
gRPC keepalive            60~120s
Reconnect                  1/2/4/8/16/30s
Reconnect jitter           ±随机
Offline                    15s
Suspect                    10s

Telegraf
──────────────────────────────
CPU                       10s
Memory                    10s
Load                      10s
Network                   10s
Redis                     10s
MySQL                     10s
RabbitMQ                  10s
HTTP                      10s
Disk                      30s
Filesystem                30s
Inode                     30s
Process                   30s

flush_interval             10s
collection_jitter           2s
flush_jitter                2s
metric_batch_size         500
metric_buffer_limit      5000
buffer_strategy           disk

Server
──────────────────────────────
gRPC                      :9500
REST                      :8080
WebSocket                 :8081

InfluxDB                   :8086
Redis                      :6379
PostgreSQL                 :5432
```

这套方案可以直接作为 **V1 技术设计基线**开始开发：**Telegraf 负责成熟的指标采集，Go Agent 负责设备控制面，gRPC/mTLS 负责 Agent→Server，InfluxDB 负责时序数据，Redis 负责实时状态，PostgreSQL 负责资产/配置，Vue3+WebSocket 负责实时可视化。** Telegraf 的插件、批处理、Buffer、重试和配置能力直接复用，不重复造轮子。([InfluxData Documentation][5])

[1]: https://docs.influxdata.com/telegraf/v1/concepts/?utm_source=chatgpt.com "How Telegraf works | Telegraf Documentation"
[2]: https://docs.influxdata.com/telegraf/v1/configure_plugins/input_plugins/?utm_source=chatgpt.com "Collect data with input plugins | Telegraf Documentation"
[3]: https://docs.influxdata.com/telegraf/v1/configure_plugins/output_plugins/?utm_source=chatgpt.com "Write data with output plugins | Telegraf Documentation"
[4]: https://github.com/grpc/grpc/blob/master/doc/keepalive.md?utm_source=chatgpt.com "grpc/doc/keepalive.md at master · grpc/grpc · GitHub"
[5]: https://docs.influxdata.com/telegraf/v1/configuration/?utm_source=chatgpt.com "Configure Telegraf | Telegraf Documentation"
[6]: https://github.com/influxdata/telegraf/blob/master/docs/CONFIGURATION.md?utm_source=chatgpt.com "telegraf/docs/CONFIGURATION.md at master · influxdata/telegraf · GitHub"
[7]: https://docs.influxdata.com/telegraf/v1/concepts/data-pipeline/?utm_source=chatgpt.com "The Telegraf data pipeline | Telegraf Documentation"
