package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestAgentControlClientExecAndFS 验证 webserver 控制客户端对 Collector 桥接 JSON 的解析。
func TestAgentControlClientExecAndFS(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/agents/a1/control/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"available": true})
		case "/api/v1/agents/a1/control/exec":
			_ = json.NewEncoder(w).Encode(map[string]any{"output": "ok\n", "exit_code": 0, "error": ""})
		case "/api/v1/agents/a1/control/fs":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["op"] == "read" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true, "data": base64.StdEncoding.EncodeToString([]byte("file-data")),
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"entries": []map[string]any{{"name": "a.txt", "path": "/a.txt", "size": 1, "isDir": false}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewAgentControlClient(server.URL, false, 5, "")
	if client == nil {
		t.Fatal("client 不应为 nil")
	}
	available, err := client.Available(context.Background(), "a1")
	if err != nil || !available {
		t.Fatalf("Available = %v, %v", available, err)
	}
	result, err := client.Exec(context.Background(), "a1", "echo ok", time.Second)
	if err != nil || result.Output != "ok\n" || result.ExitCode != 0 {
		t.Fatalf("Exec = %+v, %v", result, err)
	}
	list, err := client.FS(context.Background(), "a1", "list", "/", "", nil)
	if err != nil || !list.Ok || len(list.Entries) != 1 || list.Entries[0].Name != "a.txt" {
		t.Fatalf("FS list = %+v, %v", list, err)
	}
	read, err := client.FS(context.Background(), "a1", "read", "/a.txt", "", nil)
	if err != nil || string(read.Data) != "file-data" {
		t.Fatalf("FS read = %+v, %v", read, err)
	}
}

// TestNewAgentControlClientEmptyURL 验证未配置 Collector 地址时返回 nil。
func TestNewAgentControlClientEmptyURL(t *testing.T) {
	if NewAgentControlClient("  ", false, 5, "") != nil {
		t.Fatal("空 adminURL 应返回 nil")
	}
}
