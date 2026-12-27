# Kubernetes 状态与节点运维

## 部署模型

平台新增「监控中心 → Kubernetes」。一个登记记录对应一个实际集群，绑定一台已经部署 `monitor-agent` 的 Linux 或 Windows 接入机。接入机可以是控制面、Windows 开发机，也可以是能访问 API Server 的运维机；接入机系统不等于集群 Node 系统。

中心不直连 API Server，不接收 kubeconfig 内容，不新增端口或 protobuf 消息。`kubectl` 使用接入机上的 kubeconfig/context。状态与日志属于实时运维事实，不写 InfluxDB。节点的 CPU/内存/磁盘/网络就是该主机既有的系统指标；Pod/容器的 CPU 与内存来自节点 Telegraf 的官方 `inputs.kubernetes` 插件，按需启用后经 Agent → Collector 写入 InfluxDB（见「Pod 资源使用」）。

控制路径为 webserver → Collector 管理 API → mTLS hostctl → 接入机。读取优先 Agent；Linux 仅在传输不可用且存在启用的 SSH 配置时降级 SSH，Windows 通过既有 Agent exec 执行。命令退出失败、RBAC 禁止、证书错误不能通过换通道规避。写命令结果未知时不自动换通道重放。

本版节点/工作负载变更和目标机 join/reset 只走 Agent；SSH 和备用接入机只承担读取。
这是写通道的明确边界，不代表已实现 SSH 运维降级。

## 前置条件

- 中心的 Collector 管理地址与 token 已配置；Agent 的 hostctl 在线。
- 接入机有兼容集群版本的 `kubectl`，Agent 服务账户能读取所选 kubeconfig。建议填写绝对路径，例如 Linux 的 `/etc/meerkat/kubeconfig` 或 Windows 的 `C:\Users\用户名\.kube\config`，不要依赖交互终端用户的默认配置。
- 通过 SSH 降级时，SSH 用户也须能访问同一 kubeconfig 和 context。
- 可选备用接入机使用相同操作系统类型、相同显式 kubeconfig 路径和 context，实际指向同一集群。当前登记只有一个共用路径，不支持 Windows/Linux 混合主备。平台用 `kube-system` namespace UID 固定集群身份，拒绝误接另一个集群。
- 平台不自动安装或升级 Kubernetes、容器运行时、CNI、kubeadm/kubelet，不自动创建控制面节点。

已有集群不必使用 Docker 运行时；页面不通过 Docker 状态推断 K8s 状态。

### Windows 本机 Docker/K8s

Docker Desktop、kind/k3d 或 minikube 的集群，只要 Windows 上的 `kubectl` 和对应 kubeconfig
可以访问，就可选 Windows Agent 登记并使用状态、日志及 kubectl 运维操作。

- 接入 Agent 选择这台 Windows 开发机，不要把 Docker Desktop 内部的 Linux VM 当成 Windows Node。
- kubeconfig 填实际用户文件的绝对路径，例如 `C:\Users\Administrator\.kube\config`；
  也支持盘符 `/` 写法和 UNC 文件路径，不展开 `%USERPROFILE%` 等变量。
- Context 填该 kubeconfig 中的真实名称；Docker Desktop 常见为 `docker-desktop`，kind/minikube 使用各自实际 context。
- Windows 需要 PowerShell 5.1+；`kubectl.exe` 必须能由 **Agent 运行账户的 PATH** 找到。
  Windows 服务如果以 LocalSystem 运行，其默认用户目录/PATH 与开发者终端不同；填绝对 kubeconfig
  并确认该账户的文件读取权限，不能以“我在终端能执行”替代服务账户检查。
  如果刚修改了服务账户的 PATH，需由部署人员自行重启 Agent，让进程继承新环境。
- 命令通过编码 PowerShell 和原生 argv 执行，保留中文、空格、`%` 等路径字符，输出使用 UTF-8；
  不把 Linux 的单引号 shell 命令交给 cmd 执行。现有 cmd 通道有命令长度限制，超长输入会明确拒绝。
- Windows 主机不是 Docker Desktop 内部 Linux Node：本机节点页签可能没有物理主机匹配，
  仍可在独立集群详情查看全部 Node/Pod，不能据此认定集群为空。
