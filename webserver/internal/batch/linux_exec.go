package batch

import (
	"fmt"
	"strings"
)

// linuxScriptPath 生成 Linux 临时脚本路径。
//
// 放在 /tmp 下，由执行包装命令在结束后自动删除；脚本先落盘再执行，避免把整段
// 脚本塞进命令行导致的引号转义与参数长度问题。
func linuxScriptPath(token, scriptType string) string {
	ext := "sh"
	if scriptType == ScriptPython {
		ext = "py"
	}
	return "/tmp/meerkat-batch-" + token + "." + ext
}

// linuxScriptContent 生成 Linux 脚本文件内容。
func linuxScriptContent(scriptType, script string) []byte {
	if !strings.HasSuffix(script, "\n") {
		script += "\n"
	}
	return []byte(script)
}

// linuxExecCommand 生成 Linux 脚本执行命令（带退出码透传与临时文件清理）。
//
// Shell 优先 bash，缺失时回退 sh；Python 优先 python3，缺失时回退 python。
func linuxExecCommand(path, scriptType string) string {
	quoted := shellSingleQuote(path)
	if scriptType == ScriptPython {
		return fmt.Sprintf(
			"if command -v python3 >/dev/null 2>&1; then python3 %s; else python %s; fi; rc=$?; rm -f %s; exit $rc",
			quoted, quoted, quoted)
	}
	return fmt.Sprintf(
		"if command -v bash >/dev/null 2>&1; then bash %s; else sh %s; fi; rc=$?; rm -f %s; exit $rc",
		quoted, quoted, quoted)
}
