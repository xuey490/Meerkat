package notify

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/remote"
	"github.com/company/monitor-webserver/internal/resourcealert"
)

// encryptedPrefix 标记 config_json 中的密文字段。
//
// 约定：值以 "enc:" 开头即为 AES-256-GCM 密文，其余按明文处理。
// 用前缀而不是「整段加密」的原因：渠道配置里有 host/port/to 这类**必须可读**的字段
// （前端要回显、要能校验），只有 password / secret 需要密文。
const encryptedPrefix = "enc:"

// 敏感字段名（写入时加密、读出时脱敏）。
var secretFields = map[string]bool{"password": true, "secret": true, "token": true}

// EmailConfig 是邮件渠道的配置。
type EmailConfig struct {
	// Host SMTP 服务器。
	Host string `json:"host"`
	// Port 端口：465 走隐式 TLS，587/25 走 STARTTLS。
	Port int `json:"port"`
	// Username 登录用户名（为空表示匿名发信）。
	Username string `json:"username"`
	// Password 登录密码（密文存储）。
	Password string `json:"password"`
	// From 发件人地址；为空时取 Username。
	From string `json:"from"`
	// To 收件人列表。
	To []string `json:"to"`
	// ImplicitTLS 是否强制隐式 TLS（端口非 465 但服务端要求时使用）。
	ImplicitTLS bool `json:"implicitTls"`
}

// WebhookConfig 是群机器人与通用 Webhook 渠道的配置。
type WebhookConfig struct {
	// URL 机器人地址。
	URL string `json:"url"`
	// Secret 加签密钥（钉钉/飞书）；密文存储，为空表示不加签。
	Secret string `json:"secret"`
}

// Options 是通知服务的构造参数。
type Options struct {
	// SecretKey 凭据加密密钥文本（为空时退化为明文存储并记警告）。
	SecretKey string
}

// Service 是告警通知的分发器，实现 resourcealert.Notifier。
type Service struct {
	// store 渠道与发送日志的持久化入口。
	store *Store
	// key 凭据加密密钥。
	key []byte
	// client HTTP 客户端（带超时，避免群机器人无响应时拖住评估协程）。
	client *http.Client
	// logger 结构化日志。
	logger *slog.Logger
}

// New 创建通知服务。
//
// 参数 Parameters:
//   - store (*Store): 持久化入口。
//   - opts (Options): 构造参数。
//   - logger (*slog.Logger): 日志器；nil 时使用 slog.Default()。
//
// 返回 Returns:
//   - service (*Service): 通知服务。
func New(store *Store, opts Options, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	service := &Service{
		store:  store,
		client: &http.Client{Timeout: 10 * time.Second},
		logger: logger,
	}
	if strings.TrimSpace(opts.SecretKey) != "" {
		service.key = remote.DeriveKey(opts.SecretKey)
	} else {
		logger.Warn("未配置通知凭据加密密钥，渠道密码将以明文存储")
	}
	return service
}

// Store 返回持久化入口（供 API 层做渠道 CRUD）。
//
// 返回 Returns:
//   - store (*Store): 持久化入口。
func (s *Service) Store() *Store { return s.store }

// EncryptConfig 加密配置 JSON 中的敏感字段。
//
// 参数 Parameters:
//   - channelType (string): 渠道类型（决定哪些字段是敏感字段）。
//   - configJSON (string): 明文配置 JSON。
//
// 返回 Returns:
//   - encrypted (string): 加密后的配置 JSON。
//   - err (error): JSON 非法或加密失败时返回非 nil。
func (s *Service) EncryptConfig(channelType, configJSON string) (string, error) {
	raw := strings.TrimSpace(configJSON)
	if raw == "" {
		return "{}", nil
	}
	values := make(map[string]any, 8)
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return "", fmt.Errorf("渠道配置不是合法 JSON: %w", err)
	}
	for name, value := range values {
		if !secretFields[name] {
			continue
		}
		text, ok := value.(string)
		if !ok || text == "" || strings.HasPrefix(text, encryptedPrefix) {
			continue
		}
		if len(s.key) != 32 {
			// 未配置密钥：保留明文，但已在构造时记过警告。
			continue
		}
		cipher, err := remote.EncryptSecret(s.key, text)
		if err != nil {
			return "", err
		}
		values[name] = encryptedPrefix + cipher
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// decodeConfig 解析渠道配置并解密敏感字段。
//
// 参数 Parameters:
//   - channel (Channel): 渠道。
//
// 返回 Returns:
//   - values (map[string]any): 解密后的配置。
//   - err (error): JSON 非法时返回非 nil。
func (s *Service) decodeConfig(channel Channel) (map[string]any, error) {
	raw := strings.TrimSpace(channel.ConfigJSON)
	if raw == "" {
		return map[string]any{}, nil
	}
	values := make(map[string]any, 8)
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("渠道配置不是合法 JSON: %w", err)
	}
	for name, value := range values {
		if !secretFields[name] {
			continue
		}
		text, ok := value.(string)
		if !ok || !strings.HasPrefix(text, encryptedPrefix) {
			continue
		}
		if len(s.key) != 32 {
			delete(values, name)
			continue
		}
		plain, err := remote.DecryptSecret(s.key, strings.TrimPrefix(text, encryptedPrefix))
		if err != nil {
			delete(values, name)
			continue
		}
		values[name] = plain
	}
	return values, nil
}

