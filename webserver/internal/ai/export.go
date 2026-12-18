package ai

import (
	"fmt"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/report"
)

// ---------------------------------------------------------------------------
// 导出能力：把 AI 会话历史与多机安全概览渲染为可分发的文本产物。
// ---------------------------------------------------------------------------

// AgentsSecurityText 返回全部纳管主机的安全基线摘要（安全中心装配后注入）。
// 供 AI 巡检报告的「多机安全概览」附录使用；未装配或查询失败时返回空串。
//
// 返回 Returns:
//   - text (string): Markdown 摘要；空串表示不可用。
func (s *Service) AgentsSecurityText() string {
	s.mu.Lock()
	orch := s.chat
	s.mu.Unlock()
	if orch == nil || orch.deps.AgentsSecurity == nil {
		return ""
	}
	text, err := orch.deps.AgentsSecurity()
	if err != nil || strings.TrimSpace(text) == "" {
		return ""
	}
	return strings.TrimSpace(text)
}

// ExportSessionReport 把一个 AI 会话的历史渲染为自包含单文件 HTML（复用
// 报告三件套：先转义后渲染 + 无脚本严格样式）。会话不存在或为空时报错。
//
// 参数 Parameters:
//   - sessionKey (string): 会话键（ssh:42 / vnc:7 / alert:9）。
//
// 返回 Returns:
//   - content ([]byte): 完整 HTML 文档。
//   - err (error): 会话键为空或历史为空时返回非 nil。
func (s *Service) ExportSessionReport(sessionKey string) ([]byte, error) {
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		return nil, fmt.Errorf("sessionKey 不能为空")
	}
	rows, err := s.ListChatMessages(sessionKey, 200)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("该会话没有可导出的对话历史")
	}
	roleName := func(role string) string {
		switch role {
		case "user":
			return "用户"
		case "assistant":
			return "AI 助手"
		case "tool":
			return "工具"
		}
		return role
	}
	var b strings.Builder
	b.WriteString("# AI 会话记录 · " + sessionKey + "\n\n")
	b.WriteString(fmt.Sprintf("共 %d 条消息，导出于 %s。\n\n", len(rows),
		time.Now().Format("2006-01-02 15:04:05")))
	b.WriteString("---\n\n")
	for _, m := range rows {
		fmt.Fprintf(&b, "## %s（%s）\n\n%s\n\n",
			roleName(m.Role), m.CreatedAt.Format("2006-01-02 15:04:05"), m.Content)
	}
	html := report.RenderReportHTML(report.Meta{
		Title:       "AI 会话记录 · " + sessionKey,
		GeneratedAt: time.Now(),
	}, b.String())
	return []byte(html), nil
}
