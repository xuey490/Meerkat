// Package hostctl 提供 monitor-agent 的本机主机控制能力：pty 终端会话、
// 一次性命令执行与文件操作。这些能力只在本机执行，不依赖 SSH 服务；
// 中心经独立 mTLS 控制流（HostControl.Session）下发请求。
package hostctl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Config 是主机控制能力配置。
type Config struct {
	// Shell 首选 shell 路径；空表示自动选择 /bin/bash → /bin/sh。
	Shell string
	// MaxSessions 并发 pty 会话上限；<=0 时使用 8。
	MaxSessions int
}

// FileEntry 是目录列表中的一项（与 webserver SftpFileInfo 字段对齐）。
type FileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime string `json:"modTime"`
	IsDir   bool   `json:"isDir"`
}

// Manager 管理本机 pty 会话并执行一次性命令与文件操作。
//
// 所有方法并发安全；pty 会话的读写由各自 goroutine 串行化，避免交叉写。
type Manager struct {
	// cfg 配置。
	cfg Config
	// mu 保护 sessions 与 closed。
	mu sync.Mutex
	// sessions 活跃 pty 会话（key 为中心分配的 session_id）。
	sessions map[string]*ptySession
	// closed 是否已整体关闭（退出时不再接受新会话）。
	closed bool
}

// NewManager 创建本机控制管理器。
//
// 参数 Parameters:
//   - cfg (Config): 控制配置；MaxSessions <= 0 时取默认 8。
//
// 返回 Returns:
//   - (*Manager): 管理器实例。
func NewManager(cfg Config) *Manager {
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = 8
	}
	return &Manager{cfg: cfg, sessions: make(map[string]*ptySession)}
}

// Capabilities 返回本机支持的控制能力标识。
//
// Windows 未实现本机 pty（见 pty_other.go），只开放一次性命令（exec）与文件操作（fs）。
func (m *Manager) Capabilities() []string {
	if runtime.GOOS == "windows" {
		return []string{"exec", "fs"}
	}
	return []string{"pty", "exec", "fs"}
}

// Open 在独立 pty 中启动本机 shell 会话。
//
// onData 在 pty 产生输出时被调用（来自会话读 goroutine，调用方不得阻塞过久）；
// onExit 在会话结束时调用一次（正常退出、被关闭或启动后立即失败）。
//
// 参数 Parameters:
//   - id (string): 中心分配的会话标识；重复时返回错误。
//   - reqShell (string): 请求的 shell 路径；空表示按配置自动选择。
//   - cols, rows (uint32): 初始终端尺寸；为 0 时分别按 120/32 处理。
//   - onData (func(string, []byte)): 输出回调，data 为独立拷贝。
//   - onExit (func(string, int32, string)): 退出回调，参数为会话、退出码与原因。
//
// 返回 Returns:
//   - pid (int32): 子进程 PID。
//   - userName (string): 运行 shell 的系统用户名。
//   - shellPath (string): 实际使用的 shell 路径。
//   - err (error): 会话已满、重复或 pty 启动失败时返回非 nil。
func (m *Manager) Open(id, reqShell string, cols, rows uint32, onData func(string, []byte), onExit func(string, int32, string)) (int32, string, string, error) {
	if strings.TrimSpace(id) == "" {
		return 0, "", "", errors.New("session_id 不能为空")
	}
	shellPath := m.chooseShell(reqShell)
	if shellPath == "" {
		return 0, "", "", errors.New("未找到可用的 shell（/bin/bash 或 /bin/sh）")
	}
	if cols == 0 {
		cols = 120
	}
	if rows == 0 {
		rows = 32
	}
	env := ShellEnv(shellPath)
	master, cmd, err := startPTY(shellPath, env, uint16(cols), uint16(rows))
	if err != nil {
		return 0, "", "", fmt.Errorf("启动 pty 失败: %w", err)
	}
	sess := &ptySession{
		id:     id,
		master: master,
		cmd:    cmd,
		input:  make(chan []byte, 256),
		done:   make(chan struct{}),
		ready:  make(chan struct{}),
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		killProcessTree(cmd)
		_ = master.Close()
		go func() { _ = cmd.Wait() }()
		return 0, "", "", errors.New("控制管理器已关闭")
	}
	if _, exists := m.sessions[id]; exists {
		m.mu.Unlock()
		killProcessTree(cmd)
		_ = master.Close()
		go func() { _ = cmd.Wait() }()
		return 0, "", "", fmt.Errorf("会话 %s 已存在", id)
	}
	if len(m.sessions) >= m.cfg.MaxSessions {
		m.mu.Unlock()
		killProcessTree(cmd)
		_ = master.Close()
		go func() { _ = cmd.Wait() }()
		return 0, "", "", fmt.Errorf("并发终端会话已达上限（%d）", m.cfg.MaxSessions)
	}
	m.sessions[id] = sess
	m.mu.Unlock()

	userName := currentUserName()
	go sess.writeLoop()
	go sess.readLoop(m, onData)
	go sess.waitLoop(m, onExit)
	return int32(cmd.Process.Pid), userName, shellPath, nil
}

