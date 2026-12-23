package ai

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/policy"
)

// 助手行为设置键（语义与 Motty 的 ai.* 状态键对齐，按 Web 场景取舍）。
const (
	// SettingDefaultProvider 默认服务商 ID。
	SettingDefaultProvider = "ai.default_provider"
	// SettingDefaultModel 默认模型名。
	SettingDefaultModel = "ai.default_model"
	// SettingAutoUpTo 无需确认直接执行的风险上限：low / medium / high / god。
	SettingAutoUpTo = "ai.auto_up_to"
	// AutoUpToGod 是「无需确认直接执行」的上帝模式取值：跳过一切人工确认
	// （含按工具覆盖的 confirm 与外部 MCP 白名单默认），仅保留 Critical 拦截、
	// L3 护栏与平台高危命令硬拦截。仅对交互式 AI 助手生效。
	AutoUpToGod = "god"
	// SettingMaxSteps 一次代理运行最多调用工具的次数。
	SettingMaxSteps = "ai.max_steps"
	// SettingContextLines 问答模式随问题发送的终端可见行数：0/30/60/120。
	SettingContextLines = "ai.context_lines"
	// SettingRedact 发送给模型前遮蔽密码、密钥与令牌：on / off。
	SettingRedact = "ai.redact"
	// SettingKeepHistory 对话保存在本机数据库：on / off。
	SettingKeepHistory = "ai.keep_history"
	// SettingToolPolicy 按工具的分级授权覆盖表（JSON：{"terminal_exec":"confirm"}）。
	SettingToolPolicy = "ai.tool_policy"
	// SettingMCPEnabled 对外 MCP Server 端点开关：on / off。
	SettingMCPEnabled = "mcp.enabled"
	// SettingMCPToken 对外 MCP Server 的 Bearer Token（≥24 字符可打印 ASCII）。
	SettingMCPToken = "mcp.token"
	// SettingMCPAllowHighRisk 旧版二元高危开关（仅用于兼容迁移；新逻辑以 mcp.mode 为准）。
	SettingMCPAllowHighRisk = "mcp.allow_high_risk"
	// SettingMCPMode 对外 MCP 访问级别：observe / ask / allow-all。
	SettingMCPMode = "mcp.mode"
	// SettingMCPPublicURL 对外 MCP 端点的公开展示地址（可选；空则按当前站点 origin + /mcp）。
	SettingMCPPublicURL = "mcp.public_url"
	// SettingMCPAllowedHosts 允许的 Host 白名单（逗号/换行分隔；空表示不限制 Host）。
	SettingMCPAllowedHosts = "mcp.allowed_hosts"
	// SettingMCPAllowedOrigins 允许的 Origin 白名单（逗号/换行分隔；空表示仅同源与回环放行）。
	SettingMCPAllowedOrigins = "mcp.allowed_origins"
	// SettingMCPHostScopeMode 主机授权范围模式：all / none / selected。
	SettingMCPHostScopeMode = "mcp.host_scope_mode"
	// SettingMCPTransferRoots 本地传输目录白名单（逗号/换行分隔的绝对路径；
	// sftp_upload / sftp_download 只能访问这些目录及其子目录，空表示禁用本地传输）。
	SettingMCPTransferRoots = "mcp.transfer_roots"
)

// 对外 MCP 访问级别常量（与 policy 的 auto/confirm/deny 组合使用）。
const (
	// MCPModeObserve 观察：仅发布并允许只读工具。
	MCPModeObserve = "observe"
	// MCPModeAsk 询问：只读自动执行，其余写操作进入平台审批。
	MCPModeAsk = "ask"
	// MCPModeAllowAll 全部允许：非禁用工具全部免审批执行（开启前需二次确认）。
	MCPModeAllowAll = "allow-all"
)

// 默认值（与 Motty defaultAISettings() 对齐：低风险上限、30 步、60 行、脱敏开、留历史）。
var settingDefaults = map[string]string{
	SettingDefaultProvider:   "",
	SettingDefaultModel:      "",
	SettingAutoUpTo:          "low",
	SettingMaxSteps:          "30",
	SettingContextLines:      "60",
	SettingRedact:            "on",
	SettingKeepHistory:       "on",
	SettingToolPolicy:        "",
	SettingMCPEnabled:        "off",
	SettingMCPToken:          "",
	SettingMCPAllowHighRisk:  "off",
	SettingMCPMode:           MCPModeObserve,
	SettingMCPPublicURL:      "",
	SettingMCPAllowedHosts:   "",
	SettingMCPAllowedOrigins: "",
	SettingMCPHostScopeMode:  "all",
	SettingMCPTransferRoots:  "",
}

// Settings 返回全部助手设置（未设置的键返回默认值）。
func (s *Service) Settings() (map[string]string, error) {
	values := make(map[string]string, len(settingDefaults))
	for k, v := range settingDefaults {
		values[k] = v
	}
	var rows []Setting
	if err := s.db.Find(&rows).Error; err != nil {
		return nil, err
	}
	seenMode := false
	legacyHighRisk := false
	for _, r := range rows {
		if r.Key == SettingMCPAllowHighRisk {
			legacyHighRisk = r.Value == "on"
		}
		if _, ok := settingDefaults[r.Key]; ok {
			values[r.Key] = r.Value
			if r.Key == SettingMCPMode {
				seenMode = true
			}
		}
	}
	// 兼容旧库：只存过 mcp.allow_high_risk 时映射成新访问级别。
	if !seenMode && legacyHighRisk {
		values[SettingMCPMode] = MCPModeAllowAll
	}
	values[SettingMCPAllowHighRisk] = boolSettingValue(values[SettingMCPMode] == MCPModeAllowAll)
	if !ValidMCPMode(values[SettingMCPMode]) {
		values[SettingMCPMode] = MCPModeObserve
	}
	if !ValidMCPHostScopeMode(values[SettingMCPHostScopeMode]) {
		values[SettingMCPHostScopeMode] = "all"
	}
	return values, nil
}

