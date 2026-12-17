package notify

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// PrepareConfig 校验并整理前端提交的渠道配置。
//
// 做三件事，顺序不能变：
//  1. 合并旧密文——前端回显的是掩码（****abcd），用户没改密码时提交上来的就是这个掩码；
//     直接落库会把密码改成字面量 "****abcd"。因此掩码或空值一律沿用库中已解密的值。
//  2. 校验必填与格式——把「配置错了但保存成功」挡在保存阶段，而不是等第一次告警
//     推送失败才发现。群机器人地址填成内网地址、邮箱漏填收件人都属于这一类。
//  3. 加密敏感字段——只有通过校验的配置才会被加密写入。
//
// 参数 Parameters:
//   - channelType (string): 渠道类型。
//   - submittedJSON (string): 前端提交的配置 JSON（可能含掩码）。
//   - existing (*Channel): 已有渠道；新建时传 nil。
//
// 返回 Returns:
//   - configJSON (string): 可直接落库的配置 JSON。
//   - err (error): 校验失败时返回带具体原因的错误。
func (s *Service) PrepareConfig(channelType, submittedJSON string, existing *Channel) (string, error) {
	spec, ok := TypeSpecOf(channelType)
	if !ok {
		return "", fmt.Errorf("不支持的渠道类型 %s", channelType)
	}
	if !spec.Configurable {
		// 面板渠道没有可配项：忽略前端传上来的任何内容，避免脏字段进库。
		return "{}", nil
	}
	values := make(map[string]any, len(spec.Fields))
	raw := strings.TrimSpace(submittedJSON)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &values); err != nil {
			return "", fmt.Errorf("渠道配置不是合法 JSON: %w", err)
		}
	}
	// 旧值只解密一次：decodeConfig 内部会处理 enc: 前缀与密钥缺失的情况。
	previous := map[string]any{}
	if existing != nil {
		decoded, err := s.decodeConfig(*existing)
		if err != nil {
			return "", err
		}
		previous = decoded
	}
	for _, field := range spec.Fields {
		current := normalizeFieldValue(values[field.Key])
		if secretFields[field.Key] {
			// 掩码或空值：视为「不修改」，沿用旧明文；旧值也为空时保持为空。
			text := toString(current)
			if text == "" || isMasked(text) {
				values[field.Key] = previous[field.Key]
				continue
			}
		}
		values[field.Key] = current
	}
	if err := validateValues(channelType, values); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return s.EncryptConfig(channelType, string(encoded))
}

// validateValues 按渠道类型校验配置内容。
//
// 参数 Parameters:
//   - channelType (string): 渠道类型。
//   - values (map[string]any): 已合并的配置。
//
// 返回 Returns:
//   - err (error): 校验失败时返回带具体原因的错误。
func validateValues(channelType string, values map[string]any) error {
	spec, _ := TypeSpecOf(channelType)
	for _, field := range spec.Fields {
		if !field.Required {
			continue
		}
		if strings.TrimSpace(toString(values[field.Key])) == "" {
			return fmt.Errorf("请填写%s", field.Label)
		}
	}
	switch channelType {
	case ChannelEmail:
		host := strings.TrimSpace(toString(values["host"]))
		if strings.Contains(host, "://") || strings.Contains(host, "/") {
			return fmt.Errorf("SMTP 服务器只填主机名，不要带协议或路径")
		}
		port := toInt(values["port"])
		if port <= 0 || port > 65535 {
			return fmt.Errorf("SMTP 端口需在 1 ~ 65535 之间")
		}
		recipients := toStringSlice(values["to"])
		if len(recipients) == 0 {
			return fmt.Errorf("请填写收件人")
		}
		for _, recipient := range recipients {
			if !strings.Contains(recipient, "@") {
				return fmt.Errorf("收件人地址不合法：%s", recipient)
			}
		}
	case ChannelWeCom, ChannelDingTalk, ChannelFeishu, ChannelWebhook:
		if err := validateEndpoint(toString(values["url"])); err != nil {
			return err
		}
	}
	return nil
}

// validateEndpoint 校验 Webhook 地址。
//
// 只允许 http/https：填成 ftp:// 或裸域名时 http.Client 会在发送阶段才报错，
// 而那时的错误信息（unsupported protocol scheme）对运维几乎没有指向性。
//
// 参数 Parameters:
//   - endpoint (string): 地址。
//
// 返回 Returns:
//   - err (error): 非法时返回非 nil。
func validateEndpoint(endpoint string) error {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return fmt.Errorf("Webhook 地址不合法：%v", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("Webhook 地址需以 http:// 或 https:// 开头")
	}
	if parsed.Host == "" {
		return fmt.Errorf("Webhook 地址缺少主机名")
	}
	return nil
}

