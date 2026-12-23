// Package ai/tools 定义终端 AI 助手的工具集：名称、JSON Schema 与动作类别。
// 形状对齐 Motty 的 tools.Spec（Name/Description/Schema/Kind），处理函数由
// chat 服务层注入（需要访问 remote 终端注册表与 InfluxDB）。
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/company/monitor-webserver/internal/ai/llm"
)

// Kind 是工具的动作类别（门控依据）。
type Kind = string

const (
	// KindRead 只读动作。
	KindRead Kind = "read"
	// KindExec 执行动作。
	KindExec Kind = "exec"
)

// Risk 是工具的风险等级（L0–L3，语义对齐 OpsMini 的分级授权）。
type Risk = string

const (
	// RiskReadonly L0 只读：不改动任何系统状态，免确认自主执行。
	RiskReadonly Risk = "readonly"
	// RiskLowWrite L1 低危写：影响可控，默认需确认，管理员可按工具放开为自动。
	RiskLowWrite Risk = "low_write"
	// RiskHighWrite L2 高危写：执行命令 / 写文件等，每次必须人工批准，不可设为自动。
	RiskHighWrite Risk = "high_write"
	// RiskForbidden L3 禁止：不作为工具标注出现；L3 由护栏按参数内容硬拦截。
	RiskForbidden Risk = "forbidden"
)

// Spec 描述一个工具。
type Spec struct {
	// Name 工具名（模型调用时使用）。
	Name string
	// Description 给模型看的工具说明。
	Description string
	// Schema JSON Schema 参数描述。
	Schema json.RawMessage
	// Kind 动作类别（read / exec）。
	Kind Kind
	// Risk 风险等级（readonly / low_write / high_write）；空值按 Kind 推导：
	// read → L0，exec → L2。外部 MCP 工具由只读注解推导（只读 → L0，否则 L1）。
	Risk Risk
	// External 标记该工具来自外部 MCP 服务。白名单语义：未在「AI 工具权限」
	// 显式配置为 auto（免确认）前，即使是只读工具也默认需要人工确认——
	// 防止新接入的外部服务未经审视就把工具带进自动执行清单。
	External bool
	// CommandOf 可选：根据模型参数生成「将要执行的命令文本」，供门控做风险
	// 分级与审批审计；nil 表示命令文本直接来自参数的 command 字段。
	// 探测 / 运维类工具由服务端预组装命令，在此暴露给门控。
	CommandOf func(args json.RawMessage) string
}

// EffectiveRisk 返回工具的生效风险等级：显式标注优先，未标注按 Kind 推导。
func (s Spec) EffectiveRisk() Risk {
	if s.Risk != "" {
		return s.Risk
	}
	if s.Kind == KindRead {
		return RiskReadonly
	}
	return RiskHighWrite
}

// 工具名常量。
const (
	NameListSessions      = "list_sessions"
	NameTerminalRead      = "terminal_read"
	NameTerminalExec      = "terminal_exec"
	NameTerminalSend      = "terminal_send"
	NameHostResources     = "host_resources"
	NameDesktopScreenshot = "desktop_screenshot"
	NameDesktopAct        = "desktop_act"
)

// TerminalSpecs 是 SSH 终端会话的工具（一次问答按会话类型挂载）。
var TerminalSpecs = []Spec{
	{
		Name: NameListSessions,
		Description: "List the AI-accessible terminal sessions with their ids, hosts, usernames and state. " +
			"Call this first when you need a session id. Session ids look like ssh:42.",
		Schema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		Kind:   KindRead,
		Risk:   RiskReadonly,
	},
	{
		Name:        NameTerminalRead,
		Description: "Read recent text from a terminal session without changing anything. Use scope \"screen\" for the visible screen or \"scrollback\" for earlier output. Use it to see error messages and current state before answering.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","description":"Session id from list_sessions. Required."},` +
			`"lines":{"type":"integer","minimum":1,"maximum":500,"default":60,"description":"Number of lines to return, counted from the end."},` +
			`"scope":{"type":"string","enum":["screen","scrollback"],"default":"screen","description":"Visible screen or scrollback history."}` +
			`},"required":["session"],"additionalProperties":false}`),
		Kind: KindRead,
		Risk: RiskReadonly,
	},
	{
		Name: NameTerminalExec,
		Description: "Run one command in the user's visible terminal session and return its output and exit status. " +
			"The user sees it run in their terminal and may refuse it. Use it for a single non-interactive command; " +
			"it must finish within the timeout. Do not start interactive programs.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","description":"Session id from list_sessions. Required."},` +
			`"command":{"type":"string","minLength":1,"maxLength":8192,"description":"One shell command line; no interactive programs."},` +
			`"timeout_seconds":{"type":"integer","minimum":1,"maximum":600,"default":60,"description":"Give up waiting after this many seconds."}` +
			`},"required":["session","command"],"additionalProperties":false}`),
		Kind: KindExec,
		Risk: RiskHighWrite,
	},
	{
		Name: NameTerminalSend,
		Description: "Send raw input to the user's visible terminal and return at once, without waiting for a prompt. " +
			"Use it for Ctrl-C (\"\\u0003\") or a bare Enter (enter=true). The user sees the input and may refuse it.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","description":"Session id from list_sessions. Required."},` +
			`"data":{"type":"string","maxLength":8192,"description":"Bytes to write exactly as given."},` +
			`"enter":{"type":"boolean","default":false,"description":"Append Enter after data."}` +
			`},"required":["session"],"additionalProperties":false}`),
		Kind: KindExec,
		Risk: RiskHighWrite,
	},
	{
		Name: NameHostResources,
		Description: "Read recent CPU / memory / disk / network metrics of a monitored server from the platform's " +
			"time-series database. agentId is the server's id in the platform (from list_sessions hostId, or ask the user).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"agentId":{"type":"string","description":"Server (agent) id in the platform."},` +
			`"minutes":{"type":"integer","minimum":1,"maximum":1440,"default":30,"description":"Look this many minutes back."}` +
			`},"required":["agentId"],"additionalProperties":false}`),
		Kind: KindRead,
		Risk: RiskReadonly,
	},
}

