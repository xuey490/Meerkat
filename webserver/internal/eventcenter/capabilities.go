package eventcenter

import (
	"encoding/json"
	"fmt"
	"strings"
)

// 感知信号能力声明（对标 OpsMini sentinel.Capability 的服务端视角）。
//
// 数据来源优先级：
//  1. Agent 心跳上报的 perception_capabilities_json（权威：平台 × 开关 × 运行时）；
//  2. 无心跳数据（旧版 Agent）时按 agents.os 平台回退推断——按旧版 Agent 的
//     实际行为推断，避免把「未实现」伪装成「一切正常」。
//
// 消费方是信号流筛选器：不可用的类型禁用并给原因，让「没有数据」与
// 「没人采集」在界面上可区分。

// Capability 是一类感知信号的可用性说明。
type Capability struct {
	// Key 是稳定的机器标识（change/log/auth/file/proc/net/metric）。
	Key string `json:"key"`
	// Enabled 是否可用。
	Enabled bool `json:"enabled"`
	// Reason 只在不可用时给出，说明为什么、能不能补救。
	Reason string `json:"reason,omitempty"`
}

// AgentCapability 是一台主机的感知能力快照。
type AgentCapability struct {
	AgentID      string       `json:"agentId"`
	Hostname     string       `json:"hostname"`
	OS           string       `json:"os"`
	OnlineState  string       `json:"onlineState"`
	// Source 是能力表的来源：heartbeat（Agent 上报）/ platform（按平台推断）。
	Source       string       `json:"source"`
	Capabilities []Capability `json:"capabilities"`
}

// agentCapabilitiesRow 是 agents 表的查询投影。
type agentCapabilitiesRow struct {
	ID          string
	Hostname    string
	OS          string
	OnlineState string `gorm:"column:online_state"`
	// PerceptionCapabilitiesJSON 心跳上报的能力表（旧版 Agent 为 NULL）。
	PerceptionCapabilitiesJSON *string `gorm:"column:perception_capabilities_json"`
}

// Capabilities 返回主机的感知信号能力表（可按主机过滤）。
//
// 参数 Parameters:
//   - agentID (string): 主机过滤；空表示全部主机。
//
// 返回 Returns:
//   - list ([]AgentCapability): 每台主机一条。
//   - err (error): 查询失败时返回非 nil。
func (s *Service) Capabilities(agentID string) ([]AgentCapability, error) {
	var rows []agentCapabilitiesRow
	q := s.db.Table("agents").
		Select("id, hostname, os, online_state, perception_capabilities_json").
		Order("hostname").Limit(500)
	if agentID != "" {
		q = q.Where("id = ?", agentID)
	}
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	list := make([]AgentCapability, 0, len(rows))
	for _, r := range rows {
		ac := AgentCapability{
			AgentID:     r.ID,
			Hostname:    r.Hostname,
			OS:          r.OS,
			OnlineState: r.OnlineState,
		}
		if caps, ok := parseHeartbeatCapabilities(r.PerceptionCapabilitiesJSON); ok {
			ac.Source = "heartbeat"
			ac.Capabilities = caps
		} else {
			ac.Source = "platform"
			ac.Capabilities = fallbackCapabilities(r.OS)
		}
		list = append(list, ac)
	}
	return list, nil
}

// parseHeartbeatCapabilities 解析心跳上报的能力 JSON。
// 结构不是 [{key,enabled,reason}]（旧版/损坏/为空）时返回 false，走平台回退。
func parseHeartbeatCapabilities(raw *string) ([]Capability, bool) {
	if raw == nil {
		return nil, false
	}
	text := strings.TrimSpace(*raw)
	if text == "" || text == "null" {
		return nil, false
	}
	var caps []Capability
	if err := json.Unmarshal([]byte(text), &caps); err != nil {
		return nil, false
	}
	if len(caps) == 0 {
		return nil, false
	}
	return caps, true
}

// fallbackCapabilities 按平台推断能力表（旧版 Agent 无心跳上报时的回退）。
//
// 推断口径 = 旧版 Agent 的真实行为：
//   - linux：auth/net 有实现，log/file/proc 无；
//   - windows：log（事件日志未接入）/ auth（stub）/ net（stub）都无；
//   - 其它/未知：变更与指标恒可用，其余按无实现处理。
func fallbackCapabilities(os string) []Capability {
	switch os {
	case "linux":
		return []Capability{
			{Key: "change", Enabled: true},
			{Key: "metric", Enabled: true},
			{Key: "auth", Enabled: true},
			{Key: "net", Enabled: true},
			{Key: "proc", Enabled: false, Reason: "当前 Agent 版本未实现进程异常采集，升级 Agent 后可用"},
			{Key: "file", Enabled: false, Reason: "当前 Agent 版本未实现文件安全检测，升级 Agent 后可用"},
			{Key: "log", Enabled: false, Reason: "当前 Agent 版本未实现日志增长检测，升级 Agent 后可用"},
		}
	case "windows":
		return []Capability{
			{Key: "change", Enabled: true},
			{Key: "metric", Enabled: true},
			{Key: "proc", Enabled: false, Reason: "当前 Agent 版本未实现进程异常采集，升级 Agent 后可用"},
			{Key: "file", Enabled: false, Reason: "当前 Agent 版本未实现关键文件检测，升级 Agent 后可用"},
			{Key: "net", Enabled: false, Reason: "当前 Agent 版本未实现外联采集，升级 Agent 后可用"},
			{Key: "auth", Enabled: false, Reason: "当前 Agent 版本未接入安全事件日志（4624/4625），升级 Agent 后可用"},
			{Key: "log", Enabled: false, Reason: "Windows 的日志在事件日志（.evtx）里，需要 EvtQuery 读取；文本 tail 实现不适用，因此不产生日志信号"},
		}
	default:
		return []Capability{
			{Key: "change", Enabled: true},
			{Key: "metric", Enabled: true},
		}
	}
}

// capabilityByKey 从能力表中取某一类（找不到时返回未知的禁用项）。
func capabilityByKey(caps []Capability, key string) Capability {
	for _, c := range caps {
		if strings.EqualFold(c.Key, key) {
			return c
		}
	}
	return Capability{Key: key, Enabled: false, Reason: fmt.Sprintf("Agent 未声明 %s 能力", key)}
}
