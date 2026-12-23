package ai

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/company/monitor-webserver/internal/ai/report"
	"github.com/company/monitor-webserver/pkg/textx"
)

// ReportFile 是一份已归档的报告文件条目。
type ReportFile struct {
	// Name 相对文件名（task/xxx-时间戳.html），view/download 端点的 name 参数。
	Name string `json:"name"`
	// TaskSlug 任务目录名。
	TaskSlug string `json:"taskSlug"`
	// Format html / md。
	Format string `json:"format"`
	// Size 字节数。
	Size int64 `json:"size"`
	// ModifiedAt 修改时间。
	ModifiedAt time.Time `json:"modifiedAt"`
}

// reportNameSafe 清洗文件名：只保留安全字符。
var reportNameSafe = regexp.MustCompile(`[^A-Za-z0-9_\-\p{Han}]+`)

// ReportsDir 返回报告归档目录（data/reports；不存在时创建）。
func (s *Service) ReportsDir() (string, error) {
	dir := s.reportsDir
	if dir == "" {
		dir = filepath.Join("data", "reports")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// SetReportsDir 覆盖报告归档目录（应用装配阶段按配置注入；空值用默认 data/reports）。
func (s *Service) SetReportsDir(dir string) {
	if strings.TrimSpace(dir) != "" {
		s.reportsDir = dir
	}
}

// ArchiveReport 把一次无人值守运行归档为 HTML + Markdown 双格式文件。
//
// 文件布局：<reportsDir>/<task-slug>/<task-slug>-<时间戳>.{html,md}。
// 失败的任务同样归档——「跑坏了也要留下证据」。
//
// 参数 Parameters:
//   - taskName (string): 任务名（用作目录与文件名前缀，自动清洗）。
//   - m (report.Meta): 报告元信息（状态/步数/工具调用数等）。
//   - bodyMarkdown (string): 正文 Markdown（结论 + 执行过程附录）。
//
// 返回 Returns:
//   - htmlRel (string): HTML 文件相对路径（相对归档目录），存入 sa_job.last_report。
//   - err (error): 目录创建或写文件失败时返回非 nil。
func (s *Service) ArchiveReport(taskName string, m report.Meta, bodyMarkdown string) (string, error) {
	dir, err := s.ReportsDir()
	if err != nil {
		return "", err
	}
	slug := slugifyTask(taskName)
	if slug == "" {
		slug = "task"
	}
	taskDir := filepath.Join(dir, slug)
	if err := os.MkdirAll(taskDir, 0o755); err != nil {
		return "", err
	}
	stamp := time.Now().Format("20060102-150405")
	base := fmt.Sprintf("%s-%s", slug, stamp)

	html := report.RenderReportHTML(m, bodyMarkdown)
	if err := os.WriteFile(filepath.Join(taskDir, base+".html"), []byte(html), 0o644); err != nil {
		return "", err
	}
	_ = os.WriteFile(filepath.Join(taskDir, base+".md"), []byte(bodyMarkdown), 0o644)
	return filepath.ToSlash(filepath.Join(slug, base+".html")), nil
}

// slugifyTask 把任务名清洗成安全的目录/文件名片段（保留中文）。
func slugifyTask(name string) string {
	slug := strings.TrimSpace(reportNameSafe.ReplaceAllString(name, "-"))
	slug = strings.Trim(slug, "-")
	if len(slug) > 64 {
		slug = slug[:64]
	}
	return slug
}

// ListReports 列出归档目录下的全部报告（按修改时间倒序）。
func (s *Service) ListReports() ([]ReportFile, error) {
	dir, err := s.ReportsDir()
	if err != nil {
		return nil, err
	}
	out := []ReportFile{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out, nil
	}
	for _, taskEntry := range entries {
		if !taskEntry.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(dir, taskEntry.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(f.Name()))
			if ext != ".html" && ext != ".md" {
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			out = append(out, ReportFile{
				Name:       filepath.ToSlash(filepath.Join(taskEntry.Name(), f.Name())),
				TaskSlug:   taskEntry.Name(),
				Format:     strings.TrimPrefix(ext, "."),
				Size:       info.Size(),
				ModifiedAt: info.ModTime(),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ModifiedAt.After(out[j].ModifiedAt) })
	return out, nil
}

// ReadReport 读取归档报告内容（路径穿越校验：名称必须落在归档目录内）。
//
// 参数 Parameters:
//   - name (string): ListReports 返回的相对路径。
//
// 返回 Returns:
//   - content ([]byte): 文件内容。
//   - err (error): 名称非法或文件不存在时返回非 nil。
func (s *Service) ReadReport(name string) ([]byte, error) {
	dir, err := s.ReportsDir()
	if err != nil {
		return nil, err
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return nil, fmt.Errorf("非法的报告路径")
	}
	full := filepath.Join(dir, clean)
	// 双重校验：实际路径必须在归档目录内。
	absFull, err := filepath.Abs(full)
	if err != nil {
		return nil, err
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(absFull, absDir+string(filepath.Separator)) {
		return nil, fmt.Errorf("非法的报告路径")
	}
	return os.ReadFile(full)
}

// BuildUnattendedReportBody 把一次无人值守运行的结果组装成报告正文 Markdown
// （执行摘要 → 任务指令 → 结论 → 附：执行过程，每次工具调用一行）。
func BuildUnattendedReportBody(opt RunOptions, res *UnattendedResult, duration time.Duration, status string) string {
	var b strings.Builder
	b.WriteString("## 执行摘要\n\n")
	b.WriteString("| 项目 | 内容 |\n|---|---|\n")
	// 失败原因可能带换行或竖线（服务商响应体），压成一行才能留在表格单元格里。
	b.WriteString("| 状态 | " + oneLine(status, 600) + " |\n")
	b.WriteString(fmt.Sprintf("| 推理步数 | %d |\n", res.Steps))
	b.WriteString(fmt.Sprintf("| 工具调用 | %d 次 |\n", len(res.ToolCalls)))
	b.WriteString(fmt.Sprintf("| 耗时 | %s |\n", duration.Round(time.Second)))
	if res.Retries > 0 {
		fmt.Fprintf(&b, "| 模型调用重试 | %d 次（最近原因：%s） |\n", res.Retries, oneLine(res.RetryReason, 200))
	}
	if len(res.Skipped) > 0 {
		b.WriteString("| 因无人值守被拒绝 | " + strings.Join(res.Skipped, "、") + " |\n")
	}
	b.WriteString("\n## 任务指令\n\n```\n" + opt.Prompt + "\n```\n\n")
	if strings.TrimSpace(res.FinalText) != "" {
		b.WriteString("## 结论\n\n" + res.FinalText + "\n\n")
	} else if status != "执行成功" {
		b.WriteString("## 结论\n\n本次运行未产出结论（见执行摘要）。\n\n")
	}
	b.WriteString("## 附：执行过程\n\n")
	if len(res.ToolCalls) == 0 {
		b.WriteString("（本次运行没有工具调用）\n")
		return b.String()
	}
	b.WriteString("| # | 工具 | 参数 | 观察结果 | 状态 |\n|---|---|---|---|---|\n")
	for i, tc := range res.ToolCalls {
		state := "完成"
		switch {
		case tc.Denied:
			state = "被拒绝"
		case tc.Failed:
			state = "失败"
		}
		b.WriteString(fmt.Sprintf("| %d | `%s` | `%s` | %s | %s |\n",
			i+1, tc.Name, oneLine(tc.Args, 120), oneLine(tc.Result, 200), state))
	}
	return b.String()
}

// oneLine 把多行文本压成单行并限长（表格单元格用）。限长按字符边界截断：
// 按字节切会把中文切成非法 UTF-8，报告文件从此无法按 UTF-8 打开。
func oneLine(text string, max int) string {
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.ReplaceAll(text, "|", "\\|")
	return textx.Truncate(text, max)
}