- Windows 接入支持 cordon/uncordon/drain、工作负载重启/扩缩容和删除 Pod，仍受平台权限与 K8s RBAC 限制。
  本版 `kubeadm join/reset` 剧本要求 Linux 接入机和 Linux 目标机；不用于增减 Docker Desktop 内部 VM。

## Pod 资源使用

Pod 列表的 CPU/内存列展示各 Pod 近 3 分钟的最新值（各容器 `cpu_usage_nanocores` 与 `memory_working_set_bytes` 之和）。数据只来自 Telegraf 官方 `inputs.kubernetes` 插件（R11：不自研指标采集、不写两套口径），平台不安装或配置 Kubernetes 组件，启用与否由部署人员决定。

启用步骤（在每个集群节点上执行，Linux）：

1. 准备一个只读 ServiceAccount，授予读取 kubelet 统计的权限，并把 token 放到节点文件。示例：

   ```yaml
   apiVersion: v1
   kind: ServiceAccount
   metadata:
     name: meerkat-telegraf
     namespace: kube-system
   ---
   apiVersion: rbac.authorization.k8s.io/v1
   kind: ClusterRole
   metadata:
     name: meerkat-telegraf-kubelet-stats
   rules:
     - apiGroups: [""]
       resources: ["nodes/stats"]
       verbs: ["create"]
   ---
   apiVersion: rbac.authorization.k8s.io/v1
   kind: ClusterRoleBinding
   metadata:
     name: meerkat-telegraf-kubelet-stats
   roleRef:
     apiGroup: rbac.authorization.k8s.io
     kind: ClusterRole
     name: meerkat-telegraf-kubelet-stats
   subjects:
     - kind: ServiceAccount
       name: meerkat-telegraf
       namespace: kube-system
   ```

   token 用 `kubectl -n kube-system create token meerkat-telegraf --duration=8760h` 签发（有有效期，到期需轮换），保存为节点上的 `/etc/meerkat/telegraf-kubelet.token`，属主 root、权限 `0640`、组 `telegraf`（发行版 Telegraf 服务以 `telegraf` 用户运行，必须可读）。不要给该账户绑定管理员证书，也不要复用 kubelet 自己的 kubeconfig。

2. 先看该节点 Telegraf 进程的实际参数（`ps` 或 `systemctl status telegraf`），把下面的片段写进**正在使用的配置**，不要写到仓库里并不存在的 `config/agent/extra-inputs.conf`。
   - 一键安装的 Linux Agent 通常是 systemd 服务，配置为 `/etc/telegraf/telegraf.conf`，并加载 `/etc/telegraf/telegraf.d/`。此时把片段保存为 `/etc/telegraf/telegraf.d/kubernetes.conf`，属主与现有 `telegraf.d` 文件一致。
   - 若进程使用仓库脚本启动，Linux 读安装目录下的 `Telegraf/telegraf-linux.conf`，Windows 读 `Telegraf/telegraf.conf`，把片段追加到该文件末尾。
   改完后由部署人员重启该节点 Telegraf（`systemctl restart telegraf` 或 `monitor.sh restart telegraf`）。平台不会自动改节点配置，也不会自动重启 Telegraf。

   ```toml
   [[inputs.kubernetes]]
     url = "https://127.0.0.1:10250"
     bearer_token = "/etc/meerkat/telegraf-kubelet.token"
     # 不把 Pod 标签变成 tag，避免时序基数膨胀
     label_exclude = ["*"]
     # kubelet 默认使用自签服务证书；若集群已启用服务证书由集群 CA 签发，改用 tls_ca = "/etc/kubernetes/pki/ca.crt"
     insecure_skip_verify = true
   ```

3. 在集群详情的 Pod 页签刷新：有数据即表示链路已通。未启用或近 3 分钟没有采集点时，页面只显示提示，CPU/内存列为「—」，不影响状态与日志。

说明：

