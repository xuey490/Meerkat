// 验证与回滚：处置运行结束后的「事后验证」与「失败自动回滚」。
//
// 对齐 OpsMini trigger 的 Safety.Verify / VerifyActions 语义：
//   - 策略可带 Verify 断言 JSON（no_new_signal / process_absent / disk_usage_lt）；
//   - 断言失败时重试一次（半超时）；仍失败则把事件标为 failed，
//     并自动回滚本次运行产生的可逆动作（隔离→还原、封禁→解封、冻结→恢复），
//     NoAutoRollback 的策略跳过回滚。
package eventcenter

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// verifyAssertion 是一条运行后验证断言（策略 Verify 列的 JSON 数组元素）。
type verifyAssertion struct {
	// Type 断言类型：no_new_signal / process_absent / disk_usage_lt。
	Type string `json:"type"`
	// Family no_new_signal 用：监控的信号场景。
	Family string `json:"family"`
	// Window no_new_signal 用：观察窗口（如 "30m"）。
	Window string `json:"window"`
	// Pattern process_absent 用：进程匹配模式（pgrep -f）。
	Pattern string `json:"pattern"`
	// Port port_listen 用：期望监听的端口。
	Port int `json:"port,omitempty"`
	// Unit service_active 用：systemd 单元名。
	Unit string `json:"unit,omitempty"`
	// Path disk_usage_lt 用：挂载点/目录。
	Path string `json:"path"`
	// Value disk_usage_lt 用：使用率上限（百分比）。
	Value float64 `json:"value"`
}

// verifyCheck 是一条断言的执行结果（落 Run.ActionChecks）。
type verifyCheck struct {
	Type  string `json:"type"`
	Pass  bool   `json:"pass"`
	Known bool   `json:"known"` // false = 无法验证（无执行通道），不计入失败
	Info  string `json:"info"`
}

// parseVerifyAssertions 解析策略的 Verify 文本；空串/非法 JSON 返回空切片。
func parseVerifyAssertions(s string) []verifyAssertion {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []verifyAssertion
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		slog.Warn("eventcenter: verify assertions parse failed", "error", err)
		return nil
	}
	return out
}

