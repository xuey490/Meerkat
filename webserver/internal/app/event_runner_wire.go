// 事件自主处置 Runner 的装配适配：把 ai.Service 的事件处置能力嫁接到
// eventcenter.Engine 的 Runner 接口上，并注入响应工具的平台依赖。
//
// 职责边界：ai 包不 import eventcenter（避免反向耦合），这里做双向映射——
// engine.RunRequest → ai.EventIncidentRequest，ai.EventIncidentResult → engine.RunResult；
// 响应工具（隔离/封禁/冻结/截断/快照）经事件中心 Service 的 Do* 方法执行，
// 自动复用动作审计（ec_actions）与急停检查（requireActive）。
package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai"
	"github.com/company/monitor-webserver/internal/eventcenter"
)

// aiEventRunner 把 ai.Service 适配为 eventcenter.Runner。
type aiEventRunner struct {
	app *App
}

// RunIncident 实现 eventcenter.Runner：执行一次事件自主处置。
//
// 参数 Parameters:
//   - ctx (context.Context): 引擎按策略 MaxSeconds 设置的超时上下文。
//   - req (eventcenter.RunRequest): 引擎构造的运行请求。
//
// 返回 Returns:
//   - (eventcenter.RunResult): 运行产物；NoModel/NoRunner 等语义由引擎处理。
//   - err (error): 运行失败（引擎计一次策略失败，进入熔断计数）。
func (r *aiEventRunner) RunIncident(ctx context.Context, req eventcenter.RunRequest) (eventcenter.RunResult, error) {
	in := toAIEventRequest(req)
	out, err := r.app.aiSvc.RunEventIncident(ctx, in)
	res := fromAIEventResult(out)
	return res, err
}

// ResumeIncident 实现 eventcenter.ResumeRunner：人工批准/拒绝后继续挂起的处置。
func (r *aiEventRunner) ResumeIncident(ctx context.Context, req eventcenter.ResumeRequest) (eventcenter.RunResult, error) {
	in := toAIEventRequest(req.RunRequest)
	out, err := r.app.aiSvc.ResumeEventIncident(ctx, in, req.SuspensionState, req.ApprovalID, req.Approved)
	res := fromAIEventResult(out)
	return res, err
}

// toAIEventRequest 把引擎运行请求映射为 AI 层事件处置请求。
func toAIEventRequest(req eventcenter.RunRequest) ai.EventIncidentRequest {
	in := ai.EventIncidentRequest{
		IncidentID:     req.Incident.ID,
		AgentID:        req.Incident.AgentID,
		AgentName:      req.Incident.AgentName,
		Title:          req.Incident.Title,
		Family:         req.Incident.Family,
		Subject:        req.Incident.Subject,
		Mode:           req.Mode,
		Prompt:         req.Prompt,
		AllowedTools:   req.AllowedTools,
		DeniedTools:    req.DeniedTools,
		AutoTools:      req.AutoTools,
		MaxSteps:       req.MaxSteps,
		MaxSeconds:     req.MaxSeconds,
		MaxWrites:      req.MaxWrites,
		MaxTokens:      req.MaxTokens,
		RelatedChanges: req.RelatedChanges,
	}
	for _, s := range req.Signals {
		in.Signals = append(in.Signals, ai.EventSignal{
			Kind: s.Kind, Severity: s.Severity, Subject: s.Subject,
			Message: s.Message, Evidence: s.Evidence, ObservedAt: s.ObservedAt,
		})
	}
	return in
}

// fromAIEventResult 把 AI 层事件处置结果映射回引擎结果。
func fromAIEventResult(out ai.EventIncidentResult) eventcenter.RunResult {
	return eventcenter.RunResult{
		SessionID:       out.SessionID,
		Summary:         out.Summary,
		Steps:           out.Steps,
		Tools:           out.Tools,
		Writes:          out.Writes,
		Tokens:          out.Tokens,
		ReportRel:       out.ReportRel,
		Skipped:         out.Skipped,
		Suspended:       out.Suspended,
		ApprovalID:      out.ApprovalID,
		SuspensionState: out.SuspensionState,
		BudgetExceeded:  out.BudgetExceeded,
		NoModel:         out.NoModel,
	}
}