- 只有匹配到监控主机（InternalIP 或 hostname 唯一对应一台已登记 Agent）的节点会参与汇总；其余节点的 Pod 没有资源数据。
- 指标按 `agent_id`（即节点主机）入库，measurement 为 `kubernetes_pod_container`，与主机监控共用同一条 Telegraf → Agent → Collector → InfluxDB 链路。
- Pod 详情抽屉展示该 Pod 近 1 小时的 CPU/内存曲线，口径与列表最新值相同。
- 资源告警可启用 `pod_cpu`（毫核）和 `pod_memory`（MiB），按节点主机上的 Pod 分别判定；默认关闭，需先启用 `inputs.kubernetes`。

## 集群事件与事件中心

平台每分钟经接入机只读拉取各已登记集群保留期内的 Warning 事件（`kubectl get events --field-selector type=Warning`），发布为事件中心里类型/场景均为 `k8s` 的信号，固定在该集群的接入主机下。事件属于离散事实，只进入事件中心的 PG 表，不写 InfluxDB（R11）。

- 去重按事件 UID：同一事件在保留期内只发布一次；进程重启后的首轮只发布最近 15 分钟内的事件，不回放历史。
- 个别集群不可读时跳过并按指数退避重试（2 分钟起、最长 15 分钟，成功后立即恢复每轮读取），不影响其余集群；恢复后不会把旧事件当作新信号。日志只在进入失败、恢复以及持续失败每 10 轮时各记一次，内容为单行原因（如「无法连接 API Server（集群未运行或地址已变化）」），不包含 kubectl 原始输出。
- `OOMKilling`、`SystemOOM`、`NodeNotReady`、`EvictionThresholdMet` 记为 high，其余 Warning 记为 medium。
- **该场景不可建处置策略**：信号只聚合展示与关联，不会触发 AI 或自动处置。这是有意为之——在 Kubernetes 写操作具备独立审批路径之前，不让集群事件成为让平台动手的入口。
- 事件仍以集群自身的保留时间为准，平台不做长期归档。

需要更实时或更大规模的采集时，再评估 Watch/Informer 方案；当前每轮每个集群两次只读调用（身份核对 + 事件列表）。

## 权限

- `monitor:k8s:view`：集群/节点/工作负载/Pod 状态、日志、Pod 关联事件、Pod 曲线、任务历史。
- `monitor:k8s:operate`：cordon、uncordon、重启工作负载。
- `monitor:k8s:disrupt`：drain、扩缩容、删除 Pod 和受控部署（会直接影响业务可用性）。
- `monitor:k8s:admin`：登记/修改/注销平台记录，worker 加入和移出，审批、只读核对与人工结束任务。

所有接口先校验平台登录和 view 权限，写操作按风险额外校验 operate / disrupt / admin。默认超管拥有全部，运维拥有 view+operate+disrupt，访客只读。`disrupt` 是从原 `operate` 拆出的高风险权限：为不改变拆分前的能力，启动迁移会把它默认授予运维角色，管理员可按需收回。平台权限不能代替 Kubernetes RBAC；实际可执行能力还受接入机 kubeconfig 限制。

只读 kubeconfig 至少需要读取 namespaces、nodes、pods、pods/log、deployments、statefulsets、daemonsets，以及发现服务端版本。运维 kubeconfig 额外需要：

- patch nodes（cordon/uncordon）。
- create pods/eviction（drain 遵守 PDB），以及查询相关 Pod/控制器/PDB 的权限。
- patch deployments/statefulsets/daemonsets（rollout restart）。
- update/patch deployments/scale 和 statefulsets/scale。
- create deployments（受控部署）。
- delete pods（正常终止，不使用强制零宽限删除）。

worker 加入/移出还需要控制面上的 kubeadm 能力与目标主机 root 权限；不要给普通只读接入账户复制管理员证书。平台不向前端开放任意 kubectl、exec、YAML apply 或 Secrets 读取。

## 页面使用

