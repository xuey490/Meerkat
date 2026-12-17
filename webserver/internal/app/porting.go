package app

// 本文件是「运维移植批次」（分级授权 / MCP 双向 / AI 巡检任务 / 主机安全中心）
// 的装配逻辑：远程扫描触发客户端、AI 巡检运行器闭包、后台清扫循环。
// 与 app.go 的既有装配解耦，集中在一处便于审阅。

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/company/monitor-webserver/internal/ai"
	"github.com/company/monitor-webserver/internal/ai/report"
	"github.com/company/monitor-webserver/internal/job"
	"github.com/company/monitor-webserver/internal/resourcealert"
)

// panelPortFromAddr 从监听地址（如 ":8090" / "127.0.0.1:8090"）解析端口。
// 解析失败返回 0（防火墙防锁死逻辑会跳过未知端口，仍放行远程管理端口）。
func panelPortFromAddr(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n > 65535 {
		return 0
	}
	return n
}

// platformDataDirs 汇总平台自身的落盘目录（报告归档 / 备份 / 上传），
// 作为 L3 护栏面板自保护的保护对象。空配置项跳过。
func platformDataDirs(cfg Config) []string {
	dirs := []string{cfg.ReportsDir, cfg.BackupDir, cfg.Upload.Dir}
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		if strings.TrimSpace(d) != "" {
			out = append(out, filepath.Clean(d))
		}
	}
	return out
}

// newScanTrigger 创建向 Collector 下发远程安全扫描的客户端闭包。
//
// Collector 管理 HTTPS 使用自签证书：insecureTLS=true 时跳过校验
// （仅限中心到本机/内网 Collector 的管理面）。adminURL 为空时返回 nil
// （安全控制器的远程扫描端点会明确提示「通道未装配」）。
//
// 参数 Parameters:
//   - adminURL (string): Collector 管理 HTTPS 基地址。
//   - insecureTLS (bool): 是否跳过证书校验。
//   - timeoutSeconds (int): 请求超时（秒）。
//
// 返回 Returns:
//   - trigger (func(string) error): 下发闭包；nil 表示未启用。
func newScanTrigger(adminURL string, insecureTLS bool, timeoutSeconds int) func(string) error {
	if strings.TrimSpace(adminURL) == "" {
		return nil
	}
	client := &http.Client{Timeout: time.Duration(timeoutSeconds) * time.Second}
	if insecureTLS {
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	}
	base := strings.TrimRight(adminURL, "/")
	return func(agentID string) error {
		if agentID == "" || strings.ContainsAny(agentID, "/?#") {
			return fmt.Errorf("agentId 非法")
		}
		url := base + "/api/v1/agents/" + agentID + "/security-scan"
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader([]byte("{}")))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("请求 Collector 失败: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			return fmt.Errorf("Collector 返回 HTTP %d（Agent 可能离线）", resp.StatusCode)
		}
		return nil
	}
}

