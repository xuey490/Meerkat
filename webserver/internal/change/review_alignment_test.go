package change

import (
	"strings"
	"testing"
	"time"
)

// TestScoreChangeObjectKeysAligned 固化 G3/G4 修复：account/cron 对象键必须是
// 原始绝对路径、firewall/cron 默认归因 unknown，复核理由与 OpsMini 一致。
func TestScoreChangeObjectKeysAligned(t *testing.T) {
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.Local) // 工作时段、周二
	cases := []struct {
		name        string
		ev          Event
		wantScore   float64
		wantVerdict string
		wantReason  string
	}{
		{
			name: "account_passwd_sensitive",
			ev: Event{Kind: KindAccount, Source: "accounts", Object: Object{Key: "/etc/passwd"},
				Actor: Actor{Kind: "unknown", Confidence: ConfidenceUnknown}},
			wantScore: 0.70, wantVerdict: VerdictSuspicious, wantReason: "高危路径：/etc/passwd",
		},
		{
			name: "cron_crontab_sensitive",
			ev: Event{Kind: KindCron, Source: "cron", Object: Object{Key: "/etc/crontab"},
				Actor: Actor{Kind: "unknown", Confidence: ConfidenceUnknown}},
			wantScore: 0.70, wantVerdict: VerdictSuspicious, wantReason: "高危路径：/etc/crontab",
		},
		{
			name: "cron_timers_unknown_actor",
			ev: Event{Kind: KindCron, Source: "cron", Object: Object{Key: "systemd-timers"},
				Actor: Actor{Kind: "unknown", Confidence: ConfidenceUnknown}},
			wantScore: 0.25, wantVerdict: VerdictNormal, wantReason: "无法确认操作者",
		},
		{
			name: "firewall_unknown_actor",
			ev: Event{Kind: KindFirewall, Source: "firewall", Object: Object{Key: "iptables"},
				Actor: Actor{Kind: "unknown", How: "iptables", Confidence: ConfidenceUnknown}},
			wantScore: 0.25, wantVerdict: VerdictNormal, wantReason: "无法确认操作者",
		},
		{
			name: "package_discount",
			ev: Event{Kind: KindPackage, Source: "pkglog", Object: Object{Key: "openssl"},
				Actor: Actor{Kind: "package_manager", How: "dpkg", Confidence: ConfidenceHigh}},
			wantScore: 0.0, wantVerdict: VerdictNormal, wantReason: "由包管理器产生",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			review, reasons := ScoreChange(tc.ev, ReviewContext{}, now)
			if review.Verdict != tc.wantVerdict {
				t.Errorf("verdict = %s, want %s (reasons=%v)", review.Verdict, tc.wantVerdict, reasons)
			}
			if diff := review.Score - tc.wantScore; diff > 0.001 || diff < -0.001 {
				t.Errorf("score = %.2f, want %.2f (reasons=%v)", review.Score, tc.wantScore, reasons)
			}
			found := false
			for _, reason := range reasons {
				if strings.Contains(reason, tc.wantReason) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("reasons = %v, want contains %q", reasons, tc.wantReason)
			}
		})
	}
}
