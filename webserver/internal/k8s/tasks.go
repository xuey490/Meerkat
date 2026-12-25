package k8s

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/apperr"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// StartJoin 持久化 worker 加入任务并在服务生命周期内后台运行；相同活动请求返回原任务。
// targetAgentID 必须显式指定 Linux Agent；actorID 仅作审计归属，不代表已通过权限检查。
// 调用前 API 须鉴权；参数/并发/数据库错误返回非 nil，不执行任意用户命令。
func (s *Service) StartJoin(ctx context.Context, id uint, targetAgentID string, actorID uint) (*Operation, error) {
	return s.start(ctx, id, "join", "", targetAgentID, actorID, false)
}

// StartRemove 持久化移除任务：drain → delete Node → reset；同请求幂等复用活动任务。
// nodeName 和 targetAgentID 均须明确指定，实时 UUID 必须唯一匹配且不得为控制面/接入机。
// deleteEmptyDirData 默认 false；返回参数、并发或数据库错误，后台失败写入任务。
func (s *Service) StartRemove(ctx context.Context, id uint, nodeName, targetAgentID string, actorID uint, deleteEmptyDirData bool) (*Operation, error) {
	if err := names(nodeName); err != nil {
		return nil, err
	}
	return s.start(ctx, id, "remove", nodeName, targetAgentID, actorID, deleteEmptyDirData)
}

// start 原子预留集群/目标唯一锁，提交后启动一次 worker，不重放已持久化任务。
func (s *Service) start(ctx context.Context, id uint, kind, nodeName, targetAgentID string, actorID uint, deleteData bool) (*Operation, error) {
	if _, err := s.agent(ctx, targetAgentID); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, apperr.Unavailable("Kubernetes 服务已关闭", nil)
	}
	var op Operation
	var c Cluster
	created := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&c, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperr.NotFound("集群不存在")
			}
			return err
		}
		if targetAgentID == c.AccessAgentID || targetAgentID == c.BackupAccessAgentID {
			return apperr.Forbidden("目标不能是主/备用接入 Agent")
		}
		lookup := tx.Where("active_cluster = ? OR active_target = ?", id, targetAgentID).Take(&op).Error
		if lookup == nil {
			if op.ClusterID == id && op.Kind == kind && op.TargetAgentID == targetAgentID &&
				(kind == "join" || op.NodeName == nodeName) && op.DeleteEmptyDirData == deleteData {
				return nil
			}
			return apperr.Conflict("集群或目标已有活动/未知任务，禁止并发和重复变更")
		}
		if !errors.Is(lookup, gorm.ErrRecordNotFound) {
			return lookup
		}
		if s.executor == nil {
			return apperr.Unavailable("远程执行器未配置", nil)
		}
		osType, err := s.executor.AgentOSContext(ctx, c.AccessAgentID)
		if err != nil {
			return apperr.Unavailable("无法确认接入机操作系统", err)
		}
		if osType != "linux" {
			return apperr.Invalid("kubeadm 加入/移出剧本须使用 Linux 接入机；Windows 接入机可执行状态、日志和 kubectl 运维")
		}
		op = Operation{ClusterID: id, Kind: kind, NodeName: nodeName, TargetAgentID: targetAgentID,
			ActorID: actorID, DeleteEmptyDirData: deleteData, Status: "pending", Step: "queued",
			Owner: s.owner, ActiveCluster: &id, ActiveTarget: &targetAgentID,
			LeaseUntil: time.Now().UTC().Add(12 * time.Minute)}
		if err := tx.Create(&op).Error; err != nil {
			// ActiveTarget 的 DB 唯一约束覆盖两个集群同时抢同一主机的情况。
			return apperr.Wrap(apperr.KindConflict, "创建任务失败，集群或目标可能已被占用", err)
		}
		created = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	result := op // 返回值不与 worker 共享可变内存。
	if created {
		s.wg.Add(1)
		go s.worker(c, op)
	}
	return &result, nil
}

