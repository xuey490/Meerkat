package batch

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/apperr"
)

// ExecRequest 是批量命令执行请求。
type ExecRequest struct {
	// OS 目标系统：linux / windows（由对应路由固定传入）。
	OS string
	// AgentIDs 目标机器 ID 列表。
	AgentIDs []string
	// ScriptType 脚本类型：shell / python。
	ScriptType string
	// Script 脚本内容。
	Script string
	// TimeoutSeconds 单机执行超时（秒）。
	TimeoutSeconds int
	// Concurrency 并发机器数。
	Concurrency int
	// Operator 操作人账号。
	Operator string
}

// Exec 执行一次批量脚本任务：并发在多台目标机上执行脚本并落库记录。
//
// 参数 Parameters:
//   - req (ExecRequest): 批量执行请求。
//
// 返回 Returns:
//   - task (*ExecTask): 已完成的执行任务（含每台机器的明细与汇总）。
//   - err (error): 参数校验或记录写入失败时返回非 nil。
func (s *Service) Exec(req ExecRequest) (*ExecTask, error) {
	osType := normalizeOS(req.OS)
	if osType == "" {
		return nil, apperr.Invalid("系统类型仅支持 linux 或 windows")
	}
	scriptType := normalizeScriptType(req.ScriptType)
	if scriptType == "" {
		return nil, apperr.Invalid("脚本类型仅支持 shell 或 python")
	}
	if strings.TrimSpace(req.Script) == "" {
		return nil, apperr.Invalid("脚本内容不能为空")
	}
	if len(req.Script) > MaxScriptBytes {
		return nil, apperr.Invalid(fmt.Sprintf("脚本内容超过上限（%d KB）", MaxScriptBytes>>10))
	}
	targets, err := s.resolveTargets(osType, req.AgentIDs)
	if err != nil {
		return nil, err
	}
	concurrency := clampConcurrency(req.Concurrency)
	timeoutSeconds := clampTimeoutSeconds(req.TimeoutSeconds)
	timeout := time.Duration(timeoutSeconds) * time.Second

	startedAt := time.Now()
	task := &ExecTask{
		Operator:       strings.TrimSpace(req.Operator),
		OS:             osType,
		ScriptType:     scriptType,
		Script:         req.Script,
		TimeoutSeconds: timeoutSeconds,
		Concurrency:    concurrency,
		Total:          len(targets),
		Status:         StatusRunning,
		StartedAt:      startedAt,
	}
	if err := s.db.Create(task).Error; err != nil {
		return nil, err
	}

	// 多线程：每个 worker 在一台目标机上落盘脚本并执行。
	results := make([]ExecItem, len(targets))
	runPool(len(targets), concurrency, func(index int) {
		results[index] = s.execOnAgent(osType, task.ID, targets[index], scriptType, req.Script, timeout)
	})

	items := make([]ExecItem, 0, len(results))
	successMachines, failedMachines := 0, 0
	for _, item := range results {
		items = append(items, item)
		if item.Status == ItemSuccess {
			successMachines++
		} else {
			failedMachines++
		}
	}

	finishedAt := time.Now()
	task.Status = computeTaskStatus(successMachines, failedMachines)
	task.SuccessCount = successMachines
	task.FailedCount = failedMachines
	task.FinishedAt = &finishedAt
	task.DurationMs = finishedAt.Sub(startedAt).Milliseconds()
	task.Items = items

	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if len(items) > 0 {
			if err := tx.CreateInBatches(&items, 100).Error; err != nil {
				return err
			}
		}
		return tx.Model(&ExecTask{}).Where("id = ?", task.ID).Updates(map[string]any{
			"status":        task.Status,
			"success_count": task.SuccessCount,
			"failed_count":  task.FailedCount,
			"finished_at":   finishedAt,
			"duration_ms":   task.DurationMs,
		}).Error
	}); err != nil {
		return nil, err
	}
	return task, nil
}

