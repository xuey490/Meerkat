# Kubernetes 状态与节点运维

## 部署模型

平台新增「监控中心 → Kubernetes」。一个登记记录对应一个实际集群，绑定一台已经部署 `monitor-agent` 的 Linux 或 Windows 接入机。接入机可以是控制面、Windows 开发机，也可以是能访问 API Server 的运维机；接入机系统不等于集群 Node 系统。

中心不直连 API Server，不接收 kubeconfig 内容，不新增端口或 protobuf 消息。`kubectl` 使用接入机上的 kubeconfig/context。状态与日志属于实时运维事实，不写 InfluxDB。Node/Pod 资源趋势仍由后续 Telegraf 官方插件负责。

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

## 权限

- `monitor:k8s:view`：集群/节点/工作负载/Pod 状态、日志、任务历史。
- `monitor:k8s:operate`：cordon、uncordon、drain、重启工作负载、扩缩容和删除 Pod。
- `monitor:k8s:admin`：登记/修改/注销平台记录，以及 worker 加入和移出。

所有接口先校验平台登录和 view 权限，写操作额外校验对应动作权限。默认超管拥有全部，运维拥有 view+operate，访客只读。平台权限不能代替 Kubernetes RBAC；实际可执行能力还受接入机 kubeconfig 限制。

只读 kubeconfig 至少需要读取 namespaces、nodes、pods、pods/log、deployments、statefulsets、daemonsets，以及发现服务端版本。运维 kubeconfig 额外需要：

- patch nodes（cordon/uncordon）。
- create pods/eviction（drain 遵守 PDB），以及查询相关 Pod/控制器/PDB 的权限。
- patch deployments/statefulsets/daemonsets（rollout restart）。
- update/patch deployments/scale 和 statefulsets/scale。
- delete pods（正常终止，不使用强制零宽限删除）。

worker 加入/移出还需要控制面上的 kubeadm 能力与目标主机 root 权限；不要给普通只读接入账户复制管理员证书。平台不向前端开放任意 kubectl、exec、YAML apply 或 Secrets 读取。

## 页面使用

1. 在 Kubernetes 列表登记名称、接入 Agent、kubeconfig 路径和 context；可选备用接入 Agent。
2. 点击探测，确认实际集群身份与版本。错误会显示为不可用/未知，不会伪装成零个节点。
3. 进入集群详情查看概览、节点、工作负载、Pod 和任务记录。namespace 留空表示跨 namespace 查询。
4. Pod 日志可以选择容器、最近行数和上一次容器日志；最多 2000 行，并限制返回字节数。采用手动刷新，不是日志存储或无限 follow。
5. Node 与已登记主机用 InternalIP、hostname 关联。没有匹配 Agent 的 Node 仍正常显示；主机详情的 K8s 页签只显示本机节点/Pod。

节点维护：

- cordon 只禁止新的调度，不会自动迁移已有 Pod。
- uncordon 恢复调度。
- drain 会驱逐可驱逐的 Pod，保留 DaemonSet，遵守 PDB。默认不删除 emptyDir 数据；只有显式选择并确认才允许 `--delete-emptydir-data`。PDB 阻止或本地数据未授权时任务停止，不隐式 force。
- 工作负载重启依赖控制器逐步滚动更新。请求受理不代表所有副本已就绪，应刷新列表确认。
- 注销集群只删平台登记，不会销毁实际 Kubernetes 集群。

## 当前能力边界

平台现在开放的是固定动作，页面和接口都不接受任意 kubectl 命令行。

- 查看：节点、工作负载、Pod、日志。
- 运维：cordon / uncordon / drain、工作负载重启和扩缩容、删除 Pod。
- 管理：Linux 集群上的 worker 加入 / 移出。

`kubectl run nginx --image nginx`、`kubectl apply -f`、任意 YAML 部署，当前都未开放。
平台不向前端开放任意 kubectl、exec、YAML apply 或 Secrets 读取。接入机 kubeconfig 往往具备集群管理权限，把任意命令或 YAML 直接交给页面，会把这组权限整段暴露出去，也无法按动作做参数校验、审计和结果核对。

## 后期计划：受控部署与 kom

本节属于后期计划，当前版本不实现。

仓库中的 `kom-main`（`github.com/weibaohui/kom`）是 Kubernetes 操作库，可做资源创建、YAML apply、CRUD、日志和扩缩容。它要求运行进程本机持有 kubeconfig，并用 `client-go` 直连 API Server。当前控制路径是中心 → Agent → 接入机上的 `kubectl`，kubeconfig 留在接入机，中心不直连 API Server。因此 kom 不能直接替换现有通道，也不作为当前依赖引入。

后期若支持部署，继续走现有 Agent + kubectl 通道，在接入机执行受控命令，并沿用现有权限、审计和写操作不重放规则。建议形态是固定参数创建或更新工作负载，例如指定 namespace、镜像、副本数创建 Deployment；需要提交清单时，再评估受控的 `kubectl apply`。页面继续使用固定动作，不开放任意 kubectl 命令行，也不把 kom 或 `client-go` 部署到中心直连集群。

后期部署仍须单独评估：目标 namespace 白名单、镜像与清单大小限制、RBAC 最小权限、任务持久化和失败后的只读核对。任意 YAML、Pod exec、Secrets 读取不在该计划默认范围内。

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

