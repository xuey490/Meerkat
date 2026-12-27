// Package k8s 通过接入 Agent 的固定 CLI 指令管理 Kubernetes 运维事实，不采集指标。
package k8s

import (
	"encoding/json"
	"time"

	"github.com/company/monitor-webserver/internal/apperr"
	"gorm.io/gorm"
)

// Cluster 是登记的集群；备用接入机必须具备相同的显式 kubeconfig 路径和 context。
type Cluster struct {
	ID                  uint   `gorm:"primaryKey" json:"id"`
	Name                string `gorm:"size:128;not null" json:"name"`
	AccessAgentID       string `gorm:"size:128;not null" json:"accessAgentId"`
	BackupAccessAgentID string `gorm:"size:128" json:"backupAccessAgentId"`
	KubeconfigPath      string `gorm:"size:1024" json:"kubeconfigPath"`
	ContextName         string `gorm:"size:253" json:"contextName"`
	Remark              string `gorm:"size:2048" json:"remark"`
	// ApprovalRequired 开启后，drain/扩缩容/删除 Pod/受控部署须管理员批准才执行；默认关闭。
	ApprovalRequired bool      `gorm:"not null;default:false" json:"approvalRequired"`
	IdentityUID      string    `gorm:"size:128" json:"identityUid,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
	AccessOS         string    `gorm:"-" json:"accessOs,omitempty"`
	BackupAccessOS   string    `gorm:"-" json:"backupAccessOs,omitempty"`
	// source 仅属于当前请求的快照通道汇总，不落库、不共享于并发请求。
	source string
}

// TableName 固定登记表名。
func (Cluster) TableName() string { return "k8s_clusters" }

// ClusterForm 是集群登记输入，不接受中心上传证书或任意命令。
type ClusterForm struct {
	Name                string `json:"name"`
	AccessAgentID       string `json:"accessAgentId"`
	BackupAccessAgentID string `json:"backupAccessAgentId"`
	KubeconfigPath      string `json:"kubeconfigPath"`
	ContextName         string `json:"contextName"`
	Remark              string `json:"remark"`
	ApprovalRequired    bool   `json:"approvalRequired"`
}

// Overview 是一次完整读取的快照；读取失败返回错误，不把未知计为零。
type Overview struct {
	Available    bool      `json:"available"`
	Source       string    `json:"source"`
	CollectedAt  time.Time `json:"collectedAt"`
	Version      string    `json:"version"`
	NodeCount    int       `json:"nodeCount"`
	ReadyNodes   int       `json:"readyNodes"`
	PodCount     int       `json:"podCount"`
	AbnormalPods int       `json:"abnormalPods"`
	Namespaces   []string  `json:"namespaces"`
}

// Condition 是 Kubernetes Node condition。
type Condition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	Reason             string `json:"reason"`
	Message            string `json:"message"`
	LastTransitionTime string `json:"lastTransitionTime"`
}

// Node 是节点视图；AgentID 仅是展示关联，破坏性操作另验实时硬件 UUID。
type Node struct {
	Name          string      `json:"name"`
	UID           string      `json:"uid"`
	Ready         string      `json:"ready"`
	Roles         []string    `json:"roles"`
	InternalIPs   []string    `json:"internalIPs"`
	Version       string      `json:"version"`
	OS            string      `json:"os"`
	Architecture  string      `json:"architecture"`
	Unschedulable bool        `json:"unschedulable"`
	AgentID       string      `json:"agentId"`
	Conditions    []Condition `json:"conditions"`
	SystemUUID    string      `json:"systemUuid"`
}

// Pod 是 Pod 状态，不返回可能包含凭据的完整 spec。
// Conditions 保留 Pod 级条件（PodScheduled/Initialized/ContainersReady/Ready），
// 用于解释 Pending 等容器状态给不出的原因。
type Pod struct {
	Name            string      `json:"name"`
	UID             string      `json:"uid"`
	Namespace       string      `json:"namespace"`
	NodeName        string      `json:"nodeName"`
	Phase           string      `json:"phase"`
	Reason          string      `json:"reason"`
	Restarts        int         `json:"restarts"`
	ReadyContainers int         `json:"readyContainers"`
	TotalContainers int         `json:"totalContainers"`
	Containers      []string    `json:"containers"`
	CreatedAt       string      `json:"createdAt"`
	Conditions      []Condition `json:"conditions"`
}

// PodEvent 是与某个对象相关的 Kubernetes 事件摘要；Message 已清理控制字符并截断。
type PodEvent struct {
	Type    string `json:"type"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Source  string `json:"source"`
	Count   int32  `json:"count"`
	FirstAt string `json:"firstAt"`
	LastAt  string `json:"lastAt"`
}

