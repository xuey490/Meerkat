package v1

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/eventhub"
	"github.com/company/monitor-webserver/internal/monitor"
	"github.com/company/monitor-webserver/internal/remote"
	"github.com/company/monitor-webserver/internal/util"
)

// monitorUnavailableCode 是监控库不可用时的业务码（保持与迁移前一致）。
const monitorUnavailableCode = "B0200"

// Swagger 骨架说明（评审 P2-6）：本轮先为认证模块与监控模块的核心查询端点补齐
// 注解（全局信息见 cmd/webserver/main.go），其余路由按需增量补充。

// MonitorAPI 是监控模块的 HTTP 控制器。
//
// 监控模块是平台核心能力，本控制器的响应码、提示语与查询语义与迁移前逐字保持一致。
type MonitorAPI struct {
	// monitor 监控查询服务。
	monitor *monitor.Service
	// events SSE 广播中心。
	events *eventhub.Hub
	// purgeAgent 删除服务器及其全部关联数据（由 app 层装配，跨模块清理在 app 层完成）。
	purgeAgent func(ctx context.Context, agentID string) (*monitor.PurgeAgentDataResult, error)
	// docker 目标机 Docker 实时采集（Agent 控制通道优先，SSH 降级）。
	docker *remote.Service
}

// WithAgentPurger 挂载删除服务器能力（返回自身，便于链式装配）。
//
// 参数 Parameters:
//   - fn (func): 删除服务器及其全部关联数据的实现。
//
// 返回 Returns:
//   - api (*MonitorAPI): 监控控制器。
func (h *MonitorAPI) WithAgentPurger(
	fn func(ctx context.Context, agentID string) (*monitor.PurgeAgentDataResult, error),
) *MonitorAPI {
	h.purgeAgent = fn
	return h
}

// WithDocker 挂载目标机 Docker 实时采集（返回自身，便于链式装配）。
func (h *MonitorAPI) WithDocker(svc *remote.Service) *MonitorAPI {
	h.docker = svc
	return h
}

// NewMonitorAPI 创建监控控制器。
//
// 参数 Parameters:
//   - monitorService (*monitor.Service): 监控查询服务。
//   - events (*eventhub.Hub): SSE 广播中心。
//
// 返回 Returns:
//   - api (*MonitorAPI): 监控控制器。
func NewMonitorAPI(monitorService *monitor.Service, events *eventhub.Hub) *MonitorAPI {
	return &MonitorAPI{monitor: monitorService, events: events}
}

// Register 注册监控相关路由。
//
// 查询类接口只要求登录、不做权限标识限制（保持原行为）；破坏性接口（清理采集数据）
// 单独挂权限标识——能看监控曲线不等于可以删掉历史数据。
//
// 参数 Parameters:
//   - group (*gin.RouterGroup): 已挂载登录鉴权中间件的路由组。
//   - guard (Guard): 按权限标识生成中间件。
func (h *MonitorAPI) Register(group *gin.RouterGroup, guard Guard) {
	group.GET("/monitor/overview", h.Overview)
	group.GET("/monitor/agents", h.Agents)
	group.GET("/monitor/agents/:id", h.AgentDetail)
	group.GET("/monitor/agents/:id/snapshot", h.Snapshot)
	group.GET("/monitor/agents/:id/metrics", h.Metrics)
	group.GET("/monitor/agents/:id/docker", guard("monitor:docker:view"), h.DockerStatus)
	group.GET("/monitor/services/:id", h.Services)
	group.GET("/monitor/containers/:id", h.Containers)
	group.GET("/monitor/alerts", h.Alerts)
	group.GET("/monitor/maintenance", h.Maintenance)
	group.GET("/sse/connect", h.SSE)
	// 清理某台主机的采集数据（时序库指标 + 采集回执）：不可逆，需要独立权限标识。
	group.DELETE("/monitor/agents/:id/metrics", guard("monitor:metrics:clean"), h.CleanAgentMetrics)
	// 删除服务器及其全部关联数据（告警/事件中心/变更/安全/AI/远程运维/指标）：不可逆，独立权限标识。
	group.DELETE("/monitor/agents/:id", guard("monitor:agent:delete"), h.PurgeAgent)
}

