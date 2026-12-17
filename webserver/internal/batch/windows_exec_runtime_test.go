package batch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestWindowsExecWrapperRuntime 在真实 Windows PowerShell 上验证批量执行包装脚本：
// 退出码透传、UTF-8 中文输出、临时脚本清理。
func TestWindowsExecWrapperRuntime(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("仅在 Windows 上运行")
	}
	dir := t.TempDir()

	t.Run("powershell", func(t *testing.T) {
		scriptPath := filepath.Join(dir, "batch-test.ps1")
		content := windowsScriptContent(ScriptShell, "Write-Output 'hello-批量'\nexit 7")
		if err := os.WriteFile(scriptPath, content, 0o600); err != nil {
			t.Fatalf("写入测试脚本失败: %v", err)
		}
		output, code := runWindowsWrapper(t, scriptPath, ScriptShell)
		if code != 7 {
			t.Fatalf("PowerShell 退出码应为 7，实际 %d，输出: %s", code, output)
		}
		if !strings.Contains(output, "hello-批量") {
			t.Fatalf("PowerShell 输出应包含中文内容，实际: %q", output)
		}
		if _, err := os.Stat(scriptPath); !os.IsNotExist(err) {
			t.Fatalf("执行后临时脚本应被清理: %v", err)
		}
	})

	t.Run("python", func(t *testing.T) {
		if _, err := exec.LookPath("python"); err != nil {
			if _, pyErr := exec.LookPath("py"); pyErr != nil {
				t.Skip("本机未安装 python/py")
			}
		}
		scriptPath := filepath.Join(dir, "batch-test.py")
		content := windowsScriptContent(ScriptPython, "print('hi-py-中文')\nimport sys\nsys.exit(3)")
		if err := os.WriteFile(scriptPath, content, 0o600); err != nil {
			t.Fatalf("写入测试脚本失败: %v", err)
		}
		output, code := runWindowsWrapper(t, scriptPath, ScriptPython)
		if code != 3 {
			t.Fatalf("Python 退出码应为 3，实际 %d，输出: %s", code, output)
		}
		if !strings.Contains(output, "hi-py-中文") {
			t.Fatalf("Python 输出应包含中文内容，实际: %q", output)
		}
		if _, err := os.Stat(scriptPath); !os.IsNotExist(err) {
			t.Fatalf("执行后临时脚本应被清理: %v", err)
		}
	})
}

// runWindowsWrapper 模拟 Agent 通道（cmd /c）执行包装命令并返回输出与退出码。
func runWindowsWrapper(t *testing.T, scriptPath, scriptType string) (string, int) {
	t.Helper()
	command := buildExecCommand(OSWindows, scriptPath, scriptType)
	cmd := exec.Command("cmd", "/c", command)
	raw, err := cmd.CombinedOutput()
	output := decodeOutput(string(raw), OSWindows)
	if err == nil {
		return output, 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return output, exitErr.ExitCode()
	}
	t.Fatalf("执行包装命令失败: %v, 输出: %s", err, output)
	return "", -1
}
