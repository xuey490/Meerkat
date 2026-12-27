package ai

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/company/monitor-webserver/internal/ai/tools"
	"github.com/company/monitor-webserver/internal/remote"
)

// TestMottyToolsRegistered 验证 Motty 风格工具已全部挂载，且风险等级划分正确。
func TestMottyToolsRegistered(t *testing.T) {
	svc := New(nil, "")
	orch := &chatOrchestrator{svc: svc}
	reg := tools.NewRegistry()
	registerPlatformTools(reg, orch)

	readonlyNames := []string{
		"list_agents", "list_hosts", "list_sessions", "host_query", "host_activity",
		"terminal_read", "terminal_poll", "tool_output_read",
		"sftp_list", "sftp_read", "sftp_stat", "sftp_checksum", "transfer_status",
		"desktop_screenshot", "note_query", "remember",
		"host_resources", "query_alerts", "security_status", "agents_security",
		"query_metrics", "query_services", "change_history", "change_diff",
		"sys_overview", "list_processes", "list_ports", "list_disks", "list_network",
		"list_services", "dir_usage", "read_file", "search_logs", "list_cron_jobs",
		"k8s_list_clusters", "k8s_overview", "k8s_nodes", "k8s_pods", "k8s_logs",
	}
	writeNames := []string{
		"host_edit", "terminal_exec", "terminal_send", "terminal_start", "terminal_stop",
		"terminal_exec_many", "sftp_write", "sftp_remove", "sftp_upload", "sftp_download",
		"transfer_cancel", "desktop_act", "note_edit",
		"clean_temp", "truncate_log", "freeze_process", "resume_process", "clean_logs",
		"service_control", "kill_process", "write_file", "delete_path", "compress_dir",
		"modify_sshd", "firewall_rule",
		"quarantine_file", "restore_quarantine", "block_ip", "unblock_ip",
		"snapshot_path", "restore_snapshot",
	}
	for _, name := range readonlyNames {
		spec, ok := reg.Get(name)
		if !ok {
			t.Fatalf("缺少只读工具 %s", name)
		}
		if spec.EffectiveRisk() != tools.RiskReadonly {
			t.Fatalf("工具 %s 应为只读风险，实际 %s", name, spec.EffectiveRisk())
		}
	}
	for _, name := range writeNames {
		spec, ok := reg.Get(name)
		if !ok {
			t.Fatalf("缺少操作工具 %s", name)
		}
		if spec.EffectiveRisk() == tools.RiskReadonly {
			t.Fatalf("工具 %s 不应标记为只读", name)
		}
	}
}

// TestMCPRuntimeHelpers 验证主机范围校验、输出保留与作业快照。
func TestMCPRuntimeHelpers(t *testing.T) {
	svc := New(nil, "")
	ctx := withMCPHostScope(context.Background(), MCPHostScope{Mode: "selected", AgentIDs: []string{"agent-a"}})
	if err := mcpRequireHostAllowed(ctx, "agent-a"); err != nil {
		t.Fatalf("授权主机应放行: %v", err)
	}
	if err := mcpRequireHostAllowed(ctx, "agent-b"); err == nil {
		t.Fatalf("未授权主机应拒绝")
	}
	if err := mcpRequireHostAllowed(context.Background(), "any"); err != nil {
		t.Fatalf("内部路径不应受主机范围约束: %v", err)
	}

	id := svc.storeMCPOutput([]byte("hello world"))
	if id == "" {
		t.Fatalf("storeMCPOutput 应返回 output_id")
	}
	chunk, next, total, ok := svc.readMCPOutput(id, 6, 5)
	if !ok || string(chunk) != "world" || next != 11 || total != 11 {
		t.Fatalf("readMCPOutput = %q next=%d total=%d ok=%v", chunk, next, total, ok)
	}

	job := &mcpJob{ID: "job_x", AgentID: "agent-a", status: "completed", exitCode: 0, output: []byte("abc"), startedAt: time.Now()}
	snap := mcpJobSnapshot(job, 1, 10)
	if snap["output"] != "bc" || snap["state"] != "completed" || snap["next_offset"] != int(3) {
		t.Fatalf("mcpJobSnapshot 不符合预期: %+v", snap)
	}
}

// TestMCPTargetAndAuditRedaction 验证目标提取与审计参数脱敏。
func TestMCPTargetAndAuditRedaction(t *testing.T) {
	if got := mcpToolTarget(json.RawMessage(`{"agent_id":"abc","session":"ssh:1"}`)); got != "abc" {
		t.Fatalf("目标提取错误: %q", got)
	}
	if got := mcpToolTarget(json.RawMessage(`{"session":"ssh:1"}`)); got != "ssh:1" {
		t.Fatalf("目标提取错误: %q", got)
	}
	raw := mcpAuditArgs(json.RawMessage(`{"action":"create","secret":"super-secret-value","nested":{"passphrase":"pp"}}`))
	if strings.Contains(raw, "super-secret-value") || strings.Contains(raw, "pp") {
		t.Fatalf("审计参数未脱敏: %s", raw)
	}
	if !strings.Contains(raw, `"action":"create"`) {
		t.Fatalf("普通参数不应被移除: %s", raw)
	}
}

// TestTransferRootValidation 验证本地传输目录白名单与路径约束。
func TestTransferRootValidation(t *testing.T) {
	dir := t.TempDir()
	if err := validateTransferRoots(dir); err != nil {
		t.Fatalf("绝对路径目录应合法: %v", err)
	}
	if err := validateTransferRoots("relative/path"); err == nil {
		t.Fatalf("相对路径应拒绝")
	}
	roots := splitTransferRoots(dir)
	target := filepath.Join(dir, "sub", "file.txt")
	if _, err := pathWithinRoot(target, roots); err != nil {
		t.Fatalf("根目录内路径应放行: %v", err)
	}
	outside := filepath.Join(filepath.Dir(dir), "outside.txt")
	if _, err := pathWithinRoot(outside, roots); err == nil {
		t.Fatalf("根目录外路径应拒绝")
	}
	if _, err := pathWithinRoot(outside, nil); err == nil {
		t.Fatalf("未配置传输目录时应禁用")
	}
}

// TestResolveMCPAgentOrSessionScope 验证会话解析与主机范围拦截。
func TestResolveMCPAgentOrSessionScope(t *testing.T) {
	remoteSvc := remote.New(nil, "", "", remote.GuacOptions{})
	orch := &chatOrchestrator{svc: New(nil, ""), deps: ChatDeps{Remote: remoteSvc}}
	ctx := withMCPHostScope(context.Background(), MCPHostScope{Mode: "selected", AgentIDs: []string{"agent-a"}})
	got, err := resolveMCPAgentOrSession(ctx, orch, "agent-a")
	if err != nil || got != "agent-a" {
		t.Fatalf("授权主机解析失败: got=%q err=%v", got, err)
	}
	if _, err := resolveMCPAgentOrSession(ctx, orch, "agent-b"); err == nil {
		t.Fatalf("未授权主机应被拒绝")
	}
}

// TestLocalPathValidation 验证 sftp 本地路径校验（不存在目录/文件时的错误路径）。
func TestLocalPathValidation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateTransferRoots(dir); err != nil {
		t.Fatalf("保存传输目录校验失败: %v", err)
	}
	// 直接验证路径白名单函数（不依赖 DB）。
	roots := splitTransferRoots(dir)
	if _, err := pathWithinRoot(file, roots); err != nil {
		t.Fatalf("文件应在白名单内: %v", err)
	}
}
