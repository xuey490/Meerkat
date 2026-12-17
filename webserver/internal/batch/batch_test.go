package batch

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeLinuxDir(t *testing.T) {
	cases := []struct {
		input   string
		want    string
		wantErr bool
	}{
		{"/opt/meerkat/upload", "/opt/meerkat/upload", false},
		{"/opt//meerkat/../upload/", "/opt/upload", false},
		{"/", "/", false},
		{"", "", true},
		{"relative/dir", "", true},
		{"opt/upload", "", true},
	}
	for _, c := range cases {
		got, err := normalizeLinuxDir(c.input)
		if (err != nil) != c.wantErr {
			t.Errorf("normalizeLinuxDir(%q) err=%v wantErr=%v", c.input, err, c.wantErr)
			continue
		}
		if !c.wantErr && got != c.want {
			t.Errorf("normalizeLinuxDir(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}

func TestJoinLinuxPath(t *testing.T) {
	if got := joinLinuxPath("/opt/upload", "a.sh"); got != "/opt/upload/a.sh" {
		t.Errorf("joinLinuxPath = %q", got)
	}
	if got := joinLinuxPath("/", "a.sh"); got != "/a.sh" {
		t.Errorf("joinLinuxPath root = %q", got)
	}
}

func TestNormalizeWindowsDir(t *testing.T) {
	cases := []struct {
		input   string
		want    string
		wantErr bool
	}{
		{`C:\meerkat\upload`, `C:\meerkat\upload`, false},
		{`c:/meerkat/upload/`, `C:\meerkat\upload`, false},
		{`C:\`, `C:\`, false},
		{`\\server\share\dir`, `\\server\share\dir`, false},
		{`relative\dir`, "", true},
		{`C:relative`, "", true},
		{`\\server`, "", true},
		{"", "", true},
	}
	for _, c := range cases {
		got, err := normalizeWindowsDir(c.input)
		if (err != nil) != c.wantErr {
			t.Errorf("normalizeWindowsDir(%q) err=%v wantErr=%v", c.input, err, c.wantErr)
			continue
		}
		if !c.wantErr && got != c.want {
			t.Errorf("normalizeWindowsDir(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}

func TestJoinWindowsPathAndSFTPPath(t *testing.T) {
	if got := joinWindowsPath(`C:\meerkat\upload`, "a.ps1"); got != `C:\meerkat\upload\a.ps1` {
		t.Errorf("joinWindowsPath = %q", got)
	}
	if got := joinWindowsPath(`C:\`, "a.ps1"); got != `C:\a.ps1` {
		t.Errorf("joinWindowsPath root = %q", got)
	}
	if got := windowsSFTPPath(`C:\meerkat\upload\a.ps1`); got != "/C:/meerkat/upload/a.ps1" {
		t.Errorf("windowsSFTPPath = %q", got)
	}
	if got := windowsSFTPPath(`\\server\share\a.ps1`); got != "//server/share/a.ps1" {
		t.Errorf("windowsSFTPPath UNC = %q", got)
	}
}

func TestSanitizeFileName(t *testing.T) {
	if got, err := sanitizeFileName(OSLinux, `C:\fakepath\test.sh`); err != nil || got != "test.sh" {
		t.Errorf("sanitizeFileName linux = %q, %v", got, err)
	}
	if got, err := sanitizeFileName(OSWindows, `dir/sub/report.txt`); err != nil || got != "report.txt" {
		t.Errorf("sanitizeFileName windows = %q, %v", got, err)
	}
	if _, err := sanitizeFileName(OSLinux, ".."); err == nil {
		t.Error("sanitizeFileName 应拒绝 ..")
	}
	if _, err := sanitizeFileName(OSWindows, `bad:name.txt`); err == nil {
		t.Error("sanitizeFileName 应拒绝 Windows 非法字符")
	}
	if _, err := sanitizeFileName(OSWindows, "trailing."); err == nil {
		t.Error("sanitizeFileName 应拒绝以点结尾的 Windows 文件名")
	}
}

func TestLinuxExecCommand(t *testing.T) {
	shellCmd := linuxExecCommand("/tmp/a b.sh", ScriptShell)
	if !strings.Contains(shellCmd, "'/tmp/a b.sh'") || !strings.Contains(shellCmd, "exit $rc") {
		t.Errorf("linux shell 命令异常: %s", shellCmd)
	}
	pyCmd := linuxExecCommand("/tmp/x.py", ScriptPython)
	if !strings.Contains(pyCmd, "python3") || !strings.Contains(pyCmd, "rm -f '/tmp/x.py'") {
		t.Errorf("linux python 命令异常: %s", pyCmd)
	}
	if got := shellSingleQuote("it's"); got != `'it'\''s'` {
		t.Errorf("shellSingleQuote = %q", got)
	}
}

func TestWindowsScriptContentHasBOM(t *testing.T) {
	content := windowsScriptContent(ScriptShell, "Write-Output 'hello'")
	if len(content) < 3 || content[0] != 0xEF || content[1] != 0xBB || content[2] != 0xBF {
		t.Fatal("PowerShell 脚本应带 UTF-8 BOM")
	}
	if !strings.Contains(string(content), "ErrorActionPreference") {
		t.Error("PowerShell 脚本应包含 ErrorActionPreference 设置")
	}
	pyContent := windowsScriptContent(ScriptPython, "print('hi')")
	if strings.HasPrefix(string(pyContent), "\xEF\xBB\xBF") {
		t.Error("Python 脚本不应带 BOM")
	}
	if cmd := windowsExecCommand(`C:\Users\Public\meerkat-batch\a.ps1`, ScriptShell); !strings.HasPrefix(cmd, "powershell -NoProfile -NonInteractive -EncodedCommand ") {
		t.Errorf("windows 命令格式异常: %s", cmd[:min(len(cmd), 60)])
	}
}

func TestTruncateOutputKeepsValidUTF8(t *testing.T) {
	short := "hello"
	if truncateOutput(short) != short {
		t.Error("短输出不应被截断")
	}
	long := strings.Repeat("中", maxStoredOutputBytes/3+100)
	truncated := truncateOutput(long)
	if len(truncated) <= maxStoredOutputBytes {
		t.Error("超长输出应被截断并附带提示")
	}
	body := strings.TrimSuffix(truncated, "\n…（输出过长，已截断，仅保留前 64KB）")
	if !utf8.ValidString(body) {
		t.Error("截断后的输出必须是合法 UTF-8")
	}
}

func TestComputeTaskStatus(t *testing.T) {
	if got := computeTaskStatus(3, 0); got != StatusSuccess {
		t.Errorf("computeTaskStatus(3,0) = %s", got)
	}
	if got := computeTaskStatus(2, 1); got != StatusPartial {
		t.Errorf("computeTaskStatus(2,1) = %s", got)
	}
	if got := computeTaskStatus(0, 2); got != StatusFailed {
		t.Errorf("computeTaskStatus(0,2) = %s", got)
	}
}
