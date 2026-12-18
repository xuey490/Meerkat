package security

import "testing"

// TestComputeScore 表驱动覆盖 ComputeScore 的全部分支：
// 基线比例与零除保护、登录三档、防火墙开关、FIM 扣分与下限、
// 威胁三种级别与下限、总分与等级边界。
func TestComputeScore(t *testing.T) {
	tests := []struct {
		name string

		baselineGot   int
		baselineTotal int
		bruteTargets  int
		failed24h     int
		fwEnabled     bool
		fimChanges24h int

		threatCritical int
		threatWarning  int
		threatOther    int

		want Score
	}{
		{
			name:        "全部良好得满分100优秀",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			threatCritical: 0, threatWarning: 0, threatOther: 0,
			want: Score{Total: 100, Grade: "优秀", Baseline: 40, Login: 20, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "基线半数通过得20分",
			baselineGot: 20, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 80, Grade: "良好", Baseline: 20, Login: 20, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "基线三分之一取整",
			baselineGot: 10, baselineTotal: 30,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 73, Grade: "一般", Baseline: 13, Login: 20, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "基线总数为0不除零得0分",
			baselineGot: 0, baselineTotal: 0,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 60, Grade: "一般", Baseline: 0, Login: 20, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "两个暴破目标每个扣5",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 2, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 90, Grade: "优秀", Baseline: 40, Login: 10, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "暴破目标扣分下限为0",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 9, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 80, Grade: "良好", Baseline: 40, Login: 0, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "无暴破但有失败登录记16",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 0, failed24h: 7, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 96, Grade: "优秀", Baseline: 40, Login: 16, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "有暴破目标时失败次数不影响登录分",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 1, failed24h: 99, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 95, Grade: "优秀", Baseline: 40, Login: 15, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "防火墙未启用得0分",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: false, fimChanges24h: 0,
			want: Score{Total: 85, Grade: "良好", Baseline: 40, Login: 20, Firewall: 0, Fim: 15, Threat: 10},
		},
		{
			name:        "四处FIM变更每个扣3",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 4,
			want: Score{Total: 88, Grade: "良好", Baseline: 40, Login: 20, Firewall: 15, Fim: 3, Threat: 10},
		},
		{
			name:        "FIM扣分下限为0",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 9,
			want: Score{Total: 85, Grade: "良好", Baseline: 40, Login: 20, Firewall: 15, Fim: 0, Threat: 10},
		},
		{
			name:        "一个critical威胁扣5",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			threatCritical: 1,
			want:           Score{Total: 95, Grade: "优秀", Baseline: 40, Login: 20, Firewall: 15, Fim: 15, Threat: 5},
		},
		{
			name:        "一个warning威胁扣2",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			threatWarning: 1,
			want:          Score{Total: 98, Grade: "优秀", Baseline: 40, Login: 20, Firewall: 15, Fim: 15, Threat: 8},
		},
		{
			name:        "一个其他威胁扣1",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			threatOther: 1,
			want:        Score{Total: 99, Grade: "优秀", Baseline: 40, Login: 20, Firewall: 15, Fim: 15, Threat: 9},
		},
		{
			name:        "威胁混合扣分下限为0",
			baselineGot: 40, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			threatCritical: 1, threatWarning: 2, threatOther: 3,
			want: Score{Total: 90, Grade: "优秀", Baseline: 40, Login: 20, Firewall: 15, Fim: 15, Threat: 0},
		},
		{
			name:        "等级边界90为优秀",
			baselineGot: 30, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 90, Grade: "优秀", Baseline: 30, Login: 20, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "等级边界89为良好",
			baselineGot: 29, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 89, Grade: "良好", Baseline: 29, Login: 20, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "等级边界75为良好",
			baselineGot: 15, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 75, Grade: "良好", Baseline: 15, Login: 20, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "等级边界74为一般",
			baselineGot: 14, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 74, Grade: "一般", Baseline: 14, Login: 20, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "等级边界60为一般",
			baselineGot: 0, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			want: Score{Total: 60, Grade: "一般", Baseline: 0, Login: 20, Firewall: 15, Fim: 15, Threat: 10},
		},
		{
			name:        "等级边界59为危险",
			baselineGot: 0, baselineTotal: 40,
			bruteTargets: 0, failed24h: 0, fwEnabled: true, fimChanges24h: 0,
			threatOther: 1,
			want:        Score{Total: 59, Grade: "危险", Baseline: 0, Login: 20, Firewall: 15, Fim: 15, Threat: 9},
		},
		{
			name:        "全空得0分危险",
			baselineGot: 0, baselineTotal: 40,
			bruteTargets: 4, failed24h: 0, fwEnabled: false, fimChanges24h: 15,
			threatCritical: 2,
			want:           Score{Total: 0, Grade: "危险", Baseline: 0, Login: 0, Firewall: 0, Fim: 0, Threat: 0},
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			got := ComputeScore(tt.baselineGot, tt.baselineTotal, tt.bruteTargets, tt.failed24h,
				tt.fwEnabled, tt.fimChanges24h, tt.threatCritical, tt.threatWarning, tt.threatOther)
			if got != tt.want {
				t.Errorf("ComputeScore(%d, %d, %d, %d, %v, %d, %d, %d, %d) = %+v, want %+v",
					tt.baselineGot, tt.baselineTotal, tt.bruteTargets, tt.failed24h,
					tt.fwEnabled, tt.fimChanges24h, tt.threatCritical, tt.threatWarning, tt.threatOther,
					got, tt.want)
			}
		})
	}
}

