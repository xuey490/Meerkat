package ai

import (
	"context"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"
)

// MCPHostScope 是外部 MCP 客户端可访问的纳管主机范围。
//
// 语义对齐 Motty 的「对代理开放的主机」：all=全部纳管主机，none=不允许任何主机，
// selected=仅 AgentIDs 白名单中的主机。对内部 AI 助手不生效，只约束对外 MCP 端点。
type MCPHostScope struct {
	// Mode 范围模式：all / none / selected。
	Mode string `json:"mode"`
	// AgentIDs 选中的主机（agent_id 稳定标识，仅 selected 模式使用）。
	AgentIDs []string `json:"agentIds"`
}

// ValidMCPHostScopeMode 判断主机授权范围模式是否合法。
func ValidMCPHostScopeMode(mode string) bool {
	return mode == "all" || mode == "none" || mode == "selected"
}

// Allows 判断指定主机是否在授权范围内。
//
// 参数 Parameters:
//   - agentID (string): 纳管主机标识（agent_id）。
//
// 返回 Returns:
//   - (bool): 是否允许访问；all 恒为 true，none 恒为 false。
func (s MCPHostScope) Allows(agentID string) bool {
	switch s.Mode {
	case "all":
		return true
	case "selected":
		for _, id := range s.AgentIDs {
			if id == agentID {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// Restricted 判断是否不是「全部主机」范围（用于对全平台汇总类工具做限制）。
func (s MCPHostScope) Restricted() bool { return s.Mode != "all" }

// MCPHostGrant 对应 sa_ai_mcp_host_grants 表：主机授权 scope=selected 时的白名单。
type MCPHostGrant struct {
	// AgentID 纳管主机标识（主键）。
	AgentID string `gorm:"column:agent_id;primaryKey;size:128" json:"agentId"`
	// CreatedAt 授权时间。
	CreatedAt time.Time `gorm:"column:create_time" json:"createdAt"`
}

// TableName 返回 sa_ai_mcp_host_grants 表名。
func (MCPHostGrant) TableName() string { return "sa_ai_mcp_host_grants" }

// mcpHostScopeCtxKey 是外部 MCP 调用上下文中的主机范围键。
type mcpHostScopeCtxKey struct{}

// withMCPHostScope 把主机授权范围放入上下文（仅对外 MCP 调用路径设置）。
func withMCPHostScope(ctx context.Context, scope MCPHostScope) context.Context {
	return context.WithValue(ctx, mcpHostScopeCtxKey{}, scope)
}

// mcpHostScopeFromContext 读取上下文里的主机授权范围；内部助手路径返回 false。
func mcpHostScopeFromContext(ctx context.Context) (MCPHostScope, bool) {
	scope, ok := ctx.Value(mcpHostScopeCtxKey{}).(MCPHostScope)
	return scope, ok
}

// GetMCPHostScope 读取当前对外 MCP 主机授权范围。
//
// 返回 Returns:
//   - scope (MCPHostScope): 当前范围（selected 时含白名单）。
//   - err (error): 读取设置或白名单失败时返回非 nil。
func (s *Service) GetMCPHostScope() (MCPHostScope, error) {
	values, err := s.Settings()
	if err != nil {
		return MCPHostScope{Mode: "none"}, err
	}
	mode := values[SettingMCPHostScopeMode]
	if !ValidMCPHostScopeMode(mode) {
		mode = "all"
	}
	scope := MCPHostScope{Mode: mode, AgentIDs: []string{}}
	if mode != "selected" {
		return scope, nil
	}
	var rows []MCPHostGrant
	if err := s.db.Order("agent_id ASC").Find(&rows).Error; err != nil {
		return MCPHostScope{Mode: "none"}, err
	}
	for _, row := range rows {
		if strings.TrimSpace(row.AgentID) != "" {
			scope.AgentIDs = append(scope.AgentIDs, row.AgentID)
		}
	}
	return scope, nil
}

// UpdateMCPHostScope 保存主机授权范围（模式与白名单在同一事务内更新）。
//
// 参数 Parameters:
//   - scope (MCPHostScope): 新范围；模式非法返回错误，AgentIDs 会去重并做长度校验。
//
// 返回 Returns:
//   - err (error): 校验失败或写库失败时返回非 nil。
func (s *Service) UpdateMCPHostScope(scope MCPHostScope) error {
	normalized, err := normalizeMCPHostScope(scope)
	if err != nil {
		return err
	}
	now := time.Now()
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&Setting{Key: SettingMCPHostScopeMode, Value: normalized.Mode, UpdatedAt: now}).Error; err != nil {
			return err
		}
		if err := tx.Where("1 = 1").Delete(&MCPHostGrant{}).Error; err != nil {
			return err
		}
		for _, id := range normalized.AgentIDs {
			if err := tx.Create(&MCPHostGrant{AgentID: id, CreatedAt: now}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// normalizeMCPHostScope 校验并规整主机授权范围（模式 + 去重后的主机列表）。
func normalizeMCPHostScope(scope MCPHostScope) (MCPHostScope, error) {
	if !ValidMCPHostScopeMode(scope.Mode) {
		return MCPHostScope{}, &settingError{msg: "MCP 主机授权范围只支持 all / none / selected"}
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(scope.AgentIDs))
	for _, raw := range scope.AgentIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		if len(id) > 128 {
			return MCPHostScope{}, &settingError{msg: "主机标识过长"}
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) > 500 {
		return MCPHostScope{}, &settingError{msg: "选中的主机数量过多"}
	}
	return MCPHostScope{Mode: scope.Mode, AgentIDs: ids}, nil
}

// splitListEntries 把逗号/分号/换行分隔的白名单文本解析为去空白条目列表。
func splitListEntries(value string) []string {
	raw := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r'
	})
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// validateHostList 校验允许的 Host 列表（支持 * 与 *.domain 通配）。
func validateHostList(value string) error {
	if len(strings.TrimSpace(value)) > 500 {
		return &settingError{msg: "允许的 Host 列表过长"}
	}
	for _, item := range splitListEntries(value) {
		if item == "*" {
			continue
		}
		if strings.Contains(item, "://") || strings.ContainsAny(item, " \t/\\") {
			return &settingError{msg: "Host 列表项不能包含协议或路径: " + item}
		}
	}
	return nil
}

// validateOriginList 校验允许的 Origin 列表（* 或 http(s)://host[:port]）。
func validateOriginList(value string) error {
	if len(strings.TrimSpace(value)) > 500 {
		return &settingError{msg: "允许的 Origin 列表过长"}
	}
	for _, item := range splitListEntries(value) {
		if item == "*" {
			continue
		}
		if !strings.HasPrefix(item, "http://") && !strings.HasPrefix(item, "https://") {
			return &settingError{msg: "Origin 必须以 http:// 或 https:// 开头: " + item}
		}
		u, err := url.Parse(item)
		if err != nil || u.Host == "" {
			return &settingError{msg: "Origin 格式不合法: " + item}
		}
	}
	return nil
}
