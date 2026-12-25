package k8s

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"unicode/utf16"

	"github.com/company/monitor-webserver/internal/apperr"
)

// windowsAbsolutePath 独立于中心服务器系统识别盘符绝对路径和 UNC 路径，不展开环境变量。
func windowsAbsolutePath(value string) bool {
	if len(value) >= 3 && ((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z')) &&
		value[1] == ':' && (value[2] == '\\' || value[2] == '/') {
		return true
	}
	if strings.HasPrefix(value, `\\`) && !strings.HasPrefix(value, `\\?\`) && !strings.HasPrefix(value, `\\.\`) {
		parts := strings.FieldsFunc(value[2:], func(r rune) bool { return r == '\\' || r == '/' })
		return len(parts) >= 3
	}
	return false
}

// validateAccessPath 验证 kubeconfig 路径属于目标系统，而不是当前 webserver 系统。
// 空串保留 kubectl 默认行为；错误返回 Invalid，不修改文件或展开用户环境。
func validateAccessPath(value, osType string) error {
	if value == "" {
		return nil
	}
	if osType == "windows" {
		if !windowsAbsolutePath(value) || strings.ContainsAny(value, `"<>|*?`) {
			return apperr.Invalid(`Windows kubeconfig 请填写绝对路径，例如 C:\Users\用户名\.kube\config`)
		}
	} else if !strings.HasPrefix(value, "/") {
		return apperr.Invalid("Linux kubeconfig 请填写 / 开头的绝对路径")
	}
	return nil
}

// windowsArgument 生成 Windows 原生命令行中的一个参数；遵循反斜杠/双引号转义规则。
// 始终加双引号，空串、空格、内嵌引号及尾部反斜杠都保持原值。
func windowsArgument(value string) string {
	var out strings.Builder
	out.WriteByte('"')
	slashes := 0
	for _, char := range value {
		if char == '\\' {
			slashes++
			continue
		}
		if char == '"' {
			out.WriteString(strings.Repeat(`\`, 2*slashes+1))
		} else {
			out.WriteString(strings.Repeat(`\`, slashes))
		}
		slashes = 0
		out.WriteRune(char)
	}
	out.WriteString(strings.Repeat(`\`, 2*slashes))
	out.WriteByte('"')
	return out.String()
}

// powershellLiteral 编码脚本中的单引号字面值，不进行 $、反引号或命令替换。
func powershellLiteral(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }

// windowsCommand 经 cmd /c 安全启动 PowerShell，再以原生 argv 执行单个固定程序。
// 外层命令仅含固定选项和 UTF-16LE Base64，动态路径/context 不经过 cmd 的 %/& 等展开。
// ProcessStartInfo 避免 Windows PowerShell 5.1 的原生命令参数重新引用问题；保留退出码及 UTF-8 输出。
func windowsCommand(args ...string) string {
	argv := make([]string, len(args)-1)
	for i, arg := range args[1:] {
		argv[i] = windowsArgument(arg)
	}
	script := "$ErrorActionPreference='Stop';$ProgressPreference='SilentlyContinue';" +
		"$u=[System.Text.UTF8Encoding]::new($false);[Console]::OutputEncoding=$u;" +
		"$p=[System.Diagnostics.Process]::new();" +
		"$p.StartInfo.FileName=" + powershellLiteral(args[0]) + ";" +
		"$p.StartInfo.Arguments=" + powershellLiteral(strings.Join(argv, " ")) + ";" +
		"$p.StartInfo.UseShellExecute=$false;$p.StartInfo.CreateNoWindow=$true;" +
		"$p.StartInfo.RedirectStandardOutput=$true;$p.StartInfo.RedirectStandardError=$true;" +
		"$p.StartInfo.StandardOutputEncoding=$u;$p.StartInfo.StandardErrorEncoding=$u;" +
		"try{[void]$p.Start();" +
		"$o=$p.StandardOutput.ReadToEndAsync();$e=$p.StandardError.ReadToEndAsync();" +
		"$p.WaitForExit();[Console]::Error.Write($e.GetAwaiter().GetResult());" +
		"[Console]::Out.Write($o.GetAwaiter().GetResult());$code=$p.ExitCode;$p.Dispose();exit $code" +
		"}catch{[Console]::Error.WriteLine(" + powershellLiteral("无法执行 "+args[0]+": ") + "+$_.Exception.Message);exit 1}"
	units := utf16.Encode([]rune(script))
	data := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(data[i*2:], unit)
	}
	return "powershell.exe -NoLogo -NoProfile -NonInteractive -EncodedCommand " + base64.StdEncoding.EncodeToString(data)
}
