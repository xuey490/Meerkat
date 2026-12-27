package v1

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/company/monitor-webserver/internal/apperr"
	"github.com/company/monitor-webserver/internal/k8s"
)

// TestK8sIDStrict 验证主键不会接受逗号列表、负数或溢出，防止目标集群被误解析。
func TestK8sIDStrict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, value := range []string{"", "0", "-1", "1,2", "1x", "4294967296"} {
		t.Run(value, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Params = gin.Params{{Key: "clusterID", Value: value}}
			if id, ok := k8sID(c, "clusterID"); ok || id != 0 || rec.Code != http.StatusBadRequest {
				t.Fatalf("invalid id %q accepted: id=%d ok=%v HTTP=%d", value, id, ok, rec.Code)
			}
		})
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Params = gin.Params{{Key: "clusterID", Value: "123"}}
	if id, ok := k8sID(c, "clusterID"); !ok || id != 123 {
		t.Fatalf("valid id rejected: id=%d ok=%v", id, ok)
	}
}

// TestK8sRoutePermissions 检查 Gin 路由无冲突，且读取、操作、管理分别要求正确权限。
func TestK8sRoutePermissions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		method, path, required string
	}{
		{"GET", "/ops", "monitor:k8s:view"},
		{"GET", "/clusters", "monitor:k8s:view"},
		{"GET", "/clusters/1/pods/default/web/events", "monitor:k8s:view"},
		{"GET", "/clusters/1/pod-metrics", "monitor:k8s:view"},
		{"GET", "/clusters/1/pods/default/web/metrics", "monitor:k8s:view"},
		{"POST", "/clusters/1/workloads", "monitor:k8s:disrupt"},
		// 低风险变更保留 operate；会直接影响业务可用性的变更要求 disrupt。
		{"POST", "/clusters/1/nodes/web/cordon", "monitor:k8s:operate"},
		{"POST", "/clusters/1/nodes/web/uncordon", "monitor:k8s:operate"},
		{"POST", "/clusters/1/workloads/deployment/default/web/restart", "monitor:k8s:operate"},
		{"POST", "/clusters/1/nodes/web/drain", "monitor:k8s:disrupt"},
		{"POST", "/clusters/1/workloads/deployment/default/web/scale", "monitor:k8s:disrupt"},
		{"DELETE", "/clusters/1/pods/default/web", "monitor:k8s:disrupt"},
		{"POST", "/clusters/1/nodes/join", "monitor:k8s:admin"},
		{"POST", "/clusters/1/nodes/web/remove", "monitor:k8s:admin"},
		{"PUT", "/clusters/1", "monitor:k8s:admin"},
		{"DELETE", "/clusters/1", "monitor:k8s:admin"},
		{"GET", "/clusters/1/ops/1", "monitor:k8s:view"},
		{"POST", "/clusters/1/ops/1/reconcile", "monitor:k8s:admin"},
		{"POST", "/clusters/1/ops/1/approve", "monitor:k8s:admin"},
		{"POST", "/clusters/1/ops/1/reject", "monitor:k8s:admin"},
		{"POST", "/clusters/1/ops/1/acknowledge", "monitor:k8s:admin"},
	}
	for _, tt := range tests {
		t.Run(tt.method+tt.path, func(t *testing.T) {
			engine := gin.New()
			var visited []string
			guard := func(perm string) gin.HandlerFunc {
				return func(c *gin.Context) {
					visited = append(visited, perm)
					if perm == tt.required {
						c.AbortWithStatus(http.StatusForbidden)
					}
				}
			}
			NewK8sAPI(nil).Register(engine.Group("/api/v1"), guard)
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, httptest.NewRequest(tt.method, "/api/v1/monitor/k8s"+tt.path, nil))
			if rec.Code != http.StatusForbidden || len(visited) == 0 || visited[len(visited)-1] != tt.required {
				t.Fatalf("unguarded endpoint: HTTP=%d permissions=%v", rec.Code, visited)
			}
		})
	}
}

// TestK8sInputBoundaries 确认危险默认值在到达服务前被拒绝，缺失 replicas 不能意外缩为零。
func TestK8sInputBoundaries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	NewK8sAPI(nil).Register(engine.Group("/api/v1"), func(string) gin.HandlerFunc {
		return func(*gin.Context) {}
	})
	tests := []struct{ method, path, body string }{
		{"GET", "/clusters/1/pods/default/web/logs?tail=-1", ""},
		{"GET", "/clusters/1/pods/default/web/logs?tail=2001", ""},
		{"GET", "/clusters/1/pods/default/web/logs?previous=invalid", ""},
		{"POST", "/clusters/1/workloads/deployment/default/web/scale", "{}"},
		{"POST", "/clusters/1/workloads/deployment/default/web/scale", `{"replicas":-1}`},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tt.method, "/api/v1/monitor/k8s"+tt.path, strings.NewReader(tt.body))
		req.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: HTTP=%d body=%s", tt.path, rec.Code, rec.Body.String())
		}
	}
}

// TestK8sUncertainReply 不把可能含 token 的原始远端错误转发给前端或 HTTP 操作日志。
func TestK8sUncertainReply(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	k8sReply(c, nil, fmt.Errorf("%w: token=abcdef.0123456789abcdef", k8s.ErrUncertain))
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "abcdef") ||
		!strings.Contains(rec.Body.String(), "操作结果未知") {
		t.Fatalf("unsafe or unclear response: HTTP=%d %s", rec.Code, rec.Body.String())
	}
}

// TestK8sMutationRequiresActor 确认写接口在缺少登录会话时拒绝创建任务，不会以匿名身份落审计。
func TestK8sMutationRequiresActor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	NewK8sAPI(nil).Register(engine.Group("/api/v1"), func(string) gin.HandlerFunc {
		return func(*gin.Context) {}
	})
	for _, tt := range []struct{ method, path string }{
		{"POST", "/clusters/1/nodes/web/cordon"},
		{"POST", "/clusters/1/workloads/deployment/default/web/restart"},
		{"DELETE", "/clusters/1/pods/default/web"},
	} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(tt.method, "/api/v1/monitor/k8s"+tt.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: anonymous mutation HTTP=%d body=%s", tt.path, rec.Code, rec.Body.String())
		}
	}
}

// TestK8sFailureCategories 检查错误原因可用且不会把底层凭据回显到错误响应。
func TestK8sFailureCategories(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want string
	}{
		{apperr.Unavailable("命令失败", errors.New("Forbidden token=private-value")), "RBAC"},
		{apperr.Unavailable("命令失败", errors.New("kubectl: not found")), "缺少 kubectl"},
		{apperr.Unavailable("命令失败", errors.New("无法执行 kubectl: 系统找不到指定的文件")), "缺少 kubectl"},
		{apperr.Unavailable("通道失败", context.DeadlineExceeded), "超时"},
		// 真实案例：kubectl 连接错误自带 ?timeout=20s 参数，不得据此误报为超时。
		{apperr.Unavailable("命令失败", errors.New(`couldn't get current server API group list: Get "https://127.0.0.1:51437/api?timeout=20s": dial tcp 127.0.0.1:51437: connectex: No connection could be made because the target machine actively refused it.`)), "无法连接"},
		{errors.New("解析 JSON 失败"), "JSON"},
		{apperr.Invalid("invalid context"), ""},
	} {
		message := k8sFailureMessage(tt.err)
		if !strings.Contains(message, tt.want) || strings.Contains(message, "private-value") {
			t.Fatalf("unexpected public message: %q, want %q", message, tt.want)
		}
	}
}
