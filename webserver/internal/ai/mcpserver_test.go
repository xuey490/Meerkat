package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/company/monitor-webserver/internal/ai/policy"
	"github.com/company/monitor-webserver/internal/ai/tools"
)

// TestMCPEvaluate 验证三档访问级别与工具策略的组合判定。
func TestMCPEvaluate(t *testing.T) {
	extReadonly := tools.Spec{
		Name: "mcp__demo__read", Kind: tools.KindRead,
		Risk: tools.RiskReadonly, External: true,
	}
	platformReadonly := tools.Spec{
		Name: "list_agents", Kind: tools.KindRead, Risk: tools.RiskReadonly,
	}
	extWrite := tools.Spec{
		Name: "mcp__demo__write", Kind: tools.KindExec,
		Risk: tools.RiskLowWrite, External: true,
	}
	highWrite := tools.Spec{
		Name: "danger_write", Kind: tools.KindExec, Risk: tools.RiskHighWrite,
	}
	tests := []struct {
		name          string
		spec          tools.Spec
		overrides     policy.Map
		mode          string
		wantAllowed   bool
		wantNeedsAppr bool
	}{
		{"观察-平台只读放行", platformReadonly, nil, MCPModeObserve, true, false},
		{"观察-外部只读默认放行", extReadonly, nil, MCPModeObserve, true, false},
		{"观察-外部只读显式confirm拒绝", extReadonly, policy.Map{"mcp__demo__read": policy.DecideConfirm}, MCPModeObserve, false, false},
		{"观察-外部只读显式deny拒绝", extReadonly, policy.Map{"mcp__demo__read": policy.DecideDeny}, MCPModeObserve, false, false},
		{"观察-写工具拒绝", extWrite, nil, MCPModeObserve, false, false},
		{"观察-显式auto写工具仍拒绝", extWrite, policy.Map{"mcp__demo__write": policy.DecideAuto}, MCPModeObserve, false, false},
		{"询问-只读自动", platformReadonly, nil, MCPModeAsk, true, false},
		{"询问-外部只读默认自动", extReadonly, nil, MCPModeAsk, true, false},
		{"询问-写工具需审批", extWrite, nil, MCPModeAsk, true, true},
		{"询问-高危写需审批", highWrite, nil, MCPModeAsk, true, true},
		{"询问-写工具显式auto免审批", extWrite, policy.Map{"mcp__demo__write": policy.DecideAuto}, MCPModeAsk, true, false},
		{"询问-显式confirm只读需审批", platformReadonly, policy.Map{"list_agents": policy.DecideConfirm}, MCPModeAsk, true, true},
		{"询问-deny拒绝", extWrite, policy.Map{"mcp__demo__write": policy.DecideDeny}, MCPModeAsk, false, false},
		{"全部允许-写工具免审批", extWrite, nil, MCPModeAllowAll, true, false},
		{"全部允许-高危写免审批", highWrite, nil, MCPModeAllowAll, true, false},
		{"全部允许-deny仍拒绝", extWrite, policy.Map{"mcp__demo__write": policy.DecideDeny}, MCPModeAllowAll, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mcpEvaluate(tt.spec, tt.overrides, tt.mode)
			if got.Allowed != tt.wantAllowed || got.NeedsApproval != tt.wantNeedsAppr {
				t.Fatalf("mcpEvaluate() = %+v, want allowed=%v needsApproval=%v", got, tt.wantAllowed, tt.wantNeedsAppr)
			}
		})
	}
}

// TestMCPHostScope 验证主机授权范围的匹配与上下文传递。
func TestMCPHostScope(t *testing.T) {
	all := MCPHostScope{Mode: "all"}
	if !all.Allows("any") || all.Restricted() {
		t.Fatalf("all 范围应允许任意主机且非受限")
	}
	none := MCPHostScope{Mode: "none"}
	if none.Allows("a") || !none.Restricted() {
		t.Fatalf("none 范围不应允许任何主机")
	}
	selected := MCPHostScope{Mode: "selected", AgentIDs: []string{"a", "b"}}
	if !selected.Allows("a") || selected.Allows("c") || !selected.Restricted() {
		t.Fatalf("selected 范围匹配错误")
	}
	ctx := withMCPHostScope(context.Background(), selected)
	got, ok := mcpHostScopeFromContext(ctx)
	if !ok || got.Mode != "selected" || !got.Allows("b") {
		t.Fatalf("上下文未正确保存主机范围")
	}
	if _, ok := mcpHostScopeFromContext(context.Background()); ok {
		t.Fatalf("普通上下文不应带主机范围")
	}
}

// TestMCPRequestGuardHelpers 验证 Host/Origin 防护的纯匹配逻辑。
func TestMCPRequestGuardHelpers(t *testing.T) {
	if !hostMatchesList("monitor.example.com:443", []string{"monitor.example.com"}) {
		t.Fatalf("应匹配不带端口的 Host")
	}
	if !hostMatchesList("a.example.com:8080", []string{"*.example.com"}) {
		t.Fatalf("应匹配泛域名")
	}
	if hostMatchesList("evil.example.org", []string{"*.example.com"}) {
		t.Fatalf("不应匹配其他域名")
	}
	if !originAllowed("https://monitor.example.com", "https://monitor.example.com, http://localhost:3000") {
		t.Fatalf("Origin 应命中白名单")
	}
	if originAllowed("https://evil.example.com", "https://monitor.example.com") {
		t.Fatalf("未在白名单的 Origin 不应放行")
	}
	if !sameOrigin("http://127.0.0.1:3000", "127.0.0.1:3000") {
		t.Fatalf("同源判定失败")
	}
	if !isLoopbackHostPort("localhost:3000") || !isLoopbackHostPort("[::1]:8090") {
		t.Fatalf("回环 Host 判定失败")
	}
	if !isLoopbackOrigin("http://127.0.0.1:3000") || isLoopbackOrigin("https://example.com") {
		t.Fatalf("回环 Origin 判定失败")
	}
}

// TestDetectStructuredJSON 验证只有合法 JSON 对象/数组才提取为 structuredContent。
func TestDetectStructuredJSON(t *testing.T) {
	if got := detectStructuredJSON(`{"a":1}`); string(got) != `{"a":1}` {
		t.Fatalf("JSON 对象应提取，得到 %q", string(got))
	}
	if got := detectStructuredJSON("[1,2]"); string(got) != "[1,2]" {
		t.Fatalf("JSON 数组应提取，得到 %q", string(got))
	}
	if got := detectStructuredJSON("not json"); got != nil {
		t.Fatalf("普通文本不应提取")
	}
	if got := detectStructuredJSON(`{"a":`); got != nil {
		t.Fatalf("非法 JSON 不应提取")
	}
}

// TestMCPAuditArgs 验证审计参数摘要会截断超长输入。
func TestMCPAuditArgs(t *testing.T) {
	long := json.RawMessage(`{"agentId":"` + strings.Repeat("a", 3000) + `"}`)
	got := mcpAuditArgs(long)
	if len([]rune(got)) > 2048 {
		t.Fatalf("审计参数应截断到 2048 字符以内，实际 %d", len([]rune(got)))
	}
	if got := mcpAuditArgs(nil); got != "{}" {
		t.Fatalf("空参数应返回 {}，得到 %q", got)
	}
}
