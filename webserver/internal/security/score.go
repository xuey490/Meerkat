package security

// ComputeScore 按照移植自 opsmini 的评分公式计算安全总评分与各模块得分。
//
// 参数：baselineGot/baselineTotal 为基线加权得分与总权重（可用 BaselineScore
// 的返回值直接传入，两者同比例即可）；bruteTargets 为疑似暴力破解目标数；
// failed24h 为 24 小时失败登录次数；fwEnabled 为防火墙是否启用；fimChanges24h
// 为 24 小时内关键文件变更数；threatCritical/threatWarning/threatOther 分别为
// critical/warning/其他级别的未处理威胁数。
// 各模块公式（严格照抄 opsmini security.go）：
//   - 基线（满分 40）：int(40 * got / total)，total 为 0 时记 0；
//   - 登录（满分 20）：有暴破目标每个扣 5（下限 0）；无目标但有失败登录记 16；
//     全无记 20；
//   - 防火墙（满分 15）：启用 15 / 未启用 0；
//   - FIM（满分 15）：15 - 3*变更数，下限 0；
//   - 威胁（满分 10）：10 - 5*critical - 2*warning - 1*其他，下限 0。
//
// 返回：总分与等级（≥90 优秀 / ≥75 良好 / ≥60 一般 / <60 危险）。
func ComputeScore(baselineGot, baselineTotal, bruteTargets, failed24h int, fwEnabled bool, fimChanges24h, threatCritical, threatWarning, threatOther int) Score {
	// 基线（满分 40）
	baseline := 0
	if baselineTotal > 0 {
		baseline = int(40 * float64(baselineGot) / float64(baselineTotal))
	}

	// 登录安全（满分 20）
	login := 20
	if bruteTargets > 0 {
		login = 20 - bruteTargets*5
		if login < 0 {
			login = 0
		}
	} else if failed24h > 0 {
		login = 16
	}

	// 防火墙（满分 15）
	firewall := 0
	if fwEnabled {
		firewall = 15
	}

	// FIM（满分 15）：粗略按每处变更扣 3 分
	fim := 15 - fimChanges24h*3
	if fim < 0 {
		fim = 0
	}

	// 威胁（满分 10）
	threat := 10 - threatCritical*5 - threatWarning*2 - threatOther
	if threat < 0 {
		threat = 0
	}

	total := baseline + login + firewall + fim + threat
	return Score{
		Total:    total,
		Grade:    gradeOf(total),
		Baseline: baseline,
		Login:    login,
		Firewall: firewall,
		Fim:      fim,
		Threat:   threat,
	}
}

// gradeOf 把 0-100 的安全分映射为等级标签：≥90 优秀、≥75 良好、≥60 一般、
// 其余为危险。
func gradeOf(score int) string {
	switch {
	case score >= 90:
		return "优秀"
	case score >= 75:
		return "良好"
	case score >= 60:
		return "一般"
	default:
		return "危险"
	}
}

// BaselineScore 汇总基线检查结果的加权得分。
//
// 计分规则：pass 记全权重，warn 记半权重，fail 记 0。
// 返回：(got, total)。两者均按 2 倍放大（"半权重"的整数化）：pass 计 2*weight、
// warn 计 weight、total 计 2*weight，因此 got/total 比值与真实加权比完全一致，
// 可直接作为 ComputeScore 的 baselineGot/baselineTotal 传入而不损失精度。
func BaselineScore(items []ItemResult) (got, total int) {
	for _, it := range items {
		total += it.Weight * 2
		switch it.Status {
		case StatusPass:
			got += it.Weight * 2
		case StatusWarn:
			got += it.Weight
		}
	}
	return got, total
}