// registerAgentRunner 把 AI 服务的无人值守运行器注入计划任务服务：
// 执行巡检 → 归档 HTML 报告（成败都归档，失败也是证据）→
// 报告路径与被拒绝清单登记回 sa_job，由调度层记入失败计数与自动停用。
//
// 参数 Parameters:
//   - jobSvc (*job.Service): 计划任务服务。
//   - aiSvc (*ai.Service): AI 服务（RunUnattendedTask / ArchiveReport）。
func registerAgentRunner(jobSvc *job.Service, aiSvc *ai.Service) {
	jobSvc.RegisterAgentRunner(func(ctx context.Context, spec job.AgentTaskSpec) (job.AgentTaskResult, error) {
		start := time.Now()
		result, runErr := aiSvc.RunUnattendedTask(ctx, ai.RunOptions{Prompt: spec.Prompt, MaxSteps: spec.MaxSteps})
		if result == nil {
			result = &ai.UnattendedResult{ToolCalls: []ai.ToolCallRecord{}, Skipped: []string{}}
		}
		status := "执行成功"
		if runErr != nil {
			status = "执行失败：" + runErr.Error()
		}
		body := ai.BuildUnattendedReportBody(
			ai.RunOptions{Prompt: spec.Prompt, MaxSteps: spec.MaxSteps},
			result, time.Since(start), status)
		// 附：多机安全基线概览（安全中心装配且有远程扫描结果时才有内容），
		// 让巡检报告自带纳管主机的评分排行与未通过项，不必再翻安全中心页面。
		if fleet := aiSvc.AgentsSecurityText(); fleet != "" {
			body += "\n\n## 附：纳管主机安全基线概览\n\n" + fleet + "\n"
		}
		meta := report.Meta{
			Title:      spec.Name + " · " + time.Now().Format("2006-01-02"),
			Status:     status,
			Unattended: true,
			Steps:      result.Steps,
			ToolCalls:  len(result.ToolCalls),
			Skipped:    result.Skipped,
			Duration:   time.Since(start).Round(time.Second).String(),
		}
		reportPath, archiveErr := aiSvc.ArchiveReport(spec.Name, meta, body)
		if archiveErr != nil {
			slog.Warn("归档巡检报告失败", "job", spec.Name, "err", archiveErr)
		}
		summary := status
		if final := strings.TrimSpace(result.FinalText); final != "" {
			if len(final) > 200 {
				final = final[:200] + "…"
			}
			summary += "；结论：" + final
		}
		return job.AgentTaskResult{
			ReportPath: reportPath,
			Skipped:    result.Skipped,
			Summary:    summary,
		}, runErr
	})
}

// RunAIHousekeeping 周期性清扫：审批留痕过期标记（每分钟一轮）。
// ctx 取消即退出（应用生命周期管理）。
//
// 参数 Parameters:
//   - ctx (context.Context): 上层生命周期。
func (a *App) RunAIHousekeeping(ctx context.Context) {
	if a.aiSvc == nil {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := a.aiSvc.SweepApprovals(); err != nil {
				slog.Warn("审批留痕清扫失败", "err", err)
			}
		}
	}
}

// RunMCPReconciler 启动外部 MCP 服务的后台对账循环（每 2 分钟一轮：
// 重连失败的服务、同步远端工具清单）。ctx 取消即退出（应用生命周期管理）。
//
// 参数 Parameters:
//   - ctx (context.Context): 上层生命周期。
func (a *App) RunMCPReconciler(ctx context.Context) {
	if a.aiSvc == nil {
		return
	}
	a.aiSvc.StartMCPReconciler(ctx)
}

// wireAlertAutoAnalysis 把资源告警事件接到 AI 分析管线：
//   - fired（新告警周期首次触发）→ 自动发起一次告警 AI 分析；
//   - recovered（指标回落告警结束）→ 解除该告警的分析标记，下次触发可再分析。
//
// 限流按去重键（dedup_key）进行：同一告警在未闭合前只分析一次；分析发起失败
// （如模型未配置）时解除标记，允许下次触发重试。
//
// 参数 Parameters:
//   - alertService (*resourcealert.Service): 资源告警服务（事件源）。
//   - aiSvc (*ai.Service): AI 服务（分析执行者）。
func wireAlertAutoAnalysis(alertService *resourcealert.Service, aiSvc *ai.Service) {
	// analyzed 记录已发起分析的 dedup_key：LoadOrStore 天然防并发重复。
	analyzed := sync.Map{}
	alertService.SetOnAlertEvent(func(event, dedupKey string, alertID uint) {
		if dedupKey == "" || alertID == 0 {
			return
		}
		switch event {
		case resourcealert.EventFired:
			if _, busy := analyzed.LoadOrStore(dedupKey, struct{}{}); busy {
				return
			}
			go func() {
				if _, err := aiSvc.StartAlertAutoAnalysis(alertID); err != nil {
					analyzed.Delete(dedupKey)
					slog.Warn("告警自动 AI 分析发起失败（下次触发将重试）",
						"alert_id", alertID, "dedup_key", dedupKey, "err", err)
				}
			}()
		case resourcealert.EventRecovered:
			analyzed.Delete(dedupKey)
		}
	})
}
