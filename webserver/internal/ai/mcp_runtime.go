package ai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/company/monitor-webserver/internal/remote"
)

// MCP 运行时保留时长与限额。
const (
	// mcpJobTTL 后台命令作业完成后的保留时长。
	mcpJobTTL = 10 * time.Minute
	// mcpOutputTTL 保留输出的过期时长。
	mcpOutputTTL = 10 * time.Minute
	// mcpTransferRetention 传输任务记录的保留时长。
	mcpTransferRetention = time.Hour
	// mcpMaxOutputBytes 单个保留输出的最大字节数。
	mcpMaxOutputBytes = 1 << 20
)

// errMCPTransferCancelled 表示传输被 transfer_cancel 取消。
var errMCPTransferCancelled = errors.New("传输已取消")

// newMCPID 生成带前缀的随机标识（作业/输出/传输通用）。
func newMCPID(prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(b[:])
}

// mcpRequireHostAllowed 校验目标主机是否在对外 MCP 主机授权范围内。
// 内部 AI 助手路径上下文不带主机范围，直接放行。
func mcpRequireHostAllowed(ctx context.Context, agentID string) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return errors.New("agent_id / session 不能为空")
	}
	if scope, ok := mcpHostScopeFromContext(ctx); ok && !scope.Allows(agentID) {
		return fmt.Errorf("主机 %s 不在 MCP 主机授权范围内", agentID)
	}
	return nil
}

// ---------------------------------------------------------------------------
// 后台命令作业（terminal_start / terminal_poll / terminal_stop）
// ---------------------------------------------------------------------------

// mcpJob 是终端后台命令作业的状态与输出。
type mcpJob struct {
	// ID 作业标识（job_xxxx）。
	ID string
	// AgentID 目标主机标识。
	AgentID string
	// Command 执行的命令。
	Command string
	// mu 保护以下可变字段与 output。
	mu sync.Mutex
	// output 命令合并输出（完成后一次性写入）。
	output []byte
	// status running / completed / failed / cancelled。
	status string
	// exitCode 退出码；未知/失败为 -1。
	exitCode int
	// errText 错误原因。
	errText string
	// startedAt 开始时间。
	startedAt time.Time
	// finishedAt 结束时间。
	finishedAt time.Time
}

// startMCPJob 在目标主机上异步执行一条命令并返回作业句柄。
func (s *Service) startMCPJob(remoteSvc *remote.Service, agentID, command string) *mcpJob {
	job := &mcpJob{
		ID:        newMCPID("job_"),
		AgentID:   agentID,
		Command:   command,
		status:    "running",
		exitCode:  -1,
		startedAt: time.Now(),
	}
	now := time.Now()
	s.mcpToolMu.Lock()
	s.cleanupMCPJobsLocked(now)
	s.mcpJobs[job.ID] = job
	s.mcpToolMu.Unlock()

	go func() {
		out, code, err := remoteSvc.RunCommandWithExit(agentID, command, 10*time.Minute)
		job.mu.Lock()
		job.output = append(job.output, []byte(out)...)
		if job.status == "running" {
			job.exitCode = code
			if err != nil {
				job.status = "failed"
				job.errText = err.Error()
			} else {
				job.status = "completed"
			}
		}
		job.finishedAt = time.Now()
		job.mu.Unlock()
	}()
	return job
}

// cleanupMCPJobsLocked 清理超过保留期的已完成作业（调用方持有 mcpToolMu）。
func (s *Service) cleanupMCPJobsLocked(now time.Time) {
	for id, job := range s.mcpJobs {
		job.mu.Lock()
		finished := job.finishedAt
		job.mu.Unlock()
		if !finished.IsZero() && now.Sub(finished) > mcpJobTTL {
			delete(s.mcpJobs, id)
		}
	}
}

// mcpJobSnapshot 输出作业的当前状态与指定字节区间输出（供 terminal_poll）。
func mcpJobSnapshot(job *mcpJob, offset, maxBytes int) map[string]any {
	job.mu.Lock()
	defer job.mu.Unlock()
	if offset < 0 {
		offset = 0
	}
	if maxBytes <= 0 || maxBytes > 65536 {
		maxBytes = 65536
	}
	if offset > len(job.output) {
		offset = len(job.output)
	}
	end := offset + maxBytes
	if end > len(job.output) {
		end = len(job.output)
	}
	ready := "busy"
	if job.status != "running" {
		ready = "ready"
	}
	out := map[string]any{
		"job_id":         job.ID,
		"agent_id":       job.AgentID,
		"state":          job.status,
		"output":         string(job.output[offset:end]),
		"offset":         offset,
		"next_offset":    end,
		"exit_code":      job.exitCode,
		"terminal_ready": ready,
	}
	if job.errText != "" {
		out["error"] = job.errText
	}
	if !job.finishedAt.IsZero() {
		out["finished_at"] = job.finishedAt.Format(time.RFC3339)
	}
	return out
}

