package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestControlAuthorized 验证控制类端点的令牌 / 回环访问限制。
func TestControlAuthorized(t *testing.T) {
	server := &Server{}
	loopback := httptest.NewRequest(http.MethodGet, "/", nil)
	loopback.RemoteAddr = "127.0.0.1:50000"
	if !server.controlAuthorized(loopback) {
		t.Fatal("未配置 token 时应允许回环访问")
	}
	remote := httptest.NewRequest(http.MethodGet, "/", nil)
	remote.RemoteAddr = "192.168.1.50:50000"
	if server.controlAuthorized(remote) {
		t.Fatal("未配置 token 时应拒绝非回环访问")
	}
	server.SetAdminToken("secret-token")
	if server.controlAuthorized(remote) {
		t.Fatal("配置 token 后缺少请求头应拒绝")
	}
	remote.Header.Set("X-Collector-Token", "wrong")
	if server.controlAuthorized(remote) {
		t.Fatal("错误 token 应拒绝")
	}
	remote.Header.Set("X-Collector-Token", "secret-token")
	if !server.controlAuthorized(remote) {
		t.Fatal("正确 token 应放行")
	}
}
