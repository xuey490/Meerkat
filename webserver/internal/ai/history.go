package ai

import (
	"fmt"
	"time"

	"github.com/company/monitor-webserver/internal/ai/llm"
	"gorm.io/gorm"
)

// AppendChatMessage 追加一条对话消息（保存历史开关由调用方判断）。
func (s *Service) AppendChatMessage(msg *ChatMessage) error {
	return s.db.Create(msg).Error
}

// ListChatMessages 返回某终端会话最近的对话历史（按时间正序，limit 条）。
func (s *Service) ListChatMessages(sessionKey string, limit int) ([]ChatMessage, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var rows []ChatMessage
	// 先取最新的 limit 条再正序返回，避免 OFFSET 扫描。
	err := s.db.Where("session_key = ?", sessionKey).
		Order("id DESC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, nil
}

// ClearChatHistory 清空对话历史（可按会话清，sessionKey 为空则全清）。
// 返回删除的条数（前端「清除历史」按钮的数据来源）。
func (s *Service) ClearChatHistory(tx *gorm.DB, sessionKey string) (int64, error) {
	if tx == nil {
		tx = s.db
	}
	query := tx.Where("1 = 1")
	if sessionKey != "" {
		query = tx.Where("session_key = ?", sessionKey)
	}
	result := query.Delete(&ChatMessage{})
	// 内存里的会话用量累计同步归零（清了历史，「会话已上报」从新算起）。
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	if orch != nil {
		if sessionKey != "" {
			orch.resetSessionUsage(sessionKey)
		} else {
			orch.mu.Lock()
			orch.sessionUsage = map[string]llm.Usage{}
			orch.mu.Unlock()
		}
	}
	return result.RowsAffected, result.Error
}

// ChatSessionSummary 是一个终端会话的对话历史汇总（历史记录列表的一行）。
type ChatSessionSummary struct {
	// SessionKey 会话标识（ssh:42 / vnc:7）。
	SessionKey string `json:"sessionKey"`
	// SessionKind 会话类型：ssh / vnc。
	SessionKind string `json:"sessionKind"`
	// AgentID 目标资产主键（消息行未记录时回表 ssh/rdp 会话补齐）。
	AgentID string `json:"agentId"`
	// MessageCount 该会话的消息条数。
	MessageCount int64 `json:"messageCount"`
	// Preview 最后一条用户提问（截断，列表预览用）。
	Preview string `json:"preview"`
	// CreatedAt 会话第一条消息时间。
	CreatedAt time.Time `json:"createdAt"`
	// LastAt 会话最近一条消息时间。
	LastAt time.Time `json:"lastAt"`
}

// historySessionBase 是会话汇总查询的公共 FROM/JOIN：
// agent_id 解析口径为消息行自身记录优先（新数据），历史遗留行按 session_key
// 里的会话 ID 回表 ssh_sessions / rdp_sessions 补齐。
const historySessionBase = `FROM sa_ai_chat_messages m
	LEFT JOIN ssh_sessions s ON m.session_kind = 'ssh' AND m.session_key ~ '^ssh:[0-9]+$'
		AND s.id = (split_part(m.session_key, ':', 2))::bigint
	LEFT JOIN rdp_sessions r ON m.session_kind = 'vnc' AND m.session_key ~ '^vnc:[0-9]+$'
		AND r.id = (split_part(m.session_key, ':', 2))::bigint`

// historyAgentExpr 与 historySessionBase 配套的 agent_id 归并表达式。
const historyAgentExpr = `COALESCE(NULLIF(m.agent_id, ''), NULLIF(s.agent_id, ''), NULLIF(r.agent_id, ''))`

// ListChatSessions 分页返回终端对话会话汇总（按最近活跃倒序）。
//
// 参数 Parameters:
//   - agentID (string): 按机器过滤；空串表示全部。
//   - kind (string): 按会话类型过滤（ssh / vnc）；空串表示全部。
//   - page, pageSize (int): 分页参数（pageSize 上限 100）。
func (s *Service) ListChatSessions(agentID, kind string, page, pageSize int) ([]ChatSessionSummary, int64, error) {
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	if page <= 0 {
		page = 1
	}

	where := " WHERE 1 = 1"
	args := []any{}
	if agentID != "" {
		where += " AND " + historyAgentExpr + " = ?"
		args = append(args, agentID)
	}
	if kind != "" {
		where += " AND m.session_kind = ?"
		args = append(args, kind)
	}

	var total int64
	countSQL := "SELECT COUNT(*) FROM (SELECT m.session_key, m.session_kind " +
		historySessionBase + where + " GROUP BY m.session_key, m.session_kind) t"
	if err := s.db.Raw(countSQL, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []ChatSessionSummary{}, 0, nil
	}

	rows := []ChatSessionSummary{}
	// agent_id 用 MAX 聚合：同一会话里新旧消息的 agent 值不一致时取非空者，
	// 保证一个 session_key 只出一行（聚合函数忽略 NULL，全空时结果为 NULL）。
	listSQL := "SELECT m.session_key AS session_key, m.session_kind AS session_kind, " +
		"MAX(" + historyAgentExpr + ") AS agent_id, COUNT(*) AS message_count, " +
		"MIN(m.create_time) AS created_at, MAX(m.create_time) AS last_at " +
		historySessionBase + where +
		" GROUP BY m.session_key, m.session_kind" +
		" ORDER BY MAX(m.id) DESC LIMIT ? OFFSET ?"
	err := s.db.Raw(listSQL, append(args, pageSize, (page-1)*pageSize)...).Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}

	// 补列表预览：每个会话最后一条用户提问（DISTINCT ON 取每组最新）。
	keys := make([]string, 0, len(rows))
	for i := range rows {
		keys = append(keys, rows[i].SessionKey)
	}
	var prows []struct {
		SessionKey string `gorm:"column:session_key"`
		Content    string `gorm:"column:content"`
	}
	if err := s.db.Raw("SELECT DISTINCT ON (session_key) session_key, content "+
		"FROM sa_ai_chat_messages WHERE role = 'user' AND session_key IN ? "+
		"ORDER BY session_key, id DESC", keys).Scan(&prows).Error; err != nil {
		return rows, total, nil
	}
	byKey := make(map[string]string, len(prows))
	for _, p := range prows {
		byKey[p.SessionKey] = truncateRunes(p.Content, 200)
	}
	for i := range rows {
		rows[i].Preview = byKey[rows[i].SessionKey]
	}
	return rows, total, nil
}

// ListChatMessagesPage 分页返回某会话的对话消息（按时间正序）。
func (s *Service) ListChatMessagesPage(sessionKey string, page, pageSize int) ([]ChatMessage, int64, error) {
	if sessionKey == "" {
		return nil, 0, fmt.Errorf("sessionKey 不能为空")
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 50
	}
	if page <= 0 {
		page = 1
	}
	var total int64
	if err := s.db.Model(&ChatMessage{}).Where("session_key = ?", sessionKey).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []ChatMessage{}
	err := s.db.Where("session_key = ?", sessionKey).
		Order("id ASC").Limit(pageSize).Offset((page - 1) * pageSize).
		Find(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// truncateRunes 按字符数截断文本（列表预览用）。
func truncateRunes(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "…"
}
