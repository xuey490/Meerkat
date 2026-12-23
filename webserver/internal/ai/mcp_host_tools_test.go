package ai

import (
	"encoding/json"
	"testing"

	"github.com/company/monitor-webserver/internal/ai/tools"
)

func TestSchemaWithAgentIDRequiresHost(t *testing.T) {
	out := schemaWithAgentID(json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`))
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	props, _ := m["properties"].(map[string]any)
	if _, ok := props["agent_id"]; !ok {
		t.Fatal("schema 应包含 agent_id")
	}
	required, _ := m["required"].([]any)
	found := false
	for _, item := range required {
		if item == "agent_id" {
			found = true
		}
	}
	if !found {
		t.Fatalf("required 应包含 agent_id: %v", required)
	}
}

func TestInjectAgentIDFillsMissingHost(t *testing.T) {
	got := injectAgentID(json.RawMessage(`{"measurement":"cpu"}`), "agent-1")
	var m map[string]any
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatal(err)
	}
	if m["agentId"] != "agent-1" {
		t.Fatalf("应补上 agentId, got %v", m["agentId"])
	}
	keep := injectAgentID(json.RawMessage(`{"agentId":"other"}`), "agent-1")
	_ = json.Unmarshal(keep, &m)
	if m["agentId"] != "other" {
		t.Fatalf("已有 agentId 不应被覆盖, got %v", m["agentId"])
	}
}

func TestHostToolsRegisteredOnPlatformCatalog(t *testing.T) {
	svc := New(nil, "")
	orch := &chatOrchestrator{svc: svc}
	reg := tools.NewRegistry()
	registerPlatformTools(reg, orch)
	for _, name := range []string{"sys_overview", "list_cron_jobs", "service_control", "firewall_rule", "clean_logs", "quarantine_file", "block_ip", "snapshot_path", "restore_snapshot"} {
		spec, ok := reg.Get(name)
		if !ok {
			t.Fatalf("缺少主机工具 %s", name)
		}
		var schema map[string]any
		if err := json.Unmarshal(spec.Schema, &schema); err != nil {
			t.Fatalf("%s schema: %v", name, err)
		}
		props, _ := schema["properties"].(map[string]any)
		if _, ok := props["agent_id"]; !ok {
			t.Fatalf("%s 应要求 agent_id", name)
		}
	}
}

func TestBuildFirewallCommandRejectsBadPort(t *testing.T) {
	if _, _, err := buildFirewallCommand(json.RawMessage(`{"action":"allow_port","port":0}`)); err == nil {
		t.Fatal("port=0 应拒绝")
	}
	cmd, _, err := buildFirewallCommand(json.RawMessage(`{"action":"allow_port","port":443,"proto":"tcp"}`))
	if err != nil {
		t.Fatal(err)
	}
	if cmd == "" {
		t.Fatal("应组装出命令")
	}
}