// DesktopSpecs 是 VNC 桌面会话的工具。
var DesktopSpecs = []Spec{
	{
		Name: NameListSessions,
		Description: "List the AI-accessible desktop sessions with their ids, hosts and state. " +
			"Session ids look like vnc:7.",
		Schema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		Kind:   KindRead,
		Risk:   RiskReadonly,
	},
	{
		Name:        NameDesktopScreenshot,
		Description: "Take a screenshot of a remote desktop session and look at it. Use it to see what is on screen before answering or acting.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","description":"Session id from list_sessions. Required."}` +
			`},"required":["session"],"additionalProperties":false}`),
		Kind: KindRead,
		Risk: RiskReadonly,
	},
	{
		Name: NameDesktopAct,
		Description: "Perform one input action on a remote desktop: click, double-click, right-click, move the mouse, " +
			"type text, or press a key. Coordinates are absolute pixels on the desktop.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","description":"Session id from list_sessions. Required."},` +
			`"action":{"type":"string","enum":["click","double_click","right_click","move","type","key"],"description":"What to do."},` +
			`"x":{"type":"integer","description":"X pixel for click/double_click/right_click/move."},` +
			`"y":{"type":"integer","description":"Y pixel for click/double_click/right_click/move."},` +
			`"text":{"type":"string","description":"Text to type for the type action."},` +
			`"key":{"type":"string","description":"Key name for the key action, e.g. Enter, Tab, ctrl+alt+delete."}` +
			`},"required":["session","action"],"additionalProperties":false}`),
		Kind: KindExec,
		Risk: RiskHighWrite,
	},
}

// Handler 执行一个工具调用，返回给模型看的文本结果与可选图片（截图类工具）。
type Handler func(ctx context.Context, args json.RawMessage) (string, []llm.Image, error)

// Registry 把工具定义与处理函数绑定在一起。
// Registry 可被多个 goroutine 并发读写（外部 MCP 服务的后台对账会动态增删工具，
// 同时对话/无人值守运行读取并合并工具表），因此所有方法内部加锁，调用方无需再加锁。
type Registry struct {
	mu       sync.RWMutex
	specs    []Spec
	handlers map[string]Handler
}

// NewRegistry 创建空注册表。
func NewRegistry() *Registry {
	return &Registry{handlers: map[string]Handler{}}
}

// Register 注册一个工具（同名覆盖）。并发安全。
func (r *Registry) Register(spec Spec, handler Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	found := false
	for i := range r.specs {
		if r.specs[i].Name == spec.Name {
			r.specs[i] = spec
			found = true
			break
		}
	}
	if !found {
		r.specs = append(r.specs, spec)
	}
	r.handlers[spec.Name] = handler
}

// Remove 按名移除工具及其处理函数（外部 MCP 服务断开时使用）。并发安全。
func (r *Registry) Remove(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.specs {
		if r.specs[i].Name == name {
			r.specs = append(r.specs[:i], r.specs[i+1:]...)
			break
		}
	}
	delete(r.handlers, name)
}

// MergeFrom 把 other 的全部工具合并进当前注册表（同名覆盖）。并发安全：
// 先快照 other 再逐个注册，避免持有两把锁或迭代时被并发修改。
func (r *Registry) MergeFrom(other *Registry) {
	if other == nil || other == r {
		return
	}
	other.mu.RLock()
	specs := make([]Spec, len(other.specs))
	copy(specs, other.specs)
	handlers := make(map[string]Handler, len(other.handlers))
	for name, handler := range other.handlers {
		handlers[name] = handler
	}
	other.mu.RUnlock()
	for _, spec := range specs {
		handler, ok := handlers[spec.Name]
		if !ok {
			continue
		}
		r.Register(spec, handler)
	}
}

