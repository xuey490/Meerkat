package report

import (
	"strings"
	"testing"
	"time"
)

// TestRenderMarkdownSecurity 是安全关键的表驱动测试：报告文本部分来自受管主机
// （日志摘录、进程命令行、配置值），任何构造出来的行都不允许变成可执行的标记，
// 但必须仍然作为可见文本呈现给读者。
func TestRenderMarkdownSecurity(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		want      []string // 输出必须包含的片段（正确转义后的可见文本）
		forbidden []string // 输出必须不包含的片段（泄漏为标记）
	}{
		{
			name:      "script 标签被转义为可见文本",
			in:        "日志里出现了 <script>alert('xss')</script> 这条记录。",
			want:      []string{"&lt;script&gt;alert(&#39;xss&#39;)&lt;/script&gt;"},
			forbidden: []string{"<script", "</script"},
		},
		{
			name:      "img 标签被转义",
			in:        "进程名 <img src=x onerror=alert(1)> 看起来可疑。",
			want:      []string{"&lt;img src=x onerror=alert(1)&gt;"},
			forbidden: []string{"<img"},
		},
		{
			name: "引号被转义",
			in:   `配置里写着 a="b" 与 c='d'。`,
			want: []string{"a=&quot;b&quot;", "c=&#39;d&#39;"},
		},
		{
			name:      "javascript 链接退化为纯文本",
			in:        "[点我](javascript:alert(1))",
			want:      []string{"<p>点我</p>\n"},
			forbidden: []string{`<a href="javascript:`, "javascript:alert"},
		},
		{
			name:      "data 链接退化为纯文本",
			in:        "[打开](data:text/html;base64,PHNjcmlwdD4=)",
			want:      []string{"<p>打开</p>\n"},
			forbidden: []string{`<a href="data:`, "data:text/html"},
		},
		{
			name:      "协议相对链接退化为纯文本",
			in:        "[evil](//evil.com/x)",
			want:      []string{"<p>evil</p>\n"},
			forbidden: []string{`<a href="//`},
		},
		{
			name:      "围栏代码里的 HTML 被转义",
			in:        "```\ngrep '<host>' /etc/hosts && echo \"</script>\"\n```",
			want:      []string{"&lt;host&gt;", "&lt;/script&gt;"},
			forbidden: []string{"<script", "</script"},
		},
		{
			name: "安全 https 链接正常渲染",
			in:   "[文档](https://example.com/docs)",
			want: []string{`<a href="https://example.com/docs" target="_blank" rel="noopener noreferrer">文档</a>`},
		},
		{
			name: "mailto 链接正常渲染",
			in:   "[写信](mailto:ops@example.com)",
			want: []string{`<a href="mailto:ops@example.com" target="_blank" rel="noopener noreferrer">写信</a>`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := RenderMarkdown(tt.in)
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("输出缺少 %q\n输入：%q\n输出：%s", w, tt.in, out)
				}
			}
			for _, f := range tt.forbidden {
				if strings.Contains(out, f) {
					t.Errorf("输出泄漏了 %q\n输入：%q\n输出：%s", f, tt.in, out)
				}
			}
		})
	}
}

