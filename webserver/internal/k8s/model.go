// Package k8s 通过接入 Agent 的固定 CLI 指令管理 Kubernetes 运维事实，不采集指标。
package k8s

import "time"

// Cluster 是登记的集群；备用接入机必须具备相同的显式 kubeconfig 路径和 context。
type Cluster struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	Name                string    `gorm:"size:128;not null" json:"name"`
	AccessAgentID       string    `gorm:"size:128;not null" json:"accessAgentId"`
	BackupAccessAgentID string    `gorm:"size:128" json:"backupAccessAgentId"`
	KubeconfigPath      string    `gorm:"size:1024" json:"kubeconfigPath"`
	ContextName         string    `gorm:"size:253" json:"contextName"`
	Remark              string    `gorm:"size:2048" json:"remark"`
	IdentityUID         string    `gorm:"size:128" json:"identityUid,omitempty"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
	AccessOS            string    `gorm:"-" json:"accessOs,omitempty"`
	BackupAccessOS      string    `gorm:"-" json:"backupAccessOs,omitempty"`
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
type Pod struct {
	Name            string   `json:"name"`
	UID             string   `json:"uid"`
	Namespace       string   `json:"namespace"`
	NodeName        string   `json:"nodeName"`
	Phase           string   `json:"phase"`
	Reason          string   `json:"reason"`
	Restarts        int      `json:"restarts"`
	ReadyContainers int      `json:"readyContainers"`
	TotalContainers int      `json:"totalContainers"`
	Containers      []string `json:"containers"`
	CreatedAt       string   `json:"createdAt"`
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

// Operation 是持久任务和逐步检查点。unknown 保留唯一锁，禁止自动重放变更。
type Operation struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	ClusterID          uint      `gorm:"index;not null" json:"clusterId"`
	Kind               string    `gorm:"size:32" json:"kind"`
	TargetAgentID      string    `gorm:"size:128" json:"targetAgentId"`
	NodeName           string    `gorm:"size:253" json:"nodeName"`
	Status             string    `gorm:"size:32;index" json:"status"`
	Step               string    `gorm:"size:64" json:"step"`
	Output             string    `json:"output"`
	Error              string    `json:"error"`
	ActorID            uint      `json:"actorId"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
	ActiveCluster      *uint     `gorm:"uniqueIndex" json:"-"`
	ActiveTarget       *string   `gorm:"size:128;uniqueIndex" json:"-"`
	Owner              string    `gorm:"size:64" json:"-"`
	LeaseUntil         time.Time `json:"-"`
	TargetUUID         string    `gorm:"size:128" json:"-"`
	NodeUID            string    `gorm:"size:128" json:"-"`
	DeleteEmptyDirData bool      `json:"deleteEmptyDirData"`
}

// TableName 固定任务表名。
func (Operation) TableName() string { return "k8s_ops" }
