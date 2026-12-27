package k8s

import (
	"context"
	"errors"
	"strings"

	"github.com/company/monitor-webserver/internal/apperr"
)

// drainArgs 保留 PDB 默认保护，不加 force，不默认删除 emptyDir。
func drainArgs(name string, deleteEmptyDirData bool) []string {
	args := []string{"drain", name, "--ignore-daemonsets", "--timeout=580s"}
	if deleteEmptyDirData {
		args = append(args, "--delete-emptydir-data")
	}
	return args
}

// NodeAction 创建 cordon/uncordon/drain 持久任务，由服务生命周期内的后台 worker 执行一次；
// 相同活动请求返回原任务。名称与动作白名单验证，变更只走 Agent。
// deleteEmptyDirData 仅为 drain 显式选择；actor 只作审计归属。
// 返回参数、冲突或数据库错误；远端失败或结果未知写入任务，不回退 SSH、不重试。
func (s *Service) NodeAction(ctx context.Context, id uint, name, action string, actor Actor, deleteEmptyDirData bool) (*Operation, error) {
	if err := names(name); err != nil {
		return nil, err
	}
	if action != "cordon" && action != "uncordon" && action != "drain" {
		return nil, apperr.Invalid("节点操作仅支持 cordon/uncordon/drain")
	}
	if deleteEmptyDirData && action != "drain" {
		return nil, apperr.Invalid("deleteEmptyDirData 只适用于 drain")
	}
	return s.start(ctx, id, taskInput{kind: action, nodeName: name, actor: actor, deleteData: deleteEmptyDirData})
}

// workloadKind 将受支持的外部类型归一为固定 kubectl resource，拒绝任意资源。
func workloadKind(kind string) string {
	switch strings.ToLower(kind) {
	case "deployment", "deployments", "deploy":
		return "deployment"
	case "statefulset", "statefulsets", "sts":
		return "statefulset"
	case "daemonset", "daemonsets", "ds":
		return "daemonset"
	default:
		return ""
	}
}

// WorkloadAction 创建 restart 或 scale 持久任务；DaemonSet 不允许 scale，replicas 限 0..100000。
// 任务目标与参数随任务持久化，不重试不回退；返回参数、冲突或数据库错误。
func (s *Service) WorkloadAction(ctx context.Context, id uint, kind, namespace, name, action string, replicas int, actor Actor) (*Operation, error) {
	if err := names(namespace, name); err != nil {
		return nil, err
	}
	kind = workloadKind(kind)
	if kind == "" || (action != "restart" && action != "scale") {
		return nil, apperr.Invalid("工作负载类型或动作无效")
	}
	params := TaskParams{Kind: kind, Namespace: namespace, Name: name}
	if action == "scale" {
		if kind == "daemonset" || replicas < 0 || replicas > 100000 {
			return nil, apperr.Invalid("副本数必须在0..100000；DaemonSet 不支持扩缩容")
		}
		params.Replicas = &replicas
	}
	return s.start(ctx, id, taskInput{kind: action, actor: actor, params: params})
}

// validImage 只接受常见镜像引用字符，拒绝选项、空白和路径穿越。
func validImage(image string) bool {
	return imagePattern.MatchString(image) && !strings.Contains(image, "..") && !strings.Contains(image, "://")
}

// Deploy 创建固定参数的 Deployment；不接受 YAML、任意 kubectl 或自定义命令。
// 同名工作负载已存在时由 kubectl 失败并记入任务，不改为 apply。
func (s *Service) Deploy(ctx context.Context, id uint, namespace, name, image string, replicas int, actor Actor) (*Operation, error) {
	if err := names(namespace, name); err != nil {
		return nil, err
	}
	if !validImage(image) {
		return nil, apperr.Invalid("镜像引用无效")
	}
	if replicas < 0 || replicas > 100000 {
		return nil, apperr.Invalid("副本数必须在0..100000")
	}
	return s.start(ctx, id, taskInput{kind: "deploy", actor: actor, params: TaskParams{
		Kind: "deployment", Namespace: namespace, Name: name, Image: image, Replicas: &replicas,
	}})
}

// DeletePod 创建正常优雅删除单个 Pod 的持久任务，不使用 force；失败不重试、不回退 SSH。
// 参数、身份、并发或数据库错误向上传递；远端结果未知时任务保留集群锁。
func (s *Service) DeletePod(ctx context.Context, id uint, namespace, name string, actor Actor) (*Operation, error) {
	if err := names(namespace, name); err != nil {
		return nil, err
	}
	return s.start(ctx, id, taskInput{kind: "delete-pod", actor: actor, params: TaskParams{Namespace: namespace, Name: name}})
}

// controlPlane 检查 Kubernetes 新旧控制面角色，绝不允许 worker 剧本处理控制面。
func controlPlane(n Node) bool {
	for _, role := range n.Roles {
		if role == "control-plane" || role == "master" {
			return true
		}
	}
	return false
}

// hostUUID 从显式目标实时读取 DMI UUID，仅作只读检查，空值/占位值拒绝。
func (s *Service) hostUUID(ctx context.Context, agentID string) (string, error) {
	out, _, err := s.execOn(ctx, agentID, []string{"cat", "/sys/class/dmi/id/product_uuid"}, true, false, readTimeout, nil)
	if err != nil {
		return "", err
	}
	value := strings.ToLower(strings.TrimSpace(out))
	if !uuidPattern.MatchString(value) || value == "00000000-0000-0000-0000-000000000000" || value == "ffffffff-ffff-ffff-ffff-ffffffffffff" {
		return "", errors.New("目标主机无法提供可靠 DMI UUID，不能安全执行节点剧本")
	}
	return value, nil
}

// matchWorker 以实时目标 UUID 唯一匹配 Node；hostname/IP 绝不用于 reset 授权。
func matchWorker(nodes []Node, name, targetUUID, expectedUID string) (*Node, error) {
	var match *Node
	count := 0
	for i := range nodes {
		if strings.EqualFold(nodes[i].SystemUUID, targetUUID) {
			count++
			match = &nodes[i]
		}
	}
	if count != 1 || match.Name != name || match.UID == "" || (expectedUID != "" && match.UID != expectedUID) {
		return nil, apperr.Conflict("Node 与显式目标的实时硬件 UUID 不唯一匹配")
	}
	if controlPlane(*match) {
		return nil, apperr.Forbidden("禁止加入或移除控制面节点")
	}
	return match, nil
}
