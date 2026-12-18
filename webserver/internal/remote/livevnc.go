package remote

import (
	"fmt"
	"sync"

	"github.com/company/monitor-webserver/internal/remote/vncnative"
)

// LiveVNC 是 AI 助手可见的一个活跃 native VNC 桌面会话。
type LiveVNC struct {
	// SessionID 远程桌面审计会话主键（rdp_sessions.id）。
	SessionID uint
	// AgentID 目标资产主键。
	AgentID string
	// Username 登录用户名。
	Username string
	// Operator 操作人。
	Operator string

	handle *vncnative.AISession
}

// Key 返回 AI 工具使用的会话标识（vnc:<id>）。
func (l LiveVNC) Key() string { return fmt.Sprintf("vnc:%d", l.SessionID) }

// liveVNCs 是活跃 native VNC 会话注册表（AI 截图/操作按会话 ID 查找）。
type liveVNCs struct {
	mu    sync.RWMutex
	items map[uint]*vncnative.AISession
}

func newLiveVNCs() *liveVNCs {
	return &liveVNCs{items: map[uint]*vncnative.AISession{}}
}

func (l *liveVNCs) register(sessionID uint, ai *vncnative.AISession) {
	l.mu.Lock()
	l.items[sessionID] = ai
	l.mu.Unlock()
}

func (l *liveVNCs) unregister(sessionID uint) {
	l.mu.Lock()
	delete(l.items, sessionID)
	l.mu.Unlock()
}

func (l *liveVNCs) get(sessionID uint) (*vncnative.AISession, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	ai, ok := l.items[sessionID]
	return ai, ok
}

// RegisterVNCSession 把建立完成的 native VNC 会话注册为 AI 可见（runNativeVNC 调用）。
func (s *Service) RegisterVNCSession(sessionID uint, ai *vncnative.AISession) {
	s.vncs.register(sessionID, ai)
}

// UnregisterVNCSession 注销 VNC 会话（runNativeVNC 返回时调用）。
func (s *Service) UnregisterVNCSession(sessionID uint) {
	s.vncs.unregister(sessionID)
}

// VNCSessionByID 按会话 ID 取 AI 句柄。
func (s *Service) VNCSessionByID(sessionID uint) (*vncnative.AISession, bool) {
	return s.vncs.get(sessionID)
}

// HasVNCSessions 判断是否有活跃的 native VNC 会话。
func (s *Service) HasVNCSessions() bool {
	s.vncs.mu.RLock()
	defer s.vncs.mu.RUnlock()
	return len(s.vncs.items) > 0
}

// VNCAgentID 按审计会话 ID 查目标资产主键（AI 对话历史落库用）；查不到返回空串。
func (s *Service) VNCAgentID(sessionID uint) string {
	var row RDPSession
	if err := s.db.Select("agent_id").First(&row, sessionID).Error; err != nil {
		return ""
	}
	return row.AgentID
}

// VNCSessionMeta 按 RDPSession 表查活跃 VNC 会话的元数据（AI 会话列表用）。
func (s *Service) VNCSessionMeta() ([]RDPSession, error) {
	var rows []RDPSession
	err := s.db.Where("status = ? AND protocol = ?", SessionActive, "vnc").
		Order("id ASC").Limit(64).Find(&rows).Error
	return rows, err
}
