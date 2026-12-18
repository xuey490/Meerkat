package perception

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSnapshotSaveLoadRestore 验证本机变更前快照的保存/读取/回滚与安全约束。
func TestSnapshotSaveLoadRestore(t *testing.T) {
	stateDir := t.TempDir()
	store := newSnapshotStore(stateDir)
	target := filepath.Join(t.TempDir(), "nginx.conf")
	if err := os.WriteFile(target, []byte("server { listen 80; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := store.Save(target, []byte("server { listen 8080; }\n"))
	if err != nil || id == "" {
		t.Fatalf("Save failed: id=%q err=%v", id, err)
	}
	path, content, err := store.Load(id)
	if err != nil || path != target || string(content) != "server { listen 8080; }\n" {
		t.Fatalf("Load = %q %q %v", path, content, err)
	}
	// 回滚前需要 RESTORE 确认。
	if _, err := store.Restore(target, id, "yes"); err == nil {
		t.Fatal("Restore without RESTORE confirm should fail")
	}
	// 目标路径不一致必须拒绝。
	other := filepath.Join(t.TempDir(), "other.conf")
	if _, err := store.Restore(other, id, "RESTORE"); err == nil {
		t.Fatal("Restore to mismatched path should fail")
	}
	preID, err := store.Restore(target, id, "RESTORE")
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "server { listen 8080; }\n" {
		t.Fatalf("restored content = %q", got)
	}
	if preID == "" {
		t.Fatal("pre-restore snapshot id should be returned")
	}
	// 回滚前的当前内容应已另存，可再次回滚回来。
	if _, preContent, loadErr := store.Load(preID); loadErr != nil || string(preContent) != "server { listen 80; }\n" {
		t.Fatalf("pre-restore snapshot = %q err=%v", preContent, loadErr)
	}
	// 硬黑名单路径拒绝保存与回滚。
	if _, err := store.Save("/etc/shadow", []byte("x")); err == nil {
		t.Fatal("Save to hard-blocked path should fail")
	}
	if _, err := store.Restore("/etc/shadow", id, "RESTORE"); err == nil {
		t.Fatal("Restore to hard-blocked path should fail")
	}
	// 非法快照 ID 拒绝。
	if _, err := store.Restore(target, "../evil", "RESTORE"); err == nil || !strings.Contains(err.Error(), "无效") {
		t.Fatalf("invalid snapshot id should be rejected, got %v", err)
	}
}

// TestPkgLogEventParse 验证 dpkg/dnf 日志按行解析（G10g 包日志按行事件）。
func TestPkgLogEventParse(t *testing.T) {
	pkg, action, desc, _, ok := parsePkgLogEvent("2026-12-14 22:00:00 upgrade openssl:amd64 3.0.11-1 3.0.13-1")
	if !ok || pkg != "openssl" || action != "upgrade" || !strings.Contains(desc, "3.0.13-1") {
		t.Fatalf("dpkg parse = %q %q %q %v", pkg, action, desc, ok)
	}
	pkg, action, _, _, ok = parsePkgLogEvent("2026-12-14T22:00:00+0800 Upgraded nginx-1.20.1-1.el9.x86_64")
	if !ok || pkg != "nginx" || action != "upgrade" {
		t.Fatalf("dnf parse = %q %q %v", pkg, action, ok)
	}
	if _, _, _, _, ok := parsePkgLogEvent("garbage line"); ok {
		t.Fatal("garbage line should not parse")
	}
}

// TestLabelsForFile 验证文件标签提取（端口/域名/路径段）。
func TestLabelsForFile(t *testing.T) {
	labels := labelsForFile("/etc/nginx/conf.d/site.conf", "server {\n  listen 8080;\n  server_name example.com;\n}\n")
	joined := strings.Join(labels, ",")
	for _, want := range []string{"nginx", "site", "port:8080", "domain:example.com"} {
		if !strings.Contains(joined, want) {
			t.Errorf("labels = %v, want contains %s", labels, want)
		}
	}
}

// TestNoiseAndIgnoreFilters 验证编辑器噪音后缀与用户忽略规则。
func TestNoiseAndIgnoreFilters(t *testing.T) {
	for _, p := range []string{"/etc/nginx/nginx.conf~", "/etc/.nginx.conf.swp", "/etc/hosts.tmp", "/etc/x.rpmsave"} {
		if !isNoiseFile(p) {
			t.Errorf("isNoiseFile(%q) = false, want true", p)
		}
	}
	if isNoiseFile("/etc/nginx/nginx.conf") {
		t.Error("normal config should not be treated as noise")
	}
	if !isIgnored("/var/log/app/a.log", []string{"/var/log/**"}) {
		t.Error("ignore glob should match")
	}
	if isIgnored("/etc/passwd", []string{"/var/log/**"}) {
		t.Error("ignore glob should not match unrelated path")
	}
}
