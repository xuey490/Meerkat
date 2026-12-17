package eventcount

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// readFile 是 os.ReadFile 的薄封装（便于测试替换与统一错误处理）。
//
// 参数 Parameters:
//   - path (string): 文件路径。
//
// 返回 Returns:
//   - data ([]byte): 文件内容。
//   - err (error): 读取失败时返回非 nil。
func readFile(path string) ([]byte, error) { return os.ReadFile(path) }

// kernelLog 读取当前内核环形缓冲区的全部内容。
//
// 为什么用 `dmesg` 命令而不是直接读 /dev/kmsg：
//   - /dev/kmsg 需要 root，且 read 语义是「流式逐条」——要么常驻一个文件句柄，
//     要么每次 seek 到 0 重读；agent 重启后句柄丢失，状态不连续。
//   - `dmesg` 的默认输出每行带 `[开机秒数]` 前缀，天然给了我们**单调时间戳**，
//     配合水位线就能精确去重，不依赖任何本地持久化状态。
//
// 代价是每次轮询要读完整缓冲区（内核默认上限 1MB，约数千行），
// 30 秒一次的频率下开销可以忽略；换来的是「无状态、重启即自愈」。
//
// 参数 Parameters:
//   - ctx (context.Context): 采集上下文。
//
// 返回 Returns:
//   - lines ([]string): 日志行。
//   - err (error): dmesg 不可用（无权限或未安装）时返回非 nil。
func kernelLog(ctx context.Context) ([]string, error) {
	commandCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(commandCtx, "dmesg").Output()
	if err != nil {
		// 把 stderr 拼进错误里：dmesg 失败最常见的两个原因是
		// kernel.dmesg_restrict=1（Operation not permitted）与命令不存在，
		// 两者的处置方式完全不同，不带原因根本没法判断。
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			return nil, errors.New(strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, err
	}
	text := string(output)
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	return strings.Split(strings.TrimRight(text, "\n"), "\n"), nil
}

// lineStamp 解析 dmesg 行的开机秒数时间戳。
//
// dmesg 默认格式为 `[  123.456789] message`；某些发行版会在前面加
// `[    0.000000] ` 之外的设备前缀（如 `[    1.234567] pci 0000:00:00.0:`），
// 时间戳始终在第一个方括号内。
//
// 参数 Parameters:
//   - line (string): 日志行。
//
// 返回 Returns:
//   - seconds (float64): 开机秒数。
//   - ok (bool): 解析成功。
func lineStamp(line string) (float64, bool) {
	open := strings.IndexByte(line, '[')
	if open < 0 {
		return 0, false
	}
	closeIndex := strings.IndexByte(line[open:], ']')
	if closeIndex < 0 {
		return 0, false
	}
	raw := strings.TrimSpace(line[open+1 : open+closeIndex])
	// 形如 "12.345678"；带 "-" 的是 dmesg 的相对时间标记，不参与统计。
	if raw == "" || strings.ContainsAny(raw, "-: ") {
		return 0, false
	}
	seconds, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, false
	}
	return seconds, true
}

// maxLineStamp 返回一批日志行里的最大时间戳。
//
// 参数 Parameters:
//   - lines ([]string): 日志行。
//
// 返回 Returns:
//   - seconds (float64): 最大开机秒数。
//   - ok (bool): 至少有一行解析成功。
func maxLineStamp(lines []string) (float64, bool) {
	max := 0.0
	found := false
	for _, line := range lines {
		stamp, ok := lineStamp(line)
		if !ok {
			continue
		}
		if !found || stamp > max {
			max = stamp
			found = true
		}
	}
	return max, found
}