同一集群/目标机不并发执行节点增减。任务输出有界并脱敏。服务退出或远端超时后，可能存在「命令已执行但响应未收到」的情况；此时标记 unknown，先核实远端结果，不自动重跑 join/reset，也不自动切 SSH 再执行。

unknown 任务保留平台锁。管理员可以先发起只读后置核对；确实已加入且 Ready，或已移出且 reset 完成，才会转成功。
如果任务只完成了一部分，管理员先人工核实远端命令已经结束、处理所需恢复，再填写核对说明并结束任务；
该动作将任务记为失败并解除锁定，不会替用户重试或声称节点已成功完成。
只读核对完成状态或人工结束都需等待原执行租约结束；租约覆盖单次远端命令上限，
防止旧命令尚未退出就解锁并再次操作目标。普通节点/Pod 状态查询不受此限制。

## API

统一前缀 `/api/v1/monitor/k8s`，使用现有 `code/msg/data` 响应壳，清单返回 `data.list/total`。

- `GET/POST /clusters`：登记列表、新增。
- `PUT/DELETE /clusters/:clusterID`：更新、注销登记。
- `POST /clusters/:clusterID/probe`：探测。
- `GET /clusters/:clusterID/overview|nodes|workloads|pods`：状态清单；后两者接受 namespace。
- `GET /clusters/:clusterID/pods/:ns/:name`：Pod 状态。
- `GET /clusters/:clusterID/pods/:ns/:name/logs`：tail、container、previous。
- `POST /clusters/:clusterID/nodes/:name/cordon|uncordon|drain`：节点维护。
- `POST /clusters/:clusterID/workloads/:kind/:ns/:name/restart|scale`：重启、扩缩容，scale 必须提供 replicas。
- `DELETE /clusters/:clusterID/pods/:ns/:name`：删除 Pod。
- `POST /clusters/:clusterID/nodes/join`：body 中 targetAgentId。
- `POST /clusters/:clusterID/nodes/:name/remove`：body 中 targetAgentId，可显式选择 deleteEmptyDirData。
- `GET /clusters/:clusterID/ops` 与 `/ops/:opID`：任务历史和进度。
- `POST /clusters/:clusterID/ops/:opID/reconcile`：管理员只读核对 unknown 节点任务。
- `POST /clusters/:clusterID/ops/:opID/acknowledge`：管理员核实后结束 unknown 任务；body 中 `confirmed: true` 和非空 `note`，不应粘贴凭据。
- `GET /api/v1/monitor/agents/:id/k8s`：服务器本机节点视图。

## 发布与验证

更新 webserver 与前端。webserver 启动时幂等迁移 `k8s_clusters`/`k8s_ops` 和菜单种子；已有 `agents` 表及心跳写入不变。服务启停由部署人员执行，不需要因本功能重启 Collector 或 Agent。

先在测试集群验收：登记/只读 → 日志 → cordon/uncordon → PDB 保护下 drain → 工作负载操作 → 可用测试 worker 加入/移出。核对任务状态和真正 Node Ready 状态一致。断开 Agent 时，读取应显示不可用或明确 SSH 数据源，写操作应保留未知结果供核对，不能重复执行。

drain 最长等待十分钟。使用 Nginx 等反向代理时，该路径的上游读取超时也需覆盖此时长；
请求在浏览器或代理层中断后，先查看持久化任务及节点状态，不重复点击执行。

### 测试集群验收清单（部署人员执行）

- 用只读角色登录：集群/节点/工作负载/Pod/日志可读，变更按钮不可见；直接请求写接口应为 403。
- 用 Windows Agent 登记本机 Docker/K8s 的绝对 kubeconfig 路径和实际 context，
  验证 Node/Pod/日志及工作负载操作可用；Linux kubeadm 剧本应不可用，Windows VM 不应被误匹配为物理主机。
- 登记错误 kubeconfig/context 或缺少 RBAC 的集群：应提示读取失败/未知，而不是健康的零节点。
- 使用多容器 Pod 检查容器选择、1–2000 行和 previous 日志；未曾重启的 previous 查询应显示错误。
- 在测试节点执行 cordon/uncordon，刷新核对实际调度状态；检查操作日志中的操作者。
- 先用受 PDB 保护的工作负载测试 drain 被阻止，再在允许驱逐的条件下验证 drain 成功。
- 验证 emptyDir 默认受保护；只有确认允许删除时才尝试删除本地临时数据。
- 测试 Deployment/StatefulSet 扩缩容和重启、DaemonSet 重启及 Pod 删除；省略 replicas 的 scale 必须拒绝。
- 选一台可废弃测试 worker 验证 join → Ready，随后验证 drain → 停 kubelet → 删除 Node → reset，
  最终 Node 消失且任务历史可回看；不要用生产控制面或接入机进行此项验收。
- 接入 Agent 离线但 SSH 可用时，读取可降级且概览标明来源；变更不通过 SSH 重放。
- 将备用接入配置故意指向另一测试集群：UID 不匹配必须拒绝。
- 中断一个测试任务的响应或 webserver：任务最终为 unknown，不能重复执行；
  只读核对可证实成功，或等待租约结束后填写说明人工结束未完成任务。

本次开发仅执行单元测试与静态检查，未执行以上真实集群验收，不应把该清单视为验收通过记录。