// Operation 返回指定集群的一条任务，过期 running/pending 先标为 unknown；不存在返回 NotFound。
func (s *Service) Operation(ctx context.Context, clusterID, operationID uint) (*Operation, error) {
	db := s.db.WithContext(ctx)
	if err := s.expire(db); err != nil {
		return nil, err
	}
	var op Operation
	err := db.Where("cluster_id = ? AND id = ?", clusterID, operationID).Take(&op).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = apperr.NotFound("集群任务不存在")
	}
	return &op, err
}

// Operations 返回集群最近100条任务，便于重新打开页面后查找未知/活动检查点。
// ctx 控制 DB 查询；集群不存在、任务过期更新或查询失败时返回错误。
func (s *Service) Operations(ctx context.Context, clusterID uint) ([]Operation, error) {
	if _, err := s.cluster(ctx, clusterID); err != nil {
		return nil, err
	}
	db := s.db.WithContext(ctx)
	if err := s.expire(db); err != nil {
		return nil, err
	}
	rows := []Operation{}
	err := db.Where("cluster_id = ?", clusterID).Order("id DESC").Limit(100).Find(&rows).Error
	return rows, err
}

// checkpoint 在每个外部步骤之前/之后持久化并续租；CAS 失败立即停止，禁止继续变更。
func (s *Service) checkpoint(op *Operation, step, message string) error {
	op.Step, op.Status = step, "running"
	op.Output = redact(op.Output + step + ": " + message + "\n")
	op.LeaseUntil = time.Now().UTC().Add(12 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := s.db.WithContext(ctx).Model(&Operation{}).Where("id = ? AND owner = ? AND status IN ?", op.ID, s.owner, []string{"pending", "running"}).
		Updates(map[string]any{"step": op.Step, "status": op.Status, "output": op.Output,
			"lease_until": op.LeaseUntil, "target_uuid": op.TargetUUID, "node_name": op.NodeName, "node_uid": op.NodeUID})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return apperr.Conflict("任务检查点所有权已丢失；停止执行")
	}
	return nil
}

// finish 写入终态；只有明确 succeeded/failed 才释放锁，unknown 须人工发起只读核对。
// 返回数据库或 CAS 错误，写入失败时保留原始锁以避免重复变更。
func (s *Service) finish(op *Operation, status string, failure error) error {
	message := ""
	if failure != nil {
		message = redact(failure.Error())
	}
	updates := map[string]any{"status": status, "error": message, "output": redact(op.Output)}
	if status == "succeeded" || status == "failed" {
		updates["active_cluster"], updates["active_target"] = nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := s.db.WithContext(ctx).Model(&Operation{}).Where("id = ? AND owner = ? AND status IN ?", op.ID, s.owner, []string{"pending", "running"}).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return apperr.Conflict("任务终态未写入；保留锁并等待核对")
	}
	return nil
}

