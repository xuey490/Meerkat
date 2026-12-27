package k8s

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/company/monitor-webserver/internal/apperr"
)

// isKubectlTask 判断任务类型是否为单个固定 kubectl 变更，区别于 join/remove 节点剧本。
func isKubectlTask(kind string) bool {
	switch kind {
	case "cordon", "uncordon", "drain", "restart", "scale", "delete-pod", "deploy":
		return true
	}
	return false
}

// clip 把文本截断到 max 个 rune 以内，用于列宽受限的审计字段；合格文本原样返回。
func clip(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max])
}

// stateText 清除状态摘要中的控制字符并截断到列宽，避免外部注解值阻断任务写入。
func stateText(text string) string {
	return clip(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text), 512)
}

// taskArgs 由持久化任务还原固定 kubectl 参数和超时；参数再次按 Kubernetes 命名规则校验。
// 任务类型不受支持或缺少目标参数时返回 Invalid，绝不接受任意命令。
func taskArgs(op *Operation) ([]string, time.Duration, error) {
	switch op.Kind {
	case "cordon", "uncordon", "drain":
		if err := names(op.NodeName); err != nil {
			return nil, 0, err
		}
		if op.Kind == "drain" {
			return drainArgs(op.NodeName, op.DeleteEmptyDirData), longTimeout, nil
		}
		return []string{op.Kind, op.NodeName}, shortTimeout, nil
	case "restart", "scale", "delete-pod", "deploy":
	default:
		return nil, 0, apperr.Invalid("任务类型不支持 kubectl 变更")
	}
	p := op.Params
	if p == nil || p.Namespace == "" || p.Name == "" {
		return nil, 0, apperr.Invalid("任务缺少工作负载或 Pod 目标参数")
	}
	if err := names(p.Namespace, p.Name); err != nil {
		return nil, 0, err
	}
	switch op.Kind {
	case "delete-pod":
		return []string{"delete", "pod", "--namespace", p.Namespace, p.Name, "--wait=false"}, shortTimeout, nil
	case "restart":
		if kind := workloadKind(p.Kind); kind != "" {
			return []string{"rollout", "restart", kind, p.Name, "--namespace", p.Namespace}, shortTimeout, nil
		}
	case "scale":
		if kind := workloadKind(p.Kind); kind != "" && kind != "daemonset" &&
			p.Replicas != nil && *p.Replicas >= 0 && *p.Replicas <= 100000 {
			return []string{"scale", kind, p.Name, "--namespace", p.Namespace, "--replicas=" + strconv.Itoa(*p.Replicas)}, shortTimeout, nil
		}
	case "deploy":
		if p.Kind == "deployment" && validImage(p.Image) && p.Replicas != nil && *p.Replicas >= 0 && *p.Replicas <= 100000 {
			return []string{"create", "deployment", p.Name, "--namespace", p.Namespace, "--image=" + p.Image, "--replicas=" + strconv.Itoa(*p.Replicas)}, shortTimeout, nil
		}
	}
	return nil, 0, apperr.Invalid("任务的工作负载类型或参数无效")
}

// taskState 是任务目标在某一时刻的状态摘要；Done 表示当前状态已满足该任务的后置条件。
type taskState struct {
	Summary string
	Done    bool
}

// kubectlTask 执行一个固定 kubectl 变更：核对集群身份，读取并持久化操作前状态，
// 写入检查点后经接入机执行一次，成功后读取操作后状态。
// attempted 在首次变更前置位；此后任何错误（含取消、非零退出）均为 unknown，不重试、不回退 SSH。
// 变更已成功返回时，后置状态读取失败只缺少操作后记录，不改变成功终态。
func (s *Service) kubectlTask(ctx context.Context, c *Cluster, op *Operation, attempted *bool) error {
	access, _, err := s.access(ctx, c, false)
	if err != nil {
		return err
	}
	before, err := s.taskState(ctx, c, access, op)
	if err != nil {
		return err
	}
	if err := s.recordState(op, before.Summary, ""); err != nil {
		return err
	}
	args, timeout, err := taskArgs(op)
	if err != nil {
		return err
	}
	if err := s.checkpoint(op, op.Kind, "经接入机 "+access+" 执行一次 "+op.Kind+"；操作前状态："+before.Summary); err != nil {
		return err
	}
	*attempted = true
	if _, _, err = s.clusterExec(ctx, c, access, kubectl(c, args...), false, timeout); err != nil {
		return err
	}
	if err := s.checkpoint(op, "done", "kubectl 已返回成功；读取操作后状态"); err != nil {
		return err
	}
	after, err := s.taskState(ctx, c, access, op)
	if err != nil {
		return s.checkpoint(op, "done", "kubectl 已返回成功，但操作后状态读取失败（不影响终态）")
	}
	return s.recordState(op, before.Summary, after.Summary)
}

// recordState 持久化任务目标的前/后状态摘要；写入失败或任务所有权已丢失时返回错误，调用方须停止后续变更。
func (s *Service) recordState(op *Operation, before, after string) error {
	op.Before, op.After = stateText(before), stateText(after)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := s.db.WithContext(ctx).Model(&Operation{}).
		Where("id = ? AND owner = ? AND status IN ?", op.ID, s.owner, []string{"pending", "running"}).
		Updates(map[string]any{"before": op.Before, "after": op.After})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return apperr.Conflict("任务状态快照未写入；所有权已丢失，停止执行")
	}
	return nil
}