// PurgeAgent 处理 DELETE /api/v1/monitor/agents/:id：删除服务器及其全部关联数据。
//
// 清理范围见 monitor.Service.PurgeAgentData 与 app.PurgeAgent：时序库指标、告警与单机规则、
// 事件中心、变更记录、主机安全、AI 助手会话、远程运维记录、采集回执与服务器记录本身。
// 若该主机仍是已登记 Kubernetes 集群的主接入机，删除会被拒绝。
// 非 GET 请求由操作日志中间件自动审计，另记一条结构化日志便于与采集链路日志对照。
func (h *MonitorAPI) PurgeAgent(c *gin.Context) {
	agentID := strings.TrimSpace(c.Param("id"))
	if agentID == "" {
		BadRequest(c, "主机标识不能为空")
		return
	}
	if h.purgeAgent == nil {
		Fail(c, errors.New("未配置服务器删除能力"), "删除服务器失败")
		return
	}
	result, err := h.purgeAgent(c.Request.Context(), agentID)
	if err != nil {
		switch {
		case errors.Is(err, monitor.ErrInfluxDeleteFailed):
			write(c, http.StatusBadGateway, "B0201", monitor.ErrInfluxDeleteFailed.Error(), nil)
		case errors.Is(err, monitor.ErrMonitorDBDeleteFailed):
			write(c, http.StatusBadGateway, monitorUnavailableCode, monitor.ErrMonitorDBDeleteFailed.Error(), nil)
		default:
			Fail(c, err, "删除服务器失败")
		}
		return
	}
	slog.Info("已删除主机及其关联数据",
		"agent_id", agentID, "operator", operatorName(c), "client_ip", ClientIP(c),
		"total", result.Total, "influx_cleared", result.InfluxCleared, "deleted", result.Deleted)
	OK(c, result)
}

// CleanAgentMetrics 处理 DELETE /api/v1/monitor/agents/:id/metrics：清理该主机的采集数据。
//
// 会删除两处：时序库中该 agent_id 的全部指标，以及 PostgreSQL 里该主机的采集回执
// （Collector 的 (agent_id, sequence) 幂等表）。服务器记录（agents）与告警记录不受影响。
// 非 GET 请求由操作日志中间件自动审计，另记一条结构化日志便于与采集链路日志对照。
func (h *MonitorAPI) CleanAgentMetrics(c *gin.Context) {
	agentID := strings.TrimSpace(c.Param("id"))
	if agentID == "" {
		BadRequest(c, "主机标识不能为空")
		return
	}
	result, err := h.monitor.CleanAgentMetrics(c.Request.Context(), agentID)
	if err != nil {
		switch {
		case errors.Is(err, monitor.ErrInfluxDeleteFailed):
			write(c, http.StatusBadGateway, "B0201", monitor.ErrInfluxDeleteFailed.Error(), nil)
		case errors.Is(err, monitor.ErrMonitorDBDeleteFailed):
			write(c, http.StatusBadGateway, monitorUnavailableCode, monitor.ErrMonitorDBDeleteFailed.Error(), nil)
		default:
			Fail(c, err, "清理采集数据失败")
		}
		return
	}
	slog.Info("已清理主机采集数据",
		"agent_id", agentID, "operator", operatorName(c), "client_ip", ClientIP(c),
		"receipts_deleted", result.ReceiptsDeleted, "influx_cleared", result.InfluxCleared)
	OK(c, result)
}

// Overview 处理 GET /api/v1/monitor/overview：监控总览。
//
//	@Summary	监控总览
//	@Description	返回在线率、服务器数量分布与资源占用 TOP 等总览数据（面板首屏）。
//	@Tags	监控
//	@Produce	json
//	@Security	BearerAuth
//	@Success	200	{object}	monitor.OverviewResult	"监控总览（统一响应壳 {code,msg,data}）"
//	@Failure	502	{object}	nil	"查询监控状态失败（B0200）"
//	@Router	/monitor/overview [get]
func (h *MonitorAPI) Overview(c *gin.Context) {
	result, err := h.monitor.Overview()
	if err != nil {
		write(c, http.StatusBadGateway, monitorUnavailableCode, "查询监控状态失败", nil)
		return
	}
	OK(c, result)
}

