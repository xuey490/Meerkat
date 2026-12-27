package v1

import (
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/company/monitor-webserver/internal/apperr"
	"github.com/company/monitor-webserver/internal/k8s"
)

// K8sAPI 提供集群登记、只读查询及受控节点运维；命令与持久化由 k8s.Service 负责。
type K8sAPI struct {
	service *k8s.Service
}

// NewK8sAPI 装配控制器；service 必须是已迁移的集群服务。
func NewK8sAPI(service *k8s.Service) *K8sAPI { return &K8sAPI{service: service} }

// Register 在登录组下注册集群接口，全部要求 view；写操作按风险分别要求 operate（cordon/uncordon/重启）、
// disrupt（drain/扩缩容/删除 Pod/受控部署）或 admin（登记、worker 加入/移出、审批与核对）。
func (h *K8sAPI) Register(group *gin.RouterGroup, guard Guard) {
	if h == nil {
		return
	}
	g := group.Group("/monitor/k8s", guard("monitor:k8s:view"))
	g.GET("/ops", h.RetainedOperations)
	g.GET("/clusters", h.List)
	g.POST("/clusters", guard("monitor:k8s:admin"), h.Save)
	g.PUT("/clusters/:clusterID", guard("monitor:k8s:admin"), h.Save)
	g.DELETE("/clusters/:clusterID", guard("monitor:k8s:admin"), h.Delete)
	g.POST("/clusters/:clusterID/probe", h.Probe)
	g.GET("/clusters/:clusterID/overview", h.Overview)
	g.GET("/clusters/:clusterID/nodes", h.Nodes)
	g.GET("/clusters/:clusterID/workloads", h.Workloads)
	g.GET("/clusters/:clusterID/pods", h.Pods)
	g.GET("/clusters/:clusterID/pods/:ns/:name", h.Pod)
	g.GET("/clusters/:clusterID/pods/:ns/:name/events", h.PodEvents)
	g.GET("/clusters/:clusterID/pods/:ns/:name/logs", h.Logs)
	g.GET("/clusters/:clusterID/pod-metrics", h.PodMetrics)
	g.GET("/clusters/:clusterID/pods/:ns/:name/metrics", h.PodMetricHistory)
	g.POST("/clusters/:clusterID/workloads", guard("monitor:k8s:disrupt"), h.Deploy)
	g.DELETE("/clusters/:clusterID/pods/:ns/:name", guard("monitor:k8s:disrupt"), h.DeletePod)
	g.POST("/clusters/:clusterID/nodes/:name/cordon", guard("monitor:k8s:operate"), h.NodeAction)
	g.POST("/clusters/:clusterID/nodes/:name/uncordon", guard("monitor:k8s:operate"), h.NodeAction)
	g.POST("/clusters/:clusterID/nodes/:name/drain", guard("monitor:k8s:disrupt"), h.NodeAction)
	g.POST("/clusters/:clusterID/workloads/:kind/:ns/:name/restart", guard("monitor:k8s:operate"), h.WorkloadAction)
	g.POST("/clusters/:clusterID/workloads/:kind/:ns/:name/scale", guard("monitor:k8s:disrupt"), h.WorkloadAction)
	g.POST("/clusters/:clusterID/nodes/join", guard("monitor:k8s:admin"), h.Join)
	g.POST("/clusters/:clusterID/nodes/:name/remove", guard("monitor:k8s:admin"), h.Remove)
	g.GET("/clusters/:clusterID/ops", h.Operations)
	g.GET("/clusters/:clusterID/ops/:opID", h.Operation)
	g.POST("/clusters/:clusterID/ops/:opID/reconcile", guard("monitor:k8s:admin"), h.Reconcile)
	g.POST("/clusters/:clusterID/ops/:opID/approve", guard("monitor:k8s:admin"), h.Approve)
	g.POST("/clusters/:clusterID/ops/:opID/reject", guard("monitor:k8s:admin"), h.Reject)
	g.POST("/clusters/:clusterID/ops/:opID/acknowledge", guard("monitor:k8s:admin"), h.Acknowledge)
	group.GET("/monitor/agents/:id/k8s", guard("monitor:k8s:view"), h.AgentView)
}

