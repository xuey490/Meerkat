package v1

import (
	"log/slog"

	"github.com/gin-gonic/gin"
)

// 系统管理（服务器列表 → 系统管理）只读采集接口。
//
// 数据来源规划：全部走「实时命令」而不是 Agent 心跳快照——心跳只带进程/端口计数，
// 缺用户、用户组、磁盘、网卡速率与路由表；实时命令复用 remote.RunCommand 的统一路由：
// 配置了启用中的 SSH 连接走 SSH，否则经 Collector 控制通道在 Agent 本机执行
// （Linux 用 ps/ip/ss/df/getent，Windows 用 PowerShell），因此无 SSH 的主机同样可用。
// 权限统一用 monitor:agent:system（菜单 1032），与 SSH 终端权限解耦。

// AgentSysProcesses 处理 GET /api/v1/monitor/agents/:id/sys/processes：实时进程列表。
func (h *RemoteAPI) AgentSysProcesses(c *gin.Context) {
	agentID := c.Param("id")
	list, err := h.remote.SystemProcesses(agentID)
	if err != nil {
		slog.Error("查询系统进程失败", "agent_id", agentID, "operator", operatorName(c), "err", err)
		Fail(c, err, "获取进程列表失败: "+err.Error())
		return
	}
	OK(c, gin.H{"list": list, "total": len(list)})
}

// AgentSysNetwork 处理 GET /api/v1/monitor/agents/:id/sys/network：网卡与路由表。
func (h *RemoteAPI) AgentSysNetwork(c *gin.Context) {
	agentID := c.Param("id")
	network, err := h.remote.SystemNetwork(agentID)
	if err != nil {
		slog.Error("查询系统网络失败", "agent_id", agentID, "operator", operatorName(c), "err", err)
		Fail(c, err, "获取网络信息失败: "+err.Error())
		return
	}
	OK(c, network)
}

// AgentSysPorts 处理 GET /api/v1/monitor/agents/:id/sys/ports：监听端口（TCP/UDP）。
func (h *RemoteAPI) AgentSysPorts(c *gin.Context) {
	agentID := c.Param("id")
	list, err := h.remote.SystemPorts(agentID)
	if err != nil {
		slog.Error("查询系统端口失败", "agent_id", agentID, "operator", operatorName(c), "err", err)
		Fail(c, err, "获取端口列表失败: "+err.Error())
		return
	}
	OK(c, gin.H{"list": list, "total": len(list)})
}

// AgentSysDisks 处理 GET /api/v1/monitor/agents/:id/sys/disks：磁盘挂载与容量。
func (h *RemoteAPI) AgentSysDisks(c *gin.Context) {
	agentID := c.Param("id")
	list, err := h.remote.SystemDisks(agentID)
	if err != nil {
		slog.Error("查询系统磁盘失败", "agent_id", agentID, "operator", operatorName(c), "err", err)
		Fail(c, err, "获取磁盘信息失败: "+err.Error())
		return
	}
	OK(c, gin.H{"list": list, "total": len(list)})
}

// AgentSysUsers 处理 GET /api/v1/monitor/agents/:id/sys/users：系统用户。
func (h *RemoteAPI) AgentSysUsers(c *gin.Context) {
	agentID := c.Param("id")
	list, err := h.remote.SystemUsers(agentID)
	if err != nil {
		slog.Error("查询系统用户失败", "agent_id", agentID, "operator", operatorName(c), "err", err)
		Fail(c, err, "获取用户列表失败: "+err.Error())
		return
	}
	OK(c, gin.H{"list": list, "total": len(list)})
}

// AgentSysGroups 处理 GET /api/v1/monitor/agents/:id/sys/groups：系统用户组。
func (h *RemoteAPI) AgentSysGroups(c *gin.Context) {
	agentID := c.Param("id")
	list, err := h.remote.SystemGroups(agentID)
	if err != nil {
		slog.Error("查询系统用户组失败", "agent_id", agentID, "operator", operatorName(c), "err", err)
		Fail(c, err, "获取用户组列表失败: "+err.Error())
		return
	}
	OK(c, gin.H{"list": list, "total": len(list)})
}