// ValidMCPMode 判断 MCP 访问级别取值是否合法。
func ValidMCPMode(mode string) bool {
	return mode == MCPModeObserve || mode == MCPModeAsk || mode == MCPModeAllowAll
}

// MCPModeRank 返回访问级别的高低顺序（观察 < 询问 < 全部允许），
// 用于判断级别升降（降低时需取消已放行的在途调用）。
func MCPModeRank(mode string) int {
	switch mode {
	case MCPModeAsk:
		return 1
	case MCPModeAllowAll:
		return 2
	default:
		return 0
	}
}

// mcpModeOf 从设置值中解析访问级别，非法值按观察处理。
func mcpModeOf(values map[string]string) string {
	mode := values[SettingMCPMode]
	if !ValidMCPMode(mode) {
		return MCPModeObserve
	}
	return mode
}

// UpdateSettings 部分更新助手设置；键不在白名单内时报错，值不合法时报错。
func (s *Service) UpdateSettings(patch map[string]string) error {
	for key, value := range patch {
		if _, ok := settingDefaults[key]; !ok {
			return errInvalidSetting(key)
		}
		if err := validateSetting(key, value); err != nil {
			return err
		}
	}
	for key, value := range patch {
		row := Setting{Key: key, Value: value, UpdatedAt: time.Now()}
		if err := s.db.Save(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func errInvalidSetting(key string) error {
	return &settingError{msg: "不支持的设置项: " + key}
}

func validateSetting(key, value string) error {
	switch key {
	case SettingDefaultProvider:
		if value != "" && parseUint(value) == 0 {
			return &settingError{msg: "默认服务商 ID 无效"}
		}
	case SettingDefaultModel:
		if len(value) > 256 {
			return &settingError{msg: "默认模型名过长"}
		}
	case SettingAutoUpTo:
		switch value {
		case "low", "medium", "high", AutoUpToGod:
		default:
			return &settingError{msg: "风险等级只支持 low / medium / high / god"}
		}
	case SettingMaxSteps:
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 100 {
			return &settingError{msg: "最大步数范围 1-100"}
		}
	case SettingContextLines:
		switch value {
		case "0", "30", "60", "120":
		default:
			return &settingError{msg: "终端上下文行数只支持 0 / 30 / 60 / 120"}
		}
	case SettingRedact, SettingKeepHistory, SettingMCPEnabled, SettingMCPAllowHighRisk:
		if value != "on" && value != "off" {
			return &settingError{msg: "取值只支持 on / off"}
		}
	case SettingMCPMode:
		if !ValidMCPMode(value) {
			return &settingError{msg: "MCP 访问级别只支持 observe / ask / allow-all"}
		}
	case SettingMCPPublicURL:
		value = strings.TrimSpace(value)
		if value != "" {
			if len(value) > 500 {
				return &settingError{msg: "MCP 对外地址过长"}
			}
			if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
				return &settingError{msg: "MCP 对外地址必须以 http:// 或 https:// 开头"}
			}
		}
	case SettingMCPAllowedHosts:
		if err := validateHostList(value); err != nil {
			return err
		}
	case SettingMCPAllowedOrigins:
		if err := validateOriginList(value); err != nil {
			return err
		}
	case SettingMCPHostScopeMode:
		if !ValidMCPHostScopeMode(value) {
			return &settingError{msg: "MCP 主机授权范围只支持 all / none / selected"}
		}
	case SettingMCPTransferRoots:
		if err := validateTransferRoots(value); err != nil {
			return err
		}
	case SettingToolPolicy:
		if strings.TrimSpace(value) != "" {
			if _, err := policy.ParseMap(value); err != nil {
				return &settingError{msg: "工具策略 JSON 不合法: " + err.Error()}
			}
		}
	case SettingMCPToken:
		if strings.TrimSpace(value) != "" {
			if len(value) < MCPTokenMinLen {
				return &settingError{msg: "MCP 令牌长度不能少于 " + strconv.Itoa(MCPTokenMinLen) + " 个字符"}
			}
			for i := 0; i < len(value); i++ {
				if value[i] <= ' ' || value[i] >= 0x7f {
					return &settingError{msg: "MCP 令牌必须为不含空格的可打印 ASCII"}
				}
			}
		}
	}
	return nil
}

type settingError struct{ msg string }

func (e *settingError) Error() string { return e.msg }

// validateTransferRoots 校验本地传输目录白名单（逗号/分号/换行分隔的绝对路径）。
func validateTransferRoots(value string) error {
	if len(strings.TrimSpace(value)) > 500 {
		return &settingError{msg: "MCP 本地传输目录列表过长"}
	}
	for _, item := range splitListEntries(value) {
		if !filepath.IsAbs(item) {
			return &settingError{msg: "传输目录必须是绝对路径: " + item}
		}
	}
	return nil
}

// BoolSetting 把 on/off 设置值读成布尔。
func BoolSetting(values map[string]string, key string) bool {
	return values[key] != "off"
}

// IntSetting 把数字设置值读成整数（非法回落默认值）。
func IntSetting(values map[string]string, key string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(values[key]))
	if err != nil {
		return fallback
	}
	return n
}
