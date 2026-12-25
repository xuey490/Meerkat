//go:build windows

package k8s

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestWindowsNativeArgHelper 是当前测试二进制的子进程入口，仅回显 argv，不运行任何集群命令。
func TestWindowsNativeArgHelper(t *testing.T) {
	if os.Getenv("MONITOR_K8S_ARGV_HELPER") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			if _, err := io.WriteString(os.Stderr, "Warning: helper stderr\n"); err != nil {
				os.Exit(99)
			}
			if err := json.NewEncoder(os.Stdout).Encode(os.Args[i+1:]); err != nil {
				os.Exit(99)
			}
			os.Exit(17)
		}
	}
	os.Exit(98)
}

// TestWindowsCommandRoundTrip 用真实 cmd/PowerShell 与假 CLI 校验参数、UTF-8 和非零退出码。
// 仅运行当前测试二进制，不使用 Docker、kubectl、网络或服务。
func TestWindowsCommandRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("powershell.exe"); err != nil {
		t.Skip("本机没有 Windows PowerShell，跳过原生参数往返测试")
	}
	binaryPath, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"", "a b", `C:\Users\开发 100%\O'Brien\.kube\config`, `C:\trailing\`,
		`context "quoted"`, `%PATH%`, `& echo INJECTED`, "$(whoami)", "`backtick", "中文😀"}
	args := append([]string{binaryPath, "-test.run=^TestWindowsNativeArgHelper$", "--"}, want...)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd", "/c", windowsCommand(args...))
	cmd.Env = append(os.Environ(), "MONITOR_K8S_ARGV_HELPER=1")
	output, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 17 {
		t.Fatalf("native exit code lost: err=%v output=%s", err, output)
	}
	var got []string
	if !strings.HasPrefix(string(output), "Warning: helper stderr\n") {
		t.Fatalf("stderr warning must precede JSON: %s", output)
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(string(output), "Warning: helper stderr\n")), &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("native argv changed: got=%q want=%q err=%v output=%s", got, want, err, output)
	}
}
