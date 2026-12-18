//go:build windows

package security

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// psTimeout 是单条 PowerShell 查询的超时。
const psTimeout = 30 * time.Second

// psJSON 用 PowerShell 执行查询并把 JSON 输出反序列化到 out。
// UTF-8 强制输出，规避中文 Windows 默认代码页的乱码问题。
//
// 参数 Parameters:
//   - query (string): PowerShell 管道表达式（输出须为可 JSON 化的对象）。
//   - out (any): 反序列化目标（指针）。
//
// 返回 Returns:
//   - err (error): 命令失败、超时或输出非法时返回非 nil。
func psJSON(query string, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
	defer cancel()
	full := fmt.Sprintf("[Console]::OutputEncoding=[Text.Encoding]::UTF8; %s | ConvertTo-Json -Compress -Depth 4", query)
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", full)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("powershell: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	text := strings.TrimSpace(stdout.String())
	if text == "" {
		// 空输出等价于空结果集。
		return nil
	}
	// ConvertTo-Json 对单元素输出非数组；统一包一层再解。
	if !strings.HasPrefix(text, "[") {
		text = "[" + text + "]"
	}
	return json.Unmarshal([]byte(text), out)
}