// Workload 是 Deployment、StatefulSet 或 DaemonSet 的副本摘要。
type Workload struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Desired   int    `json:"desired"`
	Ready     int    `json:"ready"`
	Available int    `json:"available"`
}

// AgentCluster 是主机在某集群中的节点及本机 Pod。
type AgentCluster struct {
	ClusterID   uint   `json:"clusterId"`
	ClusterName string `json:"clusterName"`
	Node        Node   `json:"node"`
	Pods        []Pod  `json:"pods"`
}

// AgentView 是主机详情辅助视图；Errors 保留读取失败，避免误报没有关联。
type AgentView struct {
	Available bool           `json:"available"`
	Clusters  []AgentCluster `json:"clusters"`
	Errors    []string       `json:"errors,omitempty"`
}

// TaskParams 是工作负载/Pod 类任务的目标与参数，随任务持久化供审计和只读核对。
type TaskParams struct {
	Kind      string `json:"kind,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name,omitempty"`
	Replicas  *int   `json:"replicas,omitempty"`
	Image     string `json:"image,omitempty"`
}

// Actor 是任务发起方的审计归属，由 API 层从已鉴权会话提取；不代表已通过权限检查。
type Actor struct {
	ID       uint
	ClientIP string
}

// Operation 是持久任务和逐步检查点。unknown 保留唯一锁，禁止自动重放变更。
// ActorID/ClientIP 记录发起方，NodeName/Params 记录操作目标，Before/After 记录目标前后状态。
type Operation struct {
	ID                 uint        `gorm:"primaryKey" json:"id"`
	ClusterID          uint        `gorm:"index;not null" json:"clusterId"`
	Kind               string      `gorm:"size:32" json:"kind"`
	TargetAgentID      string      `gorm:"size:128" json:"targetAgentId"`
	NodeName           string      `gorm:"size:253" json:"nodeName"`
	ParamsJSON         string      `gorm:"size:1024" json:"-"`
	Params             *TaskParams `gorm:"-" json:"params,omitempty"`
	Status             string      `gorm:"size:32;index" json:"status"`
	Step               string      `gorm:"size:64" json:"step"`
	Output             string      `json:"output"`
	Error              string      `json:"error"`
	ActorID            uint        `json:"actorId"`
	ApproverID         uint        `json:"approverId"`
	ClientIP           string      `gorm:"size:64" json:"clientIp"`
	Before             string      `gorm:"size:512" json:"before"`
	After              string      `gorm:"size:512" json:"after"`
	CreatedAt          time.Time   `json:"createdAt"`
	UpdatedAt          time.Time   `json:"updatedAt"`
	ActiveCluster      *uint       `gorm:"uniqueIndex" json:"-"`
	ActiveTarget       *string     `gorm:"size:128;uniqueIndex" json:"-"`
	Owner              string      `gorm:"size:64" json:"-"`
	LeaseUntil         time.Time   `json:"-"`
	TargetUUID         string      `gorm:"size:128" json:"-"`
	NodeUID            string      `gorm:"size:128" json:"-"`
	DeleteEmptyDirData bool        `json:"deleteEmptyDirData"`
}

// TableName 固定任务表名。
func (Operation) TableName() string { return "k8s_ops" }

// AfterFind 把持久化的任务参数还原为结构化视图。内容无法解析时按缺失处理：
// 任务记录仍可读，但只读核对会因缺少参数而拒绝，不会据此猜测操作目标。
func (o *Operation) AfterFind(_ *gorm.DB) error {
	if o.ParamsJSON == "" {
		return nil
	}
	var params TaskParams
	if err := json.Unmarshal([]byte(o.ParamsJSON), &params); err != nil {
		return nil
	}
	o.Params = &params
	return nil
}

// marshalParams 把工作负载/Pod 目标编码为任务参数 JSON；编码失败或超过列宽时返回错误。
func marshalParams(params TaskParams) (string, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return "", apperr.Internal("任务参数编码失败", err)
	}
	if len(raw) > 1024 {
		return "", apperr.Invalid("任务参数过长")
	}
	return string(raw), nil
}