// wireEventRunner 装配事件自主处置 Runner：注入响应工具依赖并挂到引擎。
func (a *App) wireEventRunner() {
	if a.eventCenter == nil || a.aiSvc == nil {
		return
	}
	const aiOperator = "ai-runner"
	a.aiSvc.WireEventRunner(ai.EventRunnerDeps{
		QuarantineFile: func(_ context.Context, incidentID, path, reason string) (string, error) {
			item, err := a.eventCenter.DoQuarantine(incidentID, path, reason, aiOperator)
			if err != nil {
				return "", err
			}
			return "已隔离 → " + item.StoredPath + "（可用 restore_quarantine 还原）", nil
		},
		RestoreQuarantine: func(_ context.Context, incidentID string) (string, error) {
			var item eventcenter.QuarantineItem
			if err := a.eventCenter.DB().Where("incident_id = ? AND restored_at IS NULL", incidentID).
				Order("id DESC").First(&item).Error; err != nil {
				return "", fmt.Errorf("该事件没有可还原的隔离记录")
			}
			if _, err := a.eventCenter.UndoQuarantine(item.ID, aiOperator); err != nil {
				return "", err
			}
			return "已还原 → " + item.OriginalPath, nil
		},
		FreezeProcess: func(_ context.Context, incidentID, pattern string) (string, error) {
			return a.eventCenter.DoFreeze(incidentID, pattern, aiOperator)
		},
		ResumeProcess: func(_ context.Context, incidentID, pattern string) (string, error) {
			return a.eventCenter.DoResume(incidentID, pattern, aiOperator)
		},
		BlockIP: func(_ context.Context, incidentID, ip, reason string) (string, error) {
			rec, err := a.eventCenter.DoBlockIP(incidentID, ip, reason, aiOperator, time.Hour)
			if err != nil {
				return "", err
			}
			return "已封禁 " + rec.IP + "，" + time.Until(rec.ExpiresAt).Round(time.Second).String() + " 后自动解封", nil
		},
		UnblockIP: func(_ context.Context, incidentID, ip string) (string, error) {
			var b eventcenter.BlockedIP
			if err := a.eventCenter.DB().Where("incident_id = ? AND ip = ? AND released_at IS NULL", incidentID, ip).
				Order("id DESC").First(&b).Error; err != nil {
				return "", fmt.Errorf("该事件没有 %s 的封禁记录", ip)
			}
			if _, err := a.eventCenter.UndoBlock(b.ID, aiOperator); err != nil {
				return "", err
			}
			return "已解封 " + ip, nil
		},
		TruncateLog: func(_ context.Context, incidentID, path string, lines int) (string, error) {
			return truncateLogViaExec(a.eventCenter, incidentID, path, lines, aiOperator)
		},
		SnapshotPath: func(_ context.Context, incidentID, path string) (string, error) {
			return snapshotPathViaExec(a.eventCenter, incidentID, path, aiOperator)
		},
		RestoreSnapshot: func(_ context.Context, incidentID, archive string) (string, error) {
			return restoreSnapshotViaExec(a.eventCenter, incidentID, archive, aiOperator)
		},
		RunCommand: func(_ context.Context, agentID, command string) (string, error) {
			if a.eventCenter.Exec == nil {
				return "", fmt.Errorf("SSH 处置通道不可用")
			}
			res, err := a.eventCenter.Exec.Run(agentID, command)
			if err != nil {
				return "", err
			}
			return res.Output, nil
		},
		CheckTokenBudget: func(policyMaxTokens int) (bool, string) {
			limit := a.eventCenter.TokenDailyLimit()
			if limit <= 0 {
				return true, ""
			}
			used := a.eventCenter.TokenUsageToday()
			if used >= int64(limit) {
				return false, fmt.Sprintf("今日自主处置已消耗 %d tokens，达到日配额 %d", used, limit)
			}
			return true, ""
		},
	})
	a.eventCenter.SetRunner(&aiEventRunner{app: a})
}