// TestBaselineScore 表驱动覆盖 BaselineScore 的各分支：
// 全 pass 全权重、warn 半权重、fail 零权重、空列表，以及与 ComputeScore 的衔接。
func TestBaselineScore(t *testing.T) {
	tests := []struct {
		name      string
		items     []ItemResult
		wantGot   int
		wantTotal int
	}{
		{
			name:      "空列表",
			items:     nil,
			wantGot:   0,
			wantTotal: 0,
		},
		{
			name: "全部pass记全权重",
			items: []ItemResult{
				{Key: "a", Status: StatusPass, Weight: 3},
				{Key: "b", Status: StatusPass, Weight: 2},
			},
			wantGot:   10,
			wantTotal: 10,
		},
		{
			name: "warn按半权重计分",
			items: []ItemResult{
				{Key: "a", Status: StatusWarn, Weight: 2},
			},
			wantGot:   2,
			wantTotal: 4,
		},
		{
			name: "fail不计分但计入总分",
			items: []ItemResult{
				{Key: "a", Status: StatusFail, Weight: 3},
			},
			wantGot:   0,
			wantTotal: 6,
		},
		{
			name: "混合状态",
			items: []ItemResult{
				{Key: "a", Status: StatusPass, Weight: 3},
				{Key: "b", Status: StatusWarn, Weight: 2},
				{Key: "c", Status: StatusFail, Weight: 1},
			},
			wantGot:   8,
			wantTotal: 12,
		},
		{
			name: "零权重项不影响结果",
			items: []ItemResult{
				{Key: "a", Status: StatusPass, Weight: 0},
				{Key: "b", Status: StatusWarn, Weight: 0},
			},
			wantGot:   0,
			wantTotal: 0,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			got, total := BaselineScore(tt.items)
			if got != tt.wantGot || total != tt.wantTotal {
				t.Errorf("BaselineScore(%v) = (%d, %d), want (%d, %d)",
					tt.items, got, total, tt.wantGot, tt.wantTotal)
			}
		})
	}
}

// TestBaselineScoreFeedsComputeScore 验证 BaselineScore 的 2 倍放大返回值
// 传入 ComputeScore 后与 opsmini 的浮点公式结果一致（warn 半权重不丢精度）。
func TestBaselineScoreFeedsComputeScore(t *testing.T) {
	items := []ItemResult{
		{Key: "a", Status: StatusPass, Weight: 3},
		{Key: "b", Status: StatusWarn, Weight: 2},
		{Key: "c", Status: StatusFail, Weight: 1},
	}
	got, total := BaselineScore(items)
	// opsmini 浮点公式：int(40 * (3 + 2*0.5) / 6) = int(26.67) = 26
	s := ComputeScore(got, total, 0, 0, true, 0, 0, 0, 0)
	if s.Baseline != 26 {
		t.Errorf("基线得分 = %d, want 26", s.Baseline)
	}
}
