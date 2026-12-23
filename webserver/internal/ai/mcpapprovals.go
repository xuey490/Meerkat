package ai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
)

// newMCPApprovalID 生成对外 MCP 审批记录 ID（前缀 mcp: 与聊天审批区分）。
func newMCPApprovalID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "mcp:" + time.Now().Format("20060102150405.000000000")
	}
	return "mcp:" + hex.EncodeToString(b[:])
}

// bindMCPLevelContext 把一次对外 MCP 调用的 ctx 绑定到当前访问级别周期。
//
// 级别降低时 cancelMCPLevelCalls 会取消旧周期上下文，从而中断所有以更高
// 级别放行的在途调用（含正在等待审批的调用）；返回的 cancel 必须在调用结束时执行。
func (s *Service) bindMCPLevelContext(ctx context.Context) (context.Context, context.CancelFunc) {
	s.mcpLevelMu.Lock()
	if s.mcpLevelCtx == nil {
		s.mcpLevelCtx, s.mcpLevelCancel = context.WithCancel(context.Background())
	}
	levelCtx := s.mcpLevelCtx
	s.mcpLevelMu.Unlock()

	callCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(levelCtx, cancel)
	return callCtx, func() {
		stop()
		cancel()
	}
}

// cancelMCPLevelCalls 在访问级别降低时中断所有在途调用，并开启新的级别周期。
func (s *Service) cancelMCPLevelCalls() {
	s.mcpLevelMu.Lock()
	defer s.mcpLevelMu.Unlock()
	if s.mcpLevelCancel != nil {
		s.mcpLevelCancel()
	}
	s.mcpLevelCtx, s.mcpLevelCancel = context.WithCancel(context.Background())
}

// registerMCPApprovalWaiter 注册等待审批结果的通道。
func (s *Service) registerMCPApprovalWaiter(id string) chan bool {
	ch := make(chan bool, 1)
	s.mcpApprovalMu.Lock()
	if s.mcpApprovals == nil {
		s.mcpApprovals = map[string]chan bool{}
	}
	s.mcpApprovals[id] = ch
	s.mcpApprovalMu.Unlock()
	return ch
}

// unregisterMCPApprovalWaiter 移除等待通道（不存在时忽略）。
func (s *Service) unregisterMCPApprovalWaiter(id string) {
	s.mcpApprovalMu.Lock()
	delete(s.mcpApprovals, id)
	s.mcpApprovalMu.Unlock()
}

// requestMCPApproval 为「询问」级别下的对外 MCP 调用发起人工审批并阻塞等待。
//
// 审批记录落 sa_ai_approvals（RunID 以 mcp: 开头），前端在 MCP 管理页审批；
// 超时默认 10 分钟自动过期，ctx 取消（客户端断开或级别降低）按拒绝处理。
//
// 返回 Returns:
//   - approved (bool): 是否批准。
//   - reason (string): 拒绝原因（approved=false 时）。
func (s *Service) requestMCPApproval(ctx context.Context, sessionID string, specRisk string, toolName, summary, target string, argsSummary string) (bool, string) {
	id := newMCPApprovalID()
	ch := s.registerMCPApprovalWaiter(id)
	defer s.unregisterMCPApprovalWaiter(id)

	level := "medium"
	if specRisk == "high_write" {
		level = "high"
	}
	runID := "mcp:" + sessionID
	a := &Approval{
		ID:          id,
		RunID:       runID,
		Tool:        toolName,
		Command:     argsSummary,
		Summary:     summary,
		Target:      target,
		Level:       level,
		ReasonsJSON: `["对外 MCP 调用需人工审批"]`,
	}
	if err := s.RecordApproval(a); err != nil {
		return false, "创建审批记录失败：" + err.Error()
	}
	timer := time.NewTimer(ApprovalTTL)
	defer timer.Stop()
	select {
	case approved := <-ch:
		if !approved {
			return false, "操作人拒绝了该 MCP 调用"
		}
		return true, ""
	case <-timer.C:
		s.expireMCPApproval(id)
		return false, "审批超时（10 分钟无人处理），已拒绝"
	case <-ctx.Done():
		s.cancelMCPApproval(id)
		return false, "审批已取消（客户端断开或访问级别降低）"
	}
}

// expireMCPApproval 将待审批记录标记为过期（只更新仍为 pending 的行）。
func (s *Service) expireMCPApproval(id string) {
	_ = s.db.Model(&Approval{}).
		Where("id = ? AND status = ?", id, ApprovalPending).
		Update("status", ApprovalExpired).Error
}

// cancelMCPApproval 将待审批记录标记为拒绝（只更新仍为 pending 的行）。
func (s *Service) cancelMCPApproval(id string) {
	_ = s.db.Model(&Approval{}).
		Where("id = ? AND status = ?", id, ApprovalPending).
		Updates(map[string]any{
			"status":     ApprovalRejected,
			"operator":   "system",
			"decided_at": time.Now(),
		}).Error
}

// DecideMCPApproval 处理对外 MCP 审批决定：先落库留痕，再唤醒等待中的调用。
//
// 参数 Parameters:
//   - id (string): 审批记录 ID（必须以 mcp: 开头）。
//   - approved (bool): 是否批准。
//   - operator (string): 决定人（当前登录用户名）。
//
// 返回 Returns:
//   - err (error): 记录不存在、已决定或写库失败时返回非 nil。
func (s *Service) DecideMCPApproval(id string, approved bool, operator string) error {
	if !strings.HasPrefix(id, "mcp:") {
		return ErrApprovalNotFound
	}
	if err := s.ResolveApproval(id, approved, operator); err != nil {
		return err
	}
	s.mcpApprovalMu.Lock()
	ch := s.mcpApprovals[id]
	delete(s.mcpApprovals, id)
	s.mcpApprovalMu.Unlock()
	if ch != nil {
		select {
		case ch <- approved:
		default:
		}
	}
	return nil
}

// ListPendingMCPApprovals 返回仍在等待决定的对外 MCP 审批记录（倒序）。
//
// 返回 Returns:
//   - rows ([]Approval): 待审批记录。
//   - err (error): 查询失败时返回非 nil。
func (s *Service) ListPendingMCPApprovals() ([]Approval, error) {
	rows := []Approval{}
	err := s.db.Where("run_id LIKE ? AND status = ?", "mcp:%", ApprovalPending).
		Order("create_time DESC").Limit(100).Find(&rows).Error
	return rows, err
}
