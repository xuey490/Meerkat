package gate

import (
	"context"
	"testing"

	"github.com/company/monitor-webserver/internal/ai/risk"
)

// TestAuthorizeRiskThreshold 覆盖按命令风险等级与 ai.auto_up_to 阈值放行 / 询问 / 拦截的分支。
func TestAuthorizeRiskThreshold(t *testing.T) {
	tests := []struct {
		name      string
		policy    Policy
		req       Request
		wantAllow bool
		wantAsked bool
	}{
		{"低风险命令-低阈值-自动放行", Policy{AutoUpTo: risk.Low, BlockCritical: true},
			Request{Kind: KindExec, Command: "nproc", BaseLevel: risk.Low}, true, false},
		{"中风险命令-低阈值-询问", Policy{AutoUpTo: risk.Low, BlockCritical: true},
			Request{Kind: KindExec, Command: "mkdir -p a/b", BaseLevel: risk.Low}, true, true},
		{"中风险命令-中阈值-自动放行", Policy{AutoUpTo: risk.Medium, BlockCritical: true},
			Request{Kind: KindExec, Command: "mkdir -p a/b", BaseLevel: risk.Low}, true, false},
		{"高风险命令-中阈值-询问", Policy{AutoUpTo: risk.Medium, BlockCritical: true},
			Request{Kind: KindExec, Command: "rm -f a b", BaseLevel: risk.Low}, true, true},
		{"高风险命令-高阈值-自动放行", Policy{AutoUpTo: risk.High, BlockCritical: true},
			Request{Kind: KindExec, Command: "rm -f a b", BaseLevel: risk.Low}, true, false},
		{"极高危命令-高阈值-拦截", Policy{AutoUpTo: risk.High, BlockCritical: true},
			Request{Kind: KindExec, Command: "rm -rf /", BaseLevel: risk.Low}, false, false},
		{"高危写工具-低阈值-询问", Policy{AutoUpTo: risk.Low, BlockCritical: true},
			Request{Kind: KindExec, BaseLevel: risk.High}, true, true},
		{"高危写工具-高阈值-自动放行", Policy{AutoUpTo: risk.High, BlockCritical: true},
			Request{Kind: KindExec, BaseLevel: risk.High}, true, false},
		{"低危写工具-中阈值-自动放行", Policy{AutoUpTo: risk.Medium, BlockCritical: true},
			Request{Kind: KindExec, BaseLevel: risk.Medium}, true, false},
		{"组装命令极高危-中阈值-拦截", Policy{AutoUpTo: risk.Medium, BlockCritical: true},
			Request{Kind: KindExec, Command: "du -sh -- /; rm -rf -- /", BaseLevel: risk.Medium}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := false
			g := New(ModeAgent, tt.policy, func(context.Context, Request, risk.Level, []string) (bool, error) {
				asked = true
				return true, nil
			}, nil)
			res, err := g.Authorize(context.Background(), tt.req)
			if res.Allowed != tt.wantAllow {
				t.Fatalf("Allowed = %v, want %v (reason=%q)", res.Allowed, tt.wantAllow, res.Reason)
			}
			if asked != tt.wantAsked || res.Asked != tt.wantAsked {
				t.Fatalf("Asked = %v / approver called = %v, want %v", res.Asked, asked, tt.wantAsked)
			}
			if !tt.wantAllow && err == nil {
				t.Fatalf("拒绝时 err 不应为 nil")
			}
		})
	}
}

// TestAuthorizeForceAndGod 覆盖强制确认、强制自动、上帝模式与硬拦截 / Critical 的优先级。
func TestAuthorizeForceAndGod(t *testing.T) {
	tests := []struct {
		name      string
		policy    Policy
		req       Request
		hard      HardBlock
		wantAllow bool
		wantAsked bool
	}{
		{"强制确认-高阈值-仍询问", Policy{AutoUpTo: risk.High, BlockCritical: true},
			Request{Kind: KindExec, Command: "nproc", BaseLevel: risk.Low, ForceConfirm: true}, nil, true, true},
		{"强制确认-上帝模式-免确认", Policy{AutoUpTo: risk.High, BlockCritical: true, God: true},
			Request{Kind: KindExec, Command: "nproc", BaseLevel: risk.Low, ForceConfirm: true}, nil, true, false},
		{"强制自动-低阈值-免确认", Policy{AutoUpTo: risk.Low, BlockCritical: true},
			Request{Kind: KindExec, BaseLevel: risk.High, ForceAuto: true}, nil, true, false},
		{"强制自动-极高危-仍拦截", Policy{AutoUpTo: risk.Low, BlockCritical: true},
			Request{Kind: KindExec, Command: "rm -rf /", BaseLevel: risk.Low, ForceAuto: true}, nil, false, false},
		{"上帝模式-极高危-仍拦截", Policy{AutoUpTo: risk.High, BlockCritical: true, God: true},
			Request{Kind: KindExec, Command: "rm -rf /", BaseLevel: risk.Low}, nil, false, false},
		{"上帝模式-平台硬拦截-仍拦截", Policy{AutoUpTo: risk.High, BlockCritical: true, God: true},
			Request{Kind: KindExec, Command: "nproc", BaseLevel: risk.Low}, func(string) bool { return true }, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := false
			g := New(ModeAgent, tt.policy, func(context.Context, Request, risk.Level, []string) (bool, error) {
				asked = true
				return true, nil
			}, tt.hard)
			res, _ := g.Authorize(context.Background(), tt.req)
			if res.Allowed != tt.wantAllow || asked != tt.wantAsked || res.Asked != tt.wantAsked {
				t.Fatalf("Allowed=%v Asked=%v approver=%v, want allow=%v asked=%v (reason=%q)",
					res.Allowed, res.Asked, asked, tt.wantAllow, tt.wantAsked, res.Reason)
			}
		})
	}
}

// TestAuthorizeNoApproverAndAskMode 覆盖无审批通道与问答模式的既有语义。
func TestAuthorizeNoApproverAndAskMode(t *testing.T) {
	g := New(ModeAgent, Policy{AutoUpTo: risk.Low, BlockCritical: true}, nil, nil)
	res, err := g.Authorize(context.Background(), Request{Kind: KindExec, BaseLevel: risk.High})
	if res.Allowed || err == nil {
		t.Fatalf("无审批通道时需确认动作应被拒绝: %+v", res)
	}
	ask := New(ModeAsk, Policy{AutoUpTo: risk.High, BlockCritical: true}, approverTrue, nil)
	if res, err := ask.Authorize(context.Background(), Request{Kind: KindRead}); err != nil || !res.Allowed {
		t.Fatalf("问答模式只读应放行: %+v err=%v", res, err)
	}
	if res, err := ask.Authorize(context.Background(), Request{Kind: KindExec, Command: "nproc"}); err == nil || res.Allowed {
		t.Fatalf("问答模式执行类应拒绝: %+v", res)
	}
}

// approverTrue 是始终批准的测试审批回调。
func approverTrue(context.Context, Request, risk.Level, []string) (bool, error) {
	return true, nil
}
