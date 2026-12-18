package perception

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDiffFirstRunIsBaseline(t *testing.T) {
	cur := Snapshot{"/etc/ufw/ufw.conf": "aa"}
	signals, first := diff("files", ChangeKindConfig, "files", nil, cur)
	if !first {
		t.Fatalf("首轮采集应标记 first=true")
	}
	if len(signals) != 0 {
		t.Fatalf("首轮不应产信号，得到 %d 条", len(signals))
	}
}

func TestDiffNoChange(t *testing.T) {
	cur := Snapshot{"/etc/hosts": "aa", "iptables": "bb"}
	signals, _ := diff("files", ChangeKindConfig, "files", cur, cur)
	if len(signals) != 0 {
		t.Fatalf("无变化不应产信号，得到 %d 条", len(signals))
	}
}

func TestDiffChangeAddedRemoved(t *testing.T) {
	prev := Snapshot{"/etc/hosts": "aa", "/etc/old.conf": "bb", "iptables": "cc"}
	cur := Snapshot{"/etc/hosts": "aa", "/etc/new.conf": "dd", "iptables": "ee"}
	signals, _ := diff("files", ChangeKindConfig, "files", prev, cur)
	got := map[string]bool{}
	for _, sig := range signals {
		got[sig.Subject+"|"+sig.Fingerprint] = true
		if sig.Family != FamilyChange {
			t.Fatalf("变更信号 family 应为 change，得到 %s", sig.Family)
		}
		if sig.ID == "" || sig.ObservedAt.IsZero() {
			t.Fatalf("信号样板字段未填充: %+v", sig)
		}
	}
	for _, want := range []string{
		"/etc/new.conf|files.added:/etc/new.conf",
		"/etc/old.conf|files.removed:/etc/old.conf",
		// 采集源前缀与来源名一致（firewall 源跑 diff 时前缀才是 firewall）；
		// 本用例把两类条目混在一个快照里，前缀统一为 files。
		"iptables|files.changed:iptables",
	} {
		if !got[want] {
			t.Fatalf("缺少信号 %s，实际: %v", want, got)
		}
	}
	// 变更证据应包含新旧哈希
	for _, sig := range signals {
		if sig.Subject == "iptables" {
			var evidence map[string]any
			if err := json.Unmarshal([]byte(sig.Evidence), &evidence); err != nil {
				t.Fatalf("证据不是合法 JSON: %v", err)
			}
			if evidence["old"] != "cc" || evidence["new"] != "ee" {
				t.Fatalf("证据应含新旧哈希: %v", evidence)
			}
		}
	}
}

func TestDiffSummaryWhenTruncated(t *testing.T) {
	// 超过 50 处变更：逐条信号截断，但仍应有一条汇总信号记录真实数量
	prev := Snapshot{}
	cur := Snapshot{}
	for i := 0; i < 80; i++ {
		key := "/etc/etc" + string(rune('a'+i/26)) + string(rune('a'+i%26)) + ".conf"
		cur[key] = "hash"
		prev[key] = "old"
	}
	signals, _ := diff("files", ChangeKindConfig, "files", prev, cur)
	summary := 0
	changed := 0
	for _, sig := range signals {
		if strings.HasPrefix(sig.Fingerprint, "files.summary") {
			summary++
			if !strings.Contains(sig.Message, "80") {
				t.Fatalf("汇总信号应含真实变更总数 80: %s", sig.Message)
			}
		}
		if strings.Contains(sig.Fingerprint, ".changed:") {
			changed++
		}
	}
	if summary != 1 {
		t.Fatalf("应有恰好一条汇总信号，得到 %d", summary)
	}
	if changed > 50 {
		t.Fatalf("逐条信号应截断在 50 条，得到 %d", changed)
	}
}

func TestQueueAppendPeekCommit(t *testing.T) {
	dir := t.TempDir()
	q := NewQueue(dir)
	if signals, err := q.Peek(10); err != nil || len(signals) != 0 {
		t.Fatalf("空队列应返回空: %v %v", signals, err)
	}
	batch1 := []Signal{newSignal("change", FamilyChange, "a", "/x", SeverityInfo, "m1"),
		newSignal("change", FamilyChange, "b", "/y", SeverityInfo, "m2")}
	if err := q.Append(batch1); err != nil {
		t.Fatalf("append: %v", err)
	}
	got, err := q.Peek(10)
	if err != nil || len(got) != 2 {
		t.Fatalf("peek 应得到 2 条: %v %v", got, err)
	}
	if err := q.Append([]Signal{newSignal("change", FamilyChange, "c", "/z", SeverityInfo, "m3")}); err != nil {
		t.Fatalf("append2: %v", err)
	}
	// 提交前 2 条，剩下 1 条
	if err := q.Commit(2); err != nil {
		t.Fatalf("commit: %v", err)
	}
	got, err = q.Peek(10)
	if err != nil || len(got) != 1 || got[0].Subject != "/z" {
		t.Fatalf("commit 后应剩 1 条 /z: %v %v", got, err)
	}
	if err := q.Commit(1); err != nil {
		t.Fatalf("commit2: %v", err)
	}
	if got, _ := q.Peek(10); len(got) != 0 {
		t.Fatalf("队列应清空: %v", got)
	}
}

func TestSignalEvidenceTruncated(t *testing.T) {
	big := make([]string, 4096)
	sig := newSignal("change", FamilyChange, "a", "/x", SeverityInfo, "m").
		withEvidence(map[string]any{"blob": strings.Join(big, "x")})
	if len(sig.Evidence) > maxEvidenceBytes {
		t.Fatalf("证据应截断到 %d 字节内，实际 %d", maxEvidenceBytes, len(sig.Evidence))
	}
}