// k8sID 只接受非零无符号十进制主键；不沿用宽松的逗号列表解析，防止错误操作其他集群。
func k8sID(c *gin.Context, name string) (uint, bool) {
	value, err := strconv.ParseUint(c.Param(name), 10, 32)
	if err != nil || value == 0 {
		BadRequest(c, "集群或任务标识无效")
		return 0, false
	}
	return uint(value), true
}

// k8sReply 统一发送业务结果；失败不把原始命令或 kubeadm token 写入 HTTP 日志。
func k8sReply(c *gin.Context, data any, err error) {
	if err != nil {
		if errors.Is(err, k8s.ErrUncertain) {
			write(c, http.StatusBadGateway, "B0201", "操作结果未知，请先核对远端状态；未自动重试或切换 SSH", nil)
			return
		}
		if message := k8sFailureMessage(err); message != "" {
			write(c, http.StatusBadGateway, "B0201", message, nil)
			return
		}
		Fail(c, err, "Kubernetes 请求失败")
		return
	}
	OK(c, data)
}

// k8sFailureMessage 分类依赖错误，不向客户端/操作日志复制可能包含凭据的原始命令输出。
func k8sFailureMessage(err error) string {
	kind := apperr.KindOf(err)
	if kind != apperr.KindUnavailable && kind != apperr.KindInternal {
		return ""
	}
	text := strings.ToLower(err.Error())
	switch {
	case strings.Contains(text, "forbidden"), strings.Contains(text, "unauthorized"):
		return "Kubernetes RBAC 权限不足或登录凭据失效，请检查接入机 kubeconfig"
	case strings.Contains(text, "certificate"), strings.Contains(text, "x509"):
		return "Kubernetes 或控制通道证书验证失败，请检查证书有效期和信任配置"
	case strings.Contains(text, "kubectl") && (strings.Contains(text, "not found") || strings.Contains(text, "cannot find") || strings.Contains(text, "找不到")), strings.Contains(text, "exit 127"):
		return "接入机缺少 kubectl 或执行环境 PATH 配置不正确"
	case strings.Contains(text, "context canceled"):
		return "Kubernetes 查询已取消，状态保持未知"
	// 连接级失败先于超时判断：kubectl 的连接错误里带有 ?timeout=20s 请求参数，
	// 先匹配 timeout 会把「集群没在运行」误报成「请求超时」。
	case strings.Contains(text, "connection refused"), strings.Contains(text, "actively refused"),
		strings.Contains(text, "unable to connect"), strings.Contains(text, "no route to host"),
		strings.Contains(text, "no such host"), strings.Contains(text, "connection reset"):
		return "无法连接 Kubernetes API Server，请确认集群正在运行、服务器地址未变化，并检查接入机和控制通道网络"
	case strings.Contains(text, "deadline"), strings.Contains(text, "timeout"), strings.Contains(text, "超时"):
		return "Kubernetes 接入请求超时；状态未知，请稍后重新查询"
	case strings.Contains(text, "context"), strings.Contains(text, "kubeconfig"), strings.Contains(text, "config file"):
		return "接入机 kubeconfig/context 不可用，请检查文件路径、读取权限和 context 名称"
	case strings.Contains(text, "不在线"), strings.Contains(text, "未连接"), strings.Contains(text, "offline"):
		return "接入 Agent 控制通道离线，且没有可用的只读降级通道"
	case strings.Contains(text, "json"):
		return "Kubernetes 返回的数据不完整或不是有效 JSON，未将其计为健康空集群"
	default:
		return ""
	}
}

// List 查询已登记集群；数据库错误由统一错误映射处理。
func (h *K8sAPI) List(c *gin.Context) {
	list, err := h.service.List(c.Request.Context())
	k8sReply(c, gin.H{"list": list, "total": len(list)}, err)
}