// stopMCPJob 把运行中的作业标记为已取消（无法强制终止已发出的远程命令）。
func (s *Service) stopMCPJob(id string) (*mcpJob, bool) {
	s.mcpToolMu.Lock()
	job, ok := s.mcpJobs[id]
	s.mcpToolMu.Unlock()
	if !ok {
		return nil, false
	}
	job.mu.Lock()
	if job.status == "running" {
		job.status = "cancelled"
		job.finishedAt = time.Now()
	}
	job.mu.Unlock()
	return job, true
}

// ---------------------------------------------------------------------------
// 保留输出（tool_output_read）
// ---------------------------------------------------------------------------

// mcpOutput 是一条保留的工具输出。
type mcpOutput struct {
	// ID 输出标识（out_xxxx）。
	ID string
	// Data 输出字节内容。
	Data []byte
	// CreatedAt 创建时间。
	CreatedAt time.Time
}

// storeMCPOutput 保存一次工具输出并返回 output_id（超长截断到 1MiB）。
func (s *Service) storeMCPOutput(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	if len(data) > mcpMaxOutputBytes {
		data = data[:mcpMaxOutputBytes]
	}
	out := &mcpOutput{ID: newMCPID("out_"), Data: append([]byte(nil), data...), CreatedAt: time.Now()}
	now := time.Now()
	s.mcpToolMu.Lock()
	for id, old := range s.mcpOutputs {
		if now.Sub(old.CreatedAt) > mcpOutputTTL {
			delete(s.mcpOutputs, id)
		}
	}
	s.mcpOutputs[out.ID] = out
	s.mcpToolMu.Unlock()
	return out.ID
}

// readMCPOutput 读取保留输出的指定字节区间。
func (s *Service) readMCPOutput(id string, offset, maxBytes int) (data []byte, next int, total int, ok bool) {
	s.mcpToolMu.Lock()
	out, found := s.mcpOutputs[id]
	s.mcpToolMu.Unlock()
	if !found {
		return nil, 0, 0, false
	}
	if offset < 0 {
		offset = 0
	}
	if maxBytes <= 0 || maxBytes > 65536 {
		maxBytes = 65536
	}
	if offset > len(out.Data) {
		offset = len(out.Data)
	}
	end := offset + maxBytes
	if end > len(out.Data) {
		end = len(out.Data)
	}
	return append([]byte(nil), out.Data[offset:end]...), end, len(out.Data), true
}

// ---------------------------------------------------------------------------
// 本地传输目录与文件传输（sftp_upload / sftp_download / transfer_status / transfer_cancel）
// ---------------------------------------------------------------------------

// mcpTransfer 是一个文件传输任务的状态。
type mcpTransfer struct {
	// ID 传输标识（xfer_xxxx）。
	ID string
	// Direction upload / download。
	Direction string
	// AgentID 目标主机标识。
	AgentID string
	// LocalPath 本机（webserver）路径。
	LocalPath string
	// RemotePath 目标机路径。
	RemotePath string
	// mu 保护可变字段。
	mu sync.Mutex
	// status queued / running / completed / failed / cancelled。
	status string
	// errText 错误原因。
	errText string
	// bytes 已传输字节数。
	bytes int64
	// cancel 是否已请求取消。
	cancel bool
	// createdAt 创建时间。
	createdAt time.Time
	// finishedAt 完成时间。
	finishedAt time.Time
}

// mcpTransferSnapshot 返回传输任务的状态视图。
func mcpTransferSnapshot(t *mcpTransfer) map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]any{
		"transfer_id": t.ID,
		"direction":   t.Direction,
		"agent_id":    t.AgentID,
		"local_path":  t.LocalPath,
		"remote_path": t.RemotePath,
		"state":       t.status,
		"bytes":       t.bytes,
		"created_at":  t.createdAt.Format(time.RFC3339),
	}
	if t.errText != "" {
		out["error"] = t.errText
	}
	if !t.finishedAt.IsZero() {
		out["finished_at"] = t.finishedAt.Format(time.RFC3339)
	}
	return out
}

// mcpTransferCancelled 判断传输是否已请求取消。
func (t *mcpTransfer) mcpTransferCancelled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cancel
}

