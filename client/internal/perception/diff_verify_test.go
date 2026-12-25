// 被测函数（diff.go / sanitize.go）无平台差异，测试本机运行即可。
package perception

import (
	"strings"
	"testing"
)

func TestMakeDiffCountsAndBody(t *testing.T) {
	before := "port 22\nPermitRootLogin yes\n"
	after := "port 22\nPermitRootLogin no\nMaxAuthTries 3\n"
	body, added, removed, trunc := MakeDiff(before, after)
	if trunc {
		t.Fatalf("不应截断")
	}
	if added != 2 || removed != 1 {
		t.Fatalf("期望 +2 −1，得到 +%d −%d", added, removed)
	}
	if !strings.Contains(body, "-PermitRootLogin yes") || !strings.Contains(body, "+PermitRootLogin no") {
		t.Fatalf("diff 正文缺变更行：\n%s", body)
	}
}

func TestMakeDiffIdentical(t *testing.T) {
	_, a, r, _ := MakeDiff("a\nb\n", "a\nb\n")
	if a != 0 || r != 0 {
		t.Fatalf("相同内容应 0 变更: +%d −%d", a, r)
	}
}

func TestSanitizeRedactsSecrets(t *testing.T) {
	raw := "db_password=Sup3rSecret!\n"
	clean, redacted := SanitizeText(raw)
	if !redacted {
		t.Fatalf("密码行应被识别并打码")
	}
	if strings.Contains(clean, "Sup3rSecret!") {
		t.Fatalf("明文密码泄漏: %s", clean)
	}
	if !strings.Contains(clean, "<redacted>") {
		t.Fatalf("应有 <redacted> 标记: %s", clean)
	}
}

func TestIsBinaryContent(t *testing.T) {
	if IsBinaryText("worker_processes 4;\n") || IsBinaryBytes([]byte("hosts\n")) {
		t.Fatal("普通配置文本不应判为二进制")
	}
	if !IsBinaryBytes([]byte{'G', 'P', 'G', 0x00, 0x01}) {
		t.Fatal("含 NUL 的内容应判为二进制")
	}
	if !IsBinaryBytes([]byte{0xff, 0xfe, 0x00, 0x61}) {
		t.Fatal("非法 UTF-8 应判为二进制")
	}
}

func TestIsBlocked(t *testing.T) {
	for _, p := range []string{"/etc/shadow", "/root/.ssh/authorized_keys", "/etc/ssl/private/server.key", "/root/app/.env"} {
		if !IsBlocked(p) {
			t.Fatalf("%s 应被硬拒绝", p)
		}
	}
	for _, p := range []string{"/etc/hosts", "/etc/hostname", "/etc/nginx/nginx.conf", "/etc/hosts.allow"} {
		if IsBlocked(p) {
			t.Fatalf("%s 不应在拒绝名单里（用户要求 /etc 变更必须可见）", p)
		}
	}
}
