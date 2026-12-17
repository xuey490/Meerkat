package report

import (
	"fmt"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// 自包含的单文件 HTML 报告。
//
// 输出完全自包含：样式内联、无脚本、无外部样式表、无网络字体、无图片，报告可以
// 直接从磁盘打开、作为邮件附件或拷贝到 U 盘，仍然完整渲染。样式依赖阅读者自己的
// 系统字体（各桌面与移动浏览器都自带 CJK 字体），这让产物保持轻量。
//
// 严格 CSP 由 HTTP 层负责设置（例如
// "Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'"）；
// 本模板自身不注入任何脚本、不引用任何外部资源，仅在生成的文档头部以注释说明
// 该约定。
// ---------------------------------------------------------------------------

// reportCSS 是内联进每份报告的样式表。刻意保持精简并适配打印，Ctrl+P 即可产出
// 可用的 PDF。
const reportCSS = `
*,*::before,*::after{box-sizing:border-box}
body{margin:0;padding:32px 20px 64px;background:#f6f7f9;color:#1f2430;
 font:15px/1.75 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"PingFang SC","Hiragino Sans GB","Microsoft YaHei","Noto Sans CJK SC","Source Han Sans SC",sans-serif;
 -webkit-text-size-adjust:100%}
.wrap{max-width:880px;margin:0 auto;background:#fff;border:1px solid #e5e7eb;border-radius:12px;
 padding:40px 44px 48px}
.head{border-bottom:2px solid #2563eb;padding-bottom:20px;margin-bottom:28px}
.brand{display:flex;align-items:center;gap:6px;font-size:12px;font-weight:600;color:#2563eb;
 letter-spacing:.06em;text-transform:uppercase;margin-bottom:10px}
.brand svg{flex:none}
h1{font-size:24px;line-height:1.35;margin:0 0 14px;font-weight:600;color:#111827}
/* 正文内的标题层级。文档自身的大标题是 .head 里的 h1；模型在正文里写的 "# ..."
   是小节标题，不是页面标题。 */
.body h1{font-size:19px;margin:32px 0 12px;padding-bottom:8px;border-bottom:1px solid #e5e7eb}
.body>*:first-child{margin-top:0}
.metas{display:flex;flex-wrap:wrap;gap:8px}
.meta{font-size:12.5px;color:#4b5563;background:#f3f4f6;border:1px solid #e5e7eb;
 border-radius:6px;padding:3px 10px}
.meta svg{vertical-align:-1.5px;margin-right:4px}
.meta.ok{color:#166534;background:#f0fdf4;border-color:#bbf7d0}
.meta.bad{color:#991b1b;background:#fef2f2;border-color:#fecaca}
.meta.warn{color:#92400e;background:#fffbeb;border-color:#fde68a}
.meta code{font-size:12px;color:#4b5563}
h2{font-size:18px;margin:34px 0 12px;padding-left:11px;border-left:3px solid #2563eb;
 font-weight:600;color:#111827}
h3{font-size:15.5px;margin:24px 0 8px;font-weight:600;color:#1f2937}
h4,h5,h6{font-size:14px;margin:18px 0 6px;font-weight:600;color:#374151}
p{margin:0 0 12px}
ul,ol{margin:0 0 14px;padding-left:24px}
li{margin:4px 0}
li>ul,li>ol{margin:4px 0 4px}
strong{font-weight:600;color:#111827}
a{color:#2563eb;text-decoration:none;border-bottom:1px solid #bfdbfe}
a:hover{border-bottom-color:#2563eb}
code{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,"Liberation Mono",monospace;
 font-size:12.5px;background:#f3f4f6;border:1px solid #e5e7eb;border-radius:4px;padding:1px 5px;
 color:#b91c1c;word-break:break-word}
pre{margin:0 0 16px;padding:14px 16px;background:#f8fafc;border:1px solid #e5e7eb;
 border-radius:8px;overflow-x:auto}
pre code{background:none;border:0;padding:0;color:#1f2937;font-size:12.5px;line-height:1.65;
 white-space:pre-wrap;overflow-wrap:anywhere}
blockquote{margin:0 0 16px;padding:10px 16px;background:#f8fafc;border-left:3px solid #cbd5e1;
 color:#4b5563;font-size:13.5px}
blockquote p{margin:0}
table{width:100%;border-collapse:collapse;margin:0 0 18px;font-size:13px;display:block;overflow-x:auto}
table thead th{background:#f3f4f6;text-align:left;font-weight:600;color:#374151;
 border:1px solid #e5e7eb;padding:8px 10px;white-space:nowrap}
table td{border:1px solid #e5e7eb;padding:8px 10px;vertical-align:top}
table tbody tr:nth-child(even){background:#fafbfc}
/* 避免窄的前导列（序号/工具名、项目/值）被冗长的最后一列挤压成一字一行。 */
table th:first-child,table td:first-child{min-width:38px}
table th:nth-child(2),table td:nth-child(2){min-width:152px}
hr{border:0;border-top:1px solid #e5e7eb;margin:26px 0}
del{color:#9ca3af}
.foot{margin-top:36px;padding-top:16px;border-top:1px solid #e5e7eb;font-size:12px;color:#9ca3af;
 display:flex;justify-content:space-between;flex-wrap:wrap;gap:8px}
@media (max-width:720px){
 body{padding:12px 8px 40px}
 .wrap{padding:24px 18px 32px;border-radius:8px}
 h1{font-size:20px}
}
@media print{
 body{background:#fff;padding:0;font-size:11.5pt}
 .wrap{max-width:none;border:0;border-radius:0;padding:0}
 .head{border-bottom-width:1px}
 h2{page-break-after:avoid}
 h3{page-break-after:avoid}
 pre,table,blockquote{page-break-inside:avoid}
 a{color:#111827;border-bottom:0}
 .foot{color:#6b7280}
}
`

// 内联 SVG 图标集（currentColor 继承徽章配色）。保持「无脚本、无外部请求」
// 的自包含约定：图标直接内联在文档里，不依赖图标字体或网络资源。
const (
	// iconCheck 是「通过/成功」的对勾图标（绿色 ok 徽章用）。
	iconCheck = `<svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true"><path fill="currentColor" d="M6.3 11.7 2.6 8l1.2-1.2 2.5 2.5 5.9-5.9L13.4 4.6z"/></svg>`
	// iconCross 是「失败」的叉号图标（红色 bad 徽章用）。
	iconCross = `<svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true"><path fill="currentColor" d="M8 6.9 4.9 3.8 3.8 4.9 6.9 8l-3.1 3.1 1.1 1.1L8 9.1l3.1 3.1 1.1-1.1L9.1 8l3.1-3.1-1.1-1.1z"/></svg>`
	// iconWarn 是「注意/被拒绝」的三角感叹号图标（黄色 warn 徽章用）。
	iconWarn = `<svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true"><path fill="currentColor" d="M8 1.5 15 14H1zm-.7 4.5v3.4h1.4V6zm0 4.4v1.4h1.4v-1.4z"/></svg>`
	// iconShield 是页眉的品牌盾标（盾内带对勾，currentColor）。
	iconShield = `<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><path fill="currentColor" d="M8 1 2 3.2v4.1c0 3.6 2.6 6.4 6 7.7 3.4-1.3 6-4.1 6-7.7V3.2zM7 10.5 4.5 8l1-1L7 8.5l3.5-3.5 1 1z"/></svg>`
)

// metaIcon 按徽章配色类返回前置图标；中性徽章不带图标。
func metaIcon(class string) string {
	switch class {
	case "ok":
		return iconCheck
	case "bad":
		return iconCross
	case "warn":
		return iconWarn
	}
	return ""
}

// hasCJK 报告 s 中是否包含 CJK 字符（汉字、日文假名、韩文谚文），用于为文档挑选
// 更合适的 lang 标记。
func hasCJK(s string) bool {
	for _, r := range s {
		if (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) ||
			(r >= 0x3040 && r <= 0x30FF) || (r >= 0xAC00 && r <= 0xD7AF) {
			return true
		}
	}
	return false
}

// metaChip 是报告标题下方的一枚徽章 chip。
type metaChip struct {
	// Text 是徽章展示的最终文本（在渲染时原样写入，不再转义）。
	Text string
	// Class 是配色类：""（中性灰）、"ok"（绿）、"bad"（红）、"warn"（黄）。
	Class string
}

// Meta 描述一次运行的报告元信息：决定文档标题、语言与页眉中的徽章 chips。
type Meta struct {
	// Title 同时用作 <title> 与可见的 <h1> 标题。
	Title string
	// Status 为 "success" 时渲染绿色"执行成功"徽章，其余非空值渲染红色"执行失败"；
	// 空串按 "success" 处理。
	Status string
	// Unattended 标记这是无人值守（定时/事件触发）运行，渲染黄色徽章。
	Unattended bool
	// Steps 是推理步数，大于 0 时展示。
	Steps int
	// ToolCalls 是工具调用次数，大于 0 时展示。
	ToolCalls int
	// Skipped 是因需要人工确认而被拒绝的工具调用清单，非空时以黄色徽章展示。
	Skipped []string
	// Duration 是人类可读的耗时文本（如 "1m32s"），空串不展示。
	Duration string
	// GeneratedAt 是报告生成时间；非零时产出"生成于"徽章并写入页脚，零值时页脚
	// 回退为 time.Now()。
	GeneratedAt time.Time
	// SessionID 是会话 ID，非空时以徽章展示。
	SessionID string
}

// metaChips 把运行摘要 m 渲染为页眉徽章 chips：状态为空按成功处理，零值字段不
// 产出徽章。
func metaChips(m Meta) []metaChip {
	out := []metaChip{}
	status := m.Status
	if status == "" {
		status = "success"
	}
	if status == "success" {
		out = append(out, metaChip{Text: "执行成功", Class: "ok"})
	} else {
		out = append(out, metaChip{Text: "执行失败", Class: "bad"})
	}
	if m.Unattended {
		out = append(out, metaChip{Text: "无人值守定时任务", Class: "warn"})
	}
	if m.Steps > 0 {
		out = append(out, metaChip{Text: fmt.Sprintf("推理步数 %d", m.Steps)})
	}
	if m.ToolCalls > 0 {
		out = append(out, metaChip{Text: fmt.Sprintf("工具调用 %d", m.ToolCalls)})
	}
	if d := strings.TrimSpace(m.Duration); d != "" {
		out = append(out, metaChip{Text: "耗时 " + d})
	}
	if len(m.Skipped) > 0 {
		out = append(out, metaChip{Text: "被拒绝 " + strings.Join(m.Skipped, "、"), Class: "warn"})
	}
	if !m.GeneratedAt.IsZero() {
		out = append(out, metaChip{Text: "生成于 " + m.GeneratedAt.Format("2006-01-02 15:04:05")})
	}
	return out
}

// RenderReportHTML 把报告 Markdown 包装成一份自包含的单文件 HTML 文档：样式全部
// 内联，无脚本、无外部样式表、无网络字体、无图片，可离线打开、作为邮件附件或
// 直接分发。严格 CSP 由 HTTP 层设置，模板仅在 <head> 里以注释说明该约定。
//
// 参数：
//   - m (Meta): 报告元信息，决定标题、lang（标题或正文含 CJK 时为 zh-CN）以及页眉
//     徽章 chips（执行成功/失败配色、无人值守、推理步数、工具调用数、耗时、被拒绝
//     清单、生成时间、会话 ID）。
//   - bodyMarkdown (string): 报告正文 Markdown，经 RenderMarkdown 渲染后填入正文；
//     若以 "# 标题" 开头，首个标题行会被丢弃，避免与页眉标题重复。
//
// 返回值：
//   - 以 <!DOCTYPE html> 开头的完整 HTML 文档字符串；本函数不会失败。
func RenderReportHTML(m Meta, bodyMarkdown string) string {
	body := strings.TrimSpace(bodyMarkdown)
	// 报告正文通常以 "# <标题>" 开头；丢弃首个标题行，让样式化页眉成为标题唯一
	// 出现的地方。
	if idx := strings.IndexByte(body, '\n'); idx > 0 && strings.HasPrefix(body, "# ") {
		body = strings.TrimLeft(body[idx+1:], "\n")
	}

	lang := "en"
	if hasCJK(m.Title + body) {
		lang = "zh-CN"
	}

	generatedAt := m.GeneratedAt
	if generatedAt.IsZero() {
		generatedAt = time.Now()
	}

	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"")
	b.WriteString(lang)
	b.WriteString("\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n")
	b.WriteString("<meta name=\"generator\" content=\"Meerkat\">\n")
	b.WriteString("<!-- 严格 CSP 由 HTTP 层设置，例如 Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'。本模板无脚本、无外部引用、无图片。 -->\n")
	b.WriteString("<title>")
	b.WriteString(escHTML(m.Title))
	b.WriteString("</title>\n<style>")
	b.WriteString(reportCSS)
	b.WriteString("</style>\n</head>\n<body>\n<div class=\"wrap\">\n<div class=\"head\">\n")
	b.WriteString("<div class=\"brand\">" + iconShield + "Meerkat 运维报告</div>\n<h1>")
	b.WriteString(escHTML(m.Title))
	b.WriteString("</h1>\n<div class=\"metas\">")
	for _, c := range metaChips(m) {
		b.WriteString("<span class=\"meta")
		if c.Class != "" {
			b.WriteByte(' ')
			b.WriteString(c.Class)
		}
		b.WriteString("\">")
		b.WriteString(metaIcon(c.Class))
		b.WriteString(c.Text)
		b.WriteString("</span>")
	}
	if sid := strings.TrimSpace(m.SessionID); sid != "" {
		b.WriteString("<span class=\"meta\">会话 <code>")
		b.WriteString(escHTML(sid))
		b.WriteString("</code></span>")
	}
	b.WriteString("</div>\n</div>\n")
	b.WriteString("<div class=\"body\">\n")
	b.WriteString(RenderMarkdown(body))
	b.WriteString("</div>\n")
	b.WriteString("<div class=\"foot\"><span>本报告由 Meerkat AI 智能体自动生成</span><span>")
	b.WriteString(escHTML(generatedAt.Format("2006-01-02 15:04:05")))
	b.WriteString("</span></div>\n</div>\n</body>\n</html>\n")
	return b.String()
}
