package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// csrfEngine 构造挂了 CSRF 中间件的引擎：POST /write 回写 204 供各用例断言。
func csrfEngine(cfg CSRFConfig) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(CSRF(cfg))
	engine.POST("/write", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	engine.GET("/read", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	return engine
}

// csrfRequest 发起携带指定请求头的请求。
func csrfRequest(engine *gin.Engine, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Host = "localhost:8090"
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	return recorder
}

func TestCSRFDisabledAllowsAllWrites(t *testing.T) {
	engine := csrfEngine(CSRFConfig{Enabled: false, AllowOrigins: []string{"https://panel.example.com"}})
	response := csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin": "https://evil.example.com",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("disabled CSRF should not block writes, got %d", response.Code)
	}
}

func TestCSRFAllowsNonWriteMethods(t *testing.T) {
	engine := csrfEngine(CSRFConfig{Enabled: true})
	response := csrfRequest(engine, http.MethodGet, "/read", map[string]string{
		"Origin": "https://evil.example.com",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("read-only methods are not CSRF targets, got %d", response.Code)
	}
}

func TestCSRFAllowsMissingOriginAndReferer(t *testing.T) {
	// 无 Origin / Referer 视为非浏览器调用（curl、服务间调用），放行。
	engine := csrfEngine(CSRFConfig{Enabled: true})
	if response := csrfRequest(engine, http.MethodPost, "/write", nil); response.Code != http.StatusNoContent {
		t.Fatalf("non-browser request without Origin/Referer should pass, got %d", response.Code)
	}
}

func TestCSRFRejectsNullOrigin(t *testing.T) {
	// Origin: null（file:// 页面、沙箱 iframe）必须拒绝。
	engine := csrfEngine(CSRFConfig{Enabled: true})
	response := csrfRequest(engine, http.MethodPost, "/write", map[string]string{"Origin": "null"})
	if response.Code != http.StatusForbidden {
		t.Fatalf("null origin should be rejected, got %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), "B0205") {
		t.Fatalf("rejection should carry code B0205, got %s", response.Body.String())
	}
}

func TestCSRFAllowsSameOrigin(t *testing.T) {
	engine := csrfEngine(CSRFConfig{Enabled: true})
	response := csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin": "http://localhost:8090",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("same-origin write should pass, got %d", response.Code)
	}
}

func TestCSRFAllowsLoopbackDevServers(t *testing.T) {
	// 本地开发：Vite dev server（127.0.0.1:3000）经 changeOrigin 代理到 localhost:8090，
	// 不同源但同为本机回环地址，放行；外网来源不属于回环地址。
	engine := csrfEngine(CSRFConfig{Enabled: true})
	response := csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin": "http://127.0.0.1:3000",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("loopback dev origin should pass, got %d", response.Code)
	}
	response = csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin": "https://evil.example.com",
	})
	if response.Code != http.StatusForbidden {
		t.Fatalf("non-loopback foreign origin should be rejected, got %d", response.Code)
	}
}

func TestCSRFAllowOriginsList(t *testing.T) {
	engine := csrfEngine(CSRFConfig{
		Enabled:      true,
		AllowOrigins: []string{"https://panel.example.com/", " https://backup.example.com "},
	})
	response := csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin": "https://panel.example.com",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("explicitly allowed origin should pass (trailing slash normalized), got %d", response.Code)
	}
	response = csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin": "https://backup.example.com",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("allowed origin should pass (whitespace trimmed), got %d", response.Code)
	}
	response = csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin": "https://other.example.com",
	})
	if response.Code != http.StatusForbidden {
		t.Fatalf("origin outside allow list should be rejected, got %d", response.Code)
	}
}

func TestCSRFWildcardDisablesCheck(t *testing.T) {
	// 显式配置 "*" 表示确认无 CSRF 面时整体跳过校验（与「留空」语义不同）。
	engine := csrfEngine(CSRFConfig{Enabled: true, AllowOrigins: []string{"*"}})
	response := csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin": "https://evil.example.com",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("wildcard allow-origin disables the check entirely, got %d", response.Code)
	}
}

func TestCSRFFallsBackToReferer(t *testing.T) {
	engine := csrfEngine(CSRFConfig{Enabled: true})
	// 无 Origin 时回落 Referer：同源放行。
	response := csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Referer": "http://localhost:8090/users",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("same-origin Referer should pass, got %d", response.Code)
	}
	// Referer 跨站 → 拒绝。
	response = csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Referer": "https://evil.example.com/trap",
	})
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-site Referer should be rejected, got %d", response.Code)
	}
	// Referer 不可解析（缺 scheme）→ 视为无来源，按非浏览器调用放行。
	response = csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Referer": "not-a-url",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("unparsable Referer should be treated as no origin, got %d", response.Code)
	}
}

func TestCSRFHonorsForwardedHost(t *testing.T) {
	// 反向代理改写了 Host：同源判定按 X-Forwarded-Host 的站点名。
	engine := csrfEngine(CSRFConfig{Enabled: true})
	response := csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin":           "https://monitor.example.com",
		"X-Forwarded-Host": "monitor.example.com",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("origin matching X-Forwarded-Host should pass, got %d", response.Code)
	}
	// 转发链取第一个值。
	response = csrfRequest(engine, http.MethodPost, "/write", map[string]string{
		"Origin":           "https://monitor.example.com",
		"X-Forwarded-Host": "monitor.example.com, internal-proxy",
	})
	if response.Code != http.StatusNoContent {
		t.Fatalf("first entry of forwarded host chain should be used, got %d", response.Code)
	}
}