// taskState 只读获取任务目标的当前状态；目标缺失、身份不符或通道失败时返回错误，不猜测状态。
func (s *Service) taskState(ctx context.Context, c *Cluster, access string, op *Operation) (taskState, error) {
	switch op.Kind {
	case "cordon", "uncordon", "drain":
		return s.nodeTaskState(ctx, c, access, op)
	case "restart", "scale", "deploy":
		return s.workloadTaskState(ctx, c, access, op)
	case "delete-pod":
		return s.podTaskState(ctx, c, access, op)
	}
	return taskState{}, apperr.Invalid("任务类型不支持状态核对")
}

// nodeTaskState 读取节点可调度状态；drain 额外统计仍留在节点上且会阻塞驱逐完成的 Pod。
// DaemonSet 与镜像 Pod 不参与驱逐，已结束（Succeeded/Failed）的 Pod 不计为阻塞。
func (s *Service) nodeTaskState(ctx context.Context, c *Cluster, access string, op *Operation) (taskState, error) {
	if err := names(op.NodeName); err != nil {
		return taskState{}, err
	}
	var raw objectJSON
	if err := s.readJSON(ctx, c, access, &raw, "get", "node", op.NodeName); err != nil {
		return taskState{}, err
	}
	if raw.Kind != "Node" || raw.Metadata.Name != op.NodeName {
		return taskState{}, errors.New("Node 响应身份不匹配")
	}
	node := nodeView(raw)
	if op.Kind != "drain" {
		return taskState{Summary: "unschedulable=" + strconv.FormatBool(node.Unschedulable),
			Done: node.Unschedulable == (op.Kind == "cordon")}, nil
	}
	pods, err := s.listObjects(ctx, c, access, "get", "pods", "--all-namespaces",
		"--field-selector", "spec.nodeName="+op.NodeName)
	if err != nil {
		return taskState{}, err
	}
	remaining := 0
	for _, pod := range pods {
		if drainBlocks(pod) {
			remaining++
		}
	}
	return taskState{Summary: fmt.Sprintf("unschedulable=%t, 待驱逐 Pod=%d", node.Unschedulable, remaining),
		Done: node.Unschedulable && remaining == 0}, nil
}

// drainBlocks 判断 Pod 是否会阻塞 drain 完成：DaemonSet 与镜像 Pod 不被驱逐，已结束的 Pod 没有运行负载。
func drainBlocks(pod objectJSON) bool {
	if pod.Status.Phase == "Succeeded" || pod.Status.Phase == "Failed" {
		return false
	}
	if pod.Metadata.Annotations["kubernetes.io/config.mirror"] != "" {
		return false
	}
	for _, owner := range pod.Metadata.OwnerReferences {
		if owner.Kind == "DaemonSet" {
			return false
		}
	}
	return true
}

// workloadTaskState 读取工作负载的副本数或 restartedAt 注解。
// scale 以期望副本数、restart 以注解相对操作前状态发生变化作为后置条件。
func (s *Service) workloadTaskState(ctx context.Context, c *Cluster, access string, op *Operation) (taskState, error) {
	p := op.Params
	if p == nil || p.Namespace == "" || p.Name == "" || workloadKind(p.Kind) != p.Kind {
		return taskState{}, errors.New("任务缺少可核对的工作负载参数")
	}
	var raw objectJSON
	if err := s.readJSON(ctx, c, access, &raw, "get", p.Kind, p.Name, "--namespace", p.Namespace); err != nil {
		if op.Kind == "deploy" && apperr.KindOf(err) == apperr.KindUnavailable && strings.Contains(err.Error(), "(NotFound)") {
			return taskState{Summary: "absent", Done: false}, nil
		}
		return taskState{}, err
	}
	if !strings.EqualFold(raw.Kind, p.Kind) || raw.Metadata.Name != p.Name || raw.Metadata.Namespace != p.Namespace {
		return taskState{}, errors.New("工作负载响应身份不匹配")
	}
	if op.Kind == "scale" || op.Kind == "deploy" {
		replicas := 1
		if raw.Spec.Replicas != nil {
			replicas = *raw.Spec.Replicas
		}
		return taskState{Summary: "replicas=" + strconv.Itoa(replicas),
			Done: p.Replicas != nil && replicas == *p.Replicas}, nil
	}
	current := "restartedAt=" + raw.Spec.Template.Metadata.Annotations["kubectl.kubernetes.io/restartedAt"]
	return taskState{Summary: current, Done: strings.TrimPrefix(current, "restartedAt=") != "" && current != op.Before}, nil
}

// podTaskState 读取 Pod 是否仍然存在；已带删除时间戳或已不存在即视为删除请求已生效。
// 只有 kubectl 明确转述的 API NotFound 才算不存在，其余读取错误原样返回。
func (s *Service) podTaskState(ctx context.Context, c *Cluster, access string, op *Operation) (taskState, error) {
	p := op.Params
	if p == nil || p.Namespace == "" || p.Name == "" {
		return taskState{}, errors.New("任务缺少可核对的 Pod 参数")
	}
	var raw objectJSON
	err := s.readJSON(ctx, c, access, &raw, "get", "pod", "--namespace", p.Namespace, p.Name)
	if err != nil {
		if apperr.KindOf(err) == apperr.KindUnavailable && strings.Contains(err.Error(), "(NotFound)") {
			return taskState{Summary: "not found", Done: true}, nil
		}
		return taskState{}, err
	}
	if raw.Kind != "Pod" || raw.Metadata.Name != p.Name || raw.Metadata.Namespace != p.Namespace {
		return taskState{}, errors.New("Pod 响应身份不匹配")
	}
	if raw.Metadata.DeletionTimestamp != nil {
		return taskState{Summary: "terminating", Done: true}, nil
	}
	return taskState{Summary: "phase=" + raw.Status.Phase, Done: false}, nil
}
