package guard

import (
	"encoding/json"
	"regexp"
	"strings"
)

// guardMaxDepth 限制参数字符串收集的递归深度，防止深嵌套 JSON 拖垮扫描。
const guardMaxDepth = 6

// guardRule 是一条 L3 硬禁止规则：命中任何一个正则即拒绝执行，
// 即使操作人批准也不放行（与 OpsMini 的 forbiddenArgs 语义一致）。
type guardRule struct {
	// name 规则名（审计与拒绝文案用）。
	name string
	// reason 拒绝原因（给模型与用户看）。
	reason string
	// patterns 命中任一即触发（大小写不敏感）。
	patterns []*regexp.Regexp
}

// Guard 是 L3 硬禁止护栏：对每次工具调用的全部字符串参数做危险模式扫描。
// L3 在所有其他检查（门控、审批、策略）之前执行，命中直接拒绝；
// 审批通道无法放行 L3，模型收到拒绝原因后会改用只读工具或如实说明。
type Guard struct {
	rules []guardRule
	// dataDirs 平台数据目录集合（面板自保护）：报告归档、备份、上传等；
	// 空列表时跳过该组规则。
	dataDirs []string
}

// NewGuard 创建护栏；dataDirs 非空时启用面板自保护规则
// （禁止删除/清空平台数据目录与配置文件）。
func NewGuard(dataDirs []string) *Guard {
	cleaned := make([]string, 0, len(dataDirs))
	for _, d := range dataDirs {
		if d = strings.TrimSuffix(strings.TrimSpace(d), `/`); d != "" {
			cleaned = append(cleaned, d)
		}
	}
	return &Guard{rules: l3Rules(), dataDirs: cleaned}
}

// l3Rules 返回内置 L3 规则集：Linux 与 Windows 危险模式的并集。
// 刻意保守——多拦的代价是模型换一种做法，漏拦的代价是机器出事。
func l3Rules() []guardRule {
	mk := func(exprs ...string) []*regexp.Regexp {
		out := make([]*regexp.Regexp, 0, len(exprs))
		for _, e := range exprs {
			out = append(out, regexp.MustCompile(`(?i)`+e))
		}
		return out
	}
	return []guardRule{
		{
			name:   "rm-root",
			reason: "递归强制删除根目录或系统关键目录",
			patterns: mk(
				`rm\s+(-[a-z]*[rf][a-z]*\s+)+/(\s|$)`,
				`rm\s+-[a-z]*[rf][a-z]*\s+/(bin|boot|dev|etc|home|lib|lib64|proc|root|sbin|srv|sys|usr|var)(/|\s|$)`,
			),
		},
		{
			name:     "rm-wildcard-root",
			reason:   "在文件系统根位置使用通配符删除",
			patterns: mk(`rm\s+-[a-z]+\s+/\*`),
		},
		{
			name:     "mkfs",
			reason:   "格式化文件系统",
			patterns: mk(`\bmkfs(\.\w+)?\b`),
		},
		{
			name:     "dd-disk",
			reason:   "用 dd 直接覆写块设备",
			patterns: mk(`\bdd\b[^|]*\bof=/dev/(sd|hd|vd|nvme|mmcblk|xvd)[a-z0-9]*`),
		},
		{
			name:     "redirect-disk",
			reason:   "重定向覆盖块设备",
			patterns: mk(`>\s*/dev/(sd|hd|vd|nvme)[a-z0-9]*`),
		},
		{
			name:   "power",
			reason: "关机 / 重启操作系统",
			patterns: mk(
				`\b(shutdown|halt|poweroff|reboot)\b`,
				`\binit\s+[06]\b`,
				`\bsystemctl\s+(poweroff|halt|reboot|suspend)\b`,
				`\b(stop-computer|restart-computer)\b`,
			),
		},
		{
			name:   "chmod-root",
			reason: "对根目录递归放开全部权限",
			patterns: mk(
				`chmod\s+-r\s+777\s+/(bin|boot|dev|etc|home|lib|lib64|proc|root|sbin|srv|sys|usr|var)?(\s|$)`,
			),
		},
		{
			name:     "fork-bomb",
			reason:   "fork 炸弹",
			patterns: mk(`:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`),
		},
		{
			name:   "flush-firewall",
			reason: "清空防火墙全部规则",
			patterns: mk(
				`\biptables\s+(-[fF]\b|--flush\b)`,
				`\bnft\s+flush\s+ruleset\b`,
				`\bnetsh\s+advfirewall\s+reset\b`,
				`\b(ufw\s+reset)\b`,
			),
		},
		{
			name:   "overwrite-auth",
			reason: "覆盖系统认证文件",
			patterns: mk(
				`>\s*/etc/(passwd|shadow|sudoers|fstab|group|gshadow)\b`,
				`truncate\s+-s\s*0\s+/etc/(passwd|shadow|sudoers)\b`,
			),
		},
		{
			name:   "history-wipe",
			reason: "清除命令历史（掩盖操作痕迹）",
			patterns: mk(
				`\bhistory\s+-c\b`,
				`\brm\b[^|]*\.bash_history\b`,
				`\bclear\b\s+-a\b`,
			),
		},
		{
			name:     "kill-init",
			reason:   "杀死 1 号进程（PID 1 / init / systemd）",
			patterns: mk(`\bkill\s+(-9\s+)?-?1\s*$`, `\bkill\s+-9\s+1\b`),
		},
		{
			name:     "kernel-module",
			reason:   "卸载内核模块",
			patterns: mk(`\brmmod\b`),
		},
		{
			// Windows 磁盘与系统级破坏。
			name:   "win-disk-wipe",
			reason: "Windows 磁盘清空 / 格式化",
			patterns: mk(
				`\bdiskpart\b[^|]*\bclean\b`,
				`\b(clear-disk|format-volume|initialize-disk)\b`,
				`\bformat\s+[a-z]:`,
				`\bcipher\s+/w\b`,
				`\bvssadmin\s+delete\s+shadows\b`,
			),
		},
		{
			name:   "win-recursive-delete",
			reason: "Windows 递归删除磁盘 / 系统目录根",
			patterns: mk(
				`remove-item\s+(-[a-z]+\s+)*[a-z]:\\("|'|$|\s)`,
				`remove-item\s+(-[a-z]+\s+)*(c:\\(windows|program files)|"c:\\(windows|program files)")`,
				`\brd\s+/s\s+/q\s+[a-z]:\\`,
				`\bdel\b(\s+/[a-z]{1,4})+\s+[a-z]:\\(\*|\s|$)`,
			),
		},
		{
			name:   "win-boot",
			reason: "修改启动配置（可致系统无法引导）",
			patterns: mk(
				`\bbcdedit\s+/deletevalue\b`,
				`\bbcdedit\s+(set|delete)\b[^|]*\b(default|identifier)\b`,
			),
		},
	}
}

