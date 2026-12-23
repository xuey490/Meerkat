package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testToken = "test-token-0123456789abcdef"

type testRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type testRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func newTestServer(t *testing.T, cfg Config) *Server {
	t.Helper()
	if cfg.Token == "" {
		cfg.Token = testToken
	}
	if cfg.Catalog == nil {
		cfg.Catalog = func() []CatalogEntry {
			return []CatalogEntry{
				{Name: "read_tool", Description: "只读", InputSchema: json.RawMessage(`{"type":"object"}`), ReadOnly: true},
				{Name: "write_tool", Description: "写入", ReadOnly: false},
			}
		}
	}
	if cfg.Dispatch == nil {
		cfg.Dispatch = func(_ context.Context, name string, args json.RawMessage) ToolResult {
			if name == "write_tool" {
				return ToolResult{
					Text:       `{"ok":true}`,
					Structured: json.RawMessage(`{"ok":true}`),
					Images:     []ImageContent{{Data: []byte("png-bytes"), MediaType: "image/png"}},
				}
			}
			return ToolResult{Text: "ok:" + string(args)}
		}
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func doMCPRequest(t *testing.T, s *Server, method, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/mcp", strings.NewReader(body))
	if headers["Content-Type"] == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func rpcBody(id int, method string, params string) string {
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != "" {
		req["params"] = json.RawMessage(params)
	}
	b, _ := json.Marshal(req)
	return string(b)
}

func decodeRPC(t *testing.T, rec *httptest.ResponseRecorder) testRPCResponse {
	t.Helper()
	var resp testRPCResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v body=%s", err, rec.Body.String())
	}
	return resp
}

func TestServerAuthAndInitialize(t *testing.T) {
	s := newTestServer(t, Config{})
	auth := map[string]string{"Authorization": "Bearer " + testToken}

	// 无令牌 / 错误令牌都被 401 拒绝。
	if rec := doMCPRequest(t, s, http.MethodPost, rpcBody(1, "ping", ""), nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("无令牌应 401，得到 %d", rec.Code)
	}
	if rec := doMCPRequest(t, s, http.MethodPost, rpcBody(1, "ping", ""), map[string]string{"Authorization": "Bearer wrong-token-0123456789"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("错误令牌应 401，得到 %d", rec.Code)
	}
	// 正确令牌：initialize 返回协商版本并下发 Mcp-Session-Id。
	rec := doMCPRequest(t, s, http.MethodPost, rpcBody(1, "initialize", `{"protocolVersion":"2025-03-26"}`), auth)
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize 应 200，得到 %d: %s", rec.Code, rec.Body.String())
	}
	sid := rec.Header().Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatalf("initialize 应返回 Mcp-Session-Id")
	}
	var initResult struct {
		ProtocolVersion string         `json:"protocolVersion"`
		Capabilities    map[string]any `json:"capabilities"`
		ServerInfo      map[string]any `json:"serverInfo"`
	}
	if err := json.Unmarshal(decodeRPC(t, rec).Result, &initResult); err != nil {
		t.Fatalf("解析 initialize result 失败: %v", err)
	}
	if initResult.ProtocolVersion != "2025-03-26" || initResult.ServerInfo["name"] != "meerkat" {
		t.Fatalf("initialize result 不符合预期: %+v", initResult)
	}
	if _, ok := initResult.Capabilities["tools"]; !ok {
		t.Fatalf("initialize 应声明 tools 能力")
	}

	// initialized 通知返回 202 且无响应体。
	notif := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	rec = doMCPRequest(t, s, http.MethodPost, notif, map[string]string{
		"Authorization": "Bearer " + testToken, "Mcp-Session-Id": sid,
	})
	if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("通知应 202 空体，得到 %d %q", rec.Code, rec.Body.String())
	}
}

func TestServerSessionLifecycle(t *testing.T) {
	s := newTestServer(t, Config{})
	auth := map[string]string{"Authorization": "Bearer " + testToken}

	// 未知会话 404 + -32001。
	rec := doMCPRequest(t, s, http.MethodPost, rpcBody(1, "ping", ""), map[string]string{
		"Authorization": "Bearer " + testToken, "Mcp-Session-Id": "unknown-session",
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("未知会话应 404，得到 %d", rec.Code)
	}
	resp := decodeRPC(t, rec)
	if resp.Error == nil || resp.Error.Code != codeSessionNotFound {
		t.Fatalf("未知会话应返回 -32001，得到 %+v", resp.Error)
	}

	// 创建会话后 DELETE 终止，再次使用返回 404。
	rec = doMCPRequest(t, s, http.MethodPost, rpcBody(1, "initialize", `{}`), auth)
	sid := rec.Header().Get("Mcp-Session-Id")
	if sid == "" {
		t.Fatalf("未创建会话")
	}
	delHeaders := map[string]string{"Authorization": "Bearer " + testToken, "Mcp-Session-Id": sid}
	rec = doMCPRequest(t, s, http.MethodDelete, "", delHeaders)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE 应 204，得到 %d", rec.Code)
	}
	rec = doMCPRequest(t, s, http.MethodPost, rpcBody(2, "ping", ""), delHeaders)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("删除后会话应 404，得到 %d", rec.Code)
	}
}