// Save 创建或更新登记记录，不修改实际 Kubernetes 集群。
func (h *K8sAPI) Save(c *gin.Context) {
	var id uint
	if c.Request.Method == http.MethodPut {
		var ok bool
		if id, ok = k8sID(c, "clusterID"); !ok {
			return
		}
	}
	var body k8s.ClusterForm
	if !BindJSON(c, &body) {
		return
	}
	result, err := h.service.Save(c.Request.Context(), id, body)
	k8sReply(c, result, err)
}

// Delete 仅注销平台登记，存在活动任务时服务拒绝注销。
func (h *K8sAPI) Delete(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		k8sReply(c, nil, h.service.Delete(c.Request.Context(), id))
	}
}

// Probe 检查接入机、集群身份与 Kubernetes 访问权限，不执行集群写操作。
func (h *K8sAPI) Probe(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		result, err := h.service.Probe(c.Request.Context(), id)
		k8sReply(c, result, err)
	}
}

// Overview 返回集群当前快照，无法采集时保持错误而不伪造为零。
func (h *K8sAPI) Overview(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		result, err := h.service.Overview(c.Request.Context(), id)
		k8sReply(c, result, err)
	}
}

// Nodes 查询 Node 清单和主机匹配结果。
func (h *K8sAPI) Nodes(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		list, err := h.service.Nodes(c.Request.Context(), id)
		k8sReply(c, gin.H{"list": list, "total": len(list)}, err)
	}
}

// Workloads 查询指定 namespace 或全集群工作负载。
func (h *K8sAPI) Workloads(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		list, err := h.service.Workloads(c.Request.Context(), id, c.Query("namespace"))
		k8sReply(c, gin.H{"list": list, "total": len(list)}, err)
	}
}

// Pods 查询 Pod 清单，namespace 由业务层按 Kubernetes 命名规则校验。
func (h *K8sAPI) Pods(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		list, err := h.service.Pods(c.Request.Context(), id, c.Query("namespace"))
		k8sReply(c, gin.H{"list": list, "total": len(list)}, err)
	}
}

// Pod 查询单个 Pod，避免暴露含凭据的原始 Kubernetes 对象。
func (h *K8sAPI) Pod(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		result, err := h.service.PodDetail(c.Request.Context(), id, c.Param("ns"), c.Param("name"))
		k8sReply(c, result, err)
	}
}

// PodEvents 返回与单个 Pod 相关的事件（最多 100 条，最近发生在前），只读。
func (h *K8sAPI) PodEvents(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	result, err := h.service.PodEvents(c.Request.Context(), id, c.Param("ns"), c.Param("name"))
	k8sReply(c, gin.H{"list": result, "total": len(result)}, err)
}

// Logs 拉取有界容器日志；非法行数或 previous 值返回参数错误。
func (h *K8sAPI) Logs(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	tail, err := strconv.Atoi(c.DefaultQuery("tail", "200"))
	if err != nil || tail < 1 || tail > 2000 {
		BadRequest(c, "日志行数必须在 1 至 2000 之间")
		return
	}
	previous, err := strconv.ParseBool(c.DefaultQuery("previous", "false"))
	if err != nil {
		BadRequest(c, "previous 参数无效")
		return
	}
	logs, err := h.service.Logs(c.Request.Context(), id, c.Param("ns"), c.Param("name"), c.Query("container"), tail, previous)
	k8sReply(c, gin.H{"logs": logs}, err)
}

// PodMetrics 返回 Pod 资源使用快照；数据来自节点 Telegraf 的官方 kubernetes 插件，未启用时 available=false。
func (h *K8sAPI) PodMetrics(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		result, err := h.service.PodMetrics(c.Request.Context(), id, c.Query("namespace"))
		k8sReply(c, result, err)
	}
}

// PodMetricHistory 返回单个 Pod 近 1 小时的资源曲线；未启用采集时 available=false。
func (h *K8sAPI) PodMetricHistory(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		result, err := h.service.PodMetricHistory(c.Request.Context(), id, c.Param("ns"), c.Param("name"))
		k8sReply(c, result, err)
	}
}

