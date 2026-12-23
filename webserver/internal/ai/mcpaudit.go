package ai

import (
	"log/slog"
	"strings"
	"time"
)

// MCPCall 对应 sa_ai_mcp_calls 表：一次对外 MCP 工具调用的审计记录。
type MCPCall struct {
	// ID 主键（自增）。
	ID uint `gorm:"primaryKey;autoIncrement" json:"id"`
	// Tool 工具名。
	Tool string `gorm:"column:tool;size:128;not null;index" json:"tool"`
	// Mode 调用时的访问级别：observe / ask / allow-all。
	Mode string `gorm:"column:mode;size:16;not null;default:''" json:"mode"`
	// Risk 工具生效风险等级。
	Risk string `gorm:"column:risk;size:16;not null;default:''" json:"risk"`
	// Decision 授权决策：auto / confirm / deny / guard。
	Decision string `gorm:"column:decision;size:16;not null;default:''" json:"decision"`
	// Args 参数摘要（已脱敏并截断）。
	Args string `gorm:"column:args;size:2048;not null;default:''" json:"args"`
	// Denied 是否被拒绝。
	Denied bool `gorm:"column:denied;not null;default:false" json:"denied"`
	// ErrorText 失败/拒绝原因（截断）。
	ErrorText string `gorm:"column:error_text;size:1024;not null;default:''" json:"errorText"`
	// DurationMS 调用耗时（毫秒）。
	DurationMS int64 `gorm:"column:duration_ms;not null;default:0" json:"durationMs"`
	// SessionID 客户端 Mcp-Session-Id（可能为空）。
	SessionID string `gorm:"column:session_id;size:128;not null;default:'';index" json:"sessionId"`
	// ClientIP 来源 IP。
	ClientIP string `gorm:"column:client_ip;size:64;not null;default:''" json:"clientIp"`
	// UserAgent 客户端 User-Agent。
	UserAgent string `gorm:"column:user_agent;size:256;not null;default:''" json:"userAgent"`
	// Target 目标主机/会话标识（从参数中的 agentId/agent_id/host_id/session 提取）。
	Target string `gorm:"column:target;size:128;not null;default:'';index" json:"target"`
	// CreatedAt 调用时间。
	CreatedAt time.Time `gorm:"column:create_time;index" json:"createdAt"`
}

// TableName 返回 sa_ai_mcp_calls 表名。
func (MCPCall) TableName() string { return "sa_ai_mcp_calls" }

// normalizeMCPCall 按列宽截断审计字段，避免超长参数导致写库失败。
func normalizeMCPCall(call *MCPCall) {
	if call == nil {
		return
	}
	call.Tool = clipApprovalField(call.Tool, 128)
	call.Mode = clipApprovalField(call.Mode, 16)
	call.Risk = clipApprovalField(call.Risk, 16)
	call.Decision = clipApprovalField(call.Decision, 16)
	call.Args = clipApprovalField(call.Args, 2048)
	call.ErrorText = clipApprovalField(call.ErrorText, 1024)
	call.SessionID = clipApprovalField(call.SessionID, 128)
	call.ClientIP = clipApprovalField(call.ClientIP, 64)
	call.UserAgent = clipApprovalField(call.UserAgent, 256)
	call.Target = clipApprovalField(call.Target, 128)
}

// RecordMCPCall 落一条 MCP 调用审计；写库失败只告警，不影响工具调用结果。
func (s *Service) RecordMCPCall(call *MCPCall) {
	if call == nil || s.db == nil {
		return
	}
	normalizeMCPCall(call)
	if call.CreatedAt.IsZero() {
		call.CreatedAt = time.Now()
	}
	if err := s.db.Create(call).Error; err != nil {
		slog.Warn("写入 MCP 调用审计失败", "tool", call.Tool, "err", err)
	}
}

// ListMCPCalls 返回最近的 MCP 调用审计记录（倒序）。
//
// 参数 Parameters:
//   - limit (int): 返回条数上限；<=0 或 >200 时按 50 处理。
//   - tool (string): 按工具名模糊过滤（可选）。
//   - session (string): 按会话 ID 模糊过滤（可选）。
//
// 返回 Returns:
//   - rows ([]MCPCall): 审计记录。
//   - err (error): 查询失败时返回非 nil。
func (s *Service) ListMCPCalls(limit int, tool, session string) ([]MCPCall, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	db := s.db.Model(&MCPCall{})
	if tool = strings.TrimSpace(tool); tool != "" {
		db = db.Where("tool LIKE ?", "%"+tool+"%")
	}
	if session = strings.TrimSpace(session); session != "" {
		db = db.Where("session_id LIKE ?", "%"+session+"%")
	}
	rows := []MCPCall{}
	err := db.Order("id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// ListMCPActivity 返回指定目标最近的外部 MCP 调用审计（host_activity 工具用）。
//
// 参数 Parameters:
//   - target (string): 目标主机/会话标识；空串返回全部目标。
//   - limit (int): 条数上限；<=0 或 >100 按 20 处理。
//
// 返回 Returns:
//   - rows ([]MCPCall): 倒序审计记录。
//   - err (error): 查询失败时返回非 nil。
func (s *Service) ListMCPActivity(target string, limit int) ([]MCPCall, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	db := s.db.Model(&MCPCall{})
	if target = strings.TrimSpace(target); target != "" {
		db = db.Where("target = ? OR session_id = ?", target, target)
	}
	rows := []MCPCall{}
	err := db.Order("id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
