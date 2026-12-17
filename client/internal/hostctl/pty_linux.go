//go:build linux

package hostctl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// startPTY 使用 /dev/ptmx 创建伪终端并启动 shell 子进程。
//
// 参数 Parameters:
//   - shell (string): shell 可执行文件路径。
//   - env ([]string): 子进程环境变量。
//   - cols, rows (uint16): 初始窗口尺寸。
//
// 返回 Returns:
//   - master (*os.File): pty 主端（父进程读写此文件）。
//   - cmd (*exec.Cmd): 已启动的子进程。
//   - err (error): 打开 pty 或启动进程失败时返回非 nil；失败时已清理已打开的描述符。
func startPTY(shell string, env []string, cols, rows uint16) (*os.File, *exec.Cmd, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open /dev/ptmx: %w", err)
	}
	// TIOCSPTLCK 需要传入「指向 int 的指针」（值为 0 表示解锁），
	// 不能用 IoctlSetInt（它直接传值会被内核当作地址，返回 EFAULT）。
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		_ = master.Close()
		return nil, nil, fmt.Errorf("unlock pty: %w", err)
	}
	ptyNumber, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		_ = master.Close()
		return nil, nil, fmt.Errorf("get pty number: %w", err)
	}
	slaveName := "/dev/pts/" + strconv.Itoa(ptyNumber)
	slave, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		_ = master.Close()
		return nil, nil, fmt.Errorf("open %s: %w", slaveName, err)
	}
	if cols == 0 {
		cols = 120
	}
	if rows == 0 {
		rows = 32
	}
	if err := unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: rows}); err != nil {
		_ = slave.Close()
		_ = master.Close()
		return nil, nil, fmt.Errorf("set winsize: %w", err)
	}
	cmd := exec.Command(shell)
	cmd.Env = env
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	// Setsid + Setctty 让子进程成为新会话首进程并把 pty 从端设为控制终端，
	// 这样 job control、Ctrl+C 与 vim/top 等全屏程序才能正常工作。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = master.Close()
		return nil, nil, err
	}
	_ = slave.Close()
	return master, cmd, nil
}

// resizePTY 调整 pty 窗口尺寸；cols/rows 为 0 的维度保持原值。
func resizePTY(master *os.File, cols, rows uint32) error {
	if master == nil {
		return errors.New("pty 已关闭")
	}
	size := &unix.Winsize{}
	if cols > 0 {
		if cols > 65535 {
			cols = 65535
		}
		size.Col = uint16(cols)
	}
	if rows > 0 {
		if rows > 65535 {
			rows = 65535
		}
		size.Row = uint16(rows)
	}
	return unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, size)
}

// killProcessTree 终止 shell 及其会话组内的所有子进程。
func killProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid <= 0 {
		return
	}
	// shell 以 Setsid 启动，进程组号等于其 PID；先杀进程组再兜底杀主进程。
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}

// newShellCommand 创建独立进程组的 /bin/sh -c 命令，超时/取消时杀整个进程组，
// 避免子进程残留。
func newShellCommand(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}
