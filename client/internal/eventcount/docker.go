package eventcount

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// exitedPattern 从 `docker ps` 的 Status 列里提取退出码，形如 "Exited (1) 3 hours ago"。
//
// docker ps --format 不提供 .ExitCode 占位符（只有 .State / .Status），
// 退出码只能从 Status 文本里取。
var exitedPattern = regexp.MustCompile(`Exited \((\d+)\)`)

// dockerSocket 是 Docker 守护进程的本地套接字。
const dockerSocket = "/var/run/docker.sock"

// dockerState 探测 Docker 服务状态与异常退出的容器数。
//
// 「装没装 Docker」与「Docker 挂了」必须区分开，否则没装 Docker 的主机会
// 永久挂着「Docker 服务不可用」告警：
//   - 套接字不存在 → 返回 ok=false，指标不上报（未知，不是 0，也不是 1）；
//   - 套接字存在但 docker info 失败 → docker_down=1（真的挂了）；
//   - 正常 → docker_down=0，并统计非 0 退出码的容器数。
//
// 参数 Parameters:
//   - ctx (context.Context): 采集上下文。
//
// 返回 Returns:
//   - down (float64): 1 表示守护进程不可用。
//   - crash (float64): 非 0 退出码的容器数。
//   - ok (bool): 是否可判定（未安装 Docker 时为 false）。
func dockerState(ctx context.Context) (float64, float64, bool) {
	if _, err := os.Stat(dockerSocket); err != nil {
		// 套接字不存在：可能没装 Docker，也可能是改了 DOCKER_HOST。
		// 后者用 `docker info` 仍能成功，所以再试一次命令，成功则按已安装处理。
		if _, err := runCommand(ctx, "docker", "info", "--format", "{{.ServerVersion}}"); err != nil {
			return 0, 0, false
		}
	}
	if _, err := runCommand(ctx, "docker", "info", "--format", "{{.ServerVersion}}"); err != nil {
		return 1, 0, true
	}
	output, err := runCommand(ctx, "docker", "ps", "-a", "--format", "{{.State}}\t{{.Status}}")
	if err != nil {
		// 守护进程可用但列举失败：这是「部分不可用」，按不可用处理比谎报 0 安全。
		return 1, 0, true
	}
	crashes := 0
	for _, line := range strings.Split(output, "\n") {
		match := exitedPattern.FindStringSubmatch(line)
		if len(match) < 2 {
			continue
		}
		if code, err := strconv.Atoi(match[1]); err == nil && code != 0 {
			crashes++
		}
	}
	return 0, float64(crashes), true
}

// runCommand 执行外部命令并返回去掉首尾空白的标准输出。
//
// 参数 Parameters:
//   - ctx (context.Context): 采集上下文。
//   - name (string): 命令名。
//   - args (...string): 参数。
//
// 返回 Returns:
//   - output (string): 标准输出。
//   - err (error): 命令失败时返回非 nil。
func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	commandCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(commandCtx, name, args...).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