// Agents 处理 GET /api/v1/monitor/agents：服务器列表。
//
//	@Summary	服务器列表
//	@Description	分页返回纳管服务器，支持按关键字（主机名/IP）与在线状态过滤。
//	@Tags	监控
//	@Produce	json
//	@Security	BearerAuth
//	@Param	pageNum	query	int	false	"页码，从 1 开始（默认 1）"
//	@Param	pageSize	query	int	false	"每页条数，上限 100（默认 10）"
//	@Param	keywords	query	string	false	"关键字（主机名 / IP 模糊匹配）"
//	@Param	state	query	string	false	"在线状态过滤（online / offline）"
//	@Success	200	{object}	monitor.Page[monitor.Agent]	"分页服务器列表（统一响应壳 {code,msg,data}）"
//	@Failure	502	{object}	nil	"查询服务器失败（B0200）"
//	@Router	/monitor/agents [get]
func (h *MonitorAPI) Agents(c *gin.Context) {
	page, size := PageParams(c)
	result, err := h.monitor.Agents(page, size, c.Query("keywords"), c.Query("state"))
	if err != nil {
		write(c, http.StatusBadGateway, monitorUnavailableCode, "查询服务器失败", nil)
		return
	}
	OK(c, result)
}

// AgentDetail 处理 GET /api/v1/monitor/agents/:id：服务器详情。
//
//	@Summary	服务器详情
//	@Description	返回服务器实体与其服务探测、容器、进程、温度明细。
//	@Tags	监控
//	@Produce	json
//	@Security	BearerAuth
//	@Param	id	path	string	true	"服务器 ID（agents.id）"
//	@Success	200	{object}	object{agent=monitor.Agent,services=[]monitor.ServiceProbe,containers=[]monitor.Container,processes=[]monitor.Process,temperatures=[]monitor.Temperature}	"服务器详情（统一响应壳 {code,msg,data}）"
//	@Failure	400	{object}	nil	"服务器 ID 无效"
//	@Failure	404	{object}	nil	"服务器不存在"
//	@Failure	502	{object}	nil	"查询服务器失败（B0200）"
//	@Router	/monitor/agents/{id} [get]
func (h *MonitorAPI) AgentDetail(c *gin.Context) {
	agentID := strings.TrimSpace(c.Param("id"))
	if agentID == "" || agentID == "undefined" || agentID == "null" {
		BadRequest(c, "服务器 ID 无效")
		return
	}
	agent, services, containers, processes, temperatures, err := h.monitor.AgentDetail(agentID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "服务器不存在")
			return
		}
		write(c, http.StatusBadGateway, monitorUnavailableCode, "查询服务器失败", nil)
		return
	}
	OK(c, gin.H{
		"agent": agent, "services": services, "containers": containers,
		"processes": processes, "temperatures": temperatures,
	})
}

// Services 处理 GET /api/v1/monitor/services/:id：服务探测状态。
//
//	@Summary	服务探测状态
//	@Description	返回该服务器全部服务探针的最新状态（端口连通性与延迟）。
//	@Tags	监控
//	@Produce	json
//	@Security	BearerAuth
//	@Param	id	path	string	true	"服务器 ID（agents.id）"
//	@Success	200	{object}	[]monitor.ServiceProbe	"服务探测列表（统一响应壳 {code,msg,data}）"
//	@Failure	502	{object}	nil	"查询服务状态失败（B0200）"
//	@Router	/monitor/services/{id} [get]
func (h *MonitorAPI) Services(c *gin.Context) {
	rows, err := h.monitor.Services(c.Param("id"))
	if err != nil {
		write(c, http.StatusBadGateway, monitorUnavailableCode, "查询服务状态失败", nil)
		return
	}
	OK(c, rows)
}

// Containers 处理 GET /api/v1/monitor/containers/:id：容器状态。
//
//	@Summary	容器状态
//	@Description	返回该服务器全部容器的最新状态（镜像、状态、CPU / 内存占用）。
//	@Tags	监控
//	@Produce	json
//	@Security	BearerAuth
//	@Param	id	path	string	true	"服务器 ID（agents.id）"
//	@Success	200	{object}	[]monitor.Container	"容器列表（统一响应壳 {code,msg,data}）"
//	@Failure	502	{object}	nil	"查询容器状态失败（B0200）"
//	@Router	/monitor/containers/{id} [get]
func (h *MonitorAPI) Containers(c *gin.Context) {
	rows, err := h.monitor.Containers(c.Param("id"))
	if err != nil {
		write(c, http.StatusBadGateway, monitorUnavailableCode, "查询容器状态失败", nil)
		return
	}
	OK(c, rows)
}