1. 在 Kubernetes 列表登记名称、接入 Agent、kubeconfig 路径和 context；可选备用接入 Agent。
2. 点击探测，确认实际集群身份与版本。错误会显示为不可用/未知，不会伪装成零个节点。
3. 进入集群详情查看概览、节点、工作负载、Pod 和任务记录。namespace 留空表示跨 namespace 查询。
4. Pod 日志可以选择容器、最近行数和上一次容器日志；最多 2000 行，并限制返回字节数。可打开「跟随刷新」，页面每 3 秒重拉同一 tail 窗口；这不是接入机上的 `kubectl logs -f`，也不改 Agent/Collector 协议。Pod 详情同时列出未满足的 Pod 条件（例如 `PodScheduled · Unschedulable`）、最近 100 条关联事件和近 1 小时资源曲线；事件或曲线读取失败不影响日志。
5. Pod 列表的 CPU/内存列来自节点 Telegraf 的官方 kubernetes 插件（需按「Pod 资源使用」启用），未启用时显示提示。工作负载页可用「受控部署」按 namespace、名称、镜像和副本数创建 Deployment。
6. Node 与已登记主机用 InternalIP、hostname 关联。没有匹配 Agent 的 Node 仍正常显示；主机详情的 K8s 页签只显示本机节点/Pod。

节点维护：

- 所有变更（cordon/uncordon/drain、工作负载重启/扩缩容、受控部署、删除 Pod）都是持久化任务：接口创建任务后立即返回，由 webserver 后台经接入机执行一次。关闭页面、刷新或断开连接不会中断任务，也不会触发重试；进度和结果在「任务历史」或任务抽屉查看。
- cordon 只禁止新的调度，不会自动迁移已有 Pod。
- uncordon 恢复调度。
- drain 会驱逐可驱逐的 Pod，保留 DaemonSet，遵守 PDB。默认不删除 emptyDir 数据；只有显式选择并确认才允许 `--delete-emptydir-data`。PDB 阻止或本地数据未授权时任务停止，不隐式 force。
- 工作负载重启依赖控制器逐步滚动更新。任务成功只表示 `kubectl rollout restart` 已被 API Server 接受，不代表所有副本已就绪，应刷新列表确认。
- 注销集群只删平台登记，不会销毁实际 Kubernetes 集群。任务记录保留在列表页的「已注销集群的任务记录」中，可继续查看，不会重新执行。
- 删除服务器前，若该主机仍是某已登记集群的主接入机，平台会拒绝删除；请先改绑或注销登记。备用接入机会在删除时自动解除绑定。

## 任务记录与审计

每次变更在 `k8s_ops` 留下一条任务记录；同一集群同一时刻只允许一个活动任务。

- 发起方：操作者 ID 与来源 IP。
- 目标与参数：节点名，或工作负载/Pod 的类型、namespace、名称和副本数；drain 是否允许删除 emptyDir 数据。
- 操作前后状态：cordon/uncordon/drain 记录节点可调度状态（drain 另计待驱逐 Pod 数，DaemonSet、镜像与已结束的 Pod 不计入），扩缩容记录副本数，重启记录 `restartedAt` 注解，删除 Pod 记录是否已进入终止或已不存在。操作前状态在变更前读取并持久化，读不到时不执行变更。
- 步骤输出与终态：输出有界并脱敏。

操作日志中间件仍会记录每个写请求，但任务记录不依赖它：任务表自带发起方与目标，注销集群后也保留。

## 变更审批

在集群登记里打开「变更审批」后，drain、扩缩容、删除 Pod 和受控部署创建的任务先进入**待审批**，管理员在任务面板批准后才入队执行。cordon/uncordon/重启不受影响；worker 加入/移出本就要求 admin，不走审批。

- 待审批任务不占用集群锁，等待期间其他变更照常进行；批准时若集群存在执行中或结果未知的任务会拒绝批准，稍后再试。
- 批准人记录在任务上（`approverId`），与发起人一并留痕；不强制批准人不同于发起人。
- 拒绝需填写原因，任务记为已拒绝，不执行任何命令。
- 进程重启后待审批任务保持等待，不会被自动执行或取消。
- 默认关闭，升级不改变现有行为；建议对生产集群开启。

## 当前能力边界

平台现在开放的是固定动作，页面和接口都不接受任意 kubectl 命令行。