// truncateLogViaExec 备份后把远端日志截断到最后 N 行（cat 回写保持 inode，
// 对齐 OpsMini truncate_log 语义）。
//
// 参数 Parameters:
//   - ec (*eventcenter.Service): 事件中心服务（取执行通道并留审计）。
//   - incidentID (string): 事件 ID（审计归属）。
//   - path (string): 远端日志绝对路径。
//   - lines (int): 保留的末尾行数。
//   - operator (string): 审计操作者。
//
// 返回 Returns:
//   - (string): 执行结果摘要。
//   - err (error): 通道不可用或执行失败时返回非 nil。
func truncateLogViaExec(ec *eventcenter.Service, incidentID, path string, lines int, operator string) (string, error) {
	if ec.Exec == nil {
		return "", fmt.Errorf("SSH 处置通道不可用")
	}
	if lines <= 0 || lines > 100000 {
		lines = 1000
	}
	var inc eventcenter.Incident
	ec.DB().First(&inc, "id = ?", incidentID)
	if inc.AgentID == "" {
		return "", fmt.Errorf("事件缺少主机信息，无法定位处置目标")
	}
	backup := fmt.Sprintf("%s.bak-%s", path, time.Now().Format("20060102-150405"))
	cmd := fmt.Sprintf("cp -p %s %s && tail -n %d %s > %s.tmp && cat %s.tmp > %s && rm -f %s.tmp",
		path, backup, lines, path, path, path, path, path)
	res, err := ec.Exec.Run(inc.AgentID, cmd)
	if err != nil {
		ec.RecordToolAction(inc, "truncate_log", path, "high", false, err.Error(), operator)
		return "", err
	}
	detail := fmt.Sprintf("已备份到 %s 并截断为最后 %d 行", backup, lines)
	ec.RecordToolAction(inc, "truncate_log", path, "high", true, detail, operator)
	_ = res
	return detail, nil
}

// snapshotRoot 是远端快照归档的根目录（restore_snapshot 只接受其下的路径）。
const snapshotRoot = "/var/tmp/meerkat-snap"

// snapshotPathViaExec 在远端把一个文件复制到快照目录（可回滚，对齐 OpsMini
// snapshot_path 的文件语义），并用旁路 .orig 文件记录原路径供 restore 还原。
//
// 参数 Parameters:
//   - ec (*eventcenter.Service): 事件中心服务。
//   - incidentID (string): 事件 ID。
//   - path (string): 远端文件绝对路径。
//   - operator (string): 审计操作者。
//
// 返回 Returns:
//   - (string): 快照位置摘要（含 archive 路径，restore_snapshot 需要它）。
//   - err (error): 通道不可用或执行失败时返回非 nil。
func snapshotPathViaExec(ec *eventcenter.Service, incidentID, path string, operator string) (string, error) {
	if ec.Exec == nil {
		return "", fmt.Errorf("SSH 处置通道不可用")
	}
	if !safeSnapshotPath(path) {
		return "", fmt.Errorf("path 必须是合法的绝对路径")
	}
	var inc eventcenter.Incident
	ec.DB().First(&inc, "id = ?", incidentID)
	if inc.AgentID == "" {
		return "", fmt.Errorf("事件缺少主机信息，无法定位处置目标")
	}
	base := escapeSnapshotToken(baseName(path))
	archive := fmt.Sprintf("%s/%s-%s-%s", snapshotRoot, sanitizePathToken(incidentID), base,
		time.Now().Format("20060102-150405"))
	// mkdir -p 快照目录；复制保留属性；旁路记录原路径（restore 用）。
	cmd := fmt.Sprintf(
		"mkdir -p %s && cp -p %s %s && printf '%%s' %s > %s.orig && ls -lh %s | awk '{print $5}'",
		snapshotRoot, path, archive, path, archive, archive)
	res, err := ec.Exec.Run(inc.AgentID, cmd)
	if err != nil {
		ec.RecordToolAction(inc, "snapshot_path", path, "low", false, err.Error(), operator)
		return "", err
	}
	detail := "已快照 " + path + " → " + archive + "（大小 " + res.Output +
		"）；修改失败可用 restore_snapshot 回滚"
	ec.RecordToolAction(inc, "snapshot_path", path, "low", true, detail, operator)
	return detail, nil
}

