package k8s

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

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

// NodeAction 执行 cordon/uncordon/drain；名称与动作白名单验证，变更只走 Agent。
// deleteEmptyDirData 仅为 drain 显式选择；未知结果持久化且阻塞后续变更。
// 失败返回参数、冲突或执行错误；不回退 SSH、不重试。
func (s *Service) NodeAction(ctx context.Context, id uint, name, action string, deleteEmptyDirData bool) error {
	if err := names(name); err != nil {
		return err
	}
	if action != "cordon" && action != "uncordon" && action != "drain" {
		return apperr.Invalid("节点操作仅支持 cordon/uncordon/drain")
	}
	if deleteEmptyDirData && action != "drain" {
		return apperr.Invalid("deleteEmptyDirData 只适用于 drain")
	}
	return s.mutation(ctx, id, action, func(ctx context.Context, c *Cluster) error {
		agentID, _, err := s.access(ctx, c, false)
		if err != nil {
			return err
		}
		args, timeout := []string{action, name}, 45*time.Second
		if action == "drain" {
			args, timeout = drainArgs(name, deleteEmptyDirData), longTimeout
		}
		_, _, err = s.clusterExec(ctx, c, agentID, kubectl(c, args...), false, timeout)
		return err
	})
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

// WorkloadAction 执行 restart 或 scale；DaemonSet 不允许 scale，replicas 限0..100000。
// 持久化独占任务，不重试不回退；返回参数、冲突、执行或检查点错误。
func (s *Service) WorkloadAction(ctx context.Context, id uint, kind, namespace, name, action string, replicas int) error {
	if err := names(namespace, name); err != nil {
		return err
	}
	kind = workloadKind(kind)
	if kind == "" || (action != "restart" && action != "scale") {
		return apperr.Invalid("工作负载类型或动作无效")
	}
	if action == "scale" && (kind == "daemonset" || replicas < 0 || replicas > 100000) {
		return apperr.Invalid("副本数必须在0..100000；DaemonSet 不支持扩缩容")
	}
	return s.mutation(ctx, id, action, func(ctx context.Context, c *Cluster) error {
		agentID, _, err := s.access(ctx, c, false)
		if err != nil {
			return err
		}
		args := []string{"rollout", "restart", kind, name, "--namespace", namespace}
		if action == "scale" {
			args = []string{"scale", kind, name, "--namespace", namespace, "--replicas=" + strconv.Itoa(replicas)}
		}
		_, _, err = s.clusterExec(ctx, c, agentID, kubectl(c, args...), false, 45*time.Second)
		return err
	})
}

// DeletePod 正常优雅删除单个 Pod，不使用 force；失败不重试、不回退 SSH。
// 参数、身份、并发或执行错误向上传递，未知结果保留任务锁。
func (s *Service) DeletePod(ctx context.Context, id uint, namespace, name string) error {
	if err := names(namespace, name); err != nil {
		return err
	}
	return s.mutation(ctx, id, "delete-pod", func(ctx context.Context, c *Cluster) error {
		agentID, _, err := s.access(ctx, c, false)
		if err != nil {
			return err
		}
		_, _, err = s.clusterExec(ctx, c, agentID, kubectl(c, "delete", "pod", "--namespace", namespace, name, "--wait=false"), false, 45*time.Second)
		return err
	})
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
