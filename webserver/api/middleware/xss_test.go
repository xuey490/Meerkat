package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// xssEchoEngine 构造挂了 XSS 清洗中间件的引擎：GET /echo 回写清洗后的 RawQuery，
// POST /echo 回写收到的请求体（绑定前的原始字节），供各用例断言清洗行为。
func xssEchoEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(XSS())
	engine.GET("/echo", func(c *gin.Context) { c.String(http.StatusOK, c.Request.URL.RawQuery) })
	engine.POST("/echo", func(c *gin.Context) {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(c.Request.Body)
		c.String(http.StatusOK, buf.String())
	})
	return engine
}

func xssGet(engine *gin.Engine, target string) string {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	return recorder.Body.String()
}

func xssPost(engine *gin.Engine, contentType, body string) string {
	req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	return recorder.Body.String()
}

func TestXSSSanitizesQueryValues(t *testing.T) {
	engine := xssEchoEngine()
	cleaned := xssGet(engine, "/echo?name="+url.QueryEscape("<script>alert(1)</script>ok")+"&page=2")
	if strings.Contains(cleaned, "script") {
		t.Fatalf("paired script tag with content should be removed from query, got %q", cleaned)
	}
	if !strings.Contains(cleaned, "ok") || !strings.Contains(cleaned, "page=2") {
		t.Fatalf("clean part of query should be preserved, got %q", cleaned)
	}
}

func TestXSSKeepsBenignQueryIntact(t *testing.T) {
	engine := xssEchoEngine()
	// 无特征时不重编码：保持原始查询串（含 + 空格等原样语义）。
	raw := "name=Alice+Smith&page=2"
	if got := xssGet(engine, "/echo?"+raw); got != raw {
		t.Fatalf("benign query should stay byte-identical, want %q got %q", raw, got)
	}
}

func TestXSSSanitizesJSONBody(t *testing.T) {
	engine := xssEchoEngine()
	body := `{"name":"<script>alert(1)</script>面板","nested":{"note":"<img src=x onerror=alert(1)>"},"score":3,"tags":["<iframe src=//x></iframe>"]}`
	got := xssPost(engine, "application/json", body)
	var decoded map[string]any
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("sanitized body should stay valid JSON, got %q", got)
	}
	if name, _ := decoded["name"].(string); strings.Contains(name, "<") || strings.Contains(name, "script") {
		t.Fatalf("paired tag with content should be removed, got %q", name)
	}
	if name, _ := decoded["name"].(string); !strings.Contains(name, "面板") {
		t.Fatalf("text outside tags should be preserved, got %q", name)
	}
	if nested, _ := decoded["nested"].(map[string]any)["note"].(string); strings.Contains(nested, "onerror") {
		t.Fatalf("on* inline handler should be removed from nested object, got %q", nested)
	}
	if score, _ := decoded["score"].(float64); score != 3 {
		t.Fatalf("non-string values must not be touched, got %v", decoded["score"])
	}
	if tags, _ := decoded["tags"].([]any); len(tags) != 1 || strings.Contains(tags[0].(string), "iframe") {
		t.Fatalf("script tag inside array should be removed, got %v", decoded["tags"])
	}
}

func TestXSSRemovesPseudoProtocol(t *testing.T) {
	engine := xssEchoEngine()
	got := xssPost(engine, "application/json", `{"url":"javascript:alert(document.cookie)"}`)
	if strings.Contains(strings.ToLower(got), "javascript") {
		t.Fatalf("javascript: pseudo protocol should be removed, got %q", got)
	}
	got = xssPost(engine, "application/json", `{"url":"VBscript:msgbox(1)"}`)
	if strings.Contains(strings.ToLower(got), "vbscript") {
		t.Fatalf("vbscript: pseudo protocol should be removed, got %q", got)
	}
}

func TestXSSRemovesOrphanTags(t *testing.T) {
	engine := xssEchoEngine()
	got := xssPost(engine, "application/json", `{"a":"x<style>body{}</style>y","b":"x<iframe src=//evil>y","c":"<meta charset=utf-8>z"}`)
	if strings.Contains(got, "style") || strings.Contains(got, "body{}") {
		t.Fatalf("paired style tag with content should be removed, got %q", got)
	}
	if strings.Contains(got, "<iframe") {
		t.Fatalf("orphan iframe tag should be removed, got %q", got)
	}
	if strings.Contains(got, "<meta") {
		t.Fatalf("orphan meta tag should be removed, got %q", got)
	}
}

func TestXSSKeepsBenignHTML(t *testing.T) {
	// 黑名单清洗而非全量转义：公告富文本的合法 HTML（<b>/<p>/<a href>）语义保留
	// （重新序列化时 encoding/json 会把 <、> 转义为 \u003c\u003e，属正常行为）。
	engine := xssEchoEngine()
	body := `{"html":"<b>加粗</b><p data-x=\"1\">段落</p><a href='https://example.com'>链接</a>"}`
	got := xssPost(engine, "application/json", body)
	var decoded struct {
		HTML string `json:"html"`
	}
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("sanitized body should stay valid JSON, got %q", got)
	}
	for _, keep := range []string{"<b>加粗</b>", `<p data-x="1">段落</p>`, "<a href='https://example.com'>链接</a>"} {
		if !strings.Contains(decoded.HTML, keep) {
			t.Fatalf("benign HTML %q should be preserved, got %q", keep, decoded.HTML)
		}
	}
}

func TestXSSPassthroughForNonJSONBody(t *testing.T) {
	engine := xssEchoEngine()
	// 非 JSON（或解析失败）原样透传，交给绑定层报错。
	raw := "not json <script>"
	if got := xssPost(engine, "application/json", raw); got != raw {
		t.Fatalf("invalid JSON body should pass through unchanged, got %q", got)
	}
}

func TestXSSSkipsReadMethodsAndLargeBodies(t *testing.T) {
	engine := xssEchoEngine()
	// GET 不清洗请求体（也没有表单/JSON 体）。
	req := httptest.NewRequest(http.MethodGet, "/echo?x=<script>a</script>b", nil)
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	if strings.Contains(recorder.Body.String(), "script") {
		t.Fatalf("query should still be sanitized on GET, got %q", recorder.Body.String())
	}
	// 超过 1MB 上限的请求体原样透传（多为文件上传）。
	big := `{"a":"` + strings.Repeat("x", 1<<20) + `<script>t</script>"}`
	if got := xssPost(engine, "application/json", big); !strings.Contains(got, "<script>") {
		t.Fatalf("oversized body should pass through unsanitized, len=%d", len(got))
	}
}

func TestXSSSanitizesFormValues(t *testing.T) {
	// urlencoded 表单：中间件 ParseForm 后 Body 已被消费，处理器改回写 PostForm
	//（与真实控制器从表单取值的路径一致）；清洗发生在解码后的值上。
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(XSS())
	engine.POST("/echo", func(c *gin.Context) { c.String(http.StatusOK, c.Request.PostFormValue("remark")) })
	body := "remark=" + url.QueryEscape("<script>alert(1)</script>备注")
	req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	if strings.Contains(recorder.Body.String(), "script") {
		t.Fatalf("form value should be sanitized, got %q", recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "备注") {
		t.Fatalf("clean part of form value should be preserved, got %q", recorder.Body.String())
	}
}
