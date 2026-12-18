// Package report 提供 AI 运维报告的渲染能力：一个"先整体 HTML 转义、再套行内
// 规则"的安全 Markdown 渲染器（RenderMarkdown），以及基于它构建的自包含单文件
// HTML 报告模板（RenderReportHTML）。
//
// 报告文本一部分来自受管主机（日志摘录、进程命令行、配置值），一部分来自阅读这
// 些数据的 LLM，因此原始 HTML 绝不透传：每一段文本都先做整体 HTML 转义，然后才
// 应用行内规则。形如 "<script>alert(1)</script>" 的日志行最终只会成为可见文本，
// 而不是可执行的标记。
//
// 支持的 Markdown 子集恰好覆盖报告生成器的产出与模型的常见输出：h1-h6 标题、
// 段落、GFM 表格、围栏代码、有序/无序列表、引用、水平分隔线，以及行内形式
// `code`、**bold**、*italic*、~~strike~~ 与 [text](url)。
package report

import (
	"strings"
)

// 行内强调使用的定界符记号。
const (
	mdBoldOpen   = "**"
	mdStrikeOpen = "~~"
)

// escHTML 转义 HTML 文本与属性中真正需要转义的五个字符：& < > " '。本函数先于
// 一切行内规则执行，是"原始 HTML 永不透传"这一安全模型的基础。
func escHTML(s string) string {
	if !strings.ContainsAny(s, `&<>"'`) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#39;")
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// isWordByte 报告字节 c 是否属于"单词字符"，用于判断强调定界符究竟是开还是闭。
// 0x80 及以上的字节（任意多字节 UTF-8 字符的组成部分）也按单词字符处理。
func isWordByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z') || c >= 0x80
}

