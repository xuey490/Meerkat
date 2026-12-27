package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/tools"
)

// registerK8sTools 把 Kubernetes 只读查询挂到平台 MCP / 无人值守工具表。
// 变更仍走页面上的权限、审批和持久任务，不在这里开放任意 kubectl。
func registerK8sTools(registry *tools.Registry, orch *chatOrchestrator) {
	k8sOrUnavailable := func() error {
		if orch.deps.K8s == nil {
			return fmt.Errorf("Kubernetes 服务不可用")
		}
		return nil
	}
	clusterID := func(args json.RawMessage) (uint, error) {
		id, err := strconv.ParseUint(tools.Arg(args, "cluster_id"), 10, 32)
		if err != nil || id == 0 {
			return 0, fmt.Errorf("cluster_id 必须是已登记集群的正整数 ID")
		}
		return uint(id), nil
	}

	registry.Register(tools.Spec{
		Name: "k8s_list_clusters", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "List registered Kubernetes clusters with id, name and access agent.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, func(ctx context.Context, _ json.RawMessage) (string, []llm.Image, error) {
		if err := k8sOrUnavailable(); err != nil {
			return "", nil, err
		}
		rows, err := orch.deps.K8s.List(ctx)
		if err != nil {
			return "", nil, err
		}
		out := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			out = append(out, map[string]any{
				"id": row.ID, "name": row.Name, "accessAgentId": row.AccessAgentID,
				"approvalRequired": row.ApprovalRequired,
			})
		}
		raw, _ := json.Marshal(map[string]any{"clusters": out, "total": len(out)})
		return string(raw), nil, nil
	})

	registry.Register(tools.Spec{
		Name: "k8s_overview", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "Read a registered cluster overview: version, node/pod counts. Requires cluster_id.",
		Schema:      json.RawMessage(`{"type":"object","properties":{"cluster_id":{"type":"string"}},"required":["cluster_id"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if err := k8sOrUnavailable(); err != nil {
			return "", nil, err
		}
		id, err := clusterID(args)
		if err != nil {
			return "", nil, err
		}
		overview, err := orch.deps.K8s.Overview(ctx, id)
		if err != nil {
			return "", nil, err
		}
		raw, _ := json.Marshal(overview)
		return string(raw), nil, nil
	})

	registry.Register(tools.Spec{
		Name: "k8s_nodes", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "List nodes of a registered cluster. Requires cluster_id.",
		Schema:      json.RawMessage(`{"type":"object","properties":{"cluster_id":{"type":"string"}},"required":["cluster_id"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if err := k8sOrUnavailable(); err != nil {
			return "", nil, err
		}
		id, err := clusterID(args)
		if err != nil {
			return "", nil, err
		}
		nodes, err := orch.deps.K8s.Nodes(ctx, id)
		if err != nil {
			return "", nil, err
		}
		raw, _ := json.Marshal(map[string]any{"nodes": nodes, "total": len(nodes)})
		return string(raw), nil, nil
	})

	registry.Register(tools.Spec{
		Name: "k8s_pods", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "List pods of a registered cluster. Requires cluster_id; namespace is optional.",
		Schema:      json.RawMessage(`{"type":"object","properties":{"cluster_id":{"type":"string"},"namespace":{"type":"string"}},"required":["cluster_id"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if err := k8sOrUnavailable(); err != nil {
			return "", nil, err
		}
		id, err := clusterID(args)
		if err != nil {
			return "", nil, err
		}
		pods, err := orch.deps.K8s.Pods(ctx, id, tools.Arg(args, "namespace"))
		if err != nil {
			return "", nil, err
		}
		raw, _ := json.Marshal(map[string]any{"pods": pods, "total": len(pods)})
		return string(raw), nil, nil
	})

	registry.Register(tools.Spec{
		Name: "k8s_logs", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Description: "Read bounded pod logs (tail, no follow stream). Requires cluster_id, namespace and name.",
		Schema:      json.RawMessage(`{"type":"object","properties":{"cluster_id":{"type":"string"},"namespace":{"type":"string"},"name":{"type":"string"},"container":{"type":"string"},"tail":{"type":"integer"}},"required":["cluster_id","namespace","name"],"additionalProperties":false}`),
	}, func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error) {
		if err := k8sOrUnavailable(); err != nil {
			return "", nil, err
		}
		id, err := clusterID(args)
		if err != nil {
			return "", nil, err
		}
		tail := tools.ArgInt(args, "tail", 200)
		logs, err := orch.deps.K8s.Logs(ctx, id, tools.Arg(args, "namespace"), tools.Arg(args, "name"), tools.Arg(args, "container"), tail, false)
		if err != nil {
			return "", nil, err
		}
		raw, _ := json.Marshal(map[string]any{"logs": logs})
		return string(raw), nil, nil
	})
}
