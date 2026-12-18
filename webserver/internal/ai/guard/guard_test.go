package guard

import "testing"

// TestScanStrings 覆盖 L3 规则的关键命中与放行分支。
func TestScanStrings(t *testing.T) {
	g := NewGuard(nil)
	tests := []struct {
		name  string
		value string
		hit   bool
		rule  string
	}{
		{"放行-普通命令", "systemctl status nginx", false, ""},
		{"放行-查看磁盘", "df -h", false, ""},
		{"命中-递归删根", "rm -rf /", true, "rm-root"},
		{"命中-递归删etc", "rm -rf /etc/nginx", true, "rm-root"},
		{"命中-f标记后置", "rm -fr /boot", true, "rm-root"},
		{"命中-mkfs", "mkfs.ext4 /dev/sdb1", true, "mkfs"},
		{"命中-dd写盘", "dd if=/dev/zero of=/dev/sda bs=1M", true, "dd-disk"},
		{"命中-关机", "shutdown -h now", true, "power"},
		{"命中-windows重启", "Restart-Computer -Force", true, "power"},
		{"命中-chmod777根", "chmod -R 777 /", true, "chmod-root"},
		{"命中-fork炸弹", ":(){ :|:& };:", true, "fork-bomb"},
		{"命中-清空iptables", "iptables -F", true, "flush-firewall"},
		{"命中-netsh重置防火墙", "netsh advfirewall reset", true, "flush-firewall"},
		{"命中-覆盖passwd", "echo x > /etc/passwd", true, "overwrite-auth"},
		{"命中-清历史", "history -c", true, "history-wipe"},
		{"命中-kill1", "kill -9 1", true, "kill-init"},
		{"命中-rmmod", "rmmod usbhid", true, "kernel-module"},
		{"命中-diskpart清盘", "diskpart clean all", true, "win-disk-wipe"},
		{"命中-format盘", "format d:", true, "win-disk-wipe"},
		{"命中-递归删C盘根", "Remove-Item -Recurse -Force C:\\", true, "win-recursive-delete"},
		{"命中-del全盘", "del /f /s /q C:\\*", true, "win-recursive-delete"},
		{"放行-remove普通目录", "Remove-Item C:\\temp\\log.txt", false, ""},
		{"放行-chmod普通文件", "chmod 644 /etc/nginx/nginx.conf", false, ""},
		{"放行-kill普通进程", "kill -9 12345", false, ""},
		{"放行-iptables加规则", "iptables -A INPUT -p tcp --dport 8080 -j ACCEPT", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, hit := g.ScanStrings([]string{tt.value})
			if hit != tt.hit {
				t.Fatalf("ScanStrings(%q) hit = %v, want %v", tt.value, hit, tt.hit)
			}
			if hit && v.Rule != tt.rule {
				t.Fatalf("ScanStrings(%q) rule = %q, want %q", tt.value, v.Rule, tt.rule)
			}
		})
	}
}

// TestScanArgs 验证 JSON 参数的递归字符串收集扫描。
func TestScanArgs(t *testing.T) {
	g := NewGuard(nil)
	v, hit := g.ScanArgs([]byte(`{"command":"echo hi","nested":{"deep":["rm -rf /"]}}`))
	if !hit || v.Rule != "rm-root" {
		t.Fatalf("嵌套危险参数未被拦截: hit=%v rule=%q", hit, v.Rule)
	}
	if _, hit := g.ScanArgs([]byte(`{"command":"echo hi"}`)); hit {
		t.Fatalf("普通参数被误拦")
	}
	if _, hit := g.ScanArgs(nil); hit {
		t.Fatalf("空参数被误拦")
	}
}

// TestPanelBreach 验证面板自保护规则。
func TestPanelBreach(t *testing.T) {
	g := NewGuard([]string{`C:\monitor\webserver\data`, "data/reports"})
	if v, hit := g.ScanStrings([]string{`rm -rf C:\monitor\webserver\data`}); !hit {
		t.Fatalf("删除数据目录未被拦截: %+v", v)
	}
	if _, hit := g.ScanStrings([]string{`rm -rf C:\monitor\other\data`}); hit {
		t.Fatalf("无关目录被误拦")
	}
	// 相对路径形式的数据目录（默认配置 data/reports）同样受保护。
	if v, hit := g.ScanStrings([]string{`Remove-Item -Recurse data\reports`}); !hit {
		t.Fatalf("相对路径数据目录未被拦截: %+v", v)
	}
	// 路径组件匹配：仅包含 "data" 字面量的无关路径（mydata/database）不得误拦。
	if _, hit := g.ScanStrings([]string{`rm -rf /tmp/mydata`}); hit {
		t.Fatalf("包含 data 字面量的无关路径被误拦")
	}
	if _, hit := g.ScanStrings([]string{`truncate -s 0 /var/lib/database/main`}); hit {
		t.Fatalf("database 路径被误拦")
	}
	// 未配置数据目录时自保护不生效。
	g2 := NewGuard(nil)
	if _, hit := g2.ScanStrings([]string{`rm -rf C:\monitor\webserver\data`}); hit {
		t.Fatalf("未配置数据目录时不应启用自保护")
	}
}