// Start 放行会话的输出读取。
//
// Open 返回后调用方需先回传「会话已打开」，再调用 Start，避免首屏输出早于
// opened 确认到达中心造成顺序错乱。
//
// 参数 Parameters:
//   - id (string): 会话标识；不存在时忽略。
func (m *Manager) Start(id string) {
	sess := m.session(id)
	if sess == nil {
		return
	}
	select {
	case <-sess.ready:
	default:
		close(sess.ready)
	}
}

// chooseShell 按「配置 → 请求 → /bin/bash → /bin/sh」顺序选择可用 shell。
func (m *Manager) chooseShell(reqShell string) string {
	candidates := []string{m.cfg.Shell, reqShell, "/bin/bash", "/bin/sh"}
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// Write 向指定 pty 会话写入终端输入。
//
// 参数 Parameters:
//   - id (string): 会话标识。
//   - data ([]byte): 输入字节（原样写入 pty，不解析转义）。
//
// 返回 Returns:
//   - err (error): 会话不存在、已关闭或输入缓冲已满时返回非 nil。
func (m *Manager) Write(id string, data []byte) error {
	sess := m.session(id)
	if sess == nil {
		return fmt.Errorf("会话 %s 不存在", id)
	}
	if len(data) == 0 {
		return nil
	}
	copied := append([]byte(nil), data...)
	select {
	case sess.input <- copied:
		return nil
	case <-sess.done:
		return fmt.Errorf("会话 %s 已结束", id)
	default:
		return fmt.Errorf("会话 %s 输入缓冲已满", id)
	}
}

// Resize 调整指定 pty 会话的窗口尺寸。
//
// 参数 Parameters:
//   - id (string): 会话标识。
//   - cols, rows (uint32): 新尺寸；为 0 的维度保持不变。
//
// 返回 Returns:
//   - err (error): 会话不存在或 ioctl 失败时返回非 nil。
func (m *Manager) Resize(id string, cols, rows uint32) error {
	sess := m.session(id)
	if sess == nil {
		return fmt.Errorf("会话 %s 不存在", id)
	}
	return resizePTY(sess.master, cols, rows)
}

// Close 关闭指定 pty 会话（终止 shell 及其子进程）。
func (m *Manager) Close(id string) {
	sess := m.session(id)
	if sess == nil {
		return
	}
	sess.stop("closed")
}

// CloseAll 关闭全部活跃 pty 会话并整体停用管理器（仅 Agent 进程退出时调用）。
func (m *Manager) CloseAll() {
	m.mu.Lock()
	m.closed = true
	items := make([]*ptySession, 0, len(m.sessions))
	for _, sess := range m.sessions {
		items = append(items, sess)
	}
	m.mu.Unlock()
	for _, sess := range items {
		sess.stop("control stream closed")
	}
}

// Reset 关闭全部活跃 pty 会话，但保持管理器可用（不清除 closed 标志）。
// 控制流断开重连时调用：断流只意味着会话失去输出通道，管理器本身还要服务
// 下一条控制流——若在此处置 closed，重连后所有 Open/Exec 都会报
// "控制管理器已关闭"（2026-12-17 于 192.168.1.18 实测的生产回归）。
func (m *Manager) Reset() {
	m.mu.Lock()
	items := make([]*ptySession, 0, len(m.sessions))
	for _, sess := range m.sessions {
		items = append(items, sess)
	}
	m.mu.Unlock()
	for _, sess := range items {
		sess.stop("control stream closed")
	}
}

// session 按 id 取活跃会话。
func (m *Manager) session(id string) *ptySession {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}

// remove 会话结束时从注册表摘除（仅当仍是同一对象）。
func (m *Manager) remove(id string, sess *ptySession) {
	m.mu.Lock()
	if current, ok := m.sessions[id]; ok && current == sess {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
}

// ptySession 是一个活跃的本机 pty 会话。
type ptySession struct {
	// id 会话标识。
	id string
	// master pty 主端（读写均在此文件描述符上）。
	master *os.File
	// cmd 子进程（shell）。
	cmd *exec.Cmd
	// input 终端输入队列，由 writeLoop 独占写入 master。
	input chan []byte
	// done 会话结束信号。
	done chan struct{}
	// ready 输出读取放行信号（由 Start 关闭）。
	ready chan struct{}
	// stopOnce 保证 stop 只执行一次。
	stopOnce sync.Once
}

// stop 终止会话；reason 仅用于日志/回调（实际退出码由 Wait 决定）。
func (s *ptySession) stop(reason string) {
	s.stopOnce.Do(func() {
		killProcessTree(s.cmd)
		_ = s.master.Close()
		_ = reason
	})
}

// writeLoop 串行把输入写入 pty 主端，避免并发写导致字节交错。
func (s *ptySession) writeLoop() {
	for {
		select {
		case <-s.done:
			return
		case data := <-s.input:
			for len(data) > 0 {
				n, err := s.master.Write(data)
				if err != nil {
					return
				}
				data = data[n:]
			}
		}
	}
}

// readLoop 持续读取 pty 输出并回调。
func (s *ptySession) readLoop(m *Manager, onData func(string, []byte)) {
	select {
	case <-s.ready:
	case <-s.done:
		return
	}
	buf := make([]byte, 32*1024)
	for {
		n, err := s.master.Read(buf)
		if n > 0 {
			if onData != nil {
				chunk := append([]byte(nil), buf[:n]...)
				onData(s.id, chunk)
			}
		}
		if err != nil {
			return
		}
	}
}

// waitLoop 等待 shell 退出，清理会话并回调退出事件。
func (s *ptySession) waitLoop(m *Manager, onExit func(string, int32, string)) {
	err := s.cmd.Wait()
	_ = s.master.Close()
	close(s.done)
	m.remove(s.id, s)
	var code int32
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = int32(exitErr.ExitCode())
		} else {
			code = -1
		}
	}
	if onExit != nil {
		onExit(s.id, code, "")
	}
}

