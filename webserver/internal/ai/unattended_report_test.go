package ai

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/company/monitor-webserver/internal/ai/agent"
)

func TestToolCallRecordSeparatesDenialFromFailure(t *testing.T) {
	done := func(text string) ToolCallRecord {
		return toolCallRecord(agent.Event{Kind: agent.EventToolDone, ToolName: "t", IsError: true, Text: text}, time.Unix(0, 0))
	}
	denied := done("无人值守的运行：工具 terminal_exec 属于「需人工确认」的操作，已被安全策略拒绝执行。请改用只读工具获取信息")
	if !denied.Denied || denied.Failed {
		t.Fatalf("无人值守拒绝应记为被拒绝: denied=%v failed=%v", denied.Denied, denied.Failed)
	}
	if guarded := done("未执行：命令触及平台数据目录，已被护栏拦截"); !guarded.Denied || guarded.Failed {
		t.Fatalf("护栏拒绝应记为被拒绝: denied=%v failed=%v", guarded.Denied, guarded.Failed)
	}
	failed := done("错误：influx 读取失败")
	if failed.Denied || !failed.Failed {
		t.Fatalf("工具自身出错应记为失败而不是被拒绝: denied=%v failed=%v", failed.Denied, failed.Failed)
	}
	ok := toolCallRecord(agent.Event{Kind: agent.EventToolDone, ToolName: "t", Text: "ok"}, time.Unix(0, 0))
	if ok.Denied || ok.Failed {
		t.Fatalf("正常完成不应标记任何状态: %+v", ok)
	}

	// 超长结果按字符边界截断，报告文件才能保持合法 UTF-8。
	long := toolCallRecord(agent.Event{Kind: agent.EventToolDone, ToolName: "t", Text: strings.Repeat("指标正常；", 2000)},
		time.Unix(0, 0))
	if !utf8.ValidString(long.Result) || len(long.Result) > toolCallRecordMaxBytes {
		t.Fatalf("截断结果非法或超长: valid=%v len=%d", utf8.ValidString(long.Result), len(long.Result))
	}
}

// 报告正文是落盘的 Markdown：含非法 UTF-8 时文件无法按 UTF-8 打开；状态列里的
// 「失败 / 被拒绝」要能区分；失败原因里的换行不能撑破表格。
func TestBuildUnattendedReportBody(t *testing.T) {
	res := &UnattendedResult{
		Steps: 3,
		ToolCalls: []ToolCallRecord{
			{Name: "list_agents", Args: "{}", Result: `{"agents":[{"hostname":"chen-VMware-Virtual-Platform"`},
			{Name: "query_metrics", Args: `{"agentId":"01M9N4QJX6Z4AMBMXECR811RKW","measurement":"system"}`,
				Result: "错误：influx 读取失败", Failed: true},
			{Name: "terminal_exec", Args: `{"command":"ls"}`, Result: "未执行：已被安全策略拒绝执行", Denied: true},
		},
		Retries:     2,
		RetryReason: "llm: the stream stalled: the provider sent nothing for 2m0s",
	}
	body := BuildUnattendedReportBody(RunOptions{Prompt: "对平台全部纳管服务器做一次全面巡检"}, res, 2*time.Minute,
		"执行失败：llm: the stream stalled\n（服务商响应体换行）")

	if !utf8.ValidString(body) {
		t.Fatal("报告正文含非法 UTF-8")
	}
	for _, want := range []string{
		"| 1 | `list_agents` |", "| 完成 |",
		"| 2 | `query_metrics` |", "| 失败 |",
		"| 3 | `terminal_exec` |", "| 被拒绝 |",
		"| 模型调用重试 | 2 次（最近原因：llm: the stream stalled",
		"本次运行未产出结论",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("报告缺少 %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "stalled\n") {
		t.Fatalf("失败原因里的换行应被压成一行:\n%s", body)
	}

	// 成功的运行带结论，不出现重试行。
	clean := BuildUnattendedReportBody(RunOptions{Prompt: "巡检"}, &UnattendedResult{FinalText: "## 问题环节\n一切正常"},
		30*time.Second, "执行成功")
	if !strings.Contains(clean, "## 结论\n\n## 问题环节") || strings.Contains(clean, "模型调用重试") {
		t.Fatalf("成功报告的结论 / 重试行不符合预期:\n%s", clean)
	}
}