// MaskedConfig 返回可安全下发给前端的配置（敏感字段只留尾 4 位）。
//
// 参数 Parameters:
//   - channel (Channel): 渠道。
//
// 返回 Returns:
//   - masked (map[string]any): 脱敏后的配置。
func (s *Service) MaskedConfig(channel Channel) map[string]any {
	values, err := s.decodeConfig(channel)
	if err != nil {
		return map[string]any{}
	}
	for name := range values {
		if !secretFields[name] {
			continue
		}
		text, _ := values[name].(string)
		if text == "" {
			delete(values, name)
			continue
		}
		if len(text) <= 4 {
			values[name] = "****"
		} else {
			values[name] = "****" + text[len(text)-4:]
		}
	}
	return values
}

// Send 按规则绑定的渠道分发一条通知。
//
// 参数 Parameters:
//   - message (resourcealert.NotifyMessage): 待分发消息。
//
// 返回 Returns:
//   - result (resourcealert.NotifyResult): 分发结果。
func (s *Service) Send(message resourcealert.NotifyMessage) resourcealert.NotifyResult {
	result := resourcealert.NotifyResult{}
	channels, err := s.store.ChannelsForRule(message.RuleID)
	if err != nil {
		s.logger.Error("查询规则通知渠道失败", "rule_id", message.RuleID, "error", err)
		return result
	}
	for _, channel := range channels {
		sendErr := s.dispatch(channel, message)
		record := Notification{
			AlertID: message.AlertID, RuleID: message.RuleID, ChannelID: channel.ID,
			ChannelType: channel.Type, Event: message.Event, CreatedAt: time.Now(),
		}
		if sendErr != nil {
			record.Status = StatusFailed
			record.ErrorMessage = sendErr.Error()
			result.Errors = append(result.Errors, ChannelTypeLabel(channel.Type)+": "+sendErr.Error())
			s.logger.Warn("告警通知发送失败",
				"channel", channel.Name, "type", channel.Type, "alert_id", message.AlertID, "error", sendErr)
		} else {
			record.Status = StatusSent
			result.Channels = append(result.Channels, channel.Type)
			// 面板渠道不计入 Delivered：它只是「告警记录本身可见」，
			// 若把它算作送达，会让「没配外部渠道」看起来像「已经通知到人」，
			// 进而让通知抑制窗口错误地压住后续告警。
			if channel.Type != ChannelPanel {
				result.Delivered = true
			}
		}
		if logErr := s.store.LogNotification(&record); logErr != nil {
			s.logger.Warn("写入通知发送日志失败", "error", logErr)
		}
	}
	return result
}

// Broadcast 向全部启用中的通知渠道广播一条消息（不依赖告警规则绑定）。
//
// 事件中心自主处置的「等待确认 / 处置完成」通知走这里：它不属于某条资源
// 告警规则，但同样需要留痕在 alert_notifications（发送日志可排障）。
func (s *Service) Broadcast(message resourcealert.NotifyMessage) resourcealert.NotifyResult {
	result := resourcealert.NotifyResult{}
	channels, err := s.store.EnabledChannels()
	if err != nil {
		s.logger.Error("查询启用中的通知渠道失败", "error", err)
		return result
	}
	for _, channel := range channels {
		sendErr := s.dispatch(channel, message)
		record := Notification{
			AlertID: message.AlertID, RuleID: message.RuleID, ChannelID: channel.ID,
			ChannelType: channel.Type, Event: message.Event, CreatedAt: time.Now(),
		}
		if sendErr != nil {
			record.Status = StatusFailed
			record.ErrorMessage = sendErr.Error()
			result.Errors = append(result.Errors, ChannelTypeLabel(channel.Type)+": "+sendErr.Error())
			s.logger.Warn("事件中心通知发送失败",
				"channel", channel.Name, "type", channel.Type, "error", sendErr)
		} else {
			record.Status = StatusSent
			result.Channels = append(result.Channels, channel.Type)
			if channel.Type != ChannelPanel {
				result.Delivered = true
			}
		}
		if logErr := s.store.LogNotification(&record); logErr != nil {
			s.logger.Warn("写入通知发送日志失败", "error", logErr)
		}
	}
	return result
}

