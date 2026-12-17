package batch

import (
	"fmt"
	"strings"

	"github.com/company/monitor-webserver/internal/remote"
)

// windowsTempDir 是 Windows 批量脚本的临时落盘目录。
//
// 选 C:\Users\Public 下的子目录：Public 默认对所有本地用户可写，SSH 普通账号与
// Agent 服务进程都能创建和写入，无需管理员权限。
const windowsTempDir = `C:\Users\Public\meerkat-batch`

// windowsShellPrelude 是写入 PowerShell 脚本文件头部的统一设置。
//
//   - 设置控制台输出编码为 UTF-8，避免中文输出在 GBK 环境下乱码；
//   - ErrorActionPreference=Stop 让非终止错误也以非零退出码暴露给批量结果。
const windowsShellPrelude = "try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}\n" +
	"$ErrorActionPreference = 'Stop'\n"

// windowsScriptPath 生成 Windows 临时脚本路径。
func windowsScriptPath(token, scriptType string) string {
	ext := "ps1"
	if scriptType == ScriptPython {
		ext = "py"
	}
	return windowsTempDir + `\meerkat-batch-` + token + "." + ext
}

// windowsScriptContent 生成 Windows 脚本文件内容。
//
// PowerShell 5.1 读取无 BOM 的 UTF-8 文件时会按系统 ANSI 代码页解码，中文会乱码，
// 因此 PowerShell 脚本写入 UTF-8 BOM；Python 3 源码默认 UTF-8，不需要 BOM。
func windowsScriptContent(scriptType, script string) []byte {
	if !strings.HasSuffix(script, "\n") {
		script += "\n"
	}
	if scriptType == ScriptPython {
		return []byte(script)
	}
	body := append([]byte{0xEF, 0xBB, 0xBF}, []byte(windowsShellPrelude+script)...)
	return body
}

// windowsExecCommand 生成 Windows 脚本执行命令。
//
// 使用 PowerShell -EncodedCommand 运行一段很短的包装脚本：启动目标脚本、捕获
// $LASTEXITCODE、清理临时文件并原样返回退出码。这样整条命令长度与用户脚本大小无关。
func windowsExecCommand(path, scriptType string) string {
	escaped := strings.ReplaceAll(path, "'", "''")
	var wrapper string
	if scriptType == ScriptPython {
		wrapper = fmt.Sprintf(`try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}
$ErrorActionPreference = 'Stop'
$f = '%s'
$code = 0
try {
  $py = Get-Command python -ErrorAction SilentlyContinue
  if ($py) { & $py.Source $f; $code = $LASTEXITCODE }
  else {
    $py = Get-Command py -ErrorAction SilentlyContinue
    if ($py) { & $py.Source $f; $code = $LASTEXITCODE }
    else { Write-Output '未找到 python 或 py 命令'; $code = 127 }
  }
} catch { Write-Output $_.Exception.Message; $code = 1 } finally { Remove-Item -LiteralPath $f -Force -ErrorAction SilentlyContinue }
if ($null -eq $code) { $code = 0 }
exit $code`, escaped)
	} else {
		wrapper = fmt.Sprintf(`try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}
$f = '%s'
$code = 0
try { & powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File $f; $code = $LASTEXITCODE } catch { Write-Output $_.Exception.Message; $code = 1 } finally { Remove-Item -LiteralPath $f -Force -ErrorAction SilentlyContinue }
if ($null -eq $code) { $code = 0 }
exit $code`, escaped)
	}
	return remote.WindowsEncodedCommand(wrapper)
}