// addBytes 累加已传输字节数。
func (t *mcpTransfer) addBytes(n int) {
	t.mu.Lock()
	t.bytes += int64(n)
	t.mu.Unlock()
}

// cancelReader 包装本地文件流：分块检查取消标记并统计字节数。
type cancelReader struct {
	r io.Reader
	t *mcpTransfer
}

// Read 实现 io.Reader。
func (c *cancelReader) Read(p []byte) (int, error) {
	if c.t.mcpTransferCancelled() {
		return 0, errMCPTransferCancelled
	}
	n, err := c.r.Read(p)
	if n > 0 {
		c.t.addBytes(n)
	}
	return n, err
}

// cancelWriter 包装本地文件写入：分块检查取消标记并统计字节数。
type cancelWriter struct {
	w io.Writer
	t *mcpTransfer
}

// Write 实现 io.Writer。
func (c *cancelWriter) Write(p []byte) (int, error) {
	if c.t.mcpTransferCancelled() {
		return 0, errMCPTransferCancelled
	}
	n, err := c.w.Write(p)
	if n > 0 {
		c.t.addBytes(n)
	}
	return n, err
}

// splitTransferRoots 解析本地传输目录配置文本。
func splitTransferRoots(value string) []string {
	items := splitListEntries(value)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if abs, err := filepath.Abs(item); err == nil {
			out = append(out, filepath.Clean(abs))
		}
	}
	return out
}

// pathWithinRoot 判断目标路径是否位于任一允许根目录内（解析符号链接后比较）。
func pathWithinRoot(target string, roots []string) (string, error) {
	if len(roots) == 0 {
		return "", errors.New("未配置 MCP 本地传输目录（mcp.transfer_roots），本地文件传输已禁用")
	}
	abs, err := filepath.Abs(strings.TrimSpace(target))
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	realTarget := abs
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		realTarget = resolved
	} else if parent, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		realTarget = filepath.Join(parent, filepath.Base(abs))
	}
	for _, root := range roots {
		candidates := []string{root}
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			candidates = append(candidates, resolved)
		}
		for _, candidate := range candidates {
			for _, target := range []string{abs, realTarget} {
				rel, err := filepath.Rel(candidate, target)
				if err == nil && rel != "." && rel != "" && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".." && !filepath.IsAbs(rel) {
					return abs, nil
				}
			}
		}
	}
	return "", fmt.Errorf("路径 %s 不在允许的 MCP 本地传输目录内", target)
}

// remoteFileExists 通过列父目录判断远程路径是否存在。
func remoteFileExists(remoteSvc *remote.Service, agentID, remotePath string) (bool, error) {
	dir := path.Dir(remotePath)
	base := path.Base(remotePath)
	entries, err := remoteSvc.SFTPListDir(agentID, dir)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.Name == base {
			return true, nil
		}
	}
	return false, nil
}

// beginMCPUpload 发起一次本地到远程的 SFTP 上传。
//
// 参数 Parameters:
//   - ctx (context.Context): 调用上下文（wait=true 时参与函数返回时机）。
//   - remoteSvc (*remote.Service): 远程运维服务。
//   - agentID, localPath, remotePath, existing (string): 目标主机、已校验的本地路径、远程路径与已存在策略。
//   - wait (bool): true 同步等待完成并返回最终状态；false 立即返回 queued 的 transfer_id。
func (s *Service) beginMCPUpload(ctx context.Context, remoteSvc *remote.Service, agentID, localPath, remotePath, existing string, wait bool) (map[string]any, error) {
	if existing == "" {
		existing = "fail"
	}
	if existing != "fail" && existing != "replace" {
		return nil, errors.New("existing 只支持 fail 或 replace（resume 暂不支持）")
	}
	f, err := os.Open(localPath)
	if err != nil {
		return nil, fmt.Errorf("打开本地文件失败: %w", err)
	}
	t := &mcpTransfer{
		ID: newMCPID("xfer_"), Direction: "upload", AgentID: agentID,
		LocalPath: localPath, RemotePath: remotePath, status: "queued", createdAt: time.Now(),
	}
	s.mcpToolMu.Lock()
	s.mcpTransfers[t.ID] = t
	s.mcpToolMu.Unlock()

	run := func() {
		defer f.Close()
		t.mu.Lock()
		if t.cancel {
			t.status = "cancelled"
			t.finishedAt = time.Now()
			t.mu.Unlock()
			return
		}
		t.status = "running"
		t.mu.Unlock()

		exists, statErr := remoteFileExists(remoteSvc, agentID, remotePath)
		var runErr error
		if statErr != nil {
			runErr = fmt.Errorf("检查目标文件失败: %w", statErr)
		} else if exists && existing == "fail" {
			runErr = errors.New("目标文件已存在；如需覆盖请设置 existing=replace")
		} else {
			runErr = remoteSvc.SFTPUpload(agentID, remotePath, &cancelReader{r: f, t: t})
		}
		t.mu.Lock()
		if runErr != nil {
			if t.cancel || errors.Is(runErr, errMCPTransferCancelled) {
				t.status = "cancelled"
			} else {
				t.status = "failed"
				t.errText = runErr.Error()
			}
		} else {
			t.status = "completed"
		}
		t.finishedAt = time.Now()
		t.mu.Unlock()
	}
	if wait {
		run()
		return mcpTransferSnapshot(t), nil
	}
	go run()
	return mcpTransferSnapshot(t), nil
}