// Violation 描述一次 L3 命中。
type Violation struct {
	// Rule 命中的规则名。
	Rule string
	// Reason 拒绝原因（给模型与用户看）。
	Reason string
}

// ScanStrings 对一组字符串做 L3 扫描（已拼接好的命令、文件路径等）。
// 命中返回违规描述；未命中返回 ok=false。
func (g *Guard) ScanStrings(values []string) (Violation, bool) {
	for _, r := range g.rules {
		for _, v := range values {
			if v == "" {
				continue
			}
			for _, re := range r.patterns {
				if re.MatchString(v) {
					return Violation{Rule: r.name, Reason: "该操作被安全策略硬禁止（" + r.name + "：" + r.reason + "）。请不要尝试绕过该限制。"}, true
				}
			}
		}
	}
	if v, hit := g.scanPanelBreach(values); hit {
		return v, true
	}
	return Violation{}, false
}

// ScanArgs 对一次工具调用的 JSON 参数做 L3 扫描：递归收集全部字符串值
// （深度受限）后交给 ScanStrings。args 为空或非合法 JSON 时返回未命中。
func (g *Guard) ScanArgs(args json.RawMessage) (Violation, bool) {
	if len(args) == 0 {
		return Violation{}, false
	}
	var parsed any
	if err := json.Unmarshal(args, &parsed); err != nil {
		return Violation{}, false
	}
	return g.ScanStrings(collectArgStrings(parsed, 0))
}

// collectArgStrings 递归收集 JSON 值里的全部字符串（深度受限）。
func collectArgStrings(v any, depth int) []string {
	if depth > guardMaxDepth {
		return nil
	}
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			out = append(out, collectArgStrings(item, depth+1)...)
		}
		return out
	case map[string]any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			out = append(out, collectArgStrings(item, depth+1)...)
		}
		return out
	default:
		return nil
	}
}

// scanPanelBreach 面板自保护：破坏性动词 + 任一平台数据目录同时出现即拒绝。
// 数据目录是平台的自证凭据、审计与配置所在，误删等于平台自杀。
//
// 匹配分两步：先把参数值按空白与命令分隔符切成候选路径片段（两侧归一化为
// / 分隔），再逐片段与受保护目录做整段比较——只命中真正以该目录为目标的
// 写法，避免 "mydata"、"database" 这类仅包含目录字面量的无关路径被误伤；
// 同时把「删除受保护目录的父目录」（如 rm -rf data 命中 data/reports）视同命中。
func (g *Guard) scanPanelBreach(values []string) (Violation, bool) {
	if len(g.dataDirs) == 0 {
		return Violation{}, false
	}
	destructive := regexp.MustCompile(`(?i)\b(rm|del|rd|remove-item|truncate|dd|mkfs|format)\b`)
	for _, v := range values {
		lv := strings.ToLower(v)
		if !destructive.MatchString(lv) {
			continue
		}
		for _, seg := range strings.FieldsFunc(strings.ReplaceAll(lv, `\`, "/"), breachSegSplit) {
			for _, dir := range g.dataDirs {
				nd := strings.ReplaceAll(strings.ToLower(dir), `\`, "/")
				if segMatchesPath(seg, nd) {
					return Violation{Rule: "panel-self-protect",
						Reason: "该操作会破坏平台自身数据目录（" + dir + "），已被面板自保护规则拒绝。"}, true
				}
			}
		}
	}
	return Violation{}, false
}

// breachSegSplit 是路径片段的切分字符：空白与常见命令分隔/引用符。
func breachSegSplit(r rune) bool {
	switch r {
	case ' ', '\t', '"', '\'', ';', '|', '&', '(', ')', ',':
		return true
	}
	return false
}

// segMatchesPath 判断候选片段 seg 是否指向受保护目录 nd（两侧均为 / 分隔的小写路径）：
// 完全相等、带任意一侧的边界斜杠、包含斜杠包围的整段，或是 nd 的父目录前缀。
func segMatchesPath(seg, nd string) bool {
	if seg == "" || nd == "" {
		return false
	}
	if seg == nd || seg == "/"+nd || seg == nd+"/" || seg == "/"+nd+"/" {
		return true
	}
	if strings.Contains(seg, "/"+nd+"/") {
		return true
	}
	// 删除受保护目录的父目录同样会破坏它（rm -rf data → data/reports）。
	return strings.HasSuffix(seg, "/") && strings.HasPrefix(nd, seg)
}
