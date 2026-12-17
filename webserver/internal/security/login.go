package security

import "sort"

// bruteForceThreshold 是判定暴力破解的同账户失败次数下限（≥ 该值视为疑似爆破）。
const bruteForceThreshold = 5

// topFailedIPCount 是失败来源 IP 排行榜的条数上限。
const topFailedIPCount = 10

// AnalyzeLogins 分析最近 24 小时的登录记录，产出暴力破解 / 异常登录报告。
//
// 功能：汇总失败登录次数、疑似暴力破解目标（同账户失败 ≥ 5 次）、失败次数
// Top 10 来源 IP 与异常登录（Linux 为 root 直接 SSH 登录，Windows 为
// Administrator 远程登录）。
// 数据源按平台分派：Unix 解析 /var/log/auth.log 或 /var/log/secure 文本；
// Windows 读安全事件日志 4624（成功）/ 4625（失败）。
// 返回：报告与错误。读取失败时 err 非空，但报告仍包含 Message 说明；
// 三个列表字段保证非 nil，可直接 JSON 序列化。
func AnalyzeLogins() (LoginReport, error) {
	report, err := analyzeLogins()
	if report.BruteForce == nil {
		report.BruteForce = []BruteTarget{}
	}
	if report.TopFailedIPs == nil {
		report.TopFailedIPs = []IPCount{}
	}
	if report.Anomalies == nil {
		report.Anomalies = []LoginAnomaly{}
	}
	return report, err
}

// bruteForceFrom 汇总疑似暴力破解目标：同账户失败次数达到 bruteForceThreshold
// 的账户，按失败次数降序返回。failByUser 是"账户 → 来源 IP 集合"，
// failByIP 是"来源 IP → 失败次数"。
func bruteForceFrom(failByUser map[string]map[string]bool, failByIP map[string]int) []BruteTarget {
	var out []BruteTarget
	for user, ips := range failByUser {
		total := 0
		for ip := range ips {
			total += failByIP[ip]
		}
		if total < bruteForceThreshold {
			continue
		}
		ipList := make([]string, 0, len(ips))
		for ip := range ips {
			ipList = append(ipList, ip)
		}
		sort.Strings(ipList)
		out = append(out, BruteTarget{User: user, Count: total, IPs: ipList})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// topIPs 返回失败次数最多的前 n 个来源 IP；次数相同按 IP 字典序，保证输出稳定。
func topIPs(failByIP map[string]int, n int) []IPCount {
	type kv struct {
		ip    string
		count int
	}
	arr := make([]kv, 0, len(failByIP))
	for ip, c := range failByIP {
		arr = append(arr, kv{ip, c})
	}
	sort.Slice(arr, func(i, j int) bool {
		if arr[i].count == arr[j].count {
			return arr[i].ip < arr[j].ip
		}
		return arr[i].count > arr[j].count
	})
	out := make([]IPCount, 0, n)
	for i, e := range arr {
		if i >= n {
			break
		}
		out = append(out, IPCount{IP: e.ip, Count: e.count})
	}
	return out
}

// recordFailure 累计一次失败登录（IP 计数、账户关联 IP 集合、总失败数）。
// 两个平台的失败记录共用这条路径。
func recordFailure(report *LoginReport, failByIP map[string]int, failByUser map[string]map[string]bool, user, ip string) {
	failByIP[ip]++
	if failByUser[user] == nil {
		failByUser[user] = map[string]bool{}
	}
	failByUser[user][ip] = true
	report.FailedCount++
}
