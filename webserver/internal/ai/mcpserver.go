package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/company/monitor-webserver/internal/ai/guard"
	"github.com/company/monitor-webserver/internal/ai/mcp"
	"github.com/company/monitor-webserver/internal/ai/policy"
	"github.com/company/monitor-webserver/internal/ai/tools"
)

// MCPServerConfig 是对外 MCP 端点的配置视图（GET/PUT /ai/mcp-server 的载体）。
type MCPServerConfig struct {
	// Enabled 端点是否启用。
	Enabled bool `json:"enabled"`
	// Token Bearer 令牌（管理页查看/复制；为空表示尚未生成，首次启用时自动生成）。
	Token string `json:"token"`
	// AllowHighRisk 是否允许通过 MCP 调用非只读工具（外部客户端无法弹审批框，默认关闭）。
	AllowHighRisk bool `json:"allowHighRisk"`
	// Endpoint 端点路径（固定 /mcp）。
	Endpoint string `json:"endpoint"`
}

// mcpFacade 持有对外 MCP Server 实例及其构建参数（参数变化才重建）。
type mcpFacade struct {
	mu       sync.Mutex
	server   *mcp.Server
	builtKey string
}

// GetMCPHandler 返回挂载在 /mcp 的 HTTP 处理器。
//
// 端点未启用时返回一个恒 403 的处理器（路由无需动态摘挂）；已启用时
// 返回带 Bearer Token 鉴权的 MCP 处理器。令牌缺失时自动生成并落库。
//
// 返回 Returns:
//   - handler (http.Handler): 可直接挂载的处理器。
//   - err (error): 令牌生成或服务构建失败时返回非 nil。
func (s *Service) GetMCPHandler() (http.Handler, error) {
	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	if values[SettingMCPEnabled] != "on" {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Meerkat MCP server is disabled", http.StatusForbidden)
		}), nil
	}
	token, err := s.EnsureMCPToken()
	if err != nil {
		return nil, err
	}
	allowHighRisk := values[SettingMCPAllowHighRisk] == "on"
	facade := &s.mcpServer
	key := token + "|" + boolKey(allowHighRisk)
	facade.mu.Lock()
	defer facade.mu.Unlock()
	if facade.server != nil && facade.builtKey == key {
		return facade.server.Handler(), nil
	}
	server, err := mcp.New(mcp.Config{
		Token:       token,
		Catalog:     s.mcpCatalog(allowHighRisk),
		Dispatch:    s.mcpDispatch,
		ServerName:  "meerkat",
		Version:     "1",
		MaxBody:     mcp.DefaultMaxBody,
		CallTimeout: mcp.DefaultCallTimeout,
	})
	if err != nil {
		return nil, err
	}
	if facade.server != nil {
		facade.server.Close()
	}
	facade.server = server
	facade.builtKey = key
	return server.Handler(), nil
}

// InvalidateMCPServer 令已构建的 MCP Server 失效（配置保存后调用，下次请求按新参数重建）。
func (s *Service) InvalidateMCPServer() {
	facade := &s.mcpServer
	facade.mu.Lock()
	facade.builtKey = ""
	facade.mu.Unlock()
}