// beginMCPDownload 发起一次远程到本地的 SFTP 下载。
func (s *Service) beginMCPDownload(ctx context.Context, remoteSvc *remote.Service, agentID, localPath, remotePath, existing string, wait bool) (map[string]any, error) {
	if existing == "" {
		existing = "fail"
	}
	if existing != "fail" && existing != "replace" {
		return nil, errors.New("existing 只支持 fail 或 replace（resume 暂不支持）")
	}
	if _, err := os.Stat(localPath); err == nil && existing == "fail" {
		return nil, errors.New("本地文件已存在；如需覆盖请设置 existing=replace")
	} else if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("检查本地文件失败: %w", err)
	}
	f, err := os.Create(localPath)
	if err != nil {
		return nil, fmt.Errorf("创建本地文件失败: %w", err)
	}
	t := &mcpTransfer{
		ID: newMCPID("xfer_"), Direction: "download", AgentID: agentID,
		LocalPath: localPath, RemotePath: remotePath, status: "queued", createdAt: time.Now(),
	}
	s.mcpToolMu.Lock()
	s.mcpTransfers[t.ID] = t
	s.mcpToolMu.Unlock()

	run := func() {
		defer f.Close()
		t.mu.Lock()
		if t.cancel {
			t.status = "cancelled"
			t.finishedAt = time.Now()
			t.mu.Unlock()
			return
		}
		t.status = "running"
		t.mu.Unlock()

		runErr := remoteSvc.SFTPDownload(agentID, remotePath, &cancelWriter{w: f, t: t})
		t.mu.Lock()
		if runErr != nil {
			if t.cancel || errors.Is(runErr, errMCPTransferCancelled) {
				t.status = "cancelled"
			} else {
				t.status = "failed"
				t.errText = runErr.Error()
			}
		} else {
			t.status = "completed"
		}
		t.finishedAt = time.Now()
		t.mu.Unlock()
	}
	if wait {
		run()
		return mcpTransferSnapshot(t), nil
	}
	go run()
	return mcpTransferSnapshot(t), nil
}

// mcpTransferStatus 查询单个或最近全部传输任务。
func (s *Service) mcpTransferStatus(id string) (any, bool) {
	s.mcpToolMu.Lock()
	defer s.mcpToolMu.Unlock()
	if id != "" {
		t, ok := s.mcpTransfers[id]
		if !ok {
			return nil, false
		}
		return mcpTransferSnapshot(t), true
	}
	now := time.Now()
	for key, t := range s.mcpTransfers {
		t.mu.Lock()
		finished := t.finishedAt
		t.mu.Unlock()
		if !finished.IsZero() && now.Sub(finished) > mcpTransferRetention {
			delete(s.mcpTransfers, key)
		}
	}
	out := make([]map[string]any, 0, len(s.mcpTransfers))
	for _, t := range s.mcpTransfers {
		out = append(out, mcpTransferSnapshot(t))
	}
	return out, true
}

// mcpTransferAgentID 返回传输任务所属的目标主机标识。
func (s *Service) mcpTransferAgentID(id string) (string, bool) {
	s.mcpToolMu.Lock()
	t, ok := s.mcpTransfers[id]
	s.mcpToolMu.Unlock()
	if !ok {
		return "", false
	}
	return t.AgentID, true
}

// mcpTransferCancel 请求取消一个传输任务。
func (s *Service) mcpTransferCancel(id string) (map[string]any, bool) {
	s.mcpToolMu.Lock()
	t, ok := s.mcpTransfers[id]
	s.mcpToolMu.Unlock()
	if !ok {
		return nil, false
	}
	t.mu.Lock()
	if t.status == "queued" || t.status == "running" {
		t.cancel = true
		t.status = "cancelled"
		t.finishedAt = time.Now()
	}
	t.mu.Unlock()
	return mcpTransferSnapshot(t), true
}