// worker 仅运行本次新建任务；进程重启不会从不确定的变更步骤自动恢复。
func (s *Service) worker(c Cluster, op Operation) {
	defer s.wg.Done()
	ctx, cancel := context.WithTimeout(s.ctx, 35*time.Minute)
	defer cancel()
	attempted := false
	err := s.checkpoint(&op, "preflight", "检查 Linux、集群身份和目标主机")
	if err == nil {
		if op.Kind == "join" {
			err = s.join(ctx, &c, &op, &attempted)
		} else {
			err = s.remove(ctx, &c, &op, &attempted)
		}
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	status := "succeeded"
	if err != nil {
		status = "failed"
		if attempted || errors.Is(err, ErrUncertain) {
			status = "unknown"
		}
	}
	if finishErr := s.finish(&op, status, err); finishErr != nil {
		// 保留 running 检查点和唯一锁，租约到期由 Operation/Migrate 转 unknown。
		// 不执行任何补偿/重试；调用方读取任务即可发现失去结果。
		return
	}
}

// targetPreflight 校验固定本机前置条件，不安装软件、不修改目标文件。
func (s *Service) targetPreflight(ctx context.Context, target string, joining bool) (string, error) {
	if _, err := s.agent(ctx, target); err != nil {
		return "", err
	}
	script := "command -v kubeadm >/dev/null && command -v kubelet >/dev/null && test ! -e /etc/kubernetes/admin.conf && test ! -e /etc/kubernetes/manifests/kube-apiserver.yaml"
	if joining {
		script += " && test ! -e /etc/kubernetes/kubelet.conf"
	} else {
		script += " && command -v systemctl >/dev/null && test -d /run/systemd/system"
	}
	if _, _, err := s.execOn(ctx, target, []string{"sh", "-c", script}, true, false, readTimeout, nil); err != nil {
		return "", fmt.Errorf("目标前置检查失败（已有集群/控制面配置、缺少 kubeadm/kubelet，或移出目标不使用 systemd）: %w", err)
	}
	return s.hostUUID(ctx, target)
}

// join 按预检、token、join、Ready 步骤推进；attempted 在首次变更前设置，错误不重试。
func (s *Service) join(ctx context.Context, c *Cluster, op *Operation, attempted *bool) error {
	access, _, err := s.access(ctx, c, false)
	if err != nil {
		return err
	}
	if c.KubeconfigPath == "" {
		return apperr.Invalid("加入节点必须指定 kubeconfig 绝对路径，不能依赖 kubeadm/kubectl 不同默认配置")
	}
	targetUUID, err := s.targetPreflight(ctx, op.TargetAgentID, true)
	if err != nil {
		return err
	}
	host, _, err := s.execOn(ctx, op.TargetAgentID, []string{"hostname"}, true, false, readTimeout, nil)
	if err != nil {
		return err
	}
	op.NodeName = strings.TrimSpace(host)
	if err := names(op.NodeName); err != nil {
		return err
	}
	op.TargetUUID = targetUUID
	nodes, err := s.readNodes(ctx, c, access)
	if err != nil {
		return err
	}
	for _, n := range nodes {
		if n.Name == op.NodeName || strings.EqualFold(n.SystemUUID, targetUUID) {
			return apperr.Conflict("目标名称或 UUID 已存在于集群，禁止再次 join")
		}
	}
	// kubeadm 不支持 --context；必须先验证文件 current-context 与登记 context 一致。
	if c.ContextName != "" {
		out, _, err := s.execOn(ctx, access, kubectl(c, "config", "current-context"), true, false, readTimeout, nil)
		if err != nil {
			return err
		}
		if strings.TrimSpace(out) != c.ContextName {
			return apperr.Conflict("kubeadm 使用文件 current-context，必须与登记 context 相同")
		}
	}
	if err := s.checkpoint(op, "preflight_done", "目标未加入集群，具备 kubeadm/kubelet"); err != nil {
		return err
	}
	if err := s.checkpoint(op, "token_create", "生成10分钟有效的 worker bootstrap token；不持久化 token"); err != nil {
		return err
	}
	if _, _, err := s.identity(ctx, c, access, false); err != nil {
		return err
	}
	*attempted = true
	out, _, err := s.exec(ctx, access, []string{"kubeadm", "token", "create", "--ttl=10m", "--print-join-command", "--kubeconfig=" + c.KubeconfigPath}, false, readTimeout)
	if err != nil {
		return err
	}
	args, err := parseJoin(out)
	if err != nil {
		return err
	}
	if err := s.checkpoint(op, "token_create_done", "已验证 endpoint/token/CA hash，敏感值仅留内存"); err != nil {
		return err
	}
	recheckUUID, err := s.targetPreflight(ctx, op.TargetAgentID, true)
	if err != nil {
		return err
	}
	if recheckUUID != op.TargetUUID {
		return apperr.Conflict("join 前目标实时 UUID 发生变化")
	}
	if err := s.checkpoint(op, "join", "开始一次 worker join，不允许 SSH 重试"); err != nil {
		return err
	}
	args = append(args, "--node-name", op.NodeName)
	if _, _, err := s.exec(ctx, op.TargetAgentID, args, false, longTimeout); err != nil {
		return err
	}
	if err := s.checkpoint(op, "join_done", "kubeadm join 已返回成功，等待节点 Ready"); err != nil {
		return err
	}
	return s.waitReady(ctx, c, op, access)
}

// waitReady 有界轮询新节点，要求名称、UUID 唯一匹配且不是控制面；失败不再次 join。
func (s *Service) waitReady(ctx context.Context, c *Cluster, op *Operation, access string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		if err := s.checkpoint(op, "wait_ready", "只读核对新节点 Ready"); err != nil {
			return err
		}
		nodes, err := s.readNodes(ctx, c, access)
		if err != nil {
			return err
		}
		for _, node := range nodes {
			if node.Name == op.NodeName {
				match, err := matchWorker(nodes, op.NodeName, op.TargetUUID, "")
				if err != nil {
					return err
				}
				if match.Ready == "True" {
					op.NodeUID = match.UID
					return s.checkpoint(op, "ready", "已确认 worker UUID、Node UID 和 Ready=True")
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// verifyRemove 重新核对目标、Node UID、硬件 UUID 和接入主机身份，避免 IP/名称猜测 reset。
func (s *Service) verifyRemove(ctx context.Context, c *Cluster, op *Operation, access string) error {
	targetUUID, err := s.targetPreflight(ctx, op.TargetAgentID, false)
	if err != nil {
		return err
	}
	if op.TargetUUID != "" && !strings.EqualFold(op.TargetUUID, targetUUID) {
		return apperr.Conflict("目标实时 UUID 已变化")
	}
	nodes, err := s.readNodes(ctx, c, access)
	if err != nil {
		return err
	}
	match, err := matchWorker(nodes, op.NodeName, targetUUID, op.NodeUID)
	if err != nil {
		return err
	}
	for _, accessAgent := range []string{c.AccessAgentID, c.BackupAccessAgentID} {
		if accessAgent == "" {
			continue
		}
		id, err := s.hostUUID(ctx, accessAgent)
		if err != nil {
			return fmt.Errorf("无法排除目标是接入主机，停止移除: %w", err)
		}
		if strings.EqualFold(id, targetUUID) {
			return apperr.Forbidden("不能移除主/备用接入主机（硬件 UUID 相同）")
		}
	}
	op.TargetUUID, op.NodeUID = targetUUID, match.UID
	return nil
}

// remove 逐步执行 drain/delete/reset；每次变更前后落检查点，失败立即停止。
func (s *Service) remove(ctx context.Context, c *Cluster, op *Operation, attempted *bool) error {
	access, _, err := s.access(ctx, c, false)
	if err != nil {
		return err
	}
	if err := s.verifyRemove(ctx, c, op, access); err != nil {
		return err
	}
	if _, _, err := s.identity(ctx, c, access, false); err != nil {
		return err
	}
	if err := s.checkpoint(op, "preflight_done", "显式目标 UUID 唯一匹配 worker；已排除主/备用接入机"); err != nil {
		return err
	}
	if err := s.checkpoint(op, "drain", "尊重 PDB；不使用 force；emptyDir 仅由显式选项决定"); err != nil {
		return err
	}
	*attempted = true
	if _, _, err := s.clusterExec(ctx, c, access, kubectl(c, drainArgs(op.NodeName, op.DeleteEmptyDirData)...), false, longTimeout); err != nil {
		return err
	}
	if err := s.checkpoint(op, "drain_done", "drain 已返回成功"); err != nil {
		return err
	}
	if _, _, err := s.identity(ctx, c, access, false); err != nil {
		return err
	}
	if err := s.verifyRemove(ctx, c, op, access); err != nil {
		return err
	}
	if err := s.checkpoint(op, "stop_kubelet", "停止已核对 worker 的 kubelet，防止删除 Node 后自动重新注册"); err != nil {
		return err
	}
	if err := s.stopWorkerKubelet(ctx, op.TargetAgentID); err != nil {
		return err
	}
	if err := s.checkpoint(op, "stop_kubelet_done", "kubelet 已停止；后续失败保持停止，须人工核对恢复"); err != nil {
		return err
	}
	if err := s.checkpoint(op, "delete_node", "删除已匹配的 Node 对象"); err != nil {
		return err
	}
	if _, _, err := s.clusterExec(ctx, c, access, kubectl(c, "delete", "node", op.NodeName, "--wait=true", "--timeout=20s"), false, readTimeout); err != nil {
		return err
	}
	if err := s.checkpoint(op, "delete_node_done", "已删除 Node；本机 reset 尚未执行"); err != nil {
		return err
	}
	nodes, err := s.readNodes(ctx, c, access)
	if err != nil {
		return err
	}
	for _, node := range nodes {
		if node.Name == op.NodeName || strings.EqualFold(node.SystemUUID, op.TargetUUID) {
			return apperr.Conflict("删除后 Node 仍存在或被重建，禁止 reset")
		}
	}
	actualUUID, err := s.targetPreflight(ctx, op.TargetAgentID, false)
	if err != nil {
		return err
	}
	if actualUUID != op.TargetUUID {
		return apperr.Conflict("reset 前目标硬件身份发生变化")
	}
	if err := s.checkpoint(op, "reset", "仅在显式目标执行一次 kubeadm reset"); err != nil {
		return err
	}
	if _, _, err := s.exec(ctx, op.TargetAgentID, []string{"kubeadm", "reset", "-f"}, false, longTimeout); err != nil {
		return err
	}
	if err := s.checkpoint(op, "reset_done", "kubeadm reset 返回成功；核对最终状态"); err != nil {
		return err
	}
	return s.verifyRemoved(ctx, c, op, access)
}

// verifyRemoved 只读检查 Node 消失和 kubelet.conf 删除，无法证明即报错，绝不重复 reset。
func (s *Service) verifyRemoved(ctx context.Context, c *Cluster, op *Operation, access string) error {
	id, err := s.hostUUID(ctx, op.TargetAgentID)
	if err != nil {
		return err
	}
	if id != op.TargetUUID {
		return apperr.Conflict("目标 UUID 发生变化")
	}
	nodes, err := s.readNodes(ctx, c, access)
	if err != nil {
		return err
	}
	for _, n := range nodes {
		if n.Name == op.NodeName || strings.EqualFold(n.SystemUUID, op.TargetUUID) {
			return apperr.Conflict("集群中仍存在目标节点")
		}
	}
	_, _, err = s.execOn(ctx, op.TargetAgentID, []string{"sh", "-c", "test ! -e /etc/kubernetes/kubelet.conf && test ! -e /etc/kubernetes/admin.conf && test ! -e /etc/kubernetes/manifests/kube-apiserver.yaml"}, true, false, readTimeout, nil)
	return err
}

// ReconcileOperation 仅对 unknown join/remove 做显式只读核对，不执行任何变更或重试。
// 仅在全部后置条件可证明时转 succeeded 并解锁；否则返回冲突/读取错误且保留 unknown。
// 其它变更的未知结果须运维自行核实，不能由此方法猜测成功。
func (s *Service) ReconcileOperation(ctx context.Context, clusterID, operationID uint) (*Operation, error) {
	op, err := s.Operation(ctx, clusterID, operationID)
	if err != nil {
		return nil, err
	}
	if op.Status != "unknown" || op.LeaseUntil.After(time.Now().UTC()) {
		return op, apperr.Conflict("只有 unknown 且原执行租约结束的任务可核对并解锁")
	}
	if op.TargetUUID == "" || op.NodeName == "" || (op.Kind != "join" && op.Kind != "remove") {
		return op, apperr.Conflict("缺少可证明的节点检查点；请人工核对远端后使用 ResolveOperation，不可自动重试")
	}
	c, err := s.cluster(ctx, clusterID)
	if err != nil {
		return op, err
	}
	access, _, err := s.access(ctx, c, true)
	if err != nil {
		return op, err
	}
	if op.Kind == "join" {
		id, err := s.hostUUID(ctx, op.TargetAgentID)
		if err != nil {
			return op, err
		}
		if id != op.TargetUUID {
			return op, apperr.Conflict("目标硬件 UUID 已变化")
		}
		nodes, err := s.readNodes(ctx, c, access)
		if err != nil {
			return op, err
		}
		match, err := matchWorker(nodes, op.NodeName, op.TargetUUID, op.NodeUID)
		if err != nil {
			return op, err
		}
		if match.Ready != "True" {
			return op, apperr.Conflict("目标 worker 尚未 Ready")
		}
	} else if err := s.verifyRemoved(ctx, c, op, access); err != nil {
		return op, err
	}
	result := s.db.WithContext(ctx).Model(&Operation{}).Where("id = ? AND cluster_id = ? AND status = ? AND lease_until <= ?", operationID, clusterID, "unknown", time.Now().UTC()).
		Updates(map[string]any{"status": "succeeded", "step": "reconciled", "error": "", "active_cluster": nil,
			"active_target": nil, "output": redact(op.Output + "reconciled: 显式只读核对已证实全部后置条件\n")})
	if result.Error != nil {
		return op, result.Error
	}
	if result.RowsAffected != 1 {
		return op, apperr.Conflict("任务状态已被其它核对操作改变")
	}
	return s.Operation(ctx, clusterID, operationID)
}

// ResolveOperation 在人工核对后显式结束 unknown 任务，绝不把未知结果标成成功。
// actorID 和 note 记录核对责任人/结论；必须等待原执行租约结束，避免仍在运行的命令被重试。
// 仅写 DB，不运行远程命令；需由 API 以 admin 权限单独暴露，错误时保留锁。
func (s *Service) ResolveOperation(ctx context.Context, clusterID, operationID, actorID uint, note string) (*Operation, error) {
	note = strings.TrimSpace(note)
	if actorID == 0 || note == "" || !validText(note, 2048) {
		return nil, apperr.Invalid("必须提供核对操作者及有界、非空的核对说明")
	}
	op, err := s.Operation(ctx, clusterID, operationID)
	if err != nil {
		return nil, err
	}
	if op.Status != "unknown" || op.LeaseUntil.After(time.Now().UTC()) {
		return op, apperr.Conflict("任务必须为 unknown 且原执行租约已结束，才能人工解锁")
	}
	message := redact(fmt.Sprintf("人工核对结束（非自动确认成功），actor=%d: %s", actorID, note))
	result := s.db.WithContext(ctx).Model(&Operation{}).
		Where("id = ? AND cluster_id = ? AND status = ? AND lease_until <= ?", operationID, clusterID, "unknown", time.Now().UTC()).
		Updates(map[string]any{"status": "failed", "error": message, "active_cluster": nil, "active_target": nil,
			"output": redact(op.Output + "resolved: " + message + "\n")})
	if result.Error != nil {
		return op, result.Error
	}
	if result.RowsAffected != 1 {
		return op, apperr.Conflict("任务已被其它核对操作改变")
	}
	return s.Operation(ctx, clusterID, operationID)
}

// AcknowledgeOperation 是人工核对入口，与 ResolveOperation 的失败终态和租约约束相同。
// 参数为集群/任务/核对操作者及说明；返回数据库、参数或冲突错误，不运行远程命令。
func (s *Service) AcknowledgeOperation(ctx context.Context, clusterID, operationID, actorID uint, note string) (*Operation, error) {
	return s.ResolveOperation(ctx, clusterID, operationID, actorID, note)
}
