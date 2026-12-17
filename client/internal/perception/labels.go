package perception

import (
	"path/filepath"
	"sort"
	"strings"
)

// labelsForFile 从文件路径与（已脱敏的）正文提取关联标签（对标 OpsMini labelsForFile）。
//
// 用途：变更之间的关联评分（同服务/同端口/同域名）与事件关联的服务名匹配。
// 只从正文里提取 listen / server_name 指令，不携带任何配置值之外的内容。
func labelsForFile(path, content string) []string {
	var labels []string
	parts := strings.Split(strings.Trim(filepath.ToSlash(filepath.Clean(path)), "/"), "/")
	for _, part := range parts {
		if part == "" || part == "etc" || part == "conf" || part == "conf.d" ||
			part == "sites-enabled" || part == "sites-available" {
			continue
		}
		part = strings.TrimSuffix(part, filepath.Ext(part))
		labels = append(labels, part)
		if len(labels) >= 6 {
			break
		}
	}
	for _, line := range strings.Split(content, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "listen ") || strings.HasPrefix(l, "Listen ") {
			f := strings.Fields(l)
			if len(f) >= 2 {
				labels = append(labels, "port:"+strings.TrimSuffix(f[1], ";"))
			}
		}
		if strings.HasPrefix(l, "server_name ") {
			f := strings.Fields(strings.TrimSuffix(l, ";"))
			if len(f) >= 2 {
				labels = append(labels, "domain:"+f[1])
			}
		}
	}
	sort.Strings(labels)
	return dedupeLabels(labels)
}

// dedupeLabels 去重并保持顺序。
func dedupeLabels(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

// isNoiseFile 判断是否编辑器/包管理器临时噪音文件（对齐 OpsMini accept()）。
func isNoiseFile(path string) bool {
	base := filepath.Base(path)
	if base == "" || base == "." || base == "/" {
		return false
	}
	if strings.HasPrefix(base, ".#") {
		return true
	}
	for _, suffix := range []string{"~", ".swp", ".swx", ".tmp", ".bak", ".rpmnew", ".rpmsave", ".dpkg-new", ".dpkg-old", ".lock"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

// isIgnored 判断路径是否命中用户忽略规则（glob，支持 **）。
func isIgnored(path string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	clean := normalizeExcludePath(path)
	for _, pattern := range patterns {
		if matchGlob(normalizeExcludePath(pattern), clean) {
			return true
		}
	}
	return false
}
