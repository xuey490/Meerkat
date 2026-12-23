// 事件自主处置 Runner 的纯函数单测（不依赖数据库与模型）。
package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/company/monitor-webserver/internal/ai/llm"
	"github.com/company/monitor-webserver/internal/ai/tools"
)

func TestSanitizeReportTaskName(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"中文保留", "可疑变更 · systemd-timers"},
		{"特殊字符替换", "WebShell @ /www/wwwroot/x.php!"},
		{"空串兜底", "   "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sanitizeReportTaskName(tt.input)
			if got == "" {
				t.Fatalf("sanitizeReportTaskName(%q) 为空", tt.input)
			}
			if strings.ContainsAny(got, "/\\:*?\"<>|") {
				t.Fatalf("sanitizeReportTaskName(%q) = %q 含路径/保留字符", tt.input, got)
			}
		})
	}
	// 空输入兜底为固定名。
	if got := sanitizeReportTaskName("@@@"); got == "" {
		t.Fatal("全特殊字符输入应产出非空任务名")
	}
}

func TestBuildEventPromptIncludesEvidenceAndChanges(t *testing.T) {
	req := EventIncidentRequest{
		Title:          "疑似 WebShell",
		AgentName:      "vm3",
		AgentID:        "agent-1",
		Family:         "webshell",
		Subject:        "/www/wwwroot/shell.php",
		Prompt:         "事件「{title}」已确认，请处置。",
		Signals:        []EventSignal{{Kind: "file", Severity: "high", Message: "发现 webshell", Evidence: `{"score":2}`}},
		RelatedChanges: []string{"变更 /etc/crontab（0.70 可疑）"},
	}
	got := buildEventPrompt(req)
	for _, want := range []string{
		"事件「{title}」已确认",
		"vm3（agent-1）",
		"[file/high] 发现 webshell",
		`{"score":2}`,
		"同期相关变更",
		"/etc/crontab",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("buildEventPrompt 缺少 %q\n---\n%s", want, got)
		}
	}
}

func TestIsWriteToolCall(t *testing.T) {
	registry := tools.NewRegistry()
	registry.Register(tools.Spec{
		Name: "read_thing", Kind: tools.KindRead, Risk: tools.RiskReadonly,
		Schema: json.RawMessage(`{"type":"object","properties":{}}`),
	}, nil)
	registry.Register(tools.Spec{
		Name: "write_thing", Kind: tools.KindExec, Risk: tools.RiskLowWrite,
		Schema: json.RawMessage(`{"type":"object","properties":{}}`),
	}, nil)
	if isWriteToolCall(registry, "read_thing") {
		t.Fatal("read_thing 不应计为写动作")
	}
	if !isWriteToolCall(registry, "write_thing") {
		t.Fatal("write_thing 应计为写动作")
	}
	if isWriteToolCall(registry, "missing") {
		t.Fatal("未注册工具不应计为写动作")
	}
}

