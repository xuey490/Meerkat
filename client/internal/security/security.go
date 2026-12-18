// Package security 提供 monitor-agent 的本机安全检查能力（响应中心下发的
// SecurityScanRequest）：安全基线体检与威胁扫描，产出自包含 JSON 结果。
//
// 检查逻辑与 webserver 侧 internal/security 包同源（移植自 opsmini），此处是
// Agent 模块的独立精简副本——client 与 webserver 是两个 Go module，无法共享
// internal 包。改检查项时两边同步。评分公式（基线 40 分制，warn 半权重）与
// webserver 的 ComputeScore 保持一致，保证多机汇总口径统一。
//
// TODO(P2-3): 本包与 webserver/internal/security 是同一套扫描逻辑的手工同步
// 副本（基线检查项、威胁扫描、评分公式双份维护），属跨模块重复代码。后续应
// 抽成独立共享 module（或以生成代码同步），消除「改一处忘一处」的风险；本轮
// 评审项仅要求标注，不做跨模块重构。
package security

import (
	"encoding/json"
	"fmt"
	"time"
)

// Status 三态结果。
const (
	StatusPass = "pass"
	StatusWarn = "warn"
	StatusFail = "fail"
)

// ItemResult 是单个基线检查项的结果（JSON 结构与 webserver 侧约定一致）。
type ItemResult struct {
	Key        string `json:"key"`
	Category   string `json:"category"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Detail     string `json:"detail"`
	Suggestion string `json:"suggestion"`
	Weight     int    `json:"weight"`
}

// Finding 是一个威胁条目。
type Finding struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Detail   string `json:"detail"`
	Severity string `json:"severity"`
}

// Payload 是一次检查的自包含结果（作为 payload_json 上报）。
type Payload struct {
	// ScanID 中心生成的扫描批次（原样回传）。
	ScanID int64 `json:"scanId"`
	// AgentID 上报主机。
	AgentID string `json:"agentId"`
	// Kind 结果类型：baseline / threat。
	Kind string `json:"kind"`
	// CollectedAt 采集时间。
	CollectedAt time.Time `json:"collectedAt"`
	// Items 基线检查项（baseline 类有效）。
	Items []ItemResult `json:"items,omitempty"`
	// Findings 威胁条目（threat 类有效）。
	Findings []Finding `json:"findings,omitempty"`
	// Score 基线得分（0-40；threat 类为 0）。
	Score int `json:"score"`
	// Grade 等级（优秀/良好/一般/危险）。
	Grade string `json:"grade"`
}

// CheckKinds 支持的检查类型。
var CheckKinds = []string{"baseline", "threat"}

// Run 执行指定类型的检查。
//
// 参数 Parameters:
//   - agentID (string): 上报主机 ID。
//   - scanID (int64): 中心生成的扫描批次。
//   - kind (string): baseline / threat；未知类型返回错误。
//
// 返回 Returns:
//   - payload (*Payload): 自包含结果；JSON 序列化后即为上报的 payload_json。
//   - err (error): 未知检查类型时返回非 nil。
func Run(agentID string, scanID int64, kind string) (*Payload, error) {
	now := time.Now().UTC()
	switch kind {
	case "baseline":
		items := RunBaseline()
		score, grade := BaselineScore(items)
		return &Payload{
			ScanID: scanID, AgentID: agentID, Kind: kind,
			CollectedAt: now, Items: items, Score: score, Grade: grade,
		}, nil
	case "threat":
		findings, err := ScanThreats()
		if err != nil {
			return nil, err
		}
		if findings == nil {
			findings = []Finding{}
		}
		return &Payload{
			ScanID: scanID, AgentID: agentID, Kind: kind,
			CollectedAt: now, Findings: findings,
		}, nil
	default:
		return nil, fmt.Errorf("未知检查类型: %s", kind)
	}
}

// Marshal 把结果序列化为 payload_json（给 proto 的 PayloadJSON 字段）。
func (p *Payload) Marshal() (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// BaselineScore 计算基线得分：得分 = int(40 × Σ(pass 权重) + Σ(warn 权重×0.5)) / Σ(全部权重)。
// 与 webserver 的 security.BaselineScore / ComputeScore 口径一致。
func BaselineScore(items []ItemResult) (int, string) {
	got, total := 0, 0
	for _, it := range items {
		w := it.Weight
		if w <= 0 {
			w = 1
		}
		total += w
		switch it.Status {
		case StatusPass:
			got += w
		case StatusWarn:
			got += w / 2
		}
	}
	if total == 0 {
		return 0, "危险"
	}
	score := 40 * got / total
	return score, gradeOf(score)
}

// gradeOf 分数 → 等级（与 webserver 口径一致）。
func gradeOf(score int) string {
	switch {
	case score >= 90:
		return "优秀"
	case score >= 75:
		return "良好"
	case score >= 60:
		return "一般"
	default:
		return "危险"
	}
}