- 查看：节点、工作负载、Pod、日志、Pod 关联事件、Pod 资源曲线；集群 Warning 事件进入事件中心（只展示）。
- 运维：cordon / uncordon / drain、工作负载重启和扩缩容、删除 Pod、按固定参数创建 Deployment。
- 管理：Linux 集群上的 worker 加入 / 移出。
- AI/MCP：只读工具 `k8s_list_clusters` / `k8s_overview` / `k8s_nodes` / `k8s_pods` / `k8s_logs`。变更仍走页面权限、审批和持久任务。

`kubectl run nginx --image nginx` 可用受控部署代替：填写 namespace、名称、镜像 `nginx` 和副本数，平台执行 `kubectl create deployment`。`kubectl apply -f`、任意 YAML、任意 kubectl 命令行仍未开放。
平台不向前端开放任意 kubectl、exec、YAML apply 或 Secrets 读取。接入机 kubeconfig 往往具备集群管理权限，把任意命令或 YAML 直接交给页面，会把这组权限整段暴露出去，也无法按动作做参数校验、审计和结果核对。

## 受控部署与 kom

仓库中的 `kom-main`（`github.com/weibaohui/kom`）是 Kubernetes 操作库，可做资源创建、YAML apply、CRUD、日志和扩缩容。它要求运行进程本机持有 kubeconfig，并用 `client-go` 直连 API Server。当前控制路径是中心 → Agent → 接入机上的 `kubectl`，kubeconfig 留在接入机，中心不直连 API Server。因此 kom 不能直接替换现有通道，也不作为当前依赖引入。

受控部署继续走现有 Agent + kubectl 通道：只接受 namespace、DNS 名称、镜像引用和副本数，创建 Deployment 持久任务。同名工作负载已存在时由 kubectl 失败并记入任务，不改为 apply。镜像只允许常见引用字符，拒绝选项、空白、`://` 和 `..`。任意 YAML、Pod exec、Secrets 读取仍不开放。

## worker 加入与移出

### 加入

选择已安装 Agent、kubeadm、kubelet、容器运行时且版本/网络满足现有集群要求的 Linux 主机。此剧本还要求使用 Linux 接入机。平台做前置检查，在接入机生成短期 worker join 参数，在目标机执行并等待 Node Ready。不支持 `--control-plane`，不接受用户上传 shell/join 命令。

节点剧本目前要求目标机可读取可靠的 `/sys/class/dmi/id/product_uuid`，并与 Node 的
`systemUUID` 唯一匹配；缺少 DMI UUID 的硬件（例如部分 ARM 主机）仍可查看状态和日志，
但不能使用加入/移出剧本。IP/hostname 匹配不作为执行 reset 的依据。

加入节点使用接入机上的 kubeadm。因为 kubeadm 不支持 kubectl 的 `--context` 选项，
加入时必须填写显式 kubeconfig 路径，且登记 context 如非空，须与该文件的 current-context 一致；
平台不会修改文件的 current-context。多集群运维机可以分别使用对应集群的专用 kubeconfig 文件。

任务持久化分步状态；join token 不落入任务输出和操作日志，不返回可重复执行的完整命令。

### 移出

显式选择要移出的 Node 和对应目标主机。IP/hostname 关联只用于展示，破坏性 reset 还需验证真实节点与目标主机身份。拒绝移出控制面或正在使用的接入机。

顺序为 drain → 停止已验证目标的 kubelet → 从集群删除 Node 对象 → 在对应主机执行 `kubeadm reset -f`。
停止 kubelet 是为了防止 Node 删除后被运行中的 kubelet 自动重新注册；本版移出剧本要求目标使用 systemd 的
`kubelet.service`。任何一步失败停止，保留成功步骤，不把部分完成伪装成成功。
如果在停止 kubelet 后失败，平台不会自动启动 kubelet 或重放 reset，应人工核对并决定恢复或完成移出。
不对 CNI 配置目录、iptables 或持久卷作额外清理。

### 重试与中断

同一集群/目标机不并发执行节点增减。任务输出有界并脱敏。服务退出或远端超时后，可能存在「命令已执行但响应未收到」的情况；此时标记 unknown，先核实远端结果，不自动重跑任何变更，也不自动切 SSH 再执行。

