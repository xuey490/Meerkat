package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// authStubHandler 是鉴权中间件后面的占位处理器（不触达 store）。
func authStubHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

// TestRequireAuth 验证 /api/v1/* 统一鉴权中间件：token 精确匹配、
// 空 token 时仅回环放行、/healthz 免认证。
func TestRequireAuth(t *testing.T) {
	request := func(path, remoteAddr string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = remoteAddr
		return req
	}

	tests := []struct {
		name       string
		adminToken string
		path       string
		remoteAddr string
		token      string
		wantStatus int
		wantText   string // 期望出现在 401 响应体中的提示（可为空）
	}{
		{
			name:       "未配置token_回环放行",
			path:       "/api/v1/agents",
			remoteAddr: "127.0.0.1:50000",
			wantStatus: http.StatusOK,
		},
		{
			name:       "未配置token_IPv6回环放行",
			path:       "/api/v1/rules",
			remoteAddr: "[::1]:50000",
			wantStatus: http.StatusOK,
		},
		{
			name:       "未配置token_IPv4映射IPv6回环放行",
			path:       "/api/v1/agents",
			remoteAddr: "[::ffff:127.0.0.1]:50000",
			wantStatus: http.StatusOK,
		},
		{
			name:       "未配置token_非回环拒绝并提示admin_token",
			path:       "/api/v1/agents",
			remoteAddr: "192.168.1.50:50000",
			wantStatus: http.StatusUnauthorized,
			wantText:   "admin_token",
		},
		{
			name:       "配置token_缺少请求头拒绝",
			adminToken: "secret-token",
			path:       "/api/v1/agents",
			remoteAddr: "127.0.0.1:50000",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "配置token_错误token拒绝",
			adminToken: "secret-token",
			path:       "/api/v1/rules",
			remoteAddr: "10.0.0.8:50000",
			token:      "wrong",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "配置token_正确token放行",
			adminToken: "secret-token",
			path:       "/api/v1/agents",
			remoteAddr: "10.0.0.8:50000",
			token:      "secret-token",
			wantStatus: http.StatusOK,
		},
		{
			name:       "healthz免认证",
			adminToken: "secret-token",
			path:       "/healthz",
			remoteAddr: "10.0.0.8:50000",
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := &Server{}
			server.SetAdminToken(tt.adminToken)
			handler := server.requireAuth(http.HandlerFunc(authStubHandler))

			req := request(tt.path, tt.remoteAddr)
			if tt.token != "" {
				req.Header.Set("X-Collector-Token", tt.token)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, req)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", recorder.Code, tt.wantStatus, recorder.Body.String())
			}
			if tt.wantText != "" && !strings.Contains(recorder.Body.String(), tt.wantText) {
				t.Fatalf("response body %q 应包含 %q", recorder.Body.String(), tt.wantText)
			}
		})
	}
}

// TestLoopbackAddr 验证回环地址判断（含 IPv4-mapped IPv6 与无端口地址）。
func TestLoopbackAddr(t *testing.T) {
	loopback := []string{"127.0.0.1:50000", "[::1]:443", "[::ffff:127.0.0.1]:8080", "::1", "127.9.9.9:1"}
	for _, addr := range loopback {
		if !loopbackAddr(addr) {
			t.Errorf("loopbackAddr(%q) = false, want true", addr)
		}
	}
	remote := []string{"192.168.1.50:50000", "[fe80::1]:443", "10.0.0.8:1234", "", "not-an-ip"}
	for _, addr := range remote {
		if loopbackAddr(addr) {
			t.Errorf("loopbackAddr(%q) = true, want false", addr)
		}
	}
}