// normalizeFieldValue 把前端提交的字段值规整为可存储形态。
//
// 数组统一成 []string：前端可能传 ["a","b"]，也可能因为输入框是文本框而传 "a,b"。
//
// 参数 Parameters:
//   - raw (any): 原始值。
//
// 返回 Returns:
//   - value (any): 规整后的值。
func normalizeFieldValue(raw any) any {
	switch v := raw.(type) {
	case nil:
		return ""
	case []any:
		list := make([]string, 0, len(v))
		for _, item := range v {
			if text := strings.TrimSpace(toString(item)); text != "" {
				list = append(list, text)
			}
		}
		return list
	case string:
		// 逗号/换行分隔的收件人列表在文本域里很常见，这里统一拆开。
		if strings.ContainsAny(v, ",\n") {
			list := make([]string, 0, 4)
			for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '\n' }) {
				if text := strings.TrimSpace(part); text != "" {
					list = append(list, text)
				}
			}
			return list
		}
		return strings.TrimSpace(v)
	default:
		return raw
	}
}

// isMasked 判断字段值是否为脱敏掩码。
//
// 参数 Parameters:
//   - text (string): 字段值。
//
// 返回 Returns:
//   - masked (bool): 是否为掩码。
func isMasked(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), "****")
}

// toString 把任意值转为字符串。
//
// 参数 Parameters:
//   - raw (any): 原始值。
//
// 返回 Returns:
//   - text (string): 字符串值。
func toString(raw any) string {
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%f", v), "0"), ".")
	default:
		return fmt.Sprintf("%v", v)
	}
}

// toInt 把任意值转为整数。
//
// 参数 Parameters:
//   - raw (any): 原始值。
//
// 返回 Returns:
//   - value (int): 整数值；无法转换时为 0。
func toInt(raw any) int { return intValueOf(raw) }

// toStringSlice 把任意值转为去空的字符串列表。
//
// 参数 Parameters:
//   - raw (any): 原始值。
//
// 返回 Returns:
//   - list ([]string): 字符串列表。
func toStringSlice(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		list := make([]string, 0, len(v))
		for _, item := range v {
			if text := strings.TrimSpace(toString(item)); text != "" {
				list = append(list, text)
			}
		}
		return list
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return []string{strings.TrimSpace(v)}
	default:
		return nil
	}
}

// ChannelView 是渠道对外视图（配置已脱敏）。
//
// 放在 notify 包而不是 API 层：脱敏逻辑依赖解密密钥，只有服务内部知道哪些字段是密文。
type ChannelView struct {
	// ID 主键。
	ID uint `json:"id"`
	// Name 渠道名称。
	Name string `json:"name"`
	// Type 渠道类型。
	Type string `json:"type"`
	// TypeLabel 类型中文名。
	TypeLabel string `json:"typeLabel"`
	// Config 脱敏后的配置。
	Config map[string]any `json:"config"`
	// Enabled 是否启用。
	Enabled bool `json:"enabled"`
	// CreatedAt 创建时间。
	CreatedAt string `json:"createdAt"`
	// UpdatedAt 更新时间。
	UpdatedAt string `json:"updatedAt"`
}

// View 把渠道转为对外视图（敏感字段脱敏）。
//
// 参数 Parameters:
//   - channel (Channel): 渠道。
//
// 返回 Returns:
//   - view (ChannelView): 对外视图。
func (s *Service) View(channel Channel) ChannelView {
	return ChannelView{
		ID:        channel.ID,
		Name:      channel.Name,
		Type:      channel.Type,
		TypeLabel: ChannelTypeLabel(channel.Type),
		Config:    s.MaskedConfig(channel),
		Enabled:   channel.Enabled,
		CreatedAt: formatTime(channel.CreatedAt),
		UpdatedAt: formatTime(channel.UpdatedAt),
	}
}

// formatTime 把时间格式化为前端可直接展示的字符串。
//
// 参数 Parameters:
//   - value (time.Time): 时间。
//
// 返回 Returns:
//   - text (string): 格式化为 yyyy-MM-dd HH:mm:ss；零值返回空串。
func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Format("2006-01-02 15:04:05")
}