// Deploy 创建固定参数 Deployment 的持久任务；不接受 YAML 或任意 kubectl。
func (h *K8sAPI) Deploy(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	var body struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Image     string `json:"image"`
		Replicas  *int   `json:"replicas"`
	}
	if !BindJSON(c, &body) {
		return
	}
	if body.Replicas == nil || *body.Replicas < 0 {
		BadRequest(c, "必须提供非负副本数")
		return
	}
	actor, ok := k8sActor(c)
	if !ok {
		return
	}
	result, err := h.service.Deploy(c.Request.Context(), id, body.Namespace, body.Name, body.Image, *body.Replicas, actor)
	k8sReply(c, result, err)
}

// NodeAction 创建固定节点动作的持久任务；只有显式选择才允许清理 emptyDir 数据。
// 返回已受理的任务，进度与结果通过任务接口查询；未登录时拒绝创建。
func (h *K8sAPI) NodeAction(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	// 路由模板末段由本控制器注册，不能从请求体指定任意命令。
	action := path.Base(c.FullPath())
	var body struct {
		DeleteEmptyDirData bool `json:"deleteEmptyDirData"`
	}
	if c.Request.ContentLength != 0 && !BindJSON(c, &body) {
		return
	}
	actor, ok := k8sActor(c)
	if !ok {
		return
	}
	result, err := h.service.NodeAction(c.Request.Context(), id, c.Param("name"), action, actor, body.DeleteEmptyDirData)
	k8sReply(c, result, err)
}

// WorkloadAction 创建已注册的 restart/scale 持久任务；扩缩容必须显式传入非负副本数。
// 返回已受理的任务；未登录时拒绝创建。
func (h *K8sAPI) WorkloadAction(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	action := path.Base(c.FullPath())
	var replicas int
	if action == "scale" {
		var body struct {
			Replicas *int `json:"replicas"`
		}
		if !BindJSON(c, &body) {
			return
		}
		if body.Replicas == nil || *body.Replicas < 0 {
			BadRequest(c, "必须提供非负副本数")
			return
		}
		replicas = *body.Replicas
	}
	actor, ok := k8sActor(c)
	if !ok {
		return
	}
	result, err := h.service.WorkloadAction(c.Request.Context(), id, c.Param("kind"), c.Param("ns"), c.Param("name"), action, replicas, actor)
	k8sReply(c, result, err)
}

// DeletePod 创建删除选定 Pod 的持久任务；服务会校验命名并使用正常终止宽限期。
func (h *K8sAPI) DeletePod(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	actor, ok := k8sActor(c)
	if !ok {
		return
	}
	result, err := h.service.DeletePod(c.Request.Context(), id, c.Param("ns"), c.Param("name"), actor)
	k8sReply(c, result, err)
}

// k8sActor 返回已鉴权用户及其来源地址作为任务审计归属；缺失时拒绝创建任务。
func k8sActor(c *gin.Context) (k8s.Actor, bool) {
	user := CurrentUser(c)
	if user == nil {
		write(c, http.StatusUnauthorized, CodeTokenInvalid, "请先登录", nil)
		return k8s.Actor{}, false
	}
	return k8s.Actor{ID: uint(user.ID), ClientIP: ClientIP(c)}, true
}

// Join 创建 worker 加入任务；操作输出与状态通过任务接口查询。
func (h *K8sAPI) Join(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	var body struct {
		TargetAgentID string `json:"targetAgentId"`
	}
	if !BindJSON(c, &body) {
		return
	}
	actor, ok := k8sActor(c)
	if !ok {
		return
	}
	result, err := h.service.StartJoin(c.Request.Context(), id, body.TargetAgentID, actor)
	k8sReply(c, result, err)
}

