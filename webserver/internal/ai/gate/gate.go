// Package gate 是终端 AI 助手的工具调用门控：问答模式只读，代理模式按风险分级
// 放行或询问操作人。语义对齐 Motty 的 gate（ModeObserve / ModeAsk + risk policy），
// 审批通过 Approver 回调交给上层（Web 面板的批准卡片）。
package gate

import (
	"context"
	"errors"

	"github.com/company/monitor-webserver/internal/ai/risk"
)

// Mode 决定工具调用的执行策略。
type Mode int

const (
	// ModeAsk 问答模式：只允许只读工具，执行类工具一律拒绝。
	ModeAsk Mode = iota
	// ModeAgent 代理模式：风险不超过策略上限的动作自动放行，其余先询问。
	ModeAgent
)

// String 返回模式名（日志与事件用）。
func (m Mode) String() string {
	if m == ModeAgent {
		return "agent"
	}
	return "ask"
}

// ErrDenied 是动作被拒绝时返回的错误（文案直接给模型/用户看）。
var ErrDenied = errors.New("gate: 动作被拒绝")

// Kind 是工具的动作类别。
type Kind string

const (
	// KindRead 只读动作：读屏幕、查资源、截图。
	KindRead Kind = "read"
	// KindExec 执行动作：运行命令、发送按键、操作桌面。
	KindExec Kind = "exec"
)

// Request 描述一次待授权的工具调用。
type Request struct {
	// Tool 工具名（terminal_exec 等）。
	Tool string
	// Kind 动作类别。
	Kind Kind
	// Command exec 类工具的具体命令文本：terminal_exec 取模型给出的命令，
	// 探测 / 运维工具取服务端预组装的命令，terminal_send 取待发送输入；
	// read 类为空。
	Command string
	// BaseLevel 工具固有风险对应的风险等级（low_write → Medium、
	// high_write → High）；无固有等级（如 terminal_exec 完全按命令文本分级）
	// 时为 Low。命令文本被分级为 Critical 时仍按 Critical 兜底。
	BaseLevel risk.Level
	// Summary 展示给操作人的动作摘要。
	Summary string
	// Target 目标会话（ssh:42 / vnc:7）。
	Target string
	// ForceConfirm 强制走人工询问（分级授权策略判定为 confirm 的调用）。
	// 为 true 时代理模式跳过「风险不高于上限自动放行」的判定，直接询问操作人。
	ForceConfirm bool
	// ForceAuto 强制自动放行（管理员按工具显式设为 auto 的调用）：跳过
	// AutoUpTo 阈值；Critical 仍按策略拦截（与是否上帝模式无关）。
	ForceAuto bool
}

// Approver 在需要询问时由上层注入：展示请求并等待操作人决定。
// 返回 false 表示拒绝；返回错误表示询问通道本身失败（同样按拒绝处理）。
type Approver func(ctx context.Context, req Request, level risk.Level, reasons []string) (bool, error)

// HardBlock 平台高危命令硬拦截（复用 remote.CheckDangerousCommand 的规则）；
// 命中返回 true，门控直接拒绝，任何模式都不放行。
type HardBlock func(command string) bool

// Policy 是代理模式的风险策略。
type Policy struct {
	// AutoUpTo 不超过此等级的动作自动放行；更高等级先询问。
	// Critical 永不自动放行。
	AutoUpTo risk.Level
	// BlockCritical 直接拒绝 Critical 命令（而不是询问）。
	BlockCritical bool
	// God 上帝模式：跳过一切人工确认（含 ForceConfirm 与 AutoUpTo 阈值），
	// 但 BlockCritical、L3 护栏与平台硬拦截仍然生效。
	God bool
}

// Result 是一次门控结论。
type Result struct {
	// Allowed 是否放行。
	Allowed bool
	// Asked 是否触发了人工询问（代理模式）。
	Asked bool
	// Reason 拒绝原因（Allowed=false 时给模型看）。
	Reason string
}

// Gate 是工具调用门控。
type Gate struct {
	mode     Mode
	policy   Policy
	approver Approver
	hard     HardBlock
}

// New 创建门控。approver 为 nil 时，代理模式遇到需要询问的动作一律拒绝。
func New(mode Mode, policy Policy, approver Approver, hard HardBlock) *Gate {
	return &Gate{mode: mode, policy: policy, approver: approver, hard: hard}
}

// Mode 返回当前模式。
func (g *Gate) Mode() Mode { return g.mode }

// Authorize 对一次工具调用做门控，返回是否放行。
//
// 规则：
//  1. 命中平台高危命令硬拦截 → 一律拒绝；
//  2. 问答模式 → 只读放行，执行类拒绝（提示切换代理模式）；
//  3. 代理模式 → 确定风险等级（无固有等级的工具按命令文本分级；有固有等级的
//     工具以固有等级为档位，命令文本被判为 Critical 时按 Critical 兜底）；
//  4. Critical 且 BlockCritical → 一律拒绝；
//  5. 上帝模式 → 直接放行；
//  6. 未强制确认且（强制自动或风险不高于 AutoUpTo）→ 自动放行；
//  7. 其余走 Approver 询问，拒绝或询问失败都按拒绝处理。
func (g *Gate) Authorize(ctx context.Context, req Request) (Result, error) {
	if req.Kind == KindExec && g.hard != nil && g.hard(req.Command) {
		return Result{Allowed: false, Reason: "命中平台高危命令拦截规则，已阻止"}, ErrDenied
	}
	if g.mode == ModeAsk {
		if req.Kind == KindRead {
			return Result{Allowed: true}, nil
		}
		return Result{Allowed: false, Reason: "问答模式只回答问题，不执行操作；请切换到代理模式"}, ErrDenied
	}
	// 代理模式：确定本次动作的风险等级与理由。
	level := req.BaseLevel
	var reasons []string
	if req.Kind == KindExec && req.Command != "" {
		assessment := risk.Classify(req.Command)
		switch {
		case level == risk.Low:
			// 无工具固有等级（如 terminal_exec）：完全按命令文本分级。
			level = assessment.Level
			reasons = assessment.Reasons
		case assessment.Level >= risk.Critical:
			// 有固有等级的工具：档位以固有等级为准，但命令文本被判定为
			// 极高危时按 Critical 兜底，避免组装命令里的破坏性操作被放行。
			level = risk.Critical
			reasons = assessment.Reasons
		}
	}
	if len(reasons) == 0 && level > risk.Low {
		reasons = []string{"工具固有风险等级：" + level.String()}
	}
	if level == risk.Critical && g.policy.BlockCritical {
		return Result{Allowed: false, Reason: "命令被判定为极高风险（Critical），已阻止"}, ErrDenied
	}
	if g.policy.God {
		// 上帝模式：除已拦截的 Critical 与平台硬拦截外一律自动放行。
		return Result{Allowed: true}, nil
	}
	// 分级授权策略已判定为 confirm 的调用：不再按风险上限自动放行。
	if !req.ForceConfirm && (req.ForceAuto || level <= g.policy.AutoUpTo) && level != risk.Critical {
		return Result{Allowed: true}, nil
	}
	if g.approver == nil {
		return Result{Allowed: false, Reason: "该操作风险较高，且当前没有可用的审批通道"}, ErrDenied
	}
	ok, err := g.approver(ctx, req, level, reasons)
	if err != nil {
		return Result{Allowed: false, Asked: true, Reason: "审批通道失败：" + err.Error()}, ErrDenied
	}
	if !ok {
		return Result{Allowed: false, Asked: true, Reason: "操作人拒绝了该操作"}, ErrDenied
	}
	return Result{Allowed: true, Asked: true}, nil
}
