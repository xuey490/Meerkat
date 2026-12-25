package k8s

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestStopWorkerKubelet 拒绝仍在运行的 kubelet；停止结果未知时不重试、不走 SSH、不继续。
func TestStopWorkerKubelet(t *testing.T) {
	for _, state := range []string{"inactive", "failed", "active", "activating", "unknown-stop"} {
		t.Run(state, func(t *testing.T) {
			calls := 0
			f := &fakeExecutor{ssh: true, run: func(source, agent, cmd string) (string, int, error) {
				calls++
				if source != "agent" || agent != "target" {
					t.Fatalf("unexpected route: %s %s", source, agent)
				}
				if calls == 1 {
					if cmd != command("systemctl", "stop", "kubelet.service") {
						t.Fatalf("unexpected stop command: %s", cmd)
					}
					if state == "unknown-stop" {
						return "", -1, context.DeadlineExceeded
					}
					return "", 0, nil
				}
				if !strings.Contains(cmd, "'show' 'kubelet.service'") {
					t.Fatalf("unexpected status command: %s", cmd)
				}
				return state + "\n", 0, nil
			}}
			s := New(nil, f)
			defer s.cancel()
			err := s.stopWorkerKubelet(context.Background(), "target")
			if (err == nil) != (state == "inactive" || state == "failed") {
				t.Fatalf("state=%s err=%v", state, err)
			}
			if state == "unknown-stop" && (calls != 1 || !errors.Is(err, ErrUncertain)) {
				t.Fatalf("uncertain stop retried or lost classification: calls=%d err=%v", calls, err)
			}
		})
	}
}
