package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/company/monitor-webserver/internal/ai/tools"
)

// TestBuildProbeCommandRejectsDangerousTargets 验证探测 / 运维工具在组装命令前
// 拒绝灾难性路径、敏感系统文件与 1 号进程，避免自动放行或上帝模式误伤目标机。
func TestBuildProbeCommandRejectsDangerousTargets(t *testing.T) {
	reject := []struct {
		name    string
		args    string
		wantSub string
	}{
		// 根路径 "/" 不满足 probePath 的字符集校验（至少一个路径字符），在参数层即被拒绝。
		{tools.NameDeletePath, `{"path":"/"}`, "path 必须"},
		{tools.NameDeletePath, `{"path":"/etc"}`, "拒绝删除"},
		{tools.NameDeletePath, `{"path":"/etc/passwd"}`, "拒绝删除"},
		{tools.NameDeletePath, `{"path":"/root/.ssh/authorized_keys"}`, "拒绝删除"},
		{tools.NameWriteFile, `{"path":"/etc/passwd","content":"x"}`, "拒绝写入"},
		{tools.NameWriteFile, `{"path":"/etc/shadow","content":"x"}`, "拒绝写入"},
		{tools.NameTruncateLog, `{"path":"/etc/ssh/sshd_config","keepLines":10}`, "拒绝截断"},
		{tools.NameKillProcess, `{"pid":1,"signal":"SIGKILL"}`, "1 号进程"},
		{tools.NameFreezeProc, `{"pid":1}`, "1 号进程"},
	}
	for _, tt := range reject {
		t.Run("拒绝-"+tt.name+"-"+tt.args, func(t *testing.T) {
			if _, _, err := buildProbeCommand(tt.name, json.RawMessage(tt.args)); err == nil ||
				!strings.Contains(err.Error(), tt.wantSub) {
				t.Fatalf("buildProbeCommand(%s, %s) err = %v, want contains %q", tt.name, tt.args, err, tt.wantSub)
			}
		})
	}

	allow := []struct {
		name string
		args string
	}{
		{tools.NameDeletePath, `{"path":"/tmp/foo"}`},
		{tools.NameDeletePath, `{"path":"/var/log/old-app"}`},
		{tools.NameWriteFile, `{"path":"/tmp/agent-test.txt","content":"x"}`},
		{tools.NameWriteFile, `{"path":"/etc/nginx/nginx.conf","content":"x"}`},
		{tools.NameTruncateLog, `{"path":"/var/log/syslog","keepLines":1000}`},
		{tools.NameKillProcess, `{"pid":123,"signal":"SIGTERM"}`},
	}
	for _, tt := range allow {
		t.Run("放行-"+tt.name+"-"+tt.args, func(t *testing.T) {
			if _, _, err := buildProbeCommand(tt.name, json.RawMessage(tt.args)); err != nil {
				t.Fatalf("buildProbeCommand(%s, %s) unexpected error: %v", tt.name, tt.args, err)
			}
		})
	}
}