// Alerts 处理 GET /api/v1/monitor/alerts：告警列表。
//
// 支持的查询参数：pageNum/pageSize、agentId、state、level、acknowledged、
// scope（active / history）、keyword（模糊匹配主机、指标与目标）。
//
//	@Summary	告警列表
//	@Description	分页返回告警记录，支持按主机、状态、级别、确认状态与关键字过滤（scope=active/history 切换活动与历史）。
//	@Tags	监控
//	@Produce	json
//	@Security	BearerAuth
//	@Param	pageNum	query	int	false	"页码，从 1 开始"
//	@Param	pageSize	query	int	false	"每页条数，上限 100"
//	@Param	agentId	query	string	false	"按主机过滤"
//	@Param	state	query	string	false	"按告警状态过滤（fired / resolved 等）"
//	@Param	level	query	string	false	"按级别过滤（critical / warning / info）"
//	@Param	acknowledged	query	bool	false	"按是否已确认过滤"
//	@Param	scope	query	string	false	"active（活动）/ history（历史），默认 active"
//	@Param	keyword	query	string	false	"关键字（模糊匹配主机、指标与目标）"
//	@Success	200	{object}	monitor.Page[monitor.Alert]	"分页告警列表（统一响应壳 {code,msg,data}）"
//	@Failure	400	{object}	nil	"过滤参数无效"
//	@Failure	502	{object}	nil	"查询告警失败（B0200）"
//	@Router	/monitor/alerts [get]
func (h *MonitorAPI) Alerts(c *gin.Context) {
	page, size := PageParams(c)
	acknowledged, err := parseOptionalBool(c.Query("acknowledged"))
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	result, err := h.monitor.Alerts(monitor.AlertQuery{
		Page:         page,
		Size:         size,
		AgentID:      strings.TrimSpace(c.Query("agentId")),
		State:        strings.TrimSpace(c.Query("state")),
		Level:        strings.TrimSpace(c.Query("level")),
		Acknowledged: acknowledged,
		Scope:        strings.TrimSpace(c.Query("scope")),
		Keyword:      strings.TrimSpace(c.Query("keyword")),
	})
	if err != nil {
		if isMetricQueryError(err) {
			BadRequest(c, err.Error())
			return
		}
		write(c, http.StatusBadGateway, monitorUnavailableCode, "查询告警失败", nil)
		return
	}
	OK(c, result)
}

// parseOptionalBool 解析「可空布尔」形式的查询参数。
//
// 参数 Parameters:
//   - raw (string): 原始取值；空串表示不过滤。
//
// 返回 Returns:
//   - value (*bool): 解析结果；空串时返回 nil（表示全部）。
//   - err (error): 取值不是布尔字面量时返回 monitor.ErrInvalidFilter。
func parseOptionalBool(raw string) (*bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, monitor.ErrInvalidFilter
	}
	return &parsed, nil
}

// Maintenance 处理 GET /api/v1/monitor/maintenance：维护窗口。
//
//	@Summary	维护窗口
//	@Description	返回维护窗口列表（窗口期内告警抑制与免打扰）。
//	@Tags	监控
//	@Produce	json
//	@Security	BearerAuth
//	@Success	200	{object}	[]monitor.MaintenanceWindow	"维护窗口列表（统一响应壳 {code,msg,data}）"
//	@Failure	502	{object}	nil	"查询维护窗口失败（B0200）"
//	@Router	/monitor/maintenance [get]
func (h *MonitorAPI) Maintenance(c *gin.Context) {
	rows, err := h.monitor.Maintenance()
	if err != nil {
		write(c, http.StatusBadGateway, monitorUnavailableCode, "查询维护窗口失败", nil)
		return
	}
	OK(c, rows)
}

