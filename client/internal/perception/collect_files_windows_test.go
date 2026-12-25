//go:build windows

package perception

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIsExcludedWindowsCaseInsensitive Windows 路径匹配应忽略大小写并支持 **。
func TestIsExcludedWindowsCaseInsensitive(t *testing.T) {
	cases := []struct {
		target string
		extra  []string
		want   bool
	}{
		{`C:\ProgramData\SSH\Logs\sshd.log`, []string{"C:/ProgramData/ssh/logs/**"}, true},
		{`C:/ProgramData/ssh/logs/sub/a.log`, []string{"C:/ProgramData/ssh/logs/**"}, true},
		{`C:\Windows\System32\drivers\etc\hosts`, []string{"C:/ProgramData/ssh/logs/**"}, false},
		{`C:\Windows\System32\drivers\etc\hosts`, []string{"C:/Windows/System32/drivers/etc/*.tmp"}, false},
		{`C:\Windows\System32\drivers\etc\hosts.tmp`, []string{"C:/Windows/System32/drivers/etc/*.tmp"}, true},
	}
	for _, tc := range cases {
		if got := isExcluded(tc.target, tc.extra); got != tc.want {
			t.Errorf("isExcluded(%q, %v) = %v, want %v", tc.target, tc.extra, got, tc.want)
		}
	}
}

// TestScanWindowsFilesUsesOptions 验证 Windows 文件源真正按 opts 的监视目录、
// 排除模式与单文件上限扫描（不再使用硬编码目录）。
func TestScanWindowsFilesUsesOptions(t *testing.T) {
	root := t.TempDir()
	watchDir := filepath.Join(root, "etc")
	nested := filepath.Join(watchDir, "nested")
	logsDir := filepath.Join(watchDir, "logs")
	for _, dir := range []string{watchDir, nested, logsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	hosts := filepath.Join(watchDir, "hosts")
	conf := filepath.Join(nested, "app.conf")
	excluded := filepath.Join(logsDir, "noisy.log")
	big := filepath.Join(watchDir, "big.bin")
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	write(hosts, "127.0.0.1 localhost\n")
	write(conf, "key=value\n")
	write(excluded, "noise\n")
	write(big, strings.Repeat("x", 128))
	gpg := filepath.Join(watchDir, "RPM-GPG-KEY-k8s")
	if err := os.WriteFile(gpg, []byte{'G', 'P', 'G', 0x00, 0xff, 0x01}, 0o644); err != nil {
		t.Fatalf("write %s: %v", gpg, err)
	}

	opts := DefaultOptions(t.TempDir())
	opts.WatchDirs = []string{watchDir}
	opts.ExcludeGlobs = []string{filepath.ToSlash(logsDir) + "/**"}
	opts.MaxFileBytes = 64

	snap, contents := scanWindowsFiles(opts)
	if snap == nil {
		t.Fatalf("应扫描到监视目录下的文件")
	}
	if _, ok := snap[hosts]; !ok {
		t.Fatalf("缺少 hosts 快照: %v", keysOf(snap))
	}
	if _, ok := snap[conf]; !ok {
		t.Fatalf("应递归扫描子目录: %v", keysOf(snap))
	}
	if _, ok := snap[excluded]; ok {
		t.Fatalf("排除模式未生效，扫描到 %s", excluded)
	}
	if _, ok := snap[big]; ok {
		t.Fatalf("超过 MaxFileBytes 的文件不应进入快照: %s", big)
	}
	if contents[hosts] == "" {
		t.Fatalf("应保存脱敏正文供下一轮 diff")
	}
	if _, ok := snap[gpg]; !ok {
		t.Fatalf("二进制文件仍应进入哈希快照: %v", keysOf(snap))
	}
	if _, ok := contents[gpg]; ok {
		t.Fatalf("二进制文件不应保存正文: %q", contents[gpg])
	}
}

// TestScanWindowsFilesEnvAndSingleFile 验证 %VAR% 展开与单文件监视项。
func TestScanWindowsFilesEnvAndSingleFile(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "conf")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	fileA := filepath.Join(sub, "a.conf")
	fileB := filepath.Join(root, "single.conf")
	for path, content := range map[string]string{fileA: "a=1\n", fileB: "b=1\n"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	t.Setenv("PERCEPTION_TEST_ROOT", root)
	opts := DefaultOptions(t.TempDir())
	opts.WatchDirs = []string{"%PERCEPTION_TEST_ROOT%/conf", fileB}

	snap, _ := scanWindowsFiles(opts)
	if _, ok := snap[fileA]; !ok {
		t.Fatalf("环境变量路径未展开: %v", keysOf(snap))
	}
	if _, ok := snap[fileB]; !ok {
		t.Fatalf("单个文件监视项未生效: %v", keysOf(snap))
	}
}

// TestCollectFilesReportsChangeByRules 验证按规则扫描到文件改动后会自动产出信号。
func TestCollectFilesReportsChangeByRules(t *testing.T) {
	root := t.TempDir()
	watchDir := filepath.Join(root, "watch")
	if err := os.MkdirAll(watchDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	hosts := filepath.Join(watchDir, "hosts")
	if err := os.WriteFile(hosts, []byte("127.0.0.1 localhost\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	opts := DefaultOptions(t.TempDir())
	opts.WatchDirs = []string{watchDir}
	worker := NewWorker(opts)

	// 首轮只建基线。
	if signals := worker.collectFiles(); len(signals) != 0 {
		t.Fatalf("首轮应只建基线，实际产出 %d 条信号", len(signals))
	}
	// 修改被监视文件后应产出 change 信号。
	if err := os.WriteFile(hosts, []byte("127.0.0.1 localhost\n10.0.0.1 evil.example\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	signals := worker.collectFiles()
	if len(signals) != 1 {
		t.Fatalf("应产出 1 条文件变更信号，实际 %d", len(signals))
	}
	if signals[0].Kind != "change" || signals[0].Subject != hosts {
		t.Fatalf("信号内容不符: %+v", signals[0])
	}
}

// TestWatchRootsWindowsUsesOptions 验证实时监听目录来自配置，单文件监听其父目录。
func TestWatchRootsWindowsUsesOptions(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "conf")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	file := filepath.Join(root, "single.conf")
	if err := os.WriteFile(file, []byte("x=1\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	opts := DefaultOptions(t.TempDir())
	opts.WatchDirs = []string{dir, file, filepath.Join(root, "missing")}
	roots := watchRootsWindows(opts)
	if len(roots) != 2 {
		t.Fatalf("应返回 2 个监听目录（目录 + 单文件父目录），实际: %v", roots)
	}
	if roots[0] != dir || roots[1] != filepath.Clean(root) {
		t.Fatalf("监听目录不符: %v", roots)
	}
}

func keysOf(snap Snapshot) []string {
	keys := make([]string, 0, len(snap))
	for k := range snap {
		keys = append(keys, k)
	}
	return keys
}