func TestSafePathArg(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"普通绝对路径", "/var/log/app.log", "/var/log/app.log"},
		{"相对路径拒绝", "etc/passwd", ""},
		{"目录穿越拒绝", "/var/../etc/passwd", ""},
		{"分号注入拒绝", "/tmp/a; rm -rf /", ""},
		{"空格拒绝", "/tmp/a b", ""},
		{"反引号拒绝", "/tmp/`id`", ""},
		{"空串拒绝", "", ""},
		{"Windows 盘符拒绝", "C:\\Windows", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := safePathArg(tt.input); got != tt.want {
				t.Fatalf("safePathArg(%q) = %q, 期望 %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestSafeKeywordArg(t *testing.T) {
	if got := safeKeywordArg("connection reset"); got != "" {
		t.Fatalf("含空格关键词应拒绝，得到 %q", got)
	}
	if got := safeKeywordArg("minerd"); got != "minerd" {
		t.Fatalf("普通关键词应通过，得到 %q", got)
	}
	if got := safeKeywordArg("被拒绝"); got != "被拒绝" {
		t.Fatalf("中文关键词应通过，得到 %q", got)
	}
	if got := safeKeywordArg("a`id`b"); got != "" {
		t.Fatalf("反引号应拒绝，得到 %q", got)
	}
}

func TestShQuote(t *testing.T) {
	if got := shQuote("/var/log"); got != "'/var/log'" {
		t.Fatalf("shQuote 输出错误: %q", got)
	}
	// 参数已过白名单，单引号不会出现；shQuote 再兜底剥掉。
	if got := shQuote("a'b"); got != "'ab'" {
		t.Fatalf("单引号应被剥掉: %q", got)
	}
}

func TestEventReadToolsRegisteredByAllowList(t *testing.T) {
	// readTools 全给时 9 个探测工具都应注册。
	full := tools.NewRegistry()
	registerEventReadTools(full, EventRunnerDeps{}, EventIncidentRequest{
		AgentID:      "a1",
		AllowedTools: []string{"sys_overview", "list_processes", "list_ports", "list_services", "list_disks", "list_network", "dir_usage", "read_file", "search_logs"},
	})
	for _, name := range []string{
		"sys_overview", "list_processes", "list_ports", "list_services",
		"list_disks", "list_network", "dir_usage", "read_file", "search_logs",
	} {
		if _, ok := full.Get(name); !ok {
			t.Fatalf("readTools 全给时 %s 应被注册", name)
		}
	}
	// 只给部分时只注册子集（未列出的不注册）。
	sub := tools.NewRegistry()
	registerEventReadTools(sub, EventRunnerDeps{}, EventIncidentRequest{
		AgentID:      "a1",
		AllowedTools: []string{"sys_overview", "read_file"},
	})
	if _, ok := sub.Get("sys_overview"); !ok {
		t.Fatal("子集白名单时 sys_overview 应被注册")
	}
	if _, ok := sub.Get("search_logs"); ok {
		t.Fatal("子集白名单时未列出的 search_logs 不应被注册")
	}
	// 空白名单 = 不过滤（OpsMini 语义：AllowedTools 为空表示不设限，安全兜底
	// 仍由门控与按工具策略承担）。
	empty := tools.NewRegistry()
	registerEventReadTools(empty, EventRunnerDeps{}, EventIncidentRequest{AgentID: "a1"})
	if _, ok := empty.Get("read_file"); !ok {
		t.Fatal("空白名单（不过滤）时 read_file 应被注册")
	}
}

func TestEventSnapshotToolsRegistered(t *testing.T) {
	reg := tools.NewRegistry()
	registerEventResponseTools(reg, EventRunnerDeps{}, EventIncidentRequest{
		IncidentID:   "inc-1",
		AllowedTools: []string{"snapshot_path", "restore_snapshot"},
	})
	for _, name := range []string{"snapshot_path", "restore_snapshot"} {
		if _, ok := reg.Get(name); !ok {
			t.Fatalf("%s 应被注册", name)
		}
	}
}

func TestEventResponseToolsRespectAllowList(t *testing.T) {
	registry := tools.NewRegistry()
	req := EventIncidentRequest{
		IncidentID:   "inc-1",
		AllowedTools: []string{"quarantine_file", "block_ip"},
	}
	registerEventResponseTools(registry, EventRunnerDeps{}, req)
	if _, ok := registry.Get("quarantine_file"); !ok {
		t.Fatal("AllowTools 中的 quarantine_file 应被注册")
	}
	if _, ok := registry.Get("block_ip"); !ok {
		t.Fatal("AllowTools 中的 block_ip 应被注册")
	}
	if _, ok := registry.Get("truncate_log"); ok {
		t.Fatal("不在 AllowTools 的 truncate_log 不应被注册")
	}
	// 空白名单：全部响应工具注册（门控与按工具策略兜底）。
	full := tools.NewRegistry()
	registerEventResponseTools(full, EventRunnerDeps{}, EventIncidentRequest{IncidentID: "inc-1"})
	for _, name := range []string{
		"quarantine_file", "restore_quarantine", "freeze_process", "resume_process",
		"block_ip", "unblock_ip", "truncate_log", "snapshot_path", "restore_snapshot",
	} {
		if _, ok := full.Get(name); !ok {
			t.Fatalf("空白名单时 %s 应被注册", name)
		}
	}
}

func TestStripHostToolsRemovesPlatformHostCatalog(t *testing.T) {
	reg := tools.NewRegistry()
	reg.Register(tools.Spec{Name: "sys_overview", Kind: tools.KindRead, Risk: tools.RiskReadonly},
		func(context.Context, json.RawMessage) (string, []llm.Image, error) { return "x", nil, nil })
	reg.Register(tools.Spec{Name: "query_metrics", Kind: tools.KindRead, Risk: tools.RiskReadonly},
		func(context.Context, json.RawMessage) (string, []llm.Image, error) { return "x", nil, nil })
	stripHostTools(reg)
	if _, ok := reg.Get("sys_overview"); ok {
		t.Fatal("事件处置前应卸掉平台主机工具 sys_overview")
	}
	if _, ok := reg.Get("query_metrics"); !ok {
		t.Fatal("平台查询工具 query_metrics 应保留")
	}
}

func TestBuildEventSuspensionJSONTrimsAtPendingCall(t *testing.T) {
	history := []llm.Message{
		{Role: llm.RoleUser, Text: "prompt"},
		{Role: llm.RoleAssistant, Text: "read", ToolCalls: []llm.ToolCall{
			{ID: "c1", Name: "read_file", Arguments: `{"path":"/etc/hosts"}`},
		}},
		{Role: llm.RoleTool, ToolCallID: "c1", Text: "ok"},
		{Role: llm.RoleAssistant, Text: "act", ToolCalls: []llm.ToolCall{
			{ID: "c2", Name: "quarantine_file", Arguments: `{"path":"/www/x.php"}`},
			{ID: "c3", Name: "block_ip", Arguments: `{"ip":"1.2.3.4"}`},
		}},
		{Role: llm.RoleTool, ToolCallID: "c2", Text: "未执行：操作人拒绝了该操作"},
		{Role: llm.RoleTool, ToolCallID: "c3", Text: "未执行"},
	}
	pending := llm.ToolCall{ID: "c2", Name: "quarantine_file", Arguments: `{"path":"/www/x.php"}`}
	raw := buildEventSuspensionJSON(history, pending, eventSuspension{
		SessionID: "sess-1", Steps: 2, Tools: 2, Writes: 1, Tokens: 100,
		MaxSteps: 12, MaxWrites: 2, MaxTokens: 5000, Mode: "assist",
	})
	if raw == "" {
		t.Fatal("应产出非空挂起现场")
	}
	var st eventSuspension
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatalf("挂起现场不是合法 JSON: %v", err)
	}
	if st.PendingIndex != 0 {
		t.Fatalf("PendingIndex = %d, 期望 0", st.PendingIndex)
	}
	if len(st.History) != 4 {
		t.Fatalf("History 长度 = %d, 期望 4（截到待确认调用之前）", len(st.History))
	}
	if st.PendingCall.ID != "c2" || st.PendingCall.Name != "quarantine_file" {
		t.Fatalf("PendingCall = %+v", st.PendingCall)
	}
	if st.SessionID != "sess-1" || st.MaxWrites != 2 || st.Tokens != 100 {
		t.Fatalf("现场计数/预算未保留: %+v", st)
	}
}
