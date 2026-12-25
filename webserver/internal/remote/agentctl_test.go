package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

// TestExecUsesIndependentTimeout 验证长命令不继承普通请求总超时与响应头上限。
func TestExecUsesIndependentTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(100 * time.Millisecond):
			_, _ = io.WriteString(w, `{"output":"done","exit_code":0}`)
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	client := NewAgentControlClient(server.URL, false, 10, "")
	client.client.Timeout = 10 * time.Millisecond
	client.client.Transport.(*http.Transport).ResponseHeaderTimeout = 10 * time.Millisecond
	defer client.execClient.CloseIdleConnections()
	if client.execClient.Timeout != 0 || client.execClient.Transport.(*http.Transport).ResponseHeaderTimeout != 0 {
		t.Fatal("Exec must rely on the request context, without an HTTP client/header timeout")
	}
	result, err := client.Exec(context.Background(), "a1", "slow", 10*time.Minute)
	if err != nil || result.Output != "done" {
		t.Fatalf("Exec = %+v, %v", result, err)
	}
	if _, err := client.Available(context.Background(), "a1"); err == nil {
		t.Fatal("Available must retain the ordinary client timeout")
	}
}

// TestExecContextCancellation 验证等响应头与读取响应体时均可取消，不泄漏请求。
func TestExecContextCancellation(t *testing.T) {
	for _, headers := range []bool{false, true} {
		t.Run(map[bool]string{false: "headers", true: "body"}[headers], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if headers {
					w.WriteHeader(http.StatusOK)
					w.(http.Flusher).Flush()
				}
				<-r.Context().Done()
			}))
			defer server.Close()
			client := NewAgentControlClient(server.URL, false, 10, "")
			defer client.execClient.CloseIdleConnections()
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			_, err := client.Exec(ctx, "a1", "slow", 10*time.Minute)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("Exec cancellation = %v", err)
			}
		})
	}
}

// TestExecResponseBounds 验证大于旧 1 MiB 的完整 JSON 可读，超过 8 MiB 明确报错。
func TestExecResponseBounds(t *testing.T) {
	for _, oversized := range []bool{false, true} {
		t.Run(map[bool]string{false: "large_valid_json", true: "oversized_valid_prefix"}[oversized], func(t *testing.T) {
			output := strings.Repeat("x", 2<<20)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if oversized {
					_, _ = io.WriteString(w, `{"output":"partial","exit_code":0}`+strings.Repeat(" ", 8<<20))
					return
				}
				_ = json.NewEncoder(w).Encode(ExecResult{Output: output})
			}))
			defer server.Close()
			client := NewAgentControlClient(server.URL, false, 10, "")
			defer client.execClient.CloseIdleConnections()
			result, err := client.Exec(context.Background(), "a1", "large", time.Second)
			if oversized {
				if err == nil || !strings.Contains(err.Error(), "response too large") || result != nil {
					t.Fatalf("oversized Exec = %+v, %v", result, err)
				}
			} else if err != nil || result.Output != output {
				t.Fatalf("large Exec failed: %v", err)
			}
		})
	}
}

// TestExecTimeoutSeconds 验证 Collector 所需的默认值和 1..600 秒边界。
func TestExecTimeoutSeconds(t *testing.T) {
	for _, tc := range []struct {
		timeout time.Duration
		want    int
	}{
		{0, 15}, {-time.Second, 15}, {time.Millisecond, 1},
		{2 * time.Second, 2}, {10 * time.Minute, 600}, {time.Hour, 600},
	} {
		t.Run(tc.timeout.String(), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Seconds int `json:"timeout_seconds"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if request.Seconds != tc.want {
					t.Errorf("timeout_seconds = %d, want %d", request.Seconds, tc.want)
				}
				_, _ = io.WriteString(w, `{"exit_code":0}`)
			}))
			defer server.Close()
			client := NewAgentControlClient(server.URL, false, 10, "")
			defer client.execClient.CloseIdleConnections()
			if _, err := client.Exec(context.Background(), "a1", "test", tc.timeout); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestAgentExecContextExitSemantics 保留非零退出、启动失败与 HTTP 错误的既有区别。
func TestAgentExecContextExitSemantics(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		result     ExecResult
		wantErr    bool
		wantOutput string
		wantCode   int
	}{
		{"nonzero", 200, ExecResult{Output: "failed", ExitCode: 7}, false, "failed", 7},
		{"nonzero_with_message", 200, ExecResult{Output: "failed", ExitCode: 2, Error: "message"}, false, "failed", 2},
		{"startup", 200, ExecResult{Output: "partial", ExitCode: -1, Error: "start failed"}, true, "partial", -1},
		{"http", 503, ExecResult{Error: "offline"}, true, "", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(tc.result)
			}))
			defer server.Close()
			client := NewAgentControlClient(server.URL, false, 10, "")
			defer client.execClient.CloseIdleConnections()
			service := &Service{agentCtl: client}
			for _, execute := range []func() (string, int, error){
				func() (string, int, error) {
					return service.AgentExecContext(context.Background(), "a1", "test", time.Second)
				},
				func() (string, int, error) { return service.AgentExec("a1", "test", time.Second) },
			} {
				output, code, err := execute()
				if output != tc.wantOutput || code != tc.wantCode || (err != nil) != tc.wantErr {
					t.Fatalf("AgentExec = %q, %d, %v", output, code, err)
				}
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, code, err := (&Service{}).AgentExecContext(ctx, "a1", "test", time.Second); code != -1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled AgentExecContext = %d, %v", code, err)
	}
}