unknown 任务保留平台锁。管理员可以先发起只读后置核对；只有目标当前状态能证明任务已完成才转成功并解锁：
join 要求目标 Ready，remove 要求 Node 已删除且本机 kubelet 配置已清除，cordon/uncordon 要求可调度状态已翻转，
drain 要求节点已封锁且节点上只剩 DaemonSet、镜像与已结束的 Pod，扩缩容要求副本数等于期望值，
重启要求 `restartedAt` 注解相对操作前已变化，受控部署要求目标 Deployment 已存在且副本数等于期望值，删除 Pod 要求 Pod 已带删除时间戳或已不存在。
如果任务只完成了一部分，管理员先人工核实远端命令已经结束、处理所需恢复，再填写核对说明并结束任务；
该动作将任务记为失败并解除锁定，不会替用户重试或声称操作已成功完成。
只读核对完成状态或人工结束都需等待原执行租约结束；租约覆盖单次远端命令上限，
防止旧命令尚未退出就解锁并再次操作目标。普通节点/Pod 状态查询不受此限制。
升级前产生、未记录操作目标的 unknown 任务无法只读证明，只能人工核对后结束。

## API

统一前缀 `/api/v1/monitor/k8s`，使用现有 `code/msg/data` 响应壳，清单返回 `data.list/total`。

- `GET/POST /clusters`：登记列表、新增。
- `PUT/DELETE /clusters/:clusterID`：更新、注销登记。
- `POST /clusters/:clusterID/probe`：探测。
- `GET /clusters/:clusterID/overview|nodes|workloads|pods`：状态清单；后两者接受 namespace。
- `GET /clusters/:clusterID/pods/:ns/:name`：Pod 状态，含 Pod 级 conditions。
- `GET /clusters/:clusterID/pods/:ns/:name/events`：与该 Pod 相关的事件，最近 100 条。
- `GET /clusters/:clusterID/pods/:ns/:name/logs`：tail、container、previous。跟随刷新由页面重复调用该接口。
- `GET /clusters/:clusterID/pod-metrics`：Pod 资源使用快照，接受 namespace；`available=false` 表示近 3 分钟没有采集点。
- `GET /clusters/:clusterID/pods/:ns/:name/metrics`：该 Pod 近 1 小时资源曲线。
- `POST /clusters/:clusterID/workloads`：受控部署；body 为 namespace、name、image、replicas，要求 `monitor:k8s:disrupt`。
- `POST /clusters/:clusterID/nodes/:name/cordon|uncordon`：封锁/恢复调度；创建任务并立即返回，`data` 为任务对象。
- `POST /clusters/:clusterID/nodes/:name/drain`：驱逐 Pod；同上，要求 `monitor:k8s:disrupt`。
- `POST /clusters/:clusterID/workloads/:kind/:ns/:name/restart|scale`：重启、扩缩容，scale 必须提供 replicas 并要求 `monitor:k8s:disrupt`；同样返回任务对象。
- `DELETE /clusters/:clusterID/pods/:ns/:name`：删除 Pod；创建任务并返回任务对象，要求 `monitor:k8s:disrupt`。
- `POST /clusters/:clusterID/nodes/join`：body 中 targetAgentId。
- `POST /clusters/:clusterID/nodes/:name/remove`：body 中 targetAgentId，可显式选择 deleteEmptyDirData。
- `GET /ops`：已注销集群留下的任务历史。
- `GET /clusters/:clusterID/ops` 与 `/ops/:opID`：任务历史和进度；集群注销后仍可按原 clusterID 读取。
- `POST /clusters/:clusterID/ops/:opID/reconcile`：管理员只读核对 unknown 任务；目标当前状态满足后置条件才转成功并解锁。
- `POST /clusters/:clusterID/ops/:opID/approve`：管理员批准待审批任务入队执行。
- `POST /clusters/:clusterID/ops/:opID/reject`：管理员拒绝待审批任务；body 中 `note` 为非空原因。
- `POST /clusters/:clusterID/ops/:opID/acknowledge`：管理员核实后结束 unknown 任务；body 中 `confirmed: true` 和非空 `note`，不应粘贴凭据。
- `GET /api/v1/monitor/agents/:id/k8s`：服务器本机节点视图。

