package ai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/company/monitor-webserver/internal/ai/tools"
)

// fakeMCPServer 是最小 Streamable HTTP MCP 服务：tools/list 返回 ok 与 failing
// 两个工具，tools/call failing 返回 isError=true。
func fakeMCPServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": mcpProtocolVersion,
				"capabilities":    map[string]any{},
				"serverInfo":      map[string]any{"name": "fake", "version": "1"},
			}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{
				{"name": "ok", "description": "ok", "inputSchema": map[string]any{"type": "object"}},
				{"name": "failing", "description": "fail", "inputSchema": map[string]any{"type": "object"}},
			}}
		case "tools/call":
			var p struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(req.Params, &p); err != nil {
				http.Error(w, "bad params", http.StatusBadRequest)
				return
			}
			if p.Name == "failing" {
				result = map[string]any{
					"content": []map[string]any{{"type": "text", "text": "远端执行失败"}},
					"isError": true,
				}
			} else {
				result = map[string]any{
					"content": []map[string]any{{"type": "text", "text": "远端成功"}},
					"isError": false,
				}
			}
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": req.ID, "result": result,
		})
	}))
}

// TestMCPClientPropagatesRemoteIsError 验证外部 MCP 工具返回 isError=true 时
// 注册进本地注册表的 handler 返回 error，而不是把失败文本当成功结果。
func TestMCPClientPropagatesRemoteIsError(t *testing.T) {
	ts := fakeMCPServer(t)
	defer ts.Close()

	registry := tools.NewRegistry()
	manager := NewMCPClientManager(registry)
	defer manager.Close()
	manager.Reload([]MCPServer{{ID: 1, Name: "demo", URL: ts.URL, Enabled: true, TimeoutSeconds: 5}})

	if got := registry.Has("mcp__demo__ok"); !got {
		t.Fatalf("未注册远端工具 mcp__demo__ok")
	}
	if _, _, ok, err := registry.Call(t.Context(), "mcp__demo__ok", json.RawMessage(`{}`)); !ok || err != nil {
		t.Fatalf("调用 ok 工具失败: ok=%v err=%v", ok, err)
	}
	_, _, ok, err := registry.Call(t.Context(), "mcp__demo__failing", json.RawMessage(`{}`))
	if !ok {
		t.Fatalf("failing 工具应已注册")
	}
	if err == nil {
		t.Fatalf("远端 isError=true 应转为 error，实际返回 nil")
	}
	if err.Error() != "远端执行失败" {
		t.Fatalf("错误文本 = %q, want %q", err.Error(), "远端执行失败")
	}
}
