package notify

// FieldSpec 描述渠道配置中的一个表单字段。
//
// 字段元数据放在后端而不是前端，理由与告警指标的 MetricSpec 一致：
// 新增一种渠道时只改后端一处，前端表单自动多出对应输入项；
// 若写死在前端，漏改一处就会出现「后端能存、前端填不了」的字段。
type FieldSpec struct {
	// Key 配置 JSON 中的键名。
	Key string `json:"key"`
	// Label 中文标签。
	Label string `json:"label"`
	// Type 控件类型：text / password / number / switch / list。
	Type string `json:"type"`
	// Required 是否必填。
	Required bool `json:"required"`
	// Placeholder 输入提示。
	Placeholder string `json:"placeholder"`
	// Help 口径说明（显示在输入框下方）。
	Help string `json:"help"`
	// Default 默认值。
	Default any `json:"default"`
}

// TypeSpec 描述一种通知渠道类型。
type TypeSpec struct {
	// Type 类型标识。
	Type string `json:"type"`
	// Label 中文名。
	Label string `json:"label"`
	// Description 用途说明。
	Description string `json:"description"`
	// Configurable 是否需要配置；面板渠道为 false（它没有可配项）。
	Configurable bool `json:"configurable"`
	// Fields 配置字段。
	Fields []FieldSpec `json:"fields"`
}

// TypeSpecs 返回全部渠道类型的定义（前端渲染渠道表单与类型下拉用）。
//
// 返回 Returns:
//   - specs ([]TypeSpec): 渠道类型定义。
func TypeSpecs() []TypeSpec {
	return []TypeSpec{
		{
			Type:        ChannelPanel,
			Label:       ChannelTypeLabel(ChannelPanel),
			Description: "告警记录在告警中心与站内铃铛可见，无需配置，始终生效。",
		},
		{
			Type:         ChannelEmail,
			Label:        ChannelTypeLabel(ChannelEmail),
			Description:  "通过 SMTP 发送邮件；465 端口走隐式 TLS，587/25 走 STARTTLS。",
			Configurable: true,
			Fields: []FieldSpec{
				{Key: "host", Label: "SMTP 服务器", Type: "text", Required: true,
					Placeholder: "smtp.example.com"},
				{Key: "port", Label: "端口", Type: "number", Required: true, Default: 465,
					Help: "465 为隐式 TLS，587/25 为 STARTTLS"},
				{Key: "username", Label: "登录账号", Type: "text",
					Placeholder: "alert@example.com", Help: "留空表示匿名发信"},
				{Key: "password", Label: "登录密码 / 授权码", Type: "password",
					Help: "加密存储；回显为掩码，留空表示不修改"},
				{Key: "from", Label: "发件人地址", Type: "text",
					Placeholder: "alert@example.com", Help: "留空时取登录账号"},
				{Key: "to", Label: "收件人", Type: "list", Required: true,
					Placeholder: "ops@example.com", Help: "多个收件人用逗号分隔"},
				{Key: "implicitTls", Label: "强制隐式 TLS", Type: "switch",
					Help: "端口不是 465 但服务端要求隐式 TLS 时打开"},
			},
		},
		{
			Type:         ChannelWeCom,
			Label:        ChannelTypeLabel(ChannelWeCom),
			Description:  "企业微信群机器人；在群设置 → 群机器人中添加后复制 Webhook 地址。",
			Configurable: true,
			Fields: []FieldSpec{
				{Key: "url", Label: "Webhook 地址", Type: "text", Required: true,
					Placeholder: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..."},
			},
		},
		{
			Type:         ChannelDingTalk,
			Label:        ChannelTypeLabel(ChannelDingTalk),
			Description:  "钉钉群机器人；安全设置选「加签」时把密钥一并填入。",
			Configurable: true,
			Fields: []FieldSpec{
				{Key: "url", Label: "Webhook 地址", Type: "text", Required: true,
					Placeholder: "https://oapi.dingtalk.com/robot/send?access_token=..."},
				{Key: "secret", Label: "加签密钥", Type: "password",
					Help: "安全设置选「加签」时必填（SEC 开头）；加密存储，留空表示不修改"},
			},
		},
		{
			Type:         ChannelFeishu,
			Label:        ChannelTypeLabel(ChannelFeishu),
			Description:  "飞书群机器人；开启「签名校验」时把密钥一并填入。",
			Configurable: true,
			Fields: []FieldSpec{
				{Key: "url", Label: "Webhook 地址", Type: "text", Required: true,
					Placeholder: "https://open.feishu.cn/open-apis/bot/v2/hook/..."},
				{Key: "secret", Label: "签名密钥", Type: "password",
					Help: "开启签名校验时必填；加密存储，留空表示不修改"},
			},
		},
		{
			Type:         ChannelWebhook,
			Label:        ChannelTypeLabel(ChannelWebhook),
			Description:  "向任意地址 POST 结构化 JSON，便于对接自建工单或值班系统。",
			Configurable: true,
			Fields: []FieldSpec{
				{Key: "url", Label: "回调地址", Type: "text", Required: true,
					Placeholder: "https://ops.example.com/hooks/meerkat",
					Help:        "接收 {title,text,level,event,agent,alertId} 六个字段"},
			},
		},
	}
}

// TypeSpecOf 按类型标识查渠道类型定义。
//
// 参数 Parameters:
//   - channelType (string): 渠道类型。
//
// 返回 Returns:
//   - spec (TypeSpec): 类型定义；未知类型时仅回填 Type 与 Label。
//   - ok (bool): 是否为已知类型。
func TypeSpecOf(channelType string) (TypeSpec, bool) {
	for _, spec := range TypeSpecs() {
		if spec.Type == channelType {
			return spec, true
		}
	}
	return TypeSpec{Type: channelType, Label: ChannelTypeLabel(channelType)}, false
}

// requiredFields 返回某类型渠道的必填字段名。
//
// 参数 Parameters:
//   - channelType (string): 渠道类型。
//
// 返回 Returns:
//   - keys ([]string): 必填字段名。
func requiredFields(channelType string) []string {
	spec, ok := TypeSpecOf(channelType)
	if !ok {
		return nil
	}
	keys := make([]string, 0, len(spec.Fields))
	for _, field := range spec.Fields {
		if field.Required {
			keys = append(keys, field.Key)
		}
	}
	return keys
}