// Metrics 处理 GET /api/v1/monitor/agents/:id/metrics：指标曲线（InfluxDB）。
//
// 支持的查询参数：
//
//   - measurement：指标类型，默认 cpu，必须在白名单内；
//
//   - start / end：查询区间，默认 start=-1h，end 缺省表示到 now()；
//
//   - field：字段白名单，逗号分隔（例如 usage_user,usage_system）；
//
//   - aggregate：聚合方式 mean/max/min/sum/last/first/count，或 rate（计数器转每秒速率）；
//
//   - window：聚合窗口（1m / 5m / 1h…），有 aggregate 时默认 1m；
//
//   - limit：单序列返回点数上限，默认 5000，最大 20000。
//
//     @Summary	指标曲线
//     @Description	按白名单 measurement 查询 InfluxDB 指标曲线，支持区间、字段、聚合方式与窗口设置。
//     @Tags	监控
//     @Produce	json
//     @Security	BearerAuth
//     @Param	id	path	string	true	"服务器 ID（agents.id）"
//     @Param	measurement	query	string	false	"指标类型，默认 cpu（须在白名单内）"
//     @Param	start	query	string	false	"查询区间起点（InfluxDB 相对时间，默认 -1h）"
//     @Param	end	query	string	false	"查询区间终点（缺省表示 now()）"
//     @Param	field	query	string	false	"字段白名单，逗号分隔（例如 usage_user,usage_system）"
//     @Param	aggregate	query	string	false	"聚合方式 mean/max/min/sum/last/first/count 或 rate"
//     @Param	window	query	string	false	"聚合窗口（1m / 5m / 1h…），有 aggregate 时默认 1m"
//     @Param	limit	query	int	false	"单序列返回点数上限，默认 5000，最大 20000"
//     @Success	200	{object}	[]monitor.MetricPoint	"指标点序列（统一响应壳 {code,msg,data}）"
//     @Failure	400	{object}	nil	"查询参数无效（measurement / field / 区间 / 聚合不在白名单）"
//     @Failure	502	{object}	nil	"查询时序数据失败（B0201）"
//     @Router	/monitor/agents/{id}/metrics [get]
func (h *MonitorAPI) Metrics(c *gin.Context) {
	query := monitor.MetricQuery{
		Measurement: c.DefaultQuery("measurement", "cpu"),
		AgentID:     c.Param("id"),
		Start:       c.DefaultQuery("start", "-1h"),
		End:         c.Query("end"),
		Fields:      monitor.SplitFields(c.Query("field")),
		Aggregate:   c.Query("aggregate"),
		Window:      c.Query("window"),
		Limit:       util.AtoiSafe(c.Query("limit"), 0),
	}
	points, err := h.monitor.Metrics(query)
	if err != nil {
		if isMetricQueryError(err) {
			BadRequest(c, err.Error())
			return
		}
		write(c, http.StatusBadGateway, "B0201", "查询时序数据失败", nil)
		return
	}
	OK(c, points)
}

// Snapshot 处理 GET /api/v1/monitor/agents/:id/snapshot：主机概况当前值。
//
// 一次性返回 CPU / 内存 / 交换分区 / 负载 / 进程 / 连接数 / 磁盘 / 磁盘 IO / 网卡速率，
// 供详情页「主机概况」页签渲染，避免前端为十几张卡片轮流发起 InfluxDB 查询。
//
//	@Summary	主机概况当前值
//	@Description	一次性返回 CPU / 内存 / 交换分区 / 负载 / 进程 / 连接数 / 磁盘 / 磁盘 IO / 网卡速率当前值。
//	@Tags	监控
//	@Produce	json
//	@Security	BearerAuth
//	@Param	id	path	string	true	"服务器 ID（agents.id）"
//	@Success	200	{object}	monitor.MetricSnapshot	"主机概况快照（统一响应壳 {code,msg,data}）"
//	@Failure	400	{object}	nil	"服务器 ID 无效 / 查询参数无效"
//	@Failure	404	{object}	nil	"服务器不存在"
//	@Failure	502	{object}	nil	"查询时序数据失败（B0201）"
//	@Router	/monitor/agents/{id}/snapshot [get]
func (h *MonitorAPI) Snapshot(c *gin.Context) {
	agentID := strings.TrimSpace(c.Param("id"))
	if agentID == "" || agentID == "undefined" || agentID == "null" {
		BadRequest(c, monitor.ErrInvalidAgent.Error())
		return
	}
	snapshot, err := h.monitor.Snapshot(agentID)
	if err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			NotFound(c, "服务器不存在")
		case isMetricQueryError(err):
			BadRequest(c, err.Error())
		default:
			write(c, http.StatusBadGateway, "B0201", "查询时序数据失败", nil)
		}
		return
	}
	OK(c, snapshot)
}