// TestRenderMarkdownBlocks 用表驱动方式检查报告生成器会用到的块级子集与行内形式。
func TestRenderMarkdownBlocks(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		want   []string
		checks func(t *testing.T, out string) // 可选的额外断言
	}{
		{
			name: "ATX 标题",
			in:   "# 标题一\n## 标题二\n### 标题三",
			want: []string{"<h1>标题一</h1>", "<h2>标题二</h2>", "<h3>标题三</h3>"},
		},
		{
			name: "GFM 表格",
			in:   "| 项目 | 值 |\n|---|---|\n| 状态 | 成功 |\n| 磁盘 | 95% \\| 已用 |",
			want: []string{
				"<table>", "<th>项目</th>", "<th>值</th>",
				"<td>状态</td>", "<td>成功</td>",
				// 转义的竖线必须在单元格里还原为字面竖线。
				"<td>95% | 已用</td>",
			},
			checks: func(t *testing.T, out string) {
				// 表格列数必须以表头为准，源行末尾的竖线不得制造幻影列。
				if n := strings.Count(out, "<td>"); n != 4 {
					t.Errorf("want 4 个正文单元格（2 行 x 2 列），got %d\n%s", n, out)
				}
			},
		},
		{
			name: "围栏代码",
			in:   "```bash\ndf -h\n```",
			want: []string{"<pre><code>df -h</code></pre>"},
		},
		{
			name: "波浪线围栏代码",
			in:   "~~~\ncode line\n~~~",
			want: []string{"<pre><code>code line</code></pre>"},
		},
		{
			name: "无序列表",
			in:   "- 第一项\n- 第二项",
			want: []string{"<ul>", "<li>第一项</li>", "<li>第二项</li>", "</ul>"},
		},
		{
			name: "有序列表",
			in:   "1. 第一步\n2. 第二步",
			want: []string{"<ol>", "<li>第一步</li>", "<li>第二步</li>", "</ol>"},
		},
		{
			name: "引用",
			in:   "> 无人值守的定时任务",
			want: []string{"<blockquote><p>无人值守的定时任务</p></blockquote>"},
		},
		{
			name: "水平分隔线",
			in:   "---",
			want: []string{"<hr>"},
		},
		{
			name: "粗体与行内代码混排",
			in:   "普通段落 **加粗** 与 `代码` 混排。",
			want: []string{"<strong>加粗</strong>", "<code>代码</code>"},
		},
		{
			// 与源实现一致：斜体闭定界符必须位于词边界之前（后随空格才成立，
			// 紧跟 CJK 标点不成斜体，避免中文误判）。
			name: "删除线与斜体",
			in:   "~~废弃~~ 与 *斜体* 的对比。",
			want: []string{"<del>废弃</del>", "<em>斜体</em>"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := RenderMarkdown(tt.in)
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("输出缺少 %q\n输入：%q\n输出：%s", w, tt.in, out)
				}
			}
			if tt.checks != nil {
				tt.checks(t, out)
			}
		})
	}
}