// dispatch 把消息发往单个渠道。
//
// 参数 Parameters:
//   - channel (Channel): 渠道。
//   - message (resourcealert.NotifyMessage): 消息。
//
// 返回 Returns:
//   - err (error): 发送失败时返回非 nil。
func (s *Service) dispatch(channel Channel, message resourcealert.NotifyMessage) error {
	if !channel.Enabled {
		return errors.New("渠道已停用")
	}
	values, err := s.decodeConfig(channel)
	if err != nil {
		return err
	}
	switch channel.Type {
	case ChannelPanel:
		// 面板渠道没有外部投递动作：告警记录本身（alerts 表）就是面板内容，
		// 前端通过 SSE 实时收到。这里返回 nil 表示「面板可见」这一事实成立。
		return nil
	case ChannelEmail:
		return s.sendEmail(values, message)
	case ChannelWeCom, ChannelDingTalk, ChannelFeishu:
		return s.sendGroupRobot(channel.Type, values, message)
	case ChannelWebhook:
		return s.sendGenericWebhook(values, message)
	default:
		return fmt.Errorf("不支持的渠道类型 %s", channel.Type)
	}
}

// sendEmail 通过 SMTP 发送邮件。
//
// 465 端口走隐式 TLS，其余端口走 STARTTLS（smtp.SendMail 内部自动协商）。
// 不显式区分两者的后果：465 端口用 smtp.SendMail 会直接超时，
// 而错误信息只说「connection timed out」，极难定位。
//
// 参数 Parameters:
//   - values (map[string]any): 已解密的配置。
//   - message (resourcealert.NotifyMessage): 消息。
//
// 返回 Returns:
//   - err (error): 发送失败时返回非 nil。
func (s *Service) sendEmail(values map[string]any, message resourcealert.NotifyMessage) error {
	host := stringValue(values, "host")
	port := intValue(values, "port")
	if host == "" || port <= 0 {
		return errors.New("邮件渠道未配置 host / port")
	}
	to := stringSliceValue(values, "to")
	if len(to) == 0 {
		return errors.New("邮件渠道未配置收件人")
	}
	from := stringValue(values, "from")
	username := stringValue(values, "username")
	password := stringValue(values, "password")
	if from == "" {
		from = username
	}
	if from == "" {
		return errors.New("邮件渠道未配置发件人")
	}
	subject := message.Title
	if subject == "" {
		subject = "Meerkat 告警"
	}
	body := "From: " + from + "\r\n" +
		"To: " + strings.Join(to, ",") + "\r\n" +
		"Subject: " + mimeEncode(subject) + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n\r\n" +
		message.Body + "\r\n"

	var auth smtp.Auth
	if username != "" {
		auth = smtp.PlainAuth("", username, password, host)
	}
	address := net.JoinHostPort(host, strconv.Itoa(port))
	implicitTLS := boolValue(values, "implicitTls") || port == 465
	if !implicitTLS {
		return smtp.SendMail(address, auth, from, to, []byte(body))
	}
	conn, err := tls.Dial("tcp", address, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err != nil {
		return fmt.Errorf("TLS 连接失败: %w", err)
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = client.Close() }()
	if auth != nil {
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 认证失败: %w", err)
		}
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	for _, recipient := range to {
		if err := client.Rcpt(recipient); err != nil {
			return err
		}
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write([]byte(body)); err != nil {
		_ = writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}

// sendGroupRobot 发送群机器人消息（企业微信 / 钉钉 / 飞书）。
//
// 三个平台的报文格式与签名方式都不同：
//   - 企业微信与钉钉用 msgtype，飞书用 msg_type（且 content.text 层级不同）；
//   - 钉钉加签把 sign 拼在 URL 上，飞书把 timestamp/sign 放进报文体内。
//
// 参数 Parameters:
//   - channelType (string): 渠道类型。
//   - values (map[string]any): 已解密的配置。
//   - message (resourcealert.NotifyMessage): 消息。
//
// 返回 Returns:
//   - err (error): 发送失败时返回非 nil。
func (s *Service) sendGroupRobot(channelType string, values map[string]any, message resourcealert.NotifyMessage) error {
	endpoint := stringValue(values, "url")
	if endpoint == "" {
		return errors.New("未配置机器人地址")
	}
	secret := stringValue(values, "secret")
	text := message.Text
	if text == "" {
		text = message.Body
	}

	var payload map[string]any
	switch channelType {
	case ChannelFeishu:
		payload = map[string]any{"msg_type": "text", "content": map[string]string{"text": text}}
		if secret != "" {
			timestamp := strconv.FormatInt(time.Now().Unix(), 10)
			payload["timestamp"] = timestamp
			payload["sign"] = feishuSign(timestamp, secret)
		}
	case ChannelDingTalk:
		payload = map[string]any{"msgtype": "text", "text": map[string]string{"content": text}}
		if secret != "" {
			timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
			sign := dingTalkSign(timestamp, secret)
			separator := "?"
			if strings.Contains(endpoint, "?") {
				separator = "&"
			}
			endpoint += separator + "timestamp=" + timestamp + "&sign=" + url.QueryEscape(sign)
		}
	default:
		payload = map[string]any{"msgtype": "text", "text": map[string]string{"content": text}}
	}
	return s.postJSON(endpoint, payload, channelType)
}

// sendGenericWebhook 发送通用 Webhook（结构化 JSON）。
//
// 参数 Parameters:
//   - values (map[string]any): 已解密的配置。
//   - message (resourcealert.NotifyMessage): 消息。
//
// 返回 Returns:
//   - err (error): 发送失败时返回非 nil。
func (s *Service) sendGenericWebhook(values map[string]any, message resourcealert.NotifyMessage) error {
	endpoint := stringValue(values, "url")
	if endpoint == "" {
		return errors.New("未配置 Webhook 地址")
	}
	payload := map[string]any{
		"title": message.Title, "text": message.Text, "level": message.Level,
		"event": message.Event, "agent": message.Agent, "alertId": message.AlertID,
	}
	return s.postJSON(endpoint, payload, ChannelWebhook)
}

// postJSON 发送 JSON 请求并校验平台返回码。
//
// 只检查 HTTP 状态码是不够的：企业微信/钉钉/飞书在参数错误、token 失效、
// 签名不对时都返回 **HTTP 200 + errcode != 0**。不解析 errcode 会让
// 「通知一直发不出去」表现成「日志里一切正常」。
//
// 参数 Parameters:
//   - endpoint (string): 目标地址。
//   - payload (map[string]any): 报文。
//   - channelType (string): 渠道类型（决定返回码字段名）。
//
// 返回 Returns:
//   - err (error): 发送或平台返回错误时返回非 nil。
func (s *Service) postJSON(endpoint string, payload map[string]any, channelType string) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	response, err := s.client.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	var buffer bytes.Buffer
	if _, err := buffer.ReadFrom(response.Body); err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", response.StatusCode, truncate(buffer.String(), 200))
	}
	var reply map[string]any
	if err := json.Unmarshal(buffer.Bytes(), &reply); err != nil {
		// 通用 Webhook 的返回体格式不可预期，解析失败不算错。
		if channelType == ChannelWebhook {
			return nil
		}
		return fmt.Errorf("返回体无法解析: %s", truncate(buffer.String(), 200))
	}
	if code, ok := reply["errcode"]; ok && intValueOf(code) != 0 {
		return fmt.Errorf("平台返回 errcode=%v: %s", code, truncate(buffer.String(), 200))
	}
	if code, ok := reply["code"]; ok && intValueOf(code) != 0 {
		return fmt.Errorf("平台返回 code=%v: %s", code, truncate(buffer.String(), 200))
	}
	return nil
}

// Test 向指定渠道发送一条测试消息。
//
// 参数 Parameters:
//   - channelID (uint): 渠道主键。
//
// 返回 Returns:
//   - err (error): 渠道不存在或发送失败时返回非 nil。
func (s *Service) Test(channelID uint) error {
	channel, err := s.store.GetChannel(channelID)
	if err != nil {
		return err
	}
	return s.dispatch(channel, resourcealert.NotifyMessage{
		Level: resourcealert.LevelWarning,
		Event: resourcealert.EventFired,
		Title: "Meerkat 通知测试",
		Body:  "这是一条测试消息，收到即表示「" + channel.Name + "」渠道配置正确。",
		Text:  "Meerkat 通知测试：收到即表示渠道「" + channel.Name + "」配置正确。",
	})
}

// dingTalkSign 计算钉钉加签。
//
// 算法：HMAC-SHA256(key=secret, data=timestamp+"\n"+secret) → base64。
//
// 参数 Parameters:
//   - timestamp (string): 毫秒时间戳。
//   - secret (string): 加签密钥。
//
// 返回 Returns:
//   - sign (string): 签名。
func dingTalkSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "\n" + secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// feishuSign 计算飞书签名。
//
// 算法：以 timestamp+"\n"+secret 为**密钥**，对空内容做 HMAC-SHA256 → base64。
// 与钉钉的区别是密钥与数据的角色互换，写错会一直返回 19021 签名错误。
//
// 参数 Parameters:
//   - timestamp (string): 秒时间戳。
//   - secret (string): 加签密钥。
//
// 返回 Returns:
//   - sign (string): 签名。
func feishuSign(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	mac.Write([]byte{})
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// mimeEncode 对邮件主题做 RFC 2047 编码（中文主题不编码会被部分客户端显示为乱码）。
//
// 参数 Parameters:
//   - text (string): 原始主题。
//
// 返回 Returns:
//   - encoded (string): 编码后的主题。
func mimeEncode(text string) string {
	for _, r := range text {
		if r > 127 {
			return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(text)) + "?="
		}
	}
	return text
}

// stringValue 从配置映射取字符串。
//
// 参数 Parameters:
//   - values (map[string]any): 配置。
//   - key (string): 键名。
//
// 返回 Returns:
//   - value (string): 字符串值；缺失或类型不符时为空。
func stringValue(values map[string]any, key string) string {
	raw, ok := values[key]
	if !ok {
		return ""
	}
	text, _ := raw.(string)
	return strings.TrimSpace(text)
}

// intValue 从配置映射取整数（JSON 数字反序列化为 float64）。
//
// 参数 Parameters:
//   - values (map[string]any): 配置。
//   - key (string): 键名。
//
// 返回 Returns:
//   - value (int): 整数值；缺失时为 0。
func intValue(values map[string]any, key string) int {
	raw, ok := values[key]
	if !ok {
		return 0
	}
	return intValueOf(raw)
}

// intValueOf 把任意 JSON 数字转为 int。
//
// 参数 Parameters:
//   - raw (any): 原始值。
//
// 返回 Returns:
//   - value (int): 整数值；无法转换时为 0。
func intValueOf(raw any) int {
	switch v := raw.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		parsed, err := v.Int64()
		if err != nil {
			return 0
		}
		return int(parsed)
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0
		}
		return parsed
	default:
		return 0
	}
}

