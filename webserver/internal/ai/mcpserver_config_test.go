package ai

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// mcpSettingsRows 构造 sa_ai_settings 查询结果（只含 MCP 相关键）。
func mcpSettingsRows(enabled, token, mode string) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"key", "value", "update_time"}).AddRow("mcp.enabled", enabled, time.Now())
	if token != "" {
		rows.AddRow("mcp.token", token, time.Now())
	}
	rows.AddRow("mcp.mode", mode, time.Now())
	return rows
}

// TestGetMCPHandlerHotApplyAndSessionPreserve 验证：
//   - 启用状态下切换访问级别不重建 Server 实例（客户端会话保留）；
//   - 停用后处理器返回 403（配置热生效）。
func TestGetMCPHandlerHotApplyAndSessionPreserve(t *testing.T) {
	const token = "test-token-0123456789abcdef"
	db, mock := newAITestDB(t)
	svc := New(db, "")

	// 第一次 GetMCPHandler：Settings + EnsureMCPToken 内 Settings，共两次查询（observe）。
	mock.ExpectQuery(`SELECT \* FROM "sa_ai_settings"`).WillReturnRows(mcpSettingsRows("on", token, MCPModeObserve))
	mock.ExpectQuery(`SELECT \* FROM "sa_ai_settings"`).WillReturnRows(mcpSettingsRows("on", token, MCPModeObserve))
	if _, err := svc.GetMCPHandler(); err != nil {
		t.Fatalf("GetMCPHandler(observe): %v", err)
	}
	svc.mcpServer.mu.Lock()
	first := svc.mcpServer.server
	svc.mcpServer.mu.Unlock()
	if first == nil {
		t.Fatalf("首次调用应构建 Server 实例")
	}

	// 切换到 ask：仍是同一令牌，应复用同一个 Server 实例（不丢会话）。
	mock.ExpectQuery(`SELECT \* FROM "sa_ai_settings"`).WillReturnRows(mcpSettingsRows("on", token, MCPModeAsk))
	mock.ExpectQuery(`SELECT \* FROM "sa_ai_settings"`).WillReturnRows(mcpSettingsRows("on", token, MCPModeAsk))
	if _, err := svc.GetMCPHandler(); err != nil {
		t.Fatalf("GetMCPHandler(ask): %v", err)
	}
	svc.mcpServer.mu.Lock()
	second := svc.mcpServer.server
	svc.mcpServer.mu.Unlock()
	if first != second {
		t.Fatalf("访问级别切换不应重建 Server 实例（会丢失客户端会话）")
	}

	// 停用后动态处理器应实时返回 403。
	mock.ExpectQuery(`SELECT \* FROM "sa_ai_settings"`).WillReturnRows(mcpSettingsRows("off", token, MCPModeAsk))
	handler := svc.MCPHTTPHandler()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("停用后 /mcp 应返回 403，得到 %d", rec.Code)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("SQL 期望未满足: %v", err)
	}
}