// ShellEnv 构造本机 shell 的环境变量。
//
// systemd 服务不设置 HOME/USER/SHELL 等登录会话变量，不补齐会导致 cd、~、
// vim 等行为异常；TERM/LANG 也必须显式设置，否则全屏程序无法正常渲染。
//
// 参数 Parameters:
//   - shell (string): shell 路径，用于设置 SHELL。
//
// 返回 Returns:
//   - env ([]string): 去重覆盖后的环境变量列表。
func ShellEnv(shell string) []string {
	home, userName := "", ""
	if u, err := user.Current(); err == nil {
		home, userName = u.HomeDir, u.Username
	}
	if userName == "" {
		if uid := os.Getuid(); uid == 0 {
			userName = "root"
		} else {
			userName = fmt.Sprintf("%d", uid)
		}
	}
	if home == "" {
		if userName == "root" {
			home = "/root"
		} else {
			home = "/"
		}
	}
	overrides := map[string]string{
		"HOME":    home,
		"USER":    userName,
		"LOGNAME": userName,
		"SHELL":   shell,
		"TERM":    "xterm-256color",
		"LANG":    "C.UTF-8",
	}
	out := make([]string, 0, len(os.Environ())+len(overrides))
	for _, kv := range os.Environ() {
		name := kv
		if idx := strings.IndexByte(kv, '='); idx >= 0 {
			name = kv[:idx]
		}
		if _, replaced := overrides[name]; replaced {
			continue
		}
		out = append(out, kv)
	}
	for key, value := range overrides {
		out = append(out, key+"="+value)
	}
	sort.Strings(out)
	return out
}

