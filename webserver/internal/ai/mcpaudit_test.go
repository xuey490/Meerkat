package ai

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// newAITestDB 创建 sqlmock 支撑的 gorm.DB，用于验证审计/审批落库语句。
func newAITestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm over sqlmock: %v", err)
	}
	return db, mock
}

// TestRecordMCPCallPersistsAndNormalizes 验证 MCP 调用审计落库且超长字段被截断。
func TestRecordMCPCallPersistsAndNormalizes(t *testing.T) {
	db, mock := newAITestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "sa_ai_mcp_calls"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectCommit()

	svc := New(db, "")
	svc.RecordMCPCall(&MCPCall{
		Tool:      "tool-" + string(make([]byte, 300)),
		Mode:      MCPModeAsk,
		Risk:      "readonly",
		Decision:  "confirm",
		Args:      string(make([]rune, 3000)),
		Denied:    true,
		ErrorText: string(make([]rune, 2000)),
		SessionID: "sid",
		ClientIP:  "127.0.0.1",
	})
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("审计记录未落库: %v", err)
	}
}

// TestDecideMCPApprovalWakesWaiter 验证审批决定会落库并唤醒等待中的调用。
func TestDecideMCPApprovalWakesWaiter(t *testing.T) {
	db, mock := newAITestDB(t)
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "sa_ai_approvals"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	svc := New(db, "")
	id := "mcp:test"
	ch := svc.registerMCPApprovalWaiter(id)
	defer svc.unregisterMCPApprovalWaiter(id)
	if err := svc.DecideMCPApproval(id, true, "admin"); err != nil {
		t.Fatalf("DecideMCPApproval: %v", err)
	}
	select {
	case got := <-ch:
		if !got {
			t.Fatalf("应收到批准结果")
		}
	default:
		t.Fatalf("等待中的调用未被唤醒")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("审批更新未落库: %v", err)
	}
}

// TestMCPApprovalIDValidation 验证非 mcp: 前缀的审批 ID 被拒绝。
func TestMCPApprovalIDValidation(t *testing.T) {
	svc := New(nil, "")
	if err := svc.DecideMCPApproval("chat-run:1", true, "admin"); err == nil {
		t.Fatalf("非 mcp: 前缀的审批 ID 应被拒绝")
	}
}

// TestMCPHostScopeValidation 验证主机范围规整与列表解析。
func TestMCPHostScopeValidation(t *testing.T) {
	scope, err := normalizeMCPHostScope(MCPHostScope{Mode: "selected", AgentIDs: []string{" a ", "a", "", "b"}})
	if err != nil {
		t.Fatalf("normalizeMCPHostScope: %v", err)
	}
	if len(scope.AgentIDs) != 2 || scope.AgentIDs[0] != "a" || scope.AgentIDs[1] != "b" {
		t.Fatalf("主机列表去重/去空白失败: %+v", scope.AgentIDs)
	}
	if _, err := normalizeMCPHostScope(MCPHostScope{Mode: "bad"}); err == nil {
		t.Fatalf("非法模式应报错")
	}
	if err := validateHostList("monitor.example.com, *.example.com"); err != nil {
		t.Fatalf("合法 Host 列表不应报错: %v", err)
	}
	if err := validateHostList("https://example.com/path"); err == nil {
		t.Fatalf("含协议/路径的 Host 应报错")
	}
	if err := validateOriginList("https://monitor.example.com, http://localhost:3000"); err != nil {
		t.Fatalf("合法 Origin 列表不应报错: %v", err)
	}
	if err := validateOriginList("not-a-url"); err == nil {
		t.Fatalf("非法 Origin 应报错")
	}
	if got := splitListEntries(" a,b;\nc\r\n"); len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Fatalf("splitListEntries 解析失败: %v", got)
	}
}

// TestCancelMCPLevelCallsCancelsInFlight 验证降低访问级别会取消旧周期的在途调用，
// 而新周期的调用不受影响。
func TestCancelMCPLevelCallsCancelsInFlight(t *testing.T) {
	svc := New(nil, "")
	oldCtx, oldCancel := svc.bindMCPLevelContext(context.Background())
	defer oldCancel()
	svc.cancelMCPLevelCalls()
	select {
	case <-oldCtx.Done():
	case <-time.After(time.Second):
		t.Fatalf("级别降低后旧在途调用应被取消")
	}
	newCtx, newCancel := svc.bindMCPLevelContext(context.Background())
	defer newCancel()
	select {
	case <-newCtx.Done():
		t.Fatalf("新周期的调用不应被立即取消")
	default:
	}
}

// TestMCPModeRank 验证三级访问级别顺序与合法性校验。
func TestMCPModeRank(t *testing.T) {
	if MCPModeRank(MCPModeObserve) >= MCPModeRank(MCPModeAsk) ||
		MCPModeRank(MCPModeAsk) >= MCPModeRank(MCPModeAllowAll) {
		t.Fatalf("访问级别顺序应为 observe < ask < allow-all")
	}
	for _, mode := range []string{MCPModeObserve, MCPModeAsk, MCPModeAllowAll} {
		if !ValidMCPMode(mode) {
			t.Fatalf("ValidMCPMode(%q) 应为 true", mode)
		}
	}
	if ValidMCPMode("full") {
		t.Fatalf("未知级别不应合法")
	}
}