// safeHref 只放行 http/https/mailto 三种链接目标；空链接、协议相对链接（//）以及
// javascript:、data: 等其余协议一律返回 false，对应链接将按纯文本渲染。
func safeHref(u string) bool {
	l := strings.ToLower(strings.TrimSpace(u))
	if l == "" || strings.HasPrefix(l, "//") {
		return false
	}
	for _, p := range []string{"http://", "https://", "mailto:"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}

// renderInline 对一段"已经 HTML 转义"的字符串应用全部行内规则。
func renderInline(s string) string { return renderInlineDepth(s, 0) }

// renderInlineDepth 是 renderInline 的递归实现；depth 为当前强调嵌套深度，上限
// 4 层——报告里极少出现强调套强调，封顶可以防止恶意输入把调用栈打爆。
func renderInlineDepth(s string, depth int) string {
	if s == "" {
		return ""
	}
	if depth > 4 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 24)
	for i := 0; i < len(s); {
		switch {
		case s[i] == '`':
			if j := strings.IndexByte(s[i+1:], '`'); j > 0 {
				b.WriteString("<code>")
				b.WriteString(s[i+1 : i+1+j])
				b.WriteString("</code>")
				i += j + 2
				continue
			}

		case strings.HasPrefix(s[i:], mdBoldOpen):
			if end := strings.Index(s[i+2:], mdBoldOpen); end > 0 {
				b.WriteString("<strong>")
				b.WriteString(renderInlineDepth(s[i+2:i+2+end], depth+1))
				b.WriteString("</strong>")
				i += end + 4
				continue
			}

		case strings.HasPrefix(s[i:], mdStrikeOpen):
			if end := strings.Index(s[i+2:], mdStrikeOpen); end > 0 {
				b.WriteString("<del>")
				b.WriteString(s[i+2 : i+2+end])
				b.WriteString("</del>")
				i += end + 4
				continue
			}

		case s[i] == '*':
			if end, ok := italicClose(s, i); ok {
				b.WriteString("<em>")
				b.WriteString(renderInlineDepth(s[i+1:end], depth+1))
				b.WriteString("</em>")
				i = end + 1
				continue
			}

		case s[i] == '[':
			if text, href, n, ok := parseLink(s, i); ok {
				if safeHref(href) {
					b.WriteString(`<a href="`)
					b.WriteString(href)
					b.WriteString(`" target="_blank" rel="noopener noreferrer">`)
					b.WriteString(text)
					b.WriteString("</a>")
				} else {
					// 不安全或相对目标：保留链接文字，丢弃链接本身。
					b.WriteString(text)
				}
				i += n
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// italicClose 返回从 open 处开始的斜体星号串的收尾 `*` 下标。要求开定界符位于词
// 边界之后、闭定界符位于词边界之前，因此 "2 * 3 * 4" 与 "a*b*c" 保持字面文本。
func italicClose(s string, open int) (int, bool) {
	if open > 0 && isWordByte(s[open-1]) {
		return 0, false
	}
	if open+1 >= len(s) || s[open+1] == ' ' || s[open+1] == '*' {
		return 0, false
	}
	for j := open + 1; j < len(s); j++ {
		if s[j] != '*' {
			continue
		}
		if s[j-1] == ' ' {
			continue
		}
		if j+1 < len(s) && isWordByte(s[j+1]) {
			continue
		}
		return j, true
	}
	return 0, false
}

// parseLink 匹配从 open 处开始的 "[label](href)"，返回 label、href 以及整体消费的
// 字节数 n。目的地址中的括号按配对扫描，因此 "https://host/wiki/Foo_(bar)" 这类
// URL 不会在第一个 ")" 处被截断。
func parseLink(s string, open int) (label, href string, n int, ok bool) {
	closeBracket := strings.IndexByte(s[open:], ']')
	if closeBracket < 1 {
		return "", "", 0, false
	}
	closeBracket += open
	if closeBracket+1 >= len(s) || s[closeBracket+1] != '(' {
		return "", "", 0, false
	}
	depth := 0
	for j := closeBracket + 2; j < len(s); j++ {
		switch s[j] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return s[open+1 : closeBracket], s[closeBracket+2 : j], j + 1 - open, true
			}
			depth--
		}
	}
	return "", "", 0, false
}

// splitTableRow 按未转义的竖线把一行 GFM 表格行切分为单元格；`\|` 还原为字面
// 竖线，行首行尾的竖线与各单元格首尾空白被丢弃。
func splitTableRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		if line[i] == '\\' && i+1 < len(line) && line[i+1] == '|' {
			cur.WriteByte('|')
			i++
			continue
		}
		if line[i] == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(line[i])
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

// isTableSeparator 报告该行是否为 GFM 表头分隔行（形如 |---|:--:|）。
func isTableSeparator(line string) bool {
	line = strings.TrimSpace(line)
	if !strings.Contains(line, "-") {
		return false
	}
	if !strings.Contains(line, "|") {
		return false
	}
	for _, c := range splitTableRow(line) {
		c = strings.TrimSpace(c)
		c = strings.TrimLeft(c, ":")
		c = strings.TrimRight(c, ":")
		if c == "" || strings.Trim(c, "-") != "" || len(c) < 2 {
			return false
		}
	}
	return true
}

// startsTable 报告 lines[i] 是否开启一张 GFM 表格：本行含竖线且下一行是分隔行。
func startsTable(lines []string, i int) bool {
	if !strings.Contains(lines[i], "|") {
		return false
	}
	return i+1 < len(lines) && isTableSeparator(lines[i+1])
}

// RenderMarkdown 把报告子集的 Markdown 渲染为 HTML 片段（不含 <html>/<body> 包装）。
//
// 安全模型是"先整体 HTML 转义、再套行内规则"：所有文本（无论来自受管主机还是
// LLM）都先经过 escHTML，原始 HTML 永远不会透传为标记；javascript:、data: 等不
// 安全协议的链接只保留链接文字，不生成 <a>。支持的块级元素：ATX 标题（h1-h6）、
// 段落、GFM 表格、围栏代码（``` 或 ~~~）、有序/无序列表、引用（blockquote）、
// 水平分隔线；行内元素：`code`、**bold**、*italic*、~~strike~~ 与 [text](url)。
//
// 参数：
//   - src (string): Markdown 源文本；\r\n 与 \r 会归一化为 \n，NUL 字节会被剔除。
//
// 返回值：
//   - HTML 片段字符串；本函数对任意输入都不会失败或 panic。
func RenderMarkdown(src string) string {
	md := strings.ReplaceAll(src, "\r\n", "\n")
	md = strings.ReplaceAll(md, "\r", "\n")
	md = strings.ReplaceAll(md, "\x00", "")
	lines := strings.Split(md, "\n")

	var b strings.Builder
	// pending 累积连续的普通行，合并成一个段落，段落内的软换行不会变成 <br>。
	var pending []string

	flushParagraph := func() {
		if len(pending) == 0 {
			return
		}
		b.WriteString("<p>")
		b.WriteString(renderInline(escHTML(strings.Join(pending, " "))))
		b.WriteString("</p>\n")
		pending = nil
	}

	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(line)

		// 围栏代码块
		if fence := fenceMarker(trimmed); fence != "" {
			flushParagraph()
			body := []string{}
			i++
			for ; i < len(lines); i++ {
				if strings.HasPrefix(strings.TrimSpace(lines[i]), fence) {
					break
				}
				body = append(body, lines[i])
			}
			b.WriteString("<pre><code>")
			b.WriteString(escHTML(strings.Join(body, "\n")))
			b.WriteString("</code></pre>\n")
			continue
		}

		if trimmed == "" {
			flushParagraph()
			continue
		}

		if lvl, text, ok := heading(trimmed); ok {
			flushParagraph()
			b.WriteString("<h")
			b.WriteByte(byte('0' + lvl))
			b.WriteString(">")
			b.WriteString(renderInline(escHTML(text)))
			b.WriteString("</h")
			b.WriteByte(byte('0' + lvl))
			b.WriteString(">\n")
			continue
		}

		if isHR(trimmed) {
			flushParagraph()
			b.WriteString("<hr>\n")
			continue
		}

		if startsTable(lines, i) {
			flushParagraph()
			header := splitTableRow(lines[i])
			i += 2 // 跳过分隔行
			var rows [][]string
			for ; i < len(lines); i++ {
				if !strings.Contains(lines[i], "|") || strings.TrimSpace(lines[i]) == "" {
					break
				}
				rows = append(rows, splitTableRow(lines[i]))
			}
			i--
			b.WriteString("<table>\n<thead><tr>")
			for _, c := range header {
				b.WriteString("<th>")
				b.WriteString(renderInline(escHTML(c)))
				b.WriteString("</th>")
			}
			b.WriteString("</tr></thead>\n<tbody>\n")
			for _, r := range rows {
				b.WriteString("<tr>")
				for ci := 0; ci < len(header); ci++ {
					cell := ""
					if ci < len(r) {
						cell = r[ci]
					}
					b.WriteString("<td>")
					b.WriteString(renderInline(escHTML(cell)))
					b.WriteString("</td>")
				}
				b.WriteString("</tr>\n")
			}
			b.WriteString("</tbody></table>\n")
			continue
		}

		if strings.HasPrefix(trimmed, ">") {
			flushParagraph()
			var quoted []string
			for ; i < len(lines); i++ {
				t := strings.TrimSpace(lines[i])
				if !strings.HasPrefix(t, ">") {
					i--
					break
				}
				quoted = append(quoted, strings.TrimSpace(strings.TrimPrefix(t, ">")))
			}
			b.WriteString("<blockquote><p>")
			b.WriteString(renderInline(escHTML(strings.Join(quoted, " "))))
			b.WriteString("</p></blockquote>\n")
			continue
		}

		if items, ok := listItems(lines, i, false); ok {
			flushParagraph()
			b.WriteString("<ul>\n")
			for _, it := range items {
				b.WriteString("<li>")
				b.WriteString(renderInline(escHTML(it)))
				b.WriteString("</li>\n")
			}
			b.WriteString("</ul>\n")
			i += len(items) - 1
			continue
		}

		if items, ok := listItems(lines, i, true); ok {
			flushParagraph()
			b.WriteString("<ol>\n")
			for _, it := range items {
				b.WriteString("<li>")
				b.WriteString(renderInline(escHTML(it)))
				b.WriteString("</li>\n")
			}
			b.WriteString("</ol>\n")
			i += len(items) - 1
			continue
		}

		pending = append(pending, trimmed)
	}
	flushParagraph()
	return b.String()
}

// fenceMarker 当 trimmed 行开启代码围栏时返回围栏记号（``` 或 ~~~），否则返回空串。
func fenceMarker(trimmed string) string {
	for _, f := range []string{"```", "~~~"} {
		if strings.HasPrefix(trimmed, f) {
			return f
		}
	}
	return ""
}

// heading 解析 ATX 标题行，返回级别 lvl（1-6）与标题文本；"# " 之后必须有内容，
// 级别超过 6 或缺少空格都不算标题。
func heading(trimmed string) (int, string, bool) {
	if !strings.HasPrefix(trimmed, "#") {
		return 0, "", false
	}
	lvl := 0
	for lvl < len(trimmed) && trimmed[lvl] == '#' {
		lvl++
	}
	if lvl > 6 || lvl >= len(trimmed) || trimmed[lvl] != ' ' {
		return 0, "", false
	}
	return lvl, strings.TrimSpace(trimmed[lvl:]), true
}

// isHR 报告 trimmed 是否为水平分隔线（thematic break）：至少 3 个相同的
// -、* 或 _ 字符组成的一行。
func isHR(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	marker := trimmed[0]
	if marker != '-' && marker != '*' && marker != '_' {
		return false
	}
	return strings.Trim(trimmed, string(marker)) == ""
}

// listItems 从 lines[i] 开始收集一段连续的列表项文本；ordered 为 true 时识别
// "1. x"/"1) x"，否则识别 "- x"/"* x"/"+ x"。一个都没有时返回 ok=false。
func listItems(lines []string, i int, ordered bool) ([]string, bool) {
	var out []string
	for ; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		text, ok := matchListItem(t, ordered)
		if !ok {
			break
		}
		out = append(out, text)
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// matchListItem 识别单个列表项：无序列表接受 "- x"、"* x"、"+ x"，有序列表接受
// "1. x"/"1) x"；返回列表项文本与是否匹配成功。
func matchListItem(t string, ordered bool) (string, bool) {
	if len(t) < 2 {
		return "", false
	}
	if ordered {
		n := 0
		for n < len(t) && t[n] >= '0' && t[n] <= '9' {
			n++
		}
		if n == 0 || n+1 >= len(t) {
			return "", false
		}
		if (t[n] != '.' && t[n] != ')') || t[n+1] != ' ' {
			return "", false
		}
		return strings.TrimSpace(t[n+2:]), true
	}
	if t[0] != '-' && t[0] != '*' && t[0] != '+' {
		return "", false
	}
	if t[1] != ' ' {
		return "", false
	}
	return strings.TrimSpace(t[2:]), true
}