// boolValue 从配置映射取布尔值。
//
// 参数 Parameters:
//   - values (map[string]any): 配置。
//   - key (string): 键名。
//
// 返回 Returns:
//   - value (bool): 布尔值；缺失时为 false。
func boolValue(values map[string]any, key string) bool {
	raw, ok := values[key]
	if !ok {
		return false
	}
	value, _ := raw.(bool)
	return value
}

// stringSliceValue 从配置映射取字符串数组。
//
// 参数 Parameters:
//   - values (map[string]any): 配置。
//   - key (string): 键名。
//
// 返回 Returns:
//   - list ([]string): 去空后的字符串列表。
func stringSliceValue(values map[string]any, key string) []string {
	raw, ok := values[key]
	if !ok {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		// 兼容前端传逗号分隔字符串的情况。
		if text, ok := raw.(string); ok {
			list := make([]string, 0, 4)
			for _, part := range strings.Split(text, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					list = append(list, trimmed)
				}
			}
			return list
		}
		return nil
	}
	list := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			list = append(list, strings.TrimSpace(text))
		}
	}
	return list
}

// truncate 截断长文本（错误信息里附带完整响应体会撑爆日志）。
//
// 参数 Parameters:
//   - text (string): 原始文本。
//   - limit (int): 最大长度。
//
// 返回 Returns:
//   - text (string): 截断后的文本。
func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}
