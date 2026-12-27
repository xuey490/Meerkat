package k8s

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/apperr"
)

// objectJSON 是受控 CLI 查询所需字段，不持有 kubeconfig、Pod env 等敏感 spec。
type objectJSON struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name              string                  `json:"name"`
		UID               string                  `json:"uid"`
		Namespace         string                  `json:"namespace"`
		CreationTimestamp string                  `json:"creationTimestamp"`
		Labels            map[string]string       `json:"labels"`
		Annotations       map[string]string       `json:"annotations"`
		DeletionTimestamp *string                 `json:"deletionTimestamp"`
		OwnerReferences   []struct{ Kind string } `json:"ownerReferences"`
	} `json:"metadata"`
	Spec struct {
		NodeName            string                  `json:"nodeName"`
		Unschedulable       bool                    `json:"unschedulable"`
		Replicas            *int                    `json:"replicas"`
		Containers          []struct{ Name string } `json:"containers"`
		InitContainers      []struct{ Name string } `json:"initContainers"`
		EphemeralContainers []struct{ Name string } `json:"ephemeralContainers"`
		Template            struct {
			Metadata struct {
				Annotations map[string]string `json:"annotations"`
			} `json:"metadata"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		Phase                  string                           `json:"phase"`
		Reason                 string                           `json:"reason"`
		Conditions             []Condition                      `json:"conditions"`
		ReadyReplicas          int                              `json:"readyReplicas"`
		AvailableReplicas      int                              `json:"availableReplicas"`
		DesiredNumberScheduled int                              `json:"desiredNumberScheduled"`
		NumberReady            int                              `json:"numberReady"`
		NumberAvailable        int                              `json:"numberAvailable"`
		Addresses              []struct{ Type, Address string } `json:"addresses"`
		NodeInfo               struct {
			KubeletVersion, OperatingSystem, Architecture, SystemUUID string
		} `json:"nodeInfo"`
		ContainerStatuses          []containerStatus `json:"containerStatuses"`
		InitContainerStatuses      []containerStatus `json:"initContainerStatuses"`
		EphemeralContainerStatuses []containerStatus `json:"ephemeralContainerStatuses"`
	} `json:"status"`
}

// containerStatus 保存常规、init 和 ephemeral 容器的已知运行状态。
type containerStatus struct {
	Name         string `json:"name"`
	Ready        bool   `json:"ready"`
	RestartCount int    `json:"restartCount"`
	State        struct {
		Waiting    *struct{ Reason string } `json:"waiting"`
		Terminated *struct {
			Reason   string `json:"reason"`
			ExitCode int    `json:"exitCode"`
		} `json:"terminated"`
	} `json:"state"`
}

// listJSON 区分真实空列表和截断/错误对象。
type listJSON struct {
	Kind  string       `json:"kind"`
	Items []objectJSON `json:"items"`
}

// listObjects 执行受控 JSON 列表，缺失 items 或 Status 对象返回错误。
func (s *Service) listObjects(ctx context.Context, c *Cluster, agentID string, args ...string) ([]objectJSON, error) {
	var list listJSON
	if err := s.readJSON(ctx, c, agentID, &list, args...); err != nil {
		return nil, err
	}
	if list.Items == nil || !strings.HasSuffix(list.Kind, "List") {
		return nil, errors.New("kubectl 响应不是完整资源列表")
	}
	return list.Items, nil
}

// nodeView 解析节点角色、Ready 及硬件 UUID，保持空数组而不是 null。
func nodeView(raw objectJSON) Node {
	n := Node{Name: raw.Metadata.Name, UID: raw.Metadata.UID, Ready: "Unknown",
		Roles: []string{}, InternalIPs: []string{}, Conditions: raw.Status.Conditions,
		Version: raw.Status.NodeInfo.KubeletVersion, OS: raw.Status.NodeInfo.OperatingSystem,
		Architecture: raw.Status.NodeInfo.Architecture, SystemUUID: raw.Status.NodeInfo.SystemUUID,
		Unschedulable: raw.Spec.Unschedulable}
	if n.Conditions == nil {
		n.Conditions = []Condition{}
	}
	for key, value := range raw.Metadata.Labels {
		if strings.HasPrefix(key, "node-role.kubernetes.io/") {
			n.Roles = append(n.Roles, strings.TrimPrefix(key, "node-role.kubernetes.io/"))
		}
		if key == "kubernetes.io/role" && value != "" {
			n.Roles = append(n.Roles, value)
		}
	}
	sort.Strings(n.Roles)
	for _, address := range raw.Status.Addresses {
		if address.Type == "InternalIP" {
			n.InternalIPs = append(n.InternalIPs, address.Address)
		}
	}
	for _, condition := range n.Conditions {
		if condition.Type == "Ready" {
			n.Ready = condition.Status
		}
	}
	return n
}

// podView 合并所有容器 restart/异常状态，ready 计数只针对常规容器。
func podView(raw objectJSON) Pod {
	p := Pod{Name: raw.Metadata.Name, UID: raw.Metadata.UID, Namespace: raw.Metadata.Namespace,
		NodeName: raw.Spec.NodeName, Phase: raw.Status.Phase, Reason: raw.Status.Reason,
		CreatedAt: raw.Metadata.CreationTimestamp, Containers: []string{}, Conditions: []Condition{},
		TotalContainers: len(raw.Spec.Containers)}
	for _, condition := range raw.Status.Conditions {
		p.Conditions = append(p.Conditions, condition)
	}
	for _, container := range raw.Spec.Containers {
		p.Containers = append(p.Containers, container.Name)
	}
	for _, container := range raw.Spec.InitContainers {
		p.Containers = append(p.Containers, container.Name)
	}
	for _, container := range raw.Spec.EphemeralContainers {
		p.Containers = append(p.Containers, container.Name)
	}
	for _, status := range raw.Status.ContainerStatuses {
		if status.Ready {
			p.ReadyContainers++
		}
	}
	statuses := append(append(append([]containerStatus{}, raw.Status.InitContainerStatuses...), raw.Status.ContainerStatuses...), raw.Status.EphemeralContainerStatuses...)
	for _, status := range statuses {
		p.Restarts += status.RestartCount
		if status.State.Waiting != nil && status.State.Waiting.Reason != "" {
			p.Reason = status.State.Waiting.Reason
		}
		if status.State.Terminated != nil && status.State.Terminated.ExitCode != 0 {
			p.Reason = status.State.Terminated.Reason
		}
	}
	if raw.Metadata.DeletionTimestamp != nil {
		p.Reason = "Terminating"
	}
	// 容器状态给不出原因时，用第一个未满足的 Pod 条件解释（例如 Unschedulable）。
	if p.Reason == "" {
		for _, condition := range p.Conditions {
			if condition.Status == "False" && condition.Reason != "" && condition.Type != "Ready" {
				p.Reason = condition.Reason
				break
			}
		}
	}
	return p
}

// readNodes 在选定接入机读取节点；任意对象缺少身份即拒绝快照。
func (s *Service) readNodes(ctx context.Context, c *Cluster, agentID string) ([]Node, error) {
	rows, err := s.listObjects(ctx, c, agentID, "get", "nodes")
	if err != nil {
		return nil, err
	}
	nodes := []Node{}
	for _, row := range rows {
		if row.Kind != "Node" || row.Metadata.Name == "" || row.Metadata.UID == "" {
			return nil, errors.New("Node JSON 缺失身份字段")
		}
		nodes = append(nodes, nodeView(row))
	}
	return nodes, nil
}

// readPods 从指定接入机读取 Pod；namespace 空串表示所有 namespace。
func (s *Service) readPods(ctx context.Context, c *Cluster, agentID, namespace string) ([]Pod, error) {
	ns, err := namespaceArgs(namespace)
	if err != nil {
		return nil, err
	}
	rows, err := s.listObjects(ctx, c, agentID, append([]string{"get", "pods"}, ns...)...)
	if err != nil {
		return nil, err
	}
	pods := []Pod{}
	for _, row := range rows {
		if row.Kind != "Pod" || row.Metadata.Name == "" || row.Metadata.UID == "" || row.Metadata.Namespace == "" {
			return nil, errors.New("Pod JSON 缺失身份字段")
		}
		pods = append(pods, podView(row))
	}
	return pods, nil
}

// Overview 完整采集版本/节点/Pod/namespace，任一步失败均返回错误而非健康零值。
// ctx 控制 DB 和后续调用，单次远程读取上限25s；不写时序库。
func (s *Service) Overview(ctx context.Context, id uint) (*Overview, error) {
	c, err := s.cluster(ctx, id)
	if err != nil {
		return nil, err
	}
	agentID, _, err := s.access(ctx, c, true)
	if err != nil {
		return nil, err
	}
	var version struct {
		ServerVersion struct{ GitVersion string } `json:"serverVersion"`
	}
	if err := s.readJSON(ctx, c, agentID, &version, "version"); err != nil {
		return nil, err
	}
	if version.ServerVersion.GitVersion == "" {
		return nil, errors.New("Kubernetes 服务端版本缺失")
	}
	nodes, err := s.readNodes(ctx, c, agentID)
	if err != nil {
		return nil, err
	}
	pods, err := s.readPods(ctx, c, agentID, "")
	if err != nil {
		return nil, err
	}
	nss, err := s.listObjects(ctx, c, agentID, "get", "namespaces")
	if err != nil {
		return nil, err
	}
	view := &Overview{Available: true, Source: c.source, CollectedAt: time.Now().UTC(),
		Version: version.ServerVersion.GitVersion, NodeCount: len(nodes), PodCount: len(pods), Namespaces: []string{}}
	for _, n := range nodes {
		if n.Ready == "True" {
			view.ReadyNodes++
		}
	}
	for _, p := range pods {
		if p.Phase != "Succeeded" && (p.Phase != "Running" || p.ReadyContainers != p.TotalContainers || p.Reason != "") {
			view.AbnormalPods++
		}
	}
	for _, ns := range nss {
		if ns.Kind != "Namespace" || ns.Metadata.Name == "" {
			return nil, errors.New("Namespace JSON 缺失名称")
		}
		view.Namespaces = append(view.Namespaces, ns.Metadata.Name)
	}
	sort.Strings(view.Namespaces)
	return view, nil
}

// Nodes 读取节点并以 IP/hostname 做唯一展示关联；查询错误返回非 nil。
func (s *Service) Nodes(ctx context.Context, id uint) ([]Node, error) {
	c, err := s.cluster(ctx, id)
	if err != nil {
		return nil, err
	}
	agentID, _, err := s.access(ctx, c, true)
	if err != nil {
		return nil, err
	}
	nodes, err := s.readNodes(ctx, c, agentID)
	if err != nil {
		return nil, err
	}
	var agents []agentRow
	if err := s.db.WithContext(ctx).Table("agents").Select("id, hostname, current_ip, os").Find(&agents).Error; err != nil {
		return nil, err
	}
	for i := range nodes {
		matches := []string{}
		for _, agent := range agents {
			if nodes[i].OS != "" && agent.OS != "" && !strings.EqualFold(nodes[i].OS, agent.OS) {
				continue
			}
			for _, ip := range nodes[i].InternalIPs {
				if ip != "" && ip == agent.CurrentIP {
					matches = append(matches, agent.ID)
					break
				}
			}
		}
		if len(matches) == 0 {
			for _, agent := range agents {
				if nodes[i].OS != "" && agent.OS != "" && !strings.EqualFold(nodes[i].OS, agent.OS) {
					continue
				}
				if agent.Hostname == nodes[i].Name {
					matches = append(matches, agent.ID)
				}
			}
		}
		if len(matches) == 1 {
			nodes[i].AgentID = matches[0]
		}
	}
	return nodes, nil
}

// Pods 返回指定 namespace 或全集群 Pod，验证失败和通道失败均返回错误。
func (s *Service) Pods(ctx context.Context, id uint, namespace string) ([]Pod, error) {
	if _, err := namespaceArgs(namespace); err != nil {
		return nil, err
	}
	c, err := s.cluster(ctx, id)
	if err != nil {
		return nil, err
	}
	agentID, _, err := s.access(ctx, c, true)
	if err != nil {
		return nil, err
	}
	return s.readPods(ctx, c, agentID, namespace)
}

// PodDetail 读取单个 Pod 的安全摘要，不暴露任意 spec；不存在或读取错误向上传递。
func (s *Service) PodDetail(ctx context.Context, id uint, namespace, name string) (*Pod, error) {
	if err := names(namespace, name); err != nil {
		return nil, err
	}
	c, err := s.cluster(ctx, id)
	if err != nil {
		return nil, err
	}
	agentID, _, err := s.access(ctx, c, true)
	if err != nil {
		return nil, err
	}
	var raw objectJSON
	if err := s.readJSON(ctx, c, agentID, &raw, "get", "pod", "--namespace", namespace, name); err != nil {
		return nil, err
	}
	if raw.Kind != "Pod" || raw.Metadata.Name != name || raw.Metadata.Namespace != namespace || raw.Metadata.UID == "" {
		return nil, errors.New("Pod 响应身份不匹配")
	}
	p := podView(raw)
	return &p, nil
}

// Workloads 返回 deploy/sts/ds 副本摘要；namespace 空值表示全部，错误不返回伪零值。
func (s *Service) Workloads(ctx context.Context, id uint, namespace string) ([]Workload, error) {
	ns, err := namespaceArgs(namespace)
	if err != nil {
		return nil, err
	}
	c, err := s.cluster(ctx, id)
	if err != nil {
		return nil, err
	}
	agentID, _, err := s.access(ctx, c, true)
	if err != nil {
		return nil, err
	}
	rows, err := s.listObjects(ctx, c, agentID, append([]string{"get", "deployments,statefulsets,daemonsets"}, ns...)...)
	if err != nil {
		return nil, err
	}
	result := []Workload{}
	for _, row := range rows {
		w := Workload{Kind: row.Kind, Namespace: row.Metadata.Namespace, Name: row.Metadata.Name,
			Ready: row.Status.ReadyReplicas, Available: row.Status.AvailableReplicas}
		switch row.Kind {
		case "Deployment", "StatefulSet":
			w.Desired = 1
			if row.Spec.Replicas != nil {
				w.Desired = *row.Spec.Replicas
			}
		case "DaemonSet":
			w.Desired, w.Ready, w.Available = row.Status.DesiredNumberScheduled, row.Status.NumberReady, row.Status.NumberAvailable
		default:
			return nil, errors.New("工作负载类型不受支持")
		}
		if w.Name == "" || w.Namespace == "" {
			return nil, errors.New("工作负载缺失身份")
		}
		result = append(result, w)
	}
	return result, nil
}

// Logs 只读有界日志：tail 默认200、上限2000，字节上限128KiB。
// follow 由调用方按间隔重复拉取同一 tail 窗口实现，不在接入机上挂起 kubectl logs -f。
// container 空时由 kubectl 默认选择；指定时校验名称；previous 显式控制上次实例。
// 通道、参数或 kubectl 错误向上传递，不吞掉 stderr 错误。
func (s *Service) Logs(ctx context.Context, id uint, namespace, name, container string, tail int, previous bool) (string, error) {
	if err := names(namespace, name); err != nil {
		return "", err
	}
	if container != "" {
		if err := names(container); err != nil {
			return "", err
		}
	}
	if tail <= 0 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}
	c, err := s.cluster(ctx, id)
	if err != nil {
		return "", err
	}
	agentID, _, err := s.access(ctx, c, true)
	if err != nil {
		return "", err
	}
	args := []string{"logs", "--namespace", namespace, name, "--tail=" + strconv.Itoa(tail),
		"--limit-bytes=" + strconv.Itoa(maxLogBytes), "--previous=" + strconv.FormatBool(previous)}
	if container != "" {
		args = append(args, "--container", container)
	}
	out, _, err := s.clusterExec(ctx, c, agentID, kubectl(c, args...), true, readTimeout)
	if len(out) > maxLogBytes {
		out = strings.ToValidUTF8(out[:maxLogBytes], "")
	}
	return out, err
}

// AgentView 汇总展示关联；任何集群读取失败保留 errors，全部失败返回错误。
// 不会把 IP/hostname 关联作为 reset 授权依据。
func (s *Service) AgentView(ctx context.Context, agentID string) (*AgentView, error) {
	if !agentPattern.MatchString(agentID) {
		return nil, apperr.Invalid("Agent 标识无效")
	}
	clusters, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	view := &AgentView{Clusters: []AgentCluster{}}
	succeeded := 0
	for _, c := range clusters {
		nodes, err := s.Nodes(ctx, c.ID)
		if err != nil {
			view.Errors = append(view.Errors, fmt.Sprintf("%s: %s", c.Name, apperr.MessageOf(err, "Kubernetes 节点读取失败")))
			continue
		}
		succeeded++
		for _, n := range nodes {
			if n.AgentID != agentID {
				continue
			}
			pods, err := s.Pods(ctx, c.ID, "")
			if err != nil {
				view.Errors = append(view.Errors, fmt.Sprintf("%s: %s", c.Name, apperr.MessageOf(err, "Kubernetes Pod 读取失败")))
				continue
			}
			local := []Pod{}
			for _, pod := range pods {
				if pod.NodeName == n.Name {
					local = append(local, pod)
				}
			}
			view.Clusters = append(view.Clusters, AgentCluster{ClusterID: c.ID, ClusterName: c.Name, Node: n, Pods: local})
		}
	}
	view.Available = len(view.Clusters) > 0
	if len(clusters) > 0 && succeeded == 0 {
		return view, errors.New("所有 Kubernetes 接入机读取失败")
	}
	return view, nil
}