## 发布与验证

更新 webserver 与前端。webserver 启动时幂等迁移 `k8s_clusters`/`k8s_ops` 和菜单种子（本次为 `k8s_ops` 增加参数、来源 IP、操作前后状态与批准人列，为 `k8s_clusters` 增加审批开关列，并新增 `monitor:k8s:disrupt` 权限种子）；已有 `agents` 表及心跳写入不变。服务启停由部署人员执行，不需要因本功能重启 Collector 或 Agent。

先在测试集群验收：登记/只读 → 日志 → cordon/uncordon → PDB 保护下 drain → 工作负载操作 → 可用测试 worker 加入/移出。核对任务状态和真正 Node Ready 状态一致。断开 Agent 时，读取应显示不可用或明确 SSH 数据源，写操作应保留未知结果供核对，不能重复执行。

变更接口只创建任务并立即返回，不再要求反向代理为 drain 保留十分钟上游读取超时。
drain 在 webserver 后台执行，最长约十分钟；关闭页面不影响任务，重新打开后在「任务历史」查看结果，不要重复点击执行。

### 测试集群验收清单（部署人员执行）

- 用只读角色登录：集群/节点/工作负载/Pod/日志可读，变更按钮不可见；直接请求写接口应为 403。
- 用只有 `operate` 的角色登录：cordon/uncordon/重启可用，drain/扩缩容/删除 Pod 应为 403；授予 `disrupt` 后恢复可用。
- 在测试集群开启「变更审批」后执行一次扩缩容：任务应为待审批且集群无变化；管理员批准后执行一次；再测一次拒绝，任务应为已拒绝且不执行。
- 用 Windows Agent 登记本机 Docker/K8s 的绝对 kubeconfig 路径和实际 context，
  验证 Node/Pod/日志及工作负载操作可用；Linux kubeadm 剧本应不可用，Windows VM 不应被误匹配为物理主机。
- 登记错误 kubeconfig/context 或缺少 RBAC 的集群：应提示读取失败/未知，而不是健康的零节点。
- 使用多容器 Pod 检查容器选择、1–2000 行和 previous 日志；未曾重启的 previous 查询应显示错误。
- 在测试节点执行 cordon/uncordon：接口应立即返回任务，任务历史显示操作者、来源 IP、节点名和操作前后状态；刷新核对实际调度状态。
- 先用受 PDB 保护的工作负载测试 drain 被阻止，再在允许驱逐的条件下验证 drain 成功。
- 验证 emptyDir 默认受保护；只有确认允许删除时才尝试删除本地临时数据。
- 测试 Deployment/StatefulSet 扩缩容和重启、DaemonSet 重启及 Pod 删除；省略 replicas 的 scale 必须拒绝，任务记录应包含 namespace/名称/副本数。
- 选一台可废弃测试 worker 验证 join → Ready，随后验证 drain → 停 kubelet → 删除 Node → reset，
  最终 Node 消失且任务历史可回看；不要用生产控制面或接入机进行此项验收。
- 接入 Agent 离线但 SSH 可用时，读取可降级且概览标明来源；变更不通过 SSH 重放。
- 将备用接入配置故意指向另一测试集群：UID 不匹配必须拒绝。
- 在 drain 执行期间刷新或关闭页面再重新打开：任务应继续执行到终态，不出现重复 drain。
- 在一台测试节点启用 Telegraf `inputs.kubernetes`：Pod 列表出现该节点上 Pod 的 CPU/内存；未启用时其他 Pod 显示「—」且有提示。
- 制造一个无法调度的 Pod（如超出节点资源的 requests）：Pod 列表原因应显示 `Unschedulable`，详情里能看到未满足条件与 `FailedScheduling` 事件。
- 在测试集群制造一条 Warning 事件：约一分钟内事件中心出现 `k8s` 信号；重启 webserver 后不应重复出现更早的事件。
- 中断一个测试任务的响应或 webserver：任务最终为 unknown，不能重复执行；
  只读核对可证实成功，或等待租约结束后填写说明人工结束未完成任务。

本次开发仅执行单元测试与静态检查，未执行以上真实集群验收，不应把该清单视为验收通过记录。
