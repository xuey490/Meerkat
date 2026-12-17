// Package logx 接管 monitor-agent 的日志输出层（P2-5：Agent 无轮转日志的
// 可观测性问题）。只做输出层接管，各包的 log.Printf 调用点零改动：
//
//   - main 调 Setup 得到组合写入器后 log.SetOutput(w)：transport/spool 等
//     包经 std log 写出的每一行同时落控制台（stderr，维持原行为）与轮转文件；
//   - 控制台彩色日志（colorLog）走 Color：控制台保持原视觉（含 ANSI 颜码），
//     文件侧写去色纯文本；
//   - 轮转文件为 logs/agent.log，单文件 100MB、保留 7 份、gzip 压缩
//     （gopkg.in/natefinch/lumberjack.v2，纯 Go）。
//
// 文件侧统一剥掉 ANSI 转义序列（CSI 颜码与 OSC 标题序列），保证日志文件
// 可被 grep/采集器直接消费。
package logx

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"gopkg.in/natefinch/lumberjack.v2"
)

// 轮转参数（P2-5 约定值）。
const (
	rotateMaxSizeMB   = 100
	rotateMaxBackups  = 7
	rotateCompress    = true
	logFileName       = "agent.log"
	consoleTimeLayout = "2006-01-02 15:04:05"
)

// Writer 是控制台 + 轮转文件组合写入器，实现 io.Writer（供 log.SetOutput）。
type Writer struct {
	console io.Writer
	file    *lumberjack.Logger
	// mu 串行化双写，避免控制台与文件两侧交错出半个条件。
	mu sync.Mutex
}

// Setup 打开 logs 目录下的轮转文件并返回组合写入器。dir 为空取 "logs"。
// 控制台侧沿用 os.Stderr（std log 原输出）与 os.Stdout（colorLog 原输出）。
func Setup(dir string) *Writer {
	if dir == "" {
		dir = "logs"
	}
	return &Writer{
		console: os.Stderr,
		file: &lumberjack.Logger{
			Filename:   filepath.Join(dir, logFileName),
			MaxSize:    rotateMaxSizeMB,
			MaxBackups: rotateMaxBackups,
			Compress:   rotateCompress,
		},
	}
}

// Write 实现 io.Writer：std log 的输出（自带时间戳与换行）控制台原样透传，
// 文件侧写去 ANSI 版本。
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _ = w.console.Write(p)
	return w.file.Write(stripANSI(p))
}

// Color 输出一行控制台彩色日志（保持 main.colorLog 原视觉），文件侧写去色版本。
func (w *Writer) Color(color, message string) {
	stamp := time.Now().Format(consoleTimeLayout)
	console := fmt.Sprintf("%s[%s] %s\x1b[0m\n", color, stamp, message)
	plain := fmt.Sprintf("[%s] %s\n", stamp, message)
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _ = w.console.Write([]byte(console))
	_, _ = w.file.Write([]byte(plain))
}

// Close 关闭底层轮转文件（进程退出前调用，避免截断在写的缓冲）。
func (w *Writer) Close() error {
	return w.file.Close()
}

// ansiPattern 匹配 ANSI 转义序列：CSI（颜色/光标，如 \x1b[93m）与 OSC
// （终端标题，如 \x1b]0;title\x07）。
var ansiPattern = regexp.MustCompile("\x1b(?:\\[[0-9;?]*[A-Za-z]|\\][^\x07\x1b]*\x07)")

// stripANSI 去掉文本中的 ANSI 转义序列（文件侧保持纯文本）。
func stripANSI(p []byte) []byte {
	return ansiPattern.ReplaceAll(p, nil)
}