// TestRenderMarkdownExact 用表驱动方式断言边界输入的精确输出：既不能误判为
// Markdown 结构，也不能 panic。
func TestRenderMarkdownExact(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"空输入", "", ""},
		{"纯空白", "   ", ""},
		{"无边界的星号不成斜体", "a*b*c", "<p>a*b*c</p>\n"},
		{"算式保持字面", "2 * 3 * 4", "<p>2 * 3 * 4</p>\n"},
		{"下划线不成强调", "snake_case_name", "<p>snake_case_name</p>\n"},
		{"井号后无空格不是标题", "#nospace", "<p>#nospace</p>\n"},
		{"未闭合粗体保持文本", "**", "<p>**</p>\n"},
		{"未闭合行内代码保持文本", "`unclosed", "<p>`unclosed</p>\n"},
		{"减号后无空格不是列表", "-not-a-list", "<p>-not-a-list</p>\n"},
		{"CRLF 归一化", "a\r\nb", "<p>a b</p>\n"},
		{"裸尖括号被转义", "<", "<p>&lt;</p>\n"},
		{"删除线", "~~del~~", "<p><del>del</del></p>\n"},
		{"斜体", "*斜体*", "<p><em>斜体</em></p>\n"},
		{"粗体嵌行内代码", "**`x`**", "<p><strong><code>x</code></strong></p>\n"},
		{"URL 含括号整体消费", "[a](https://h/wiki/Foo_(bar))",
			"<p><a href=\"https://h/wiki/Foo_(bar)\" target=\"_blank\" rel=\"noopener noreferrer\">a</a></p>\n"},
		{"空标题塌缩为记号", "# ", "<p>#</p>\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RenderMarkdown(tt.in); got != tt.want {
				t.Errorf("RenderMarkdown(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
	// 超长行不能把渲染器打挂，内容也不能丢。
	long := RenderMarkdown(strings.Repeat("巡", 20000))
	if !strings.Contains(long, "巡") {
		t.Error("超长输入的内容被丢弃")
	}
}

// TestRenderReportHTML 检查自包含 HTML 文档的骨架：Meerkat 品牌、meta 徽章 chips、
// 正文渲染、打印样式与离线自包含约束。
func TestRenderReportHTML(t *testing.T) {
	gen := time.Date(2026, 12, 13, 10, 30, 0, 0, time.UTC)
	m := Meta{
		Title:       "每日主机巡检 · 2026-12-13",
		Status:      "success",
		Unattended:  true,
		Steps:       12,
		ToolCalls:   34,
		Skipped:     []string{"reboot", "systemctl stop nginx"},
		Duration:    "1m32s",
		GeneratedAt: gen,
		SessionID:   "sess9",
	}
	body := "# 每日主机巡检 · 2026-12-13\n\n一切正常。\n\n## 结论\n\n磁盘 95%。"
	html := RenderReportHTML(m, body)

	// 正文首个 H1 被丢弃，标题只出现在 <title> 与页眉 <h1> 两处。
	if n := strings.Count(html, "每日主机巡检 · 2026-12-13"); n != 2 {
		t.Errorf("标题应恰好出现 2 次（title + h1），实际 %d 次\n%s", n, html)
	}
	for _, want := range []string{
		`<html lang="zh-CN">`,
		"<title>每日主机巡检 · 2026-12-13</title>",
		"Meerkat 运维报告",
		// 状态徽章前置内联 SVG 图标（check / warn），品牌盾标同理。
		`class="meta ok"><svg`,
		`class="meta warn"><svg`,
		"推理步数 12",
		"工具调用 34",
		"耗时 1m32s",
		"被拒绝 reboot、systemctl stop nginx",
		"生成于 2026-12-13 10:30:00",
		"会话 <code>sess9</code>",
		"<h2>结论</h2>",
		"本报告由 Meerkat AI 智能体自动生成",
		"@media print",
		"@media (max-width:720px)",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML 缺少 %q", want)
		}
	}
	assertSelfContained(t, html)

	t.Run("失败状态使用 bad 配色", func(t *testing.T) {
		bad := RenderReportHTML(Meta{Title: "失败巡检", Status: "failed"}, "正文")
		if !strings.Contains(bad, `class="meta bad"><svg`) {
			t.Errorf("failed 状态应渲染红色执行失败徽章\n%s", bad)
		}
	})
	t.Run("空状态按成功处理", func(t *testing.T) {
		empty := RenderReportHTML(Meta{Title: "巡检"}, "正文")
		if !strings.Contains(empty, `class="meta ok"><svg`) {
			t.Errorf("空状态应按 success 处理\n%s", empty)
		}
	})
	t.Run("纯英文报告标记 lang=en", func(t *testing.T) {
		en := RenderReportHTML(Meta{Title: "Daily check"}, "All clear.")
		if !strings.Contains(en, `<html lang="en">`) {
			t.Errorf("纯英文报告应标记 lang=en\n%s", en)
		}
	})
	t.Run("正文中的脚本被转义", func(t *testing.T) {
		xss := RenderReportHTML(Meta{Title: "x"}, "<script>alert(1)</script>")
		if strings.Contains(xss, "<script") {
			t.Errorf("正文脚本泄漏为标记\n%s", xss)
		}
		if !strings.Contains(xss, "&lt;script&gt;") {
			t.Errorf("正文脚本应转义后可见\n%s", xss)
		}
	})
}

// assertSelfContained 拒绝任何外部引用：报告必须只凭自身渲染，无需网络、无脚本、
// 无图片、无外部字体。
func assertSelfContained(t *testing.T, html string) {
	t.Helper()
	for _, forbidden := range []string{
		"<script", "<link", "<iframe", "<img", `src="http`, `src="//`,
		"@import", "url(http", "javascript:",
	} {
		if strings.Contains(html, forbidden) {
			t.Errorf("报告不是自包含的，发现了 %q", forbidden)
		}
	}
}
