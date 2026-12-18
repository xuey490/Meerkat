package hostctl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestShellEnvOverrides 验证 shell 环境变量补齐 HOME/TERM/LANG 且不保留旧值。
func TestShellEnvOverrides(t *testing.T) {
	t.Setenv("HOME", "/old/home")
	t.Setenv("TERM", "dumb")
	env := ShellEnv("/bin/bash")
	values := map[string]string{}
	for _, kv := range env {
		if idx := strings.IndexByte(kv, '='); idx > 0 {
			values[kv[:idx]] = kv[idx+1:]
		}
	}
	if values["TERM"] != "xterm-256color" {
		t.Fatalf("TERM = %q, want xterm-256color", values["TERM"])
	}
	if values["LANG"] != "C.UTF-8" {
		t.Fatalf("LANG = %q, want C.UTF-8", values["LANG"])
	}
	if values["SHELL"] != "/bin/bash" {
		t.Fatalf("SHELL = %q, want /bin/bash", values["SHELL"])
	}
	if values["HOME"] == "/old/home" {
		t.Fatalf("HOME 旧值未被覆盖: %q", values["HOME"])
	}
}

// TestManagerFileOperations 验证 Agent 文件操作（list/read/write/rename/remove）。
func TestManagerFileOperations(t *testing.T) {
	mgr := NewManager(Config{})
	dir := t.TempDir()
	target := filepath.Join(dir, "hello.txt")
	if err := mgr.FSWrite(target, []byte("hello agent")); err != nil {
		t.Fatalf("FSWrite: %v", err)
	}
	data, err := mgr.FSRead(target)
	if err != nil {
		t.Fatalf("FSRead: %v", err)
	}
	if string(data) != "hello agent" {
		t.Fatalf("FSRead = %q", string(data))
	}
	entries, err := mgr.FSList(dir)
	if err != nil {
		t.Fatalf("FSList: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "hello.txt" || entries[0].IsDir {
		t.Fatalf("FSList = %+v", entries)
	}
	renamed := filepath.Join(dir, "renamed.txt")
	if err := mgr.FSRename(target, renamed); err != nil {
		t.Fatalf("FSRename: %v", err)
	}
	if err := mgr.FSRemove(renamed); err != nil {
		t.Fatalf("FSRemove: %v", err)
	}
	if _, err := os.Stat(renamed); !os.IsNotExist(err) {
		t.Fatalf("删除后文件仍存在: %v", err)
	}
}

// TestManagerExec 验证一次性命令执行返回输出与退出码。
func TestManagerExec(t *testing.T) {
	mgr := NewManager(Config{})
	output, code, err := mgr.Exec(context.Background(), "echo hostctl-ok", 5*time.Second)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if code != 0 || !strings.Contains(output, "hostctl-ok") {
		t.Fatalf("Exec output=%q code=%d", output, code)
	}
	_, code, err = mgr.Exec(context.Background(), "exit 3", 5*time.Second)
	if err == nil || code != 3 {
		t.Fatalf("Exec exit=3 got code=%d err=%v", code, err)
	}
}

// TestOpenUnsupportedOnNonLinux 验证非 Linux 平台打开 pty 返回明确错误。
func TestOpenUnsupportedOnNonLinux(t *testing.T) {
	if isLinux() {
		t.Skip("仅验证非 Linux 平台占位实现")
	}
	mgr := NewManager(Config{})
	_, _, _, err := mgr.Open("s1", "", 80, 24, nil, nil)
	if err == nil {
		t.Fatal("非 Linux 平台 Open 应返回错误")
	}
}