// restoreSnapshotViaExec 把远端文件回滚到快照版本（对齐 OpsMini restore_snapshot）：
// 从旁路 .orig 读取原路径，cp 回去。
//
// 参数 Parameters:
//   - ec (*eventcenter.Service): 事件中心服务。
//   - incidentID (string): 事件 ID。
//   - archive (string): snapshot_path 返回的归档路径。
//   - operator (string): 审计操作者。
//
// 返回 Returns:
//   - (string): 还原结果摘要。
//   - err (error): 路径非法或执行失败时返回非 nil。
func restoreSnapshotViaExec(ec *eventcenter.Service, incidentID, archive, operator string) (string, error) {
	if ec.Exec == nil {
		return "", fmt.Errorf("SSH 处置通道不可用")
	}
	// 归档路径必须是平台快照目录下的普通路径（防模型乱指）。
	if !safeSnapshotPath(archive) || !strings.HasPrefix(archive, snapshotRoot+"/") ||
		strings.HasSuffix(archive, ".orig") {
		return "", fmt.Errorf("archive 必须是 snapshot_path 返回的快照路径")
	}
	var inc eventcenter.Incident
	ec.DB().First(&inc, "id = ?", incidentID)
	if inc.AgentID == "" {
		return "", fmt.Errorf("事件缺少主机信息，无法定位处置目标")
	}
	// orig 路径来自远端旁路文件，读出后再校验一次字符集（防间接注入）。
	cmd := fmt.Sprintf("cat %s.orig 2>/dev/null", archive)
	probe, err := ec.Exec.Run(inc.AgentID, cmd)
	if err != nil {
		return "", fmt.Errorf("读取快照原路径失败: %w", err)
	}
	orig := strings.TrimSpace(probe.Output)
	if !safeSnapshotPath(orig) {
		return "", fmt.Errorf("快照原路径非法或已丢失")
	}
	res, err := ec.Exec.Run(inc.AgentID,
		fmt.Sprintf("cp -p %s %s && echo RESTORED", archive, orig))
	detail := "已回滚 " + orig
	if err != nil || !strings.Contains(res.Output, "RESTORED") {
		msg := "回滚失败"
		if err != nil {
			msg = "回滚失败: " + err.Error()
		}
		ec.RecordToolAction(inc, "restore_snapshot", orig, "low", false, msg, operator)
		return "", fmt.Errorf("%s", msg)
	}
	ec.RecordToolAction(inc, "restore_snapshot", orig, "low", true, detail, operator)
	return detail, nil
}

// safeSnapshotPath 校验快照相关路径的字符集（白名单，拒绝注入）。
func safeSnapshotPath(p string) bool {
	p = strings.TrimSpace(p)
	if !strings.HasPrefix(p, "/") || len(p) > 512 || strings.Contains(p, "..") {
		return false
	}
	for _, r := range p {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '/', r == '.', r == '_', r == '-', r == ':':
		default:
			return false
		}
	}
	return true
}

// sanitizePathToken 清洗事件 ID 里的非安全字符（归档文件名用）。
func sanitizePathToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "incident"
	}
	return b.String()
}

// baseName 取路径末段（快照文件名用）。
func baseName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 && i+1 < len(p) {
		return p[i+1:]
	}
	return p
}

// escapeSnapshotToken 清洗文件名片段（保留常见安全字符）。
func escapeSnapshotToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "file"
	}
	if len(b.String()) > 96 {
		return b.String()[:96]
	}
	return b.String()
}
