从代码可以看出，`certgen` 通过命令行参数控制 Server 证书的 SAN（主体备用名称）：

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-out` | `certs` | 输出目录 |
| `-dns` | `localhost,monitor.company.example` | Server 证书 DNS SAN |
| `-ip` | `127.0.0.1,::1` | Server 证书 IP SAN |
| `-agent-id` | 空（CN 为 `monitor-agent`） | Client 证书 CN；传该机的 agent_id 即为每台机器签发独立证书（见下文「每台 Agent 独立证书」） |

生成文件共 6 个：

- `ca.pem` / `ca-key.pem` — CA 根证书和私钥
- `server.pem` / `server-key.pem` — 服务端证书（SAN 含你指定的 IP/DNS）
- `client.pem` / `client-key.pem` — 客户端证书（所有 Agent 共用）

---

## 用法示例

### 1. 在 client 目录下运行（推荐）

```bash
cd /path/to/monitor/client

# 指定你的中心机 IP（如 192.168.1.100）
go run ./cmd/certgen -out ../scripts/cert -ip "127.0.0.1,192.168.1.100" -dns "localhost,monitor.company.example"
```

或指定公网 IP：

```bash
go run ./cmd/certgen -out ../scripts/cert -ip "127.0.0.1,123.45.67.89,192.168.1.14,156.245.247.3" -dns "localhost,monitor.example.com"
```

### 2. 输出位置

证书会生成到 `scripts/cert/`：

```text
monitor/scripts/cert/
├── ca.pem
├── ca-key.pem      ← CA 私钥，不能分发到 Agent
├── server.pem
├── server-key.pem  ← 仅放中心 Collector 机
├── client.pem
└── client-key.pem  ← 复制到所有 Agent
```

### 3. 手动分发

**中心机（Collector）需要：**
- `ca.pem`
- `server.pem`
- `server-key.pem`

**被监控机（Agent）需要：**
- `ca.pem`
- `client.pem`
- `client-key.pem`

---

## 每台 Agent 独立证书（推荐）

默认用法生成的 `client.pem` 是全网共用的一张（CN 固定为 `monitor-agent`），任何拿到它的
主机都能伪装成任意 Agent。更安全的做法是用 `-agent-id` 为每台被监控机签发独立证书，
让中心按证书身份绑定主机：

1. 在 client 目录下为每台机器分别签发，`-agent-id` 传该机稳定的 agent_id（生成的
   client 证书 CN 即为该值）：

   ```bash
   cd /path/to/monitor/client

   # 推荐：复用中心已部署的 CA 签发（-ca / -ca-key 指向中心现用的 ca.pem / ca-key.pem，
   # 只产出 client.pem / client-key.pem，不新建 CA；服务端无需任何变更即可信任）
   ./certgen.exe -out certs/web-01 -agent-id "web-01" \
     -ca certs/ca.pem -ca-key certs/ca-key.pem

   # 或者从零生成一套全新 CA（注意：新 CA 与中心已部署的不同链，必须连同 ca.pem
   # 一起替换中心侧，一般只用于全新环境初始化）
   go run ./cmd/certgen -out certs/web-01 -agent-id "web-01" -ip "127.0.0.1,192.168.1.100"
   ```

2. 把该输出目录下的 `ca.pem`、`client.pem`、`client-key.pem` 分发到对应主机（`ca-key.pem`
   仍然留在签发机上），并在该机的 agent.yaml 中确认 `agent_id` 与证书 CN 一致。

3. 中心侧在 `server.local.yaml` 中开启 `tls.enforce_agent_identity: true`。开启后
   Collector 会校验客户端证书的 CN 必须等于该连接上报的 agent_id，不一致（或仍使用
   共用的 `monitor-agent` 证书）则拒绝注册。

注意：**共用单张 `client.pem` 的部署模式必须保持 `tls.enforce_agent_identity` 关闭**，
否则所有 Agent 都会因 CN 不匹配被拒绝注册（表现为 Agent 反复重连、握手失败）。

---

## 关键注意事项

1. **Server 证书的 SAN 必须包含 Collector 的监听地址**。如果 Agent 通过 `192.168.1.100:9500` 连接，那 Server 证书必须有 `192.168.1.100` 这个 IP SAN。

2. **`-ip` 参数只影响 server 证书**。client 证书没有 SAN 限制，所有 Agent 可以共用同一张 `client.pem`；但更推荐每台机器独立签发（`-agent-id`，见上文「每台 Agent 独立证书」）。

3. **`ca-key.pem` 是 CA 根私钥**，只能在生成证书的环境中保留，不要复制到任何服务器或提交到 git。

4. 如果有多台中心机需要各自的服务端证书，可以运行多次（但通常只需要一套 CA，然后分别签发 server 证书）。

5. Windows 上同样用法，路径换一下即可：

```powershell
cd C:\Users\Administrator\Desktop\monitor\client
go run .\cmd\certgen -out ..\scripts\cert -ip "127.0.0.1,192.168.1.100" -dns "localhost,monitor.company.example"
```