// normalizeScriptType 归一化脚本类型；无法识别时返回空串。
func normalizeScriptType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case ScriptShell:
		return ScriptShell
	case ScriptPython:
		return ScriptPython
	default:
		return ""
	}
}

// randomToken 生成临时脚本文件名用的随机串。
//
// 随机源失败直接报错，不再降级为时间戳（评审 P1-7）：脚本落在目标机的共享
// 临时目录，可预测的文件名会引入符号链接竞态/抢先覆盖的风险。
func randomToken() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成临时脚本名失败: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// buildScriptPath 按系统生成临时脚本路径。
func buildScriptPath(osType, token, scriptType string) string {
	if osType == OSWindows {
		return windowsScriptPath(token, scriptType)
	}
	return linuxScriptPath(token, scriptType)
}

// buildScriptContent 按系统生成临时脚本内容。
func buildScriptContent(osType, scriptType, script string) []byte {
	if osType == OSWindows {
		return windowsScriptContent(scriptType, script)
	}
	return linuxScriptContent(scriptType, script)
}

// buildExecCommand 按系统生成脚本执行命令。
func buildExecCommand(osType, path, scriptType string) string {
	if osType == OSWindows {
		return windowsExecCommand(path, scriptType)
	}
	return linuxExecCommand(path, scriptType)
}

// execOnAgent 在单台目标机上落盘并执行脚本。
//
// 步骤：创建临时目录（仅 Windows）→ 写入临时脚本 → 执行并清理 → 记录退出码与输出。
// 脚本通过 SFTP/Agent 文件通道写入，执行走统一命令通道（SSH 或 Agent 本机 exec）。
func (s *Service) execOnAgent(osType string, taskID uint, target TargetAgent, scriptType, script string, timeout time.Duration) (item ExecItem) {
	channel := s.resolveChannel(target.ID)
	item = ExecItem{
		TaskID:    taskID,
		AgentID:   target.ID,
		Hostname:  target.Hostname,
		OS:        osType,
		Channel:   channel,
		Status:    ItemFailed,
		ExitCode:  -1,
		CreatedAt: time.Now(),
	}
	started := time.Now()
	defer func() { item.DurationMs = time.Since(started).Milliseconds() }()

	token, tokenErr := randomToken()
	if tokenErr != nil {
		item.Error = tokenErr.Error()
		return item
	}
	scriptPath := buildScriptPath(osType, token, scriptType)

	// Windows 临时目录需要先创建；Linux 使用已存在的 /tmp。
	if osType == OSWindows {
		_, exitCode, mkdirErr := s.remote.RunCommandWithExit(target.ID, windowsMkdirCommand(windowsTempDir), mkdirTimeout)
		if mkdirErr == nil && exitCode != 0 {
			mkdirErr = fmt.Errorf("创建脚本临时目录失败（退出码 %d）", exitCode)
		}
		if mkdirErr != nil {
			item.Error = mkdirErr.Error()
			return item
		}
	}

	// SSH 通道的 Windows 路径转 OpenSSH SFTP 风格；Agent 通道使用本机原生路径。
	writePath := scriptPath
	if osType == OSWindows && channel == ChannelSSH {
		writePath = windowsSFTPPath(scriptPath)
	}
	if err := s.remote.SFTPWrite(target.ID, writePath, buildScriptContent(osType, scriptType, script)); err != nil {
		item.Error = "写入临时脚本失败：" + err.Error()
		return item
	}

	command := buildExecCommand(osType, scriptPath, scriptType)
	output, exitCode, runErr := s.remote.RunCommandWithExit(target.ID, command, timeout)
	item.Output = truncateOutput(decodeOutput(output, osType))
	if runErr != nil {
		item.ExitCode = -1
		if strings.Contains(runErr.Error(), "超时") {
			item.Status = ItemTimeout
		}
		item.Error = runErr.Error()
		return item
	}
	item.ExitCode = exitCode
	if exitCode == 0 {
		item.Status = ItemSuccess
		return item
	}
	item.Error = fmt.Sprintf("退出码 %d", exitCode)
	return item
}
