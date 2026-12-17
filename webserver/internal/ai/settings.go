package ai

import (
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
	// SettingMCPAllowHighRisk 是否允许通过 MCP 调用执行类工具（外部客户端无法弹审批框，默认关闭）。
	SettingMCPAllowHighRisk = "mcp.allow_high_risk"
)

// 默认值（与 Motty defaultAISettings() 对齐：低风险上限、30 步、60 行、脱敏开、留历史）。
var settingDefaults = map[string]string{
	SettingDefaultProvider:  "",
	SettingDefaultModel:     "",
	SettingAutoUpTo:         "low",
	SettingMaxSteps:         "30",
	SettingContextLines:     "60",
	SettingRedact:           "on",
	SettingKeepHistory:      "on",
	SettingToolPolicy:       "",
	SettingMCPEnabled:       "off",
	SettingMCPToken:         "",
	SettingMCPAllowHighRisk: "off",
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
	for _, r := range rows {
		if _, ok := settingDefaults[r.Key]; ok {
			values[r.Key] = r.Value
		}
	}
	return values, nil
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
