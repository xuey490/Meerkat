package security

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// fimMaxExpand 约束单个模式最多展开多少个文件。
//
// 繁忙主机上的 /etc/** 能匹配数万个文件；每轮全量哈希会让完整性检查变成面板最
// 大的 CPU 消耗者。上限让宽模式保持"有用"而不是"有害"。
const fimMaxExpand = 500

// fimMaxNewPerRound 约束一轮最多产生多少条"新增文件"事件。
//
// 目录模式可能一次匹配数百个文件（一次软件包升级、一轮日志轮转）；全部上报会
// 把事件列表变成噪音，淹没真正重要的那一条。
const fimMaxNewPerRound = 20

// DefaultFimPaths 返回当前平台默认监控的关键文件列表（副本，修改不影响包内状态）。
// Linux 为 /etc 下的关键配置；Windows 为 hosts/win.ini/PowerShell 配置文件、
// 计划任务与启动目录内容。
func DefaultFimPaths() []string {
	out := make([]string, len(defaultFimPaths))
	copy(out, defaultFimPaths)
	return out
}

// CriticalFimPaths 返回被划为 critical 级别的路径模式列表（升序）。
// 模式可能是通配符；某路径变更命中任一模式时，DiffFim 把该变更标记为 critical。
func CriticalFimPaths() []string {
	out := make([]string, 0, len(criticalFimPaths))
	for p := range criticalFimPaths {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// HashFile 计算单个文件的完整性快照（SHA256、大小、修改时间）。
// 返回：快照；文件打不开、读取或 stat 失败时返回错误。
func HashFile(path string) (FimFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return FimFile{}, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return FimFile{}, err
	}
	fi, err := f.Stat()
	if err != nil {
		return FimFile{}, err
	}
	return FimFile{
		Path:    path,
		SHA256:  hex.EncodeToString(h.Sum(nil)),
		Size:    fi.Size(),
		ModTime: fi.ModTime().Unix(),
	}, nil
}

// CollectFim 展开全部模式并哈希命中的文件，返回"路径 → 快照"的当前状态表，
// 可直接作为 DiffFim 的 current 参数。
//
// 只收录能成功哈希的文件：尚未出现或无权限读取的路径不是"新增"，跳过；
// 字面路径若文件不存在则自然被跳过，DiffFim 也不会把它报成删除。
func CollectFim(patterns []string) map[string]FimFile {
	out := map[string]FimFile{}
	for _, pattern := range patterns {
		for _, path := range ExpandFimPattern(pattern) {
			if _, done := out[path]; done {
				continue
			}
			if ff, err := HashFile(path); err == nil {
				out[path] = ff
			}
		}
	}
	return out
}

// ExpandFimPattern 把一个监控模式展开为具体的文件路径列表。
//
// 语法支持三种形式：字面路径（文件不存在也原样返回——"监控这个文件，出现或
// 消失都要告诉我"依赖这一行为）；标准 glob；以及 path/filepath 不支持、但运维
// 一定会写的 **（任意深度）。展开数量受 fimMaxExpand 上限约束。
func ExpandFimPattern(pattern string) []string {
	if !strings.ContainsAny(pattern, "*?[") {
		return []string{pattern}
	}
	if idx := strings.Index(pattern, "**"); idx >= 0 {
		return expandDoubleStar(pattern, idx)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	if len(matches) > fimMaxExpand {
		matches = matches[:fimMaxExpand]
	}
	return matches
}

// expandDoubleStar 处理 "root/**/suffix" 形式：遍历 root，把 suffix 与每个候选
// 文件名做 glob 匹配。
func expandDoubleStar(pattern string, idx int) []string {
	// 分隔符两个平台都要剥：Windows 的路径是反斜杠，只 TrimSuffix("/") 会留下
	// 一个 "\\"，于是 suffix 变成 "\\*.conf"——filepath.Match 把反斜杠
	// 当转义符，匹配结果永远是 0 个文件。
	root := strings.TrimRight(pattern[:idx], `\/`)
	if root == "" {
		root = string(filepath.Separator)
	}
	suffix := strings.TrimLeft(pattern[idx+2:], `\/`)
	out := []string{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			// 跳过无权限的目录：一个权限问题不能中断对 root 下其余文件的覆盖。
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if len(out) >= fimMaxExpand {
			return filepath.SkipAll
		}
		if d.IsDir() {
			return nil
		}
		if suffix == "" {
			out = append(out, path)
			return nil
		}
		ok, merr := filepath.Match(suffix, filepath.Base(path))
		if merr == nil && ok {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// DiffFim 对比基线快照与当前快照，返回本轮变更事件（删除/修改/新增）。
//
// 功能：
//   - 基线中有、当前中没有 → "文件被删除"（NewSHA256 为空）；
//   - 两者都有但 SHA256 不同 → "文件内容发生变化"；
//   - 当前中有、基线中没有 → "新增文件"，每轮最多报 fimMaxNewPerRound 条。
//
// 级别判定：路径命中 CriticalFimPaths() 中的精确或通配模式为 critical，否则为
// warning。遍历按路径排序，同一输入的输出顺序稳定。now 用于填充每条事件的
// At 字段。返回 nil 表示无变更。修改事件产生后基线的更新（把 NewSHA256 并入
// 基线避免重复告警）由调用方负责。
func DiffFim(baseline map[string]FimFile, current map[string]FimFile, now time.Time) []FimChange {
	var changes []FimChange

	// 删除与修改：按路径排序保证输出稳定。
	for _, p := range sortedFimPaths(baseline) {
		old := baseline[p]
		cur, ok := current[p]
		if !ok {
			changes = append(changes, FimChange{
				Path: p, OldSHA256: old.SHA256, NewSHA256: "",
				Level: fimLevelFor(p), Message: "文件被删除", At: now,
			})
			continue
		}
		if cur.SHA256 != old.SHA256 {
			changes = append(changes, FimChange{
				Path: p, OldSHA256: old.SHA256, NewSHA256: cur.SHA256,
				Level: fimLevelFor(p), Message: "文件内容发生变化", At: now,
			})
		}
	}

	// 新增文件也必须报。
	//
	// 基线只覆盖"建基线时已经存在的文件"，刚被上传的 webshell 不报就是漏掉了
	// 文件完整性监控最该抓的东西。数量受 fimMaxNewPerRound 约束。
	added := 0
	for _, p := range sortedFimPaths(current) {
		if added >= fimMaxNewPerRound {
			break
		}
		if _, ok := baseline[p]; ok {
			continue
		}
		cur := current[p]
		changes = append(changes, FimChange{
			Path: p, OldSHA256: "", NewSHA256: cur.SHA256,
			Level: fimLevelFor(p), Message: "新增文件", At: now,
		})
		added++
	}
	return changes
}

// fimLevelFor 返回路径变更的级别：命中 critical 模式（精确相等或通配匹配）为
// critical，否则 warning。critical 模式可能本身是通配符（如 "/etc/ssh/*_config"），
// 所以用 filepath.Match 而不是集合查找。
func fimLevelFor(path string) string {
	for _, pat := range CriticalFimPaths() {
		if pat == path {
			return "critical"
		}
		if strings.ContainsAny(pat, "*?[") {
			if ok, err := filepath.Match(pat, path); err == nil && ok {
				return "critical"
			}
		}
	}
	return "warning"
}

// sortedFimPaths 返回快照表的全部路径，升序。
func sortedFimPaths(m map[string]FimFile) []string {
	out := make([]string, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
