package v1

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/company/monitor-webserver/internal/remote"
)

// Docker 状态与管理接口。数据来自目标机 Agent 控制通道（Linux）或 SSH，
// 不再读取 Telegraf 写入 InfluxDB 的 docker_* measurement。

func dockerAgentID(c *gin.Context) (string, bool) {
	agentID := strings.TrimSpace(c.Param("id"))
	if agentID == "" || agentID == "undefined" || agentID == "null" {
		BadRequest(c, "主机标识无效")
		return "", false
	}
	return agentID, true
}

func failDocker(c *gin.Context, err error, fallback string) {
	if errors.Is(err, remote.ErrDockerUnavailable) {
		Fail(c, err, remote.ErrDockerUnavailable.Error())
		return
	}
	Fail(c, err, fallback+": "+err.Error())
}

// AgentDockerImages 处理 GET /monitor/agents/:id/docker/images
func (h *RemoteAPI) AgentDockerImages(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	list, err := h.remote.DockerImages(agentID)
	if err != nil {
		slog.Error("查询 Docker 镜像失败", "agent_id", agentID, "err", err)
		failDocker(c, err, "获取镜像列表失败")
		return
	}
	OK(c, gin.H{"list": list, "total": len(list)})
}

// AgentDockerVolumes 处理 GET /monitor/agents/:id/docker/volumes
func (h *RemoteAPI) AgentDockerVolumes(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	list, err := h.remote.DockerVolumes(agentID)
	if err != nil {
		slog.Error("查询 Docker 存储卷失败", "agent_id", agentID, "err", err)
		failDocker(c, err, "获取存储卷列表失败")
		return
	}
	OK(c, gin.H{"list": list, "total": len(list)})
}

// AgentDockerNetworks 处理 GET /monitor/agents/:id/docker/networks
func (h *RemoteAPI) AgentDockerNetworks(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	list, err := h.remote.DockerNetworks(agentID)
	if err != nil {
		slog.Error("查询 Docker 网络失败", "agent_id", agentID, "err", err)
		failDocker(c, err, "获取网络列表失败")
		return
	}
	OK(c, gin.H{"list": list, "total": len(list)})
}

// AgentDockerLogs 处理 GET /monitor/agents/:id/docker/containers/:cid/logs
func (h *RemoteAPI) AgentDockerLogs(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	tail, _ := strconv.Atoi(c.DefaultQuery("tail", "200"))
	logs, err := h.remote.DockerLogs(agentID, c.Param("cid"), tail)
	if err != nil {
		failDocker(c, err, "获取容器日志失败")
		return
	}
	OK(c, gin.H{"logs": logs})
}

// AgentDockerInspect 处理 GET /monitor/agents/:id/docker/containers/:cid
func (h *RemoteAPI) AgentDockerInspect(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	detail, err := h.remote.DockerInspect(agentID, c.Param("cid"))
	if err != nil {
		failDocker(c, err, "获取容器详情失败")
		return
	}
	OK(c, detail)
}

func (h *RemoteAPI) dockerContainerAction(c *gin.Context, action func(string, string) error, fallback string) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	if err := action(agentID, c.Param("cid")); err != nil {
		failDocker(c, err, fallback)
		return
	}
	OK(c, nil)
}

// AgentDockerStart 处理 POST .../containers/:cid/start
func (h *RemoteAPI) AgentDockerStart(c *gin.Context) {
	h.dockerContainerAction(c, h.remote.DockerStart, "启动容器失败")
}

// AgentDockerStop 处理 POST .../containers/:cid/stop
func (h *RemoteAPI) AgentDockerStop(c *gin.Context) {
	h.dockerContainerAction(c, h.remote.DockerStop, "停止容器失败")
}

// AgentDockerRestart 处理 POST .../containers/:cid/restart
func (h *RemoteAPI) AgentDockerRestart(c *gin.Context) {
	h.dockerContainerAction(c, h.remote.DockerRestart, "重启容器失败")
}

// AgentDockerRemoveContainer 处理 DELETE .../containers/:cid
func (h *RemoteAPI) AgentDockerRemoveContainer(c *gin.Context) {
	h.dockerContainerAction(c, h.remote.DockerRemoveContainer, "删除容器失败")
}

// AgentDockerPullImage 处理 POST .../docker/images/pull
func (h *RemoteAPI) AgentDockerPullImage(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	var req struct {
		Ref string `json:"ref"`
	}
	if !BindJSON(c, &req) {
		return
	}
	if err := h.remote.DockerPullImage(agentID, strings.TrimSpace(req.Ref)); err != nil {
		failDocker(c, err, "拉取镜像失败")
		return
	}
	OK(c, nil)
}

// AgentDockerRemoveImage 处理 DELETE .../docker/images/:iid
func (h *RemoteAPI) AgentDockerRemoveImage(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	if err := h.remote.DockerRemoveImage(agentID, c.Param("iid")); err != nil {
		failDocker(c, err, "删除镜像失败")
		return
	}
	OK(c, nil)
}

// AgentDockerCreateVolume 处理 POST .../docker/volumes
func (h *RemoteAPI) AgentDockerCreateVolume(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	var req struct {
		Name   string `json:"name"`
		Driver string `json:"driver"`
	}
	if !BindJSON(c, &req) {
		return
	}
	if err := h.remote.DockerCreateVolume(agentID, strings.TrimSpace(req.Name), strings.TrimSpace(req.Driver)); err != nil {
		failDocker(c, err, "创建存储卷失败")
		return
	}
	OK(c, nil)
}

// AgentDockerRemoveVolume 处理 DELETE .../docker/volumes/:name
func (h *RemoteAPI) AgentDockerRemoveVolume(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	if err := h.remote.DockerRemoveVolume(agentID, c.Param("name")); err != nil {
		failDocker(c, err, "删除存储卷失败")
		return
	}
	OK(c, nil)
}

// AgentDockerCreateNetwork 处理 POST .../docker/networks
func (h *RemoteAPI) AgentDockerCreateNetwork(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	var req struct {
		Name    string `json:"name"`
		Driver  string `json:"driver"`
		Subnet  string `json:"subnet"`
		Gateway string `json:"gateway"`
	}
	if !BindJSON(c, &req) {
		return
	}
	if err := h.remote.DockerCreateNetwork(agentID, strings.TrimSpace(req.Name), strings.TrimSpace(req.Driver), strings.TrimSpace(req.Subnet), strings.TrimSpace(req.Gateway)); err != nil {
		failDocker(c, err, "创建网络失败")
		return
	}
	OK(c, nil)
}

// AgentDockerRemoveNetwork 处理 DELETE .../docker/networks/:nid
func (h *RemoteAPI) AgentDockerRemoveNetwork(c *gin.Context) {
	agentID, ok := dockerAgentID(c)
	if !ok {
		return
	}
	if err := h.remote.DockerRemoveNetwork(agentID, c.Param("nid")); err != nil {
		failDocker(c, err, "删除网络失败")
		return
	}
	OK(c, nil)
}