// Clone 返回一份深拷贝（运行期各自持有，互不影响注册/移除）。并发安全。
func (r *Registry) Clone() *Registry {
	out := NewRegistry()
	out.MergeFrom(r)
	return out
}

// Specs 返回全部工具定义的副本（发给模型）；返回值可被调用方安全修改。并发安全。
func (r *Registry) Specs() []Spec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Spec, len(r.specs))
	copy(out, r.specs)
	return out
}

// Get 取一个工具定义。并发安全。
func (r *Registry) Get(name string) (Spec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, s := range r.specs {
		if s.Name == name {
			return s, true
		}
	}
	return Spec{}, false
}

// Call 调用已注册的工具；未知工具返回 ok=false。并发安全：取到 handler 后
// 释放读锁再执行，避免慢工具阻塞注册表的其他读写。
func (r *Registry) Call(ctx context.Context, name string, args json.RawMessage) (result string, images []llm.Image, ok bool, err error) {
	r.mu.RLock()
	handler, found := r.handlers[name]
	r.mu.RUnlock()
	if !found {
		return "", nil, false, nil
	}
	result, images, err = handler(ctx, args)
	return result, images, true, err
}

// Has 判断工具是否已注册。并发安全。
func (r *Registry) Has(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.handlers[name]
	return ok
}

// Arg 提取字符串参数。
func Arg(args json.RawMessage, key string) string {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return ""
	}
	value, _ := m[key].(string)
	return strings.TrimSpace(value)
}

// ArgInt 提取整数参数，缺省返回 fallback。
func ArgInt(args json.RawMessage, key string, fallback int) int {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return fallback
	}
	if value, ok := m[key].(float64); ok {
		return int(value)
	}
	return fallback
}

// ArgStringSlice 提取字符串数组参数；解析失败返回空切片。
func ArgStringSlice(args json.RawMessage, key string) []string {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return []string{}
	}
	raw, ok := m[key].([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

// HasJSONKey 判断参数 JSON 中是否存在指定键。
func HasJSONKey(args json.RawMessage, key string) bool {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(args, &m); err != nil {
		return false
	}
	_, ok := m[key]
	return ok
}

// ArgBool 提取布尔参数。
func ArgBool(args json.RawMessage, key string) bool {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return false
	}
	value, _ := m[key].(bool)
	return value
}

// Summary 生成展示给操作人的动作摘要（审批卡片用）。
func Summary(spec Spec, args json.RawMessage) string {
	switch spec.Name {
	case NameTerminalExec:
		return fmt.Sprintf("在终端执行命令：%s", Arg(args, "command"))
	case NameTerminalSend:
		data := Arg(args, "data")
		if data == "" {
			return "向终端发送按键（回车）"
		}
		return fmt.Sprintf("向终端发送输入：%s", data)
	case NameDesktopAct:
		action := Arg(args, "action")
		if action == "type" {
			return fmt.Sprintf("在桌面输入文本：%s", Arg(args, "text"))
		}
		if action == "key" {
			return fmt.Sprintf("在桌面按键：%s", Arg(args, "key"))
		}
		return fmt.Sprintf("在桌面 %s（%d,%d）", action, ArgInt(args, "x", 0), ArgInt(args, "y", 0))
	case NameCleanTemp:
		return fmt.Sprintf("清理 /tmp 与 /var/tmp 中超过 %d 天的临时文件", ArgInt(args, "days", 7))
	case NameTruncateLog:
		return fmt.Sprintf("截断日志 %s 到最后 %d 行（先备份）", Arg(args, "path"), ArgInt(args, "keepLines", 1000))
	case NameFreezeProc:
		return fmt.Sprintf("冻结进程 PID %d（SIGSTOP，可恢复）", ArgInt(args, "pid", 0))
	case NameResumeProc:
		return fmt.Sprintf("恢复运行进程 PID %d（SIGCONT）", ArgInt(args, "pid", 0))
	case NameKillProcess:
		return fmt.Sprintf("向进程 PID %d 发送 %s", ArgInt(args, "pid", 0), Arg(args, "signal"))
	case NameWriteFile:
		action := "写入"
		if Arg(args, "mode") == "append" {
			action = "追加写入"
		}
		return fmt.Sprintf("%s目标机文件 %s（已有文件先备份）", action, Arg(args, "path"))
	case NameDeletePath:
		return fmt.Sprintf("删除目标机路径 %s（rm -rf，先展示体积）", Arg(args, "path"))
	case NameCompressDir:
		return fmt.Sprintf("压缩目标机目录 %s 为 tar.gz", Arg(args, "path"))
	case NameModifySSHd:
		return fmt.Sprintf("修改目标机 sshd_config：%s = %s（先备份并做语法校验）", Arg(args, "key"), Arg(args, "value"))
	}
	return "调用工具 " + spec.Name
}