// Remove 创建 worker 移出任务；必须显式指定目标主机，不能仅凭 IP 推断后 reset。
func (h *K8sAPI) Remove(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	var body struct {
		TargetAgentID      string `json:"targetAgentId"`
		DeleteEmptyDirData bool   `json:"deleteEmptyDirData"`
	}
	if !BindJSON(c, &body) {
		return
	}
	actor, ok := k8sActor(c)
	if !ok {
		return
	}
	result, err := h.service.StartRemove(c.Request.Context(), id, c.Param("name"), body.TargetAgentID, actor, body.DeleteEmptyDirData)
	k8sReply(c, result, err)
}

// Approve 批准一条待审批任务入队执行；批准人取自登录会话，未登录时拒绝。
func (h *K8sAPI) Approve(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	opID, ok := k8sID(c, "opID")
	if !ok {
		return
	}
	actor, ok := k8sActor(c)
	if !ok {
		return
	}
	result, err := h.service.ApproveOperation(c.Request.Context(), id, opID, actor)
	k8sReply(c, result, err)
}

// Reject 拒绝一条待审批任务；body 中 note 为非空说明，不会执行任何远端命令。
func (h *K8sAPI) Reject(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	opID, ok := k8sID(c, "opID")
	if !ok {
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	if !BindJSON(c, &body) {
		return
	}
	actor, ok := k8sActor(c)
	if !ok {
		return
	}
	result, err := h.service.RejectOperation(c.Request.Context(), id, opID, actor, body.Note)
	k8sReply(c, result, err)
}

// Operation 返回单个任务的脱敏进度，clusterID 防止跨集群读取记录。
func (h *K8sAPI) Operation(c *gin.Context) {
	clusterID, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	opID, ok := k8sID(c, "opID")
	if !ok {
		return
	}
	result, err := h.service.Operation(c.Request.Context(), clusterID, opID)
	k8sReply(c, result, err)
}

// Operations 返回该集群的近期任务，便于关闭页面后重新查看分步结果。
// 集群登记已注销时仍返回保留任务，不要求集群当前存在。
func (h *K8sAPI) Operations(c *gin.Context) {
	if id, ok := k8sID(c, "clusterID"); ok {
		list, err := h.service.Operations(c.Request.Context(), id)
		k8sReply(c, gin.H{"list": list, "total": len(list)}, err)
	}
}

// RetainedOperations 返回已注销集群留下的任务，供列表页继续查看审计记录。
func (h *K8sAPI) RetainedOperations(c *gin.Context) {
	list, err := h.service.RetainedOperations(c.Request.Context())
	k8sReply(c, gin.H{"list": list, "total": len(list)}, err)
}

// Reconcile 由管理员显式发起只读后置检查，不会重试 join/reset 或任何 kubectl 变更。
func (h *K8sAPI) Reconcile(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	opID, ok := k8sID(c, "opID")
	if !ok {
		return
	}
	result, err := h.service.ReconcileOperation(c.Request.Context(), id, opID)
	k8sReply(c, result, err)
}

// Acknowledge 允许管理员在核实远端已停止后结束 unknown 任务，保留核对说明并释放平台锁。
func (h *K8sAPI) Acknowledge(c *gin.Context) {
	id, ok := k8sID(c, "clusterID")
	if !ok {
		return
	}
	opID, ok := k8sID(c, "opID")
	if !ok {
		return
	}
	actor, ok := k8sActor(c)
	if !ok {
		return
	}
	var body struct {
		Confirmed bool   `json:"confirmed"`
		Note      string `json:"note"`
	}
	if !BindJSON(c, &body) {
		return
	}
	if !body.Confirmed {
		BadRequest(c, "请先确认远端命令已经结束并核对当前节点状态")
		return
	}
	result, err := h.service.AcknowledgeOperation(c.Request.Context(), id, opID, actor.ID, body.Note)
	k8sReply(c, result, err)
}

// AgentView 返回主机对应的 Node/Pod；未匹配不等于无法连接集群。
func (h *K8sAPI) AgentView(c *gin.Context) {
	result, err := h.service.AgentView(c.Request.Context(), c.Param("id"))
	k8sReply(c, result, err)
}
