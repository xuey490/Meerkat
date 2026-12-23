// Package policy 是 AI 工具的分级授权策略层：把工具的固有风险等级与
// 管理员按工具配置的策略（auto / confirm / deny）合成一个执行决策。
//
// 决策优先级（对齐 OpsMini 的 PolicyFor，并对交互式门控做了衔接）：
//  1. 按工具覆盖值生效：deny / confirm / auto 都直接生效（auto 含 L2，
//     执行前仍会过 L3 护栏与门控的 Critical / 平台硬拦截）；
//  2. 无覆盖时按固有风险：L0 自动、L1 / L2 默认需确认——交互式助手会再把
//     这类「按风险」的需确认交给门控，按 ai.auto_up_to 的命令风险阈值与
//     具体命令分级判定是否自动放行；
//  3. 外部 MCP 工具未覆盖时默认需确认（白名单语义，来源标记 external）；
//  4. L3 不经由策略出现——护栏在策略之前已经拦截。
package policy

import (
	"encoding/json"
	"strings"

	"github.com/company/monitor-webserver/internal/ai/tools"
)

// 决策常量。
const (
	// DecideAuto 自动执行（不再询问）。
	DecideAuto = "auto"
	// DecideConfirm 需人工确认（交互走审批卡片，无人值守直接拒绝）。
	DecideConfirm = "confirm"
	// DecideDeny 已禁用：直接拒绝，不执行也不询问。
	DecideDeny = "deny"
)

// 决策来源常量（Decision.Source）。
const (
	// SourceOverride 管理员按工具显式覆盖（auto / confirm / deny）。
	SourceOverride = "override"
	// SourceRisk 未覆盖时按工具固有风险等级推导。
	SourceRisk = "risk"
	// SourceExternal 外部 MCP 工具未覆盖时的白名单默认（需确认）。
	SourceExternal = "external"
)

// Map 是按工具名的策略覆盖表：{"terminal_exec": "confirm", ...}。
// nil 或缺项表示「按固有风险等级决定」。
type Map map[string]string

// ParseMap 解析策略 JSON（sa_ai_settings 里 ai.tool_policy 的值）。
// 空串返回空表；非法 JSON 或非法取值返回错误。
func ParseMap(raw string) (Map, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Map{}, nil
	}
	var m Map
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil, err
	}
	for k, v := range m {
		switch v {
		case DecideAuto, DecideConfirm, DecideDeny:
		default:
			return nil, &Error{Msg: "工具 " + k + " 的策略只支持 auto / confirm / deny"}
		}
	}
	return m, nil
}

// Error 是策略解析错误（消息可直接展示）。
type Error struct{ Msg string }

// Error 实现 error 接口。
func (e *Error) Error() string { return e.Msg }

// ValidateMap 校验策略表的取值合法性（保存前调用）。
func ValidateMap(m Map) error {
	for k, v := range m {
		if strings.TrimSpace(k) == "" {
			return &Error{Msg: "工具名不能为空"}
		}
		switch v {
		case DecideAuto, DecideConfirm, DecideDeny:
		default:
			return &Error{Msg: "工具 " + k + " 的策略只支持 auto / confirm / deny"}
		}
	}
	return nil
}

// Decision 是一次策略判定。
type Decision struct {
	// Action 生效动作：auto / confirm / deny。
	Action string
	// Source 决策来源：override（按工具覆盖）或 risk（按固有等级）。
	Source string
}

// Decide 对一个工具做策略判定。
//
// 参数 Parameters:
//   - spec (tools.Spec): 工具定义（使用其生效风险等级；External 标记外部 MCP 工具）。
//   - overrides (Map): 管理员按工具的覆盖表；可为 nil。
func Decide(spec tools.Spec, overrides Map) Decision {
	if v, ok := overrides[spec.Name]; ok {
		switch v {
		case DecideDeny, DecideConfirm:
			return Decision{Action: v, Source: SourceOverride}
		case DecideAuto:
			// 显式 auto 覆盖对所有工具生效（含 L2）；执行前仍过 L3 护栏与
			// 门控的 Critical / 平台硬拦截。
			return Decision{Action: DecideAuto, Source: SourceOverride}
		}
	}
	if spec.EffectiveRisk() == tools.RiskReadonly {
		// 外部 MCP 工具的白名单语义：默认需确认，管理员显式设为 auto 才放行。
		if spec.External {
			return Decision{Action: DecideConfirm, Source: SourceExternal}
		}
		return Decision{Action: DecideAuto, Source: SourceRisk}
	}
	return Decision{Action: DecideConfirm, Source: SourceRisk}
}

// Effective 返回每个工具的生效决策表（工具权限页展示用）。
func Effective(specs []tools.Spec, overrides Map) []Entry {
	out := make([]Entry, 0, len(specs))
	for _, s := range specs {
		d := Decide(s, overrides)
		out = append(out, Entry{
			Name:        s.Name,
			Description: s.Description,
			Risk:        s.EffectiveRisk(),
			Kind:        s.Kind,
			Override:    overrides[s.Name],
			Action:      d.Action,
			Source:      d.Source,
			Transform:   s.Kind == tools.KindExec,
		})
	}
	return out
}

// Entry 是工具权限页的一行：工具、用途描述、风险、覆盖值与生效决策。
type Entry struct {
	// Name 工具名。
	Name string `json:"name"`
	// Description 工具用途描述（给管理员阅读）。
	Description string `json:"description"`
	// Risk 风险等级（readonly / low_write / high_write）。
	Risk string `json:"risk"`
	// Kind 动作类别（read / exec）。
	Kind string `json:"kind"`
	// Override 管理员覆盖值；空串表示未配置（按默认）。
	Override string `json:"override"`
	// Action 生效动作（auto / confirm / deny）。
	Action string `json:"action"`
	// Source 决策来源（override / risk）。
	Source string `json:"source"`
	// Transform 是否属于执行类动作（执行类才可能需要审批）。
	Transform bool `json:"transform"`
}
