//go:build !linux

package hostctl

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

// errPTYUnsupported 表示当前平台尚未实现本机 pty 控制。
var errPTYUnsupported = errors.New("当前平台暂不支持本机 pty 控制（仅 Linux 支持）")

// startPTY 在非 Linux 平台返回不支持错误。
func startPTY(shell string, env []string, cols, rows uint16) (*os.File, *exec.Cmd, error) {
	return nil, nil, errPTYUnsupported
}

// resizePTY 在非 Linux 平台返回不支持错误。
func resizePTY(master *os.File, cols, rows uint32) error {
	return errPTYUnsupported
}

// killProcessTree 在非 Linux 平台仅终止主进程。
func killProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}

// newShellCommand 在非 Linux 平台使用默认命令（Windows 走 cmd /c）。
func newShellCommand(ctx context.Context, command string) *exec.Cmd {
	if isWindows() {
		return exec.CommandContext(ctx, "cmd", "/c", command)
	}
	return exec.CommandContext(ctx, "/bin/sh", "-c", command)
}
