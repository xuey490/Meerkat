package logx

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriterDualWriteAndANSIStrip(t *testing.T) {
	dir := t.TempDir()
	w := Setup(dir)
	defer func() { _ = w.Close() }()

	// 控制台侧保持 ANSI 颜码；文件侧去色。
	console := &bytes.Buffer{}
	w.console = console
	w.Color("\x1b[93m", "agent端启动成功")

	if !strings.Contains(console.String(), "\x1b[93m[") || !strings.Contains(console.String(), "agent端启动成功\x1b[0m") {
		t.Fatalf("console lost colorLog visuals: %q", console.String())
	}
	if strings.Contains(console.String(), "\x1b]0;") {
		t.Fatalf("unexpected OSC sequence on console: %q", console.String())
	}

	// std log 输出经 log.SetOutput 接管：控制台透传（含原始前缀），文件去色。
	log.SetOutput(w)
	defer log.SetOutput(os.Stderr)
	log.Printf("collector %s: %v; retry in %s", "127.0.0.1:9500", "boom", "2s")

	body, err := os.ReadFile(filepath.Join(dir, "agent.log"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, want := range []string{"agent端启动成功", "collector 127.0.0.1:9500: boom; retry in 2s"} {
		if !strings.Contains(text, want) {
			t.Fatalf("log file missing %q:\n%s", want, text)
		}
	}
	if strings.ContainsRune(text, '\x1b') {
		t.Fatalf("log file contains ANSI escapes:\n%q", text)
	}
}

func TestStripANSI(t *testing.T) {
	cases := map[string]string{
		"\x1b[93m[2026-01-02] hi\x1b[0m\n": "[2026-01-02] hi\n", // CSI 颜码
		"\x1b]0;Monitor Agent\x07title":    "title",             // OSC 终端标题
		"plain line\n":                     "plain line\n",      // 无转义原样保留
		"a\x1b[2Jb":                        "ab",                // 控制序列
	}
	for in, want := range cases {
		if got := string(stripANSI([]byte(in))); got != want {
			t.Fatalf("stripANSI(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSetupRotatesInGivenDir(t *testing.T) {
	dir := t.TempDir()
	w := Setup(filepath.Join(dir, "nested"))
	defer func() { _ = w.Close() }()
	// Write 接口满足 io.Writer（log.SetOutput 的接管的硬性要求）。
	var _ io.Writer = w
	if _, err := w.Write([]byte("hello\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "nested", "agent.log")); err != nil {
		t.Fatalf("agent.log not created in configured dir: %v", err)
	}
}