// runVerifyAssertions 执行一组断言，返回是否全部通过与结果 JSON。
//
// 断言类型对齐 OpsMini Safety.Verify 的五种：no_new_signal / process_absent /
// disk_usage_lt / port_listen / service_active。
//
// 无执行通道（Exec == nil）时需要远端执行的断言记 Known=false（视为未验证，
// 不据此判失败）；no_new_signal 只查库，始终可执行。
func (e *Engine) runVerifyAssertions(inc Incident, assertions []verifyAssertion) (bool, string) {
	if len(assertions) == 0 {
		return true, ""
	}
	checks := make([]verifyCheck, 0, len(assertions))
	allPass := true
	for _, a := range assertions {
		check := verifyCheck{Type: a.Type}
		switch a.Type {
		case "no_new_signal":
			window := parseDurationOr(a.Window, 30*time.Minute)
			cutoff := time.Now().Add(-window)
			var n int64
			// 排除本事件自身的信号（对齐 OpsMini）：本事件的信号是触发运行的原因，
			// 不是「处置后回归」；已关闭的同族旧事件是历史，也不算回归。
			q := e.DB.Model(&Signal{}).
				Where("family = ? AND observed_at > ?", a.Family, cutoff)
			if inc.AgentID != "" {
				q = q.Where("agent_id = ?", inc.AgentID)
			}
			if inc.ID != "" {
				q = q.Where("incident_id <> ?", inc.ID)
			}
			if err := q.Count(&n).Error; err != nil {
				check.Info = "查询失败: " + err.Error()
			} else if n > 0 {
				check.Known = true
				check.Info = fmt.Sprintf("窗口内新增 %d 条 %s 信号", n, a.Family)
			} else {
				check.Pass, check.Known, check.Info = true, true, "窗口内无新增信号"
			}
		case "process_absent":
			if e.Exec == nil {
				check.Info = "无执行通道，跳过验证"
				break
			}
			pattern := sanitizeShellArg(a.Pattern)
			if pattern == "" {
				check.Info = "断言缺少 pattern"
				break
			}
			res, err := e.Exec.Run(inc.AgentID, "pgrep -f "+pattern+" >/dev/null 2>&1 && echo PRESENT || echo ABSENT")
			if err != nil {
				check.Info = "执行失败: " + err.Error()
				break
			}
			check.Known = true
			if strings.TrimSpace(res.Output) == "PRESENT" {
				check.Info = "进程仍在运行: " + a.Pattern
			} else {
				check.Pass, check.Info = true, "进程已不存在: "+a.Pattern
			}
		case "port_listen":
			// 端口重新监听（如服务恢复）：ss 里出现该端口的 LISTEN 即通过。
			if e.Exec == nil {
				check.Info = "无执行通道，跳过验证"
				break
			}
			if a.Port <= 0 || a.Port > 65535 {
				check.Info = "断言缺少有效 port"
				break
			}
			res, err := e.Exec.Run(inc.AgentID,
				fmt.Sprintf("ss -ltn 2>/dev/null | awk '{print $4}' | grep -E ':%d$' | head -1", a.Port))
			if err != nil {
				check.Info = "执行失败: " + err.Error()
				break
			}
			check.Known = true
			if strings.TrimSpace(res.Output) != "" {
				check.Pass, check.Info = true, fmt.Sprintf("端口 %d 正在监听", a.Port)
			} else {
				check.Info = fmt.Sprintf("端口 %d 未监听", a.Port)
			}
		case "service_active":
			// systemd 单元处于 active 状态（对齐 OpsMini service_active）。
			if e.Exec == nil {
				check.Info = "无执行通道，跳过验证"
				break
			}
			unit := sanitizeShellArg(a.Unit)
			if unit == "" || strings.ContainsAny(unit, " /") {
				check.Info = "断言缺少有效 unit"
				break
			}
			res, err := e.Exec.Run(inc.AgentID, "systemctl is-active "+unit+" 2>/dev/null")
			if err != nil {
				check.Info = "执行失败: " + err.Error()
				break
			}
			check.Known = true
			if strings.TrimSpace(res.Output) == "active" {
				check.Pass, check.Info = true, "单元 active: "+a.Unit
			} else {
				check.Info = fmt.Sprintf("单元 %s 状态 %s", a.Unit, strings.TrimSpace(res.Output))
			}
		case "disk_usage_lt":
			if e.Exec == nil {
				check.Info = "无执行通道，跳过验证"
				break
			}
			path := sanitizeShellArg(a.Path)
			if path == "" {
				check.Info = "断言缺少 path"
				break
			}
			res, err := e.Exec.Run(inc.AgentID, "df -P "+path+" | tail -1 | awk '{print $5}'")
			if err != nil {
				check.Info = "执行失败: " + err.Error()
				break
			}
			usage := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(res.Output), "%"))
			pct, convErr := strconv.Atoi(usage)
			if convErr != nil {
				check.Info = "df 输出不可解析: " + res.Output
				break
			}
			check.Known = true
			if float64(pct) < a.Value {
				check.Pass, check.Info = true, fmt.Sprintf("%s 使用率 %d%%（< %.0f%%）", a.Path, pct, a.Value)
			} else {
				check.Info = fmt.Sprintf("%s 使用率 %d%%（≥ %.0f%%）", a.Path, pct, a.Value)
			}
		default:
			check.Info = "未知断言类型，跳过"
		}
		if check.Known && !check.Pass {
			allPass = false
		}
		checks = append(checks, check)
	}
	b, _ := json.Marshal(checks)
	return allPass, string(b)
}

// sanitizeShellArg 过滤命令注入字符（断言值由管理员配置，仍不信任）。
func sanitizeShellArg(s string) string {
	s = strings.TrimSpace(s)
	if strings.ContainsAny(s, ";|&$`\\\"'\n\r") {
		return ""
	}
	return s
}

// extractFirstIP 从动作参数文本里提取第一个 IP 形状的词。
func extractFirstIP(s string) string {
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == ',' || r == '"' || r == '\n' || r == '\t'
	}) {
		if strings.Count(tok, ".") == 3 && len(tok) <= 45 {
			return tok
		}
	}
	return ""
}

// extractFirstToken 取参数文本的第一个词（如进程模式）。
func extractFirstToken(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return strings.Trim(fields[0], "\"'")
}

// parseDurationOr 解析时长字符串，失败返回默认值。
func parseDurationOr(s string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(s)); err == nil && d > 0 {
		return d
	}
	return def
}
