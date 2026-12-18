package remote

import (
	"fmt"
	"sort"
	"sync"
)

// LiveTerminal 是 AI 助手可见的一个活跃 SSH 终端会话。
type LiveTerminal struct {
	// SessionID 审计会话主键。
	SessionID uint
	// AgentID 目标资产主键。
	AgentID string
	// Username 登录用户名。
	Username string
	// Operator 操作人。
	Operator string
	// terminal 会话对象（不导出，经 Service 方法访问）。
	terminal *Terminal
}

// Key 返回 AI 工具使用的会话标识（ssh:<id>）。
func (l LiveTerminal) Key() string { return fmt.Sprintf("ssh:%d", l.SessionID) }

// ScreenText 读取该会话的终端文本快照。
func (l LiveTerminal) ScreenText(lines int, scope string) string {
	return l.terminal.ScreenText(lines, scope)
}

// WriteInput 向该会话写入原始输入（AI 生成的命令经此注入，自动进审计）。
func (l LiveTerminal) WriteInput(data []byte) error {
	return l.terminal.WriteInput(data)
}

// AgentID 归属资产。
func (l LiveTerminal) Target() string { return l.AgentID }

// liveTerminals 是活跃终端注册表（AI 助手按会话 ID 找到在用的 Terminal）。
type liveTerminals struct {
	mu    sync.RWMutex
	items map[uint]*Terminal
}

func newLiveTerminals() *liveTerminals {
	return &liveTerminals{items: map[uint]*Terminal{}}
}

// register 登记一个活跃终端。
func (l *liveTerminals) register(t *Terminal, meta SSHSession) {
	t.meta = meta
	l.mu.Lock()
	l.items[t.sessionID] = t
	l.mu.Unlock()
}

// unregister 注销（WS 关闭时调用）。
func (l *liveTerminals) unregister(sessionID uint) {
	l.mu.Lock()
	delete(l.items, sessionID)
	l.mu.Unlock()
}

// list 返回全部活跃终端快照（按会话 ID 排序）。
func (l *liveTerminals) list() []LiveTerminal {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]LiveTerminal, 0, len(l.items))
	for _, t := range l.items {
		out = append(out, LiveTerminal{
			SessionID: t.sessionID,
			AgentID:   t.meta.AgentID,
			Username:  t.meta.Username,
			Operator:  t.meta.Operator,
			terminal:  t,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionID < out[j].SessionID })
	return out
}

// get 按会话 ID 取活跃终端。
func (l *liveTerminals) get(sessionID uint) (LiveTerminal, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	t, ok := l.items[sessionID]
	if !ok {
		return LiveTerminal{}, false
	}
	return LiveTerminal{
		SessionID: t.sessionID,
		AgentID:   t.meta.AgentID,
		Username:  t.meta.Username,
		Operator:  t.meta.Operator,
		terminal:  t,
	}, true
}

// RegisterTerminal 把建立的终端注册为 AI 可见会话（WS 处理器在打开终端后调用）。
func (s *Service) RegisterTerminal(t *Terminal, meta SSHSession) {
	s.terminals.register(t, meta)
}

// UnregisterTerminal 注销活跃终端（WS 处理器在关闭时调用）。
func (s *Service) UnregisterTerminal(sessionID uint) {
	s.terminals.unregister(sessionID)
}

// LiveTerminals 返回全部活跃 SSH 终端（AI 会话列表数据源）。
func (s *Service) LiveTerminals() []LiveTerminal {
	return s.terminals.list()
}

// LiveTerminalByID 按会话 ID 取活跃终端。
func (s *Service) LiveTerminalByID(sessionID uint) (LiveTerminal, bool) {
	return s.terminals.get(sessionID)
}

// TerminalOf 按会话 ID 取活跃终端对象（AI 命令执行需要探针挂载能力）。
func (s *Service) TerminalOf(sessionID uint) *Terminal {
	s.terminals.mu.RLock()
	defer s.terminals.mu.RUnlock()
	return s.terminals.items[sessionID]
}