// DockerStatus 处理 GET /api/v1/monitor/agents/:id/docker：Docker 状态快照。
//
// 优先读取 Telegraf 写入 InfluxDB 的 docker* 指标；窗口内没有数据时再降级到
// Agent 控制通道，Linux 通道失败或 Windows 主机再降级到 SSH。
func (h *MonitorAPI) DockerStatus(c *gin.Context) {
	agentID := strings.TrimSpace(c.Param("id"))
	if agentID == "" || agentID == "undefined" || agentID == "null" {
		BadRequest(c, monitor.ErrInvalidAgent.Error())
		return
	}
	if _, _, _, _, _, err := h.monitor.AgentDetail(agentID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			NotFound(c, "服务器不存在")
			return
		}
		write(c, http.StatusBadGateway, "B0201", "查询 Docker 状态失败", nil)
		return
	}
	if metrics, usable, err := h.monitor.DockerMetricsSnapshot(agentID); err == nil && usable {
		OK(c, dockerSnapshotFromMetrics(metrics))
		return
	}
	if h.docker == nil {
		write(c, http.StatusBadGateway, "B0201", "Docker 采集通道未装配", nil)
		return
	}
	snapshot, err := h.docker.DockerSnapshot(agentID)
	if err != nil {
		write(c, http.StatusBadGateway, "B0201", "查询 Docker 状态失败: "+err.Error(), nil)
		return
	}
	OK(c, snapshot)
}

// dockerSnapshotFromMetrics 把 Influx 快照转成状态页使用的实时快照结构。
func dockerSnapshotFromMetrics(src monitor.DockerSnapshot) remote.DockerSnapshot {
	containers := make([]remote.DockerContainerStat, 0, len(src.Containers))
	for _, item := range src.Containers {
		containers = append(containers, remote.DockerContainerStat{
			ID:         item.ID,
			Name:       item.Name,
			Image:      item.Image,
			State:      item.State,
			CPUUsage:   item.CPUUsage,
			MemUsage:   item.MemUsage,
			MemLimit:   item.MemLimit,
			MemPercent: item.MemPercent,
			NetRx:      item.NetRx,
			NetTx:      item.NetTx,
			BlkioRead:  item.BlkioRead,
			BlkioWrite: item.BlkioWrite,
			Restarts:   item.Restarts,
		})
	}
	return remote.DockerSnapshot{
		Available: true,
		Source:    "influx",
		Summary: remote.DockerSummary{
			TotalContainers:   src.Summary.TotalContainers,
			RunningContainers: src.Summary.RunningContainers,
			PausedContainers:  src.Summary.PausedContainers,
			StoppedContainers: src.Summary.StoppedContainers,
			TotalImages:       src.Summary.TotalImages,
			TotalNetworks:     src.Summary.TotalNetworks,
			TotalVolumes:      src.Summary.TotalVolumes,
		},
		Containers:  containers,
		CollectedAt: src.CollectedAt,
	}
}

// isMetricQueryError 判断错误是否为可直接回 400 的参数类错误。
//
// 参数 Parameters:
//   - err (error): service 返回的错误。
//
// 返回 Returns:
//   - invalid (bool): 属于参数类哨兵错误时返回 true。
func isMetricQueryError(err error) bool {
	for _, sentinel := range []error{
		monitor.ErrInvalidMeasurement, monitor.ErrInvalidAgent, monitor.ErrInvalidRange,
		monitor.ErrInvalidField, monitor.ErrInvalidAggregate, monitor.ErrInvalidFilter,
	} {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	return false
}

// SSE 处理 GET /api/v1/sse/connect：Server-Sent Events 长连接。
func (h *MonitorAPI) SSE(c *gin.Context) {
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		write(c, http.StatusInternalServerError, "B0001", "当前服务器不支持 SSE", nil)
		return
	}
	ch := h.events.Subscribe()
	defer h.events.Unsubscribe(ch)

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case payload := <-ch:
			_, _ = c.Writer.Write(payload)
			flusher.Flush()
		case <-time.After(20 * time.Second):
			_, _ = c.Writer.Write([]byte(": ping\n\n"))
			flusher.Flush()
		}
	}
}