func TestServerToolsListAndCallResults(t *testing.T) {
	s := newTestServer(t, Config{})
	auth := map[string]string{"Authorization": "Bearer " + testToken}

	rec := doMCPRequest(t, s, http.MethodPost, rpcBody(1, "tools/list", ""), auth)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/list 应 200，得到 %d", rec.Code)
	}
	var list struct {
		Tools []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
			Annotations struct {
				ReadOnlyHint    bool `json:"readOnlyHint"`
				DestructiveHint bool `json:"destructiveHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(decodeRPC(t, rec).Result, &list); err != nil {
		t.Fatalf("解析 tools/list 失败: %v", err)
	}
	if len(list.Tools) != 2 {
		t.Fatalf("应有 2 个工具，得到 %d", len(list.Tools))
	}
	if list.Tools[1].InputSchema["type"] != "object" {
		t.Fatalf("空 schema 应回退为 object: %+v", list.Tools[1].InputSchema)
	}
	if !list.Tools[0].Annotations.ReadOnlyHint || list.Tools[0].Annotations.DestructiveHint {
		t.Fatalf("只读工具 annotations 不正确: %+v", list.Tools[0].Annotations)
	}
	if list.Tools[1].Annotations.ReadOnlyHint || !list.Tools[1].Annotations.DestructiveHint {
		t.Fatalf("写工具 annotations 不正确: %+v", list.Tools[1].Annotations)
	}

	// tools/call 返回 text + image + structuredContent。
	rec = doMCPRequest(t, s, http.MethodPost, rpcBody(2, "tools/call", `{"name":"write_tool","arguments":{}}`), auth)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/call 应 200，得到 %d: %s", rec.Code, rec.Body.String())
	}
	var call struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Data     string `json:"data"`
			MimeType string `json:"mimeType"`
		} `json:"content"`
		IsError           bool            `json:"isError"`
		StructuredContent json.RawMessage `json:"structuredContent"`
	}
	if err := json.Unmarshal(decodeRPC(t, rec).Result, &call); err != nil {
		t.Fatalf("解析 tools/call 失败: %v", err)
	}
	if call.IsError || len(call.Content) != 2 {
		t.Fatalf("结果不符合预期: %+v", call)
	}
	if call.Content[0].Type != "text" || call.Content[0].Text != `{"ok":true}` {
		t.Fatalf("文本内容不正确: %+v", call.Content[0])
	}
	if call.Content[1].Type != "image" || call.Content[1].MimeType != "image/png" ||
		call.Content[1].Data != base64.StdEncoding.EncodeToString([]byte("png-bytes")) {
		t.Fatalf("图片内容不正确: %+v", call.Content[1])
	}
	if string(call.StructuredContent) != `{"ok":true}` {
		t.Fatalf("structuredContent 不正确: %s", string(call.StructuredContent))
	}
}

func TestServerProtocolValidation(t *testing.T) {
	s := newTestServer(t, Config{MaxBody: 4096})
	auth := map[string]string{"Authorization": "Bearer " + testToken}

	cases := []struct {
		name    string
		method  string
		body    string
		headers map[string]string
		want    int
	}{
		{"非法 Content-Type", http.MethodPost, rpcBody(1, "ping", ""), map[string]string{"Authorization": "Bearer " + testToken, "Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		{"不支持的协议版本", http.MethodPost, rpcBody(1, "ping", ""), map[string]string{"Authorization": "Bearer " + testToken, "MCP-Protocol-Version": "1900-01-01"}, http.StatusBadRequest},
		{"非法方法", http.MethodGet, "", auth, http.StatusMethodNotAllowed},
		{"请求体过大", http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"ping","params":"` + strings.Repeat("x", 5000) + `"}`, auth, http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doMCPRequest(t, s, tc.method, tc.body, tc.headers)
			if rec.Code != tc.want {
				t.Fatalf("状态码 = %d, want %d (%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}

	// 空 body / 非法 JSON 返回 -32700。
	rec := doMCPRequest(t, s, http.MethodPost, "   ", auth)
	if resp := decodeRPC(t, rec); resp.Error == nil || resp.Error.Code != codeParse {
		t.Fatalf("空 body 应返回 -32700，得到 %+v", resp.Error)
	}
	rec = doMCPRequest(t, s, http.MethodPost, "{", auth)
	if resp := decodeRPC(t, rec); resp.Error == nil || resp.Error.Code != codeParse {
		t.Fatalf("非法 JSON 应返回 -32700，得到 %+v", resp.Error)
	}
	// 超批次上限。
	var batch []string
	for i := 0; i < maxBatch+1; i++ {
		batch = append(batch, rpcBody(i+1, "ping", ""))
	}
	rec = doMCPRequest(t, s, http.MethodPost, "["+strings.Join(batch, ",")+"]", auth)
	if resp := decodeRPC(t, rec); resp.Error == nil || resp.Error.Code != codeInvalidRequest {
		t.Fatalf("超批次上限应返回 -32600，得到 %+v", resp.Error)
	}
	// 未知方法。
	rec = doMCPRequest(t, s, http.MethodPost, rpcBody(1, "no/such", ""), auth)
	if resp := decodeRPC(t, rec); resp.Error == nil || resp.Error.Code != codeMethodNotFound {
		t.Fatalf("未知方法应返回 -32601，得到 %+v", resp.Error)
	}
}

func TestServerRequestGuard(t *testing.T) {
	var guarded atomic.Int32
	s := newTestServer(t, Config{
		RequestGuard: func(r *http.Request) string {
			guarded.Add(1)
			if r.Header.Get("Origin") == "https://evil.example.com" {
				return "origin not allowed"
			}
			return ""
		},
	})
	// Guard 在鉴权前执行：即使无令牌也返回 403（拒绝原因）。
	rec := doMCPRequest(t, s, http.MethodPost, rpcBody(1, "ping", ""), map[string]string{
		"Origin": "https://evil.example.com",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非法 Origin 应 403，得到 %d", rec.Code)
	}
	if guarded.Load() != 1 {
		t.Fatalf("Guard 应被调用一次")
	}
}

func TestServerDynamicCatalogKeepsSession(t *testing.T) {
	var mode atomic.Value
	mode.Store("observe")
	s := newTestServer(t, Config{
		Catalog: func() []CatalogEntry {
			if mode.Load().(string) == "observe" {
				return []CatalogEntry{{Name: "read_tool", ReadOnly: true}}
			}
			return []CatalogEntry{
				{Name: "read_tool", ReadOnly: true},
				{Name: "write_tool", ReadOnly: false},
			}
		},
	})
	auth := map[string]string{"Authorization": "Bearer " + testToken}
	rec := doMCPRequest(t, s, http.MethodPost, rpcBody(1, "initialize", `{}`), auth)
	sid := rec.Header().Get("Mcp-Session-Id")
	h := map[string]string{"Authorization": "Bearer " + testToken, "Mcp-Session-Id": sid}

	countTools := func() int {
		rec := doMCPRequest(t, s, http.MethodPost, rpcBody(2, "tools/list", ""), h)
		if rec.Code != http.StatusOK {
			t.Fatalf("切换级别后同一会话仍应可用，得到 %d: %s", rec.Code, rec.Body.String())
		}
		var list struct {
			Tools []json.RawMessage `json:"tools"`
		}
		if err := json.Unmarshal(decodeRPC(t, rec).Result, &list); err != nil {
			t.Fatalf("解析 tools/list 失败: %v", err)
		}
		return len(list.Tools)
	}
	if n := countTools(); n != 1 {
		t.Fatalf("观察级别应只有 1 个工具，得到 %d", n)
	}
	mode.Store("ask")
	if n := countTools(); n != 2 {
		t.Fatalf("切换级别后应实时看到 2 个工具，得到 %d", n)
	}
}

func TestServerCallErrorAndPanic(t *testing.T) {
	s := newTestServer(t, Config{
		Catalog: func() []CatalogEntry {
			return []CatalogEntry{{Name: "err_tool"}, {Name: "panic_tool"}, {Name: "slow_tool"}}
		},
		Dispatch: func(ctx context.Context, name string, _ json.RawMessage) ToolResult {
			switch name {
			case "err_tool":
				return ToolResult{Text: "业务失败", IsError: true}
			case "panic_tool":
				panic("boom")
			case "slow_tool":
				<-ctx.Done()
				return ToolResult{Text: "timeout", IsError: true}
			}
			return ToolResult{Text: "ok"}
		},
		CallTimeout: 30 * time.Millisecond,
	})
	auth := map[string]string{"Authorization": "Bearer " + testToken}

	call := func(name string) (bool, string) {
		rec := doMCPRequest(t, s, http.MethodPost, rpcBody(1, "tools/call", `{"name":"`+name+`","arguments":{}}`), auth)
		if rec.Code != http.StatusOK {
			t.Fatalf("tools/call 应 200，得到 %d: %s", rec.Code, rec.Body.String())
		}
		var res struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(decodeRPC(t, rec).Result, &res); err != nil || len(res.Content) == 0 {
			t.Fatalf("解析结果失败: %v body=%s", err, rec.Body.String())
		}
		return res.IsError, res.Content[0].Text
	}
	if isErr, text := call("err_tool"); !isErr || text != "业务失败" {
		t.Fatalf("业务错误应透传: isErr=%v text=%q", isErr, text)
	}
	if isErr, text := call("panic_tool"); !isErr || !strings.Contains(text, "internal error") {
		t.Fatalf("panic 应转为错误结果: isErr=%v text=%q", isErr, text)
	}
	if isErr, text := call("slow_tool"); !isErr || !strings.Contains(text, "timed out") {
		t.Fatalf("超时应转为错误结果: isErr=%v text=%q", isErr, text)
	}
}