// currentUserName 返回当前进程运行身份的用户名。
func currentUserName() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if os.Getuid() == 0 {
		return "root"
	}
	return fmt.Sprintf("%d", os.Getuid())
}

// Exec 在本机执行一条非交互命令（/bin/sh -c），返回合并输出与退出码。
//
// 参数 Parameters:
//   - ctx (context.Context): 上层取消信号；nil 按 Background 处理。
//   - command (string): 要执行的 shell 命令行。
//   - timeout (time.Duration): 执行超时；<=0 时默认 15 秒。
//
// 返回 Returns:
//   - output (string): stdout + stderr 合并输出（失败时也返回已产生的输出）。
//   - exitCode (int): 命令退出码；超时或启动失败时为 -1。
//   - err (error): 超时、启动失败或非零退出时返回非 nil。
func (m *Manager) Exec(ctx context.Context, command string, timeout time.Duration) (string, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := newShellCommand(cctx, command)
	cmd.Env = ShellEnv("/bin/sh")
	output, err := cmd.CombinedOutput()
	if cctx.Err() == context.DeadlineExceeded {
		return string(output), -1, fmt.Errorf("命令执行超时（超过 %s）", timeout)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return string(output), exitErr.ExitCode(), err
		}
		return string(output), -1, err
	}
	return string(output), 0, nil
}

// FSList 列出本机目录内容。
//
// 参数 Parameters:
//   - dir (string): 目录绝对路径；空串按 "/" 处理。
//
// 返回 Returns:
//   - entries ([]FileEntry): 目录项（按名称排序）。
//   - err (error): 读取失败时返回非 nil。
func (m *Manager) FSList(dir string) ([]FileEntry, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "/"
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	entries := make([]FileEntry, 0, len(items))
	for _, item := range items {
		info, infoErr := item.Info()
		if infoErr != nil {
			continue
		}
		entries = append(entries, FileEntry{
			Name:    item.Name(),
			Path:    filepath.Join(dir, item.Name()),
			Size:    info.Size(),
			Mode:    info.Mode().String(),
			ModTime: info.ModTime().Format("2006-01-02 15:04:05"),
			IsDir:   item.IsDir(),
		})
	}
	return entries, nil
}

// FSRead 读取本机文件全部内容。
func (m *Manager) FSRead(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("路径不能为空")
	}
	return os.ReadFile(path)
}

// FSWrite 覆盖写入本机文件（权限 0644）。
func (m *Manager) FSWrite(path string, data []byte) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("路径不能为空")
	}
	return os.WriteFile(path, data, 0o644)
}

// FSRename 重命名本机文件或目录。
func (m *Manager) FSRename(oldPath, newPath string) error {
	if strings.TrimSpace(oldPath) == "" || strings.TrimSpace(newPath) == "" {
		return errors.New("路径不能为空")
	}
	return os.Rename(oldPath, newPath)
}

// FSRemove 删除本机文件或空目录。
func (m *Manager) FSRemove(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("路径不能为空")
	}
	return os.Remove(path)
}