// boolKey 布尔转 key 片段。
func boolKey(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// mcpCatalog 返回当前应发布的工具目录。
//
// 默认只发布只读工具（平台级 L0 + 外部只读工具）；外部客户端无法呈现平台的
// 审批弹窗，非只读工具只有管理员显式开启 allowHighRisk 后才会发布。
func (s *Service) mcpCatalog(allowHighRisk bool) func() []mcp.CatalogEntry {
	return func() []mcp.CatalogEntry {
		out := []mcp.CatalogEntry{}
		appendFrom := func(reg *tools.Registry, onlyReadonly bool) {
			if reg == nil {
				return
			}
			for _, spec := range reg.Specs() {
				readOnly := spec.EffectiveRisk() == tools.RiskReadonly
				if onlyReadonly && !readOnly {
					continue
				}
				out = append(out, mcp.CatalogEntry{
					Name:        spec.Name,
					Description: spec.Description,
					InputSchema: spec.Schema,
					ReadOnly:    readOnly,
				})
			}
		}
		appendFrom(s.platformTools, true)
		appendFrom(s.externalTools, !allowHighRisk)
		return out
	}
}

// mcpDispatch 执行一次来自外部 MCP 客户端的工具调用。
//
// 与内置 Agent 相同的安全管线：L3 护栏扫描 → 分级策略 → 执行；
// 唯一差异是没有审批通道——策略为 confirm 的调用直接拒绝（除非 allowHighRisk
// 显式放行非只读工具）。全程以 mcp-client 名义写审计日志。
func (s *Service) mcpDispatch(ctx context.Context, name string, args json.RawMessage) (string, bool) {
	registry := tools.NewRegistry()
	registry.MergeFrom(s.platformTools)
	registry.MergeFrom(s.externalTools)
	spec, known := registry.Get(name)
	if !known {
		return "未知工具 " + name, true
	}
	// L3 护栏：与内置 Agent 同一组规则。
	grd := guard.NewGuard(s.chatDataDirs)
	if v, hit := grd.ScanArgs(args); hit {
		slog.Warn("MCP 调用被 L3 护栏拒绝", "tool", name, "rule", v.Rule)
		return v.Reason, true
	}
	// 分级策略。
	values, err := s.Settings()
	if err != nil {
		return "读取策略失败：" + err.Error(), true
	}
	overrides, err := policyMapOf(values)
	if err != nil {
		return "策略配置不合法：" + err.Error(), true
	}
	allowHighRisk := values[SettingMCPAllowHighRisk] == "on"
	decision := policy.Decide(spec, overrides)
	readOnly := spec.EffectiveRisk() == tools.RiskReadonly
	if !readOnly && !allowHighRisk {
		return "该工具为非只读操作，对外 MCP 端点默认不开放；请在「AI 工具权限」中显式开启「允许 MCP 高危操作」。", true
	}
	switch decision.Action {
	case policy.DecideDeny:
		return "工具已被管理员禁用。", true
	case policy.DecideConfirm:
		if !allowHighRisk {
			return fmt.Sprintf("工具 %s 需人工确认，而外部 MCP 客户端无法呈现审批弹窗，已拒绝。", name), true
		}
	}
	// 执行。
	result, _, found, callErr := registry.Call(ctx, name, args)
	if !found {
		return "未知工具 " + name, true
	}
	if callErr != nil {
		result = "错误：" + callErr.Error()
	}
	slog.Info("MCP 远程工具调用", "tool", name, "operator", "mcp-client", "denied", false)
	return result, callErr != nil
}

// GetMCPServerConfig 返回对外 MCP 端点配置（含令牌，管理页展示/复制）。
func (s *Service) GetMCPServerConfig() (*MCPServerConfig, error) {
	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(values[SettingMCPToken])
	if values[SettingMCPEnabled] == "on" && token == "" {
		// 首次查看即生成，避免「开启后不知道令牌」的空窗。
		token, err = s.EnsureMCPToken()
		if err != nil {
			return nil, err
		}
	}
	return &MCPServerConfig{
		Enabled:       values[SettingMCPEnabled] == "on",
		Token:         token,
		AllowHighRisk: values[SettingMCPAllowHighRisk] == "on",
		Endpoint:      mcp.Path,
	}, nil
}

// UpdateMCPServerConfig 更新对外 MCP 端点配置；regenerateToken 为 true 时重置令牌。
func (s *Service) UpdateMCPServerConfig(enabled, allowHighRisk, regenerateToken bool) (*MCPServerConfig, error) {
	patch := map[string]string{
		SettingMCPEnabled:       boolSettingValue(enabled),
		SettingMCPAllowHighRisk: boolSettingValue(allowHighRisk),
	}
	if regenerateToken {
		token, err := GenerateMCPToken()
		if err != nil {
			return nil, err
		}
		patch[SettingMCPToken] = token
	}
	if err := s.UpdateSettings(patch); err != nil {
		return nil, err
	}
	s.InvalidateMCPServer()
	return s.GetMCPServerConfig()
}

// boolSettingValue 布尔转 on/off。
func boolSettingValue(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

// ToolPermissions 是工具权限页的完整视图：工具清单 + 当前策略 + MCP 连接状态。
type ToolPermissions struct {
	// Tools 每个工具的生效决策。
	Tools []policy.Entry `json:"tools"`
	// MCPServers 外部 MCP 服务连接状态。
	MCPServers []MCPConnStatus `json:"mcpServers"`
	// Overrides 当前按工具覆盖表（原样返回，便于前端回显）。
	Overrides policy.Map `json:"overrides"`
}

// GetToolPermissions 返回工具权限视图。
func (s *Service) GetToolPermissions() (*ToolPermissions, error) {
	values, err := s.Settings()
	if err != nil {
		return nil, err
	}
	overrides, err := policyMapOf(values)
	if err != nil {
		return nil, err
	}
	registry := tools.NewRegistry()
	registry.MergeFrom(s.platformTools)
	registry.MergeFrom(s.externalTools)
	servers, _ := s.MCPStatuses()
	return &ToolPermissions{
		Tools:      policy.Effective(registry.Specs(), overrides),
		MCPServers: servers,
		Overrides:  overrides,
	}, nil
}

// UpdateToolPolicy 更新按工具覆盖表（全量替换）。
func (s *Service) UpdateToolPolicy(overrides policy.Map) error {
	if err := policy.ValidateMap(overrides); err != nil {
		return err
	}
	raw, err := json.Marshal(overrides)
	if err != nil {
		return err
	}
	value := ""
	if len(overrides) > 0 {
		value = string(raw)
	}
	if err := s.UpdateSettings(map[string]string{SettingToolPolicy: value}); err != nil {
		return err
	}
	return nil
}
