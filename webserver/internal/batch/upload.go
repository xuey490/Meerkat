package batch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/apperr"
)

// UploadFile 是待上传的单个文件（文件名 + 内容）。
type UploadFile struct {
	// Name 文件名（浏览器提交的原始文件名，服务端会取基名并校验）。
	Name string
	// Data 文件内容。
	Data []byte
}

// UploadRequest 是批量上传请求。
type UploadRequest struct {
	// OS 目标系统：linux / windows（由对应路由固定传入）。
	OS string
	// AgentIDs 目标机器 ID 列表。
	AgentIDs []string
	// TargetDir 目标目录。
	TargetDir string
	// Concurrency 并发机器数。
	Concurrency int
	// Files 待上传文件列表。
	Files []UploadFile
	// Operator 操作人账号。
	Operator string
}

// Upload 执行一次批量上传：并发把文件上传到所选机器的指定目录，并落库记录。
//
// 返回的 UploadTask 包含全部明细（Items），供前端立即展示本次结果。
//
// 参数 Parameters:
//   - req (UploadRequest): 批量上传请求。
//
// 返回 Returns:
//   - task (*UploadTask): 已完成的上传任务（含明细与汇总）。
//   - err (error): 参数校验或记录写入失败时返回非 nil。
func (s *Service) Upload(req UploadRequest) (*UploadTask, error) {
	osType := normalizeOS(req.OS)
	if osType == "" {
		return nil, apperr.Invalid("系统类型仅支持 linux 或 windows")
	}
	if len(req.Files) == 0 {
		return nil, apperr.Invalid("请至少选择一个上传文件")
	}
	files, fileNames, totalBytes, err := prepareUploadFiles(osType, req.Files)
	if err != nil {
		return nil, err
	}
	if totalBytes > MaxUploadTotalBytes {
		return nil, apperr.Invalid(fmt.Sprintf("上传文件总大小超过上限（%d MB）", MaxUploadTotalBytes>>20))
	}
	targetDir, err := normalizeTargetDir(osType, req.TargetDir)
	if err != nil {
		return nil, apperr.Invalid(err.Error())
	}
	targets, err := s.resolveTargets(osType, req.AgentIDs)
	if err != nil {
		return nil, err
	}
	concurrency := clampConcurrency(req.Concurrency)

	filesJSON, err := json.Marshal(fileNames)
	if err != nil {
		return nil, err
	}
	startedAt := time.Now()
	task := &UploadTask{
		Operator:    strings.TrimSpace(req.Operator),
		OS:          osType,
		TargetDir:   targetDir,
		FilesJSON:   string(filesJSON),
		Files:       fileNames,
		FileCount:   len(files),
		TotalBytes:  totalBytes,
		Concurrency: concurrency,
		Total:       len(targets),
		Status:      StatusRunning,
		StartedAt:   startedAt,
	}
	if err := s.db.Create(task).Error; err != nil {
		return nil, err
	}

	// 多线程：每个 worker 处理一台目标机（建目录 + 逐个上传文件）。
	results := make([][]UploadItem, len(targets))
	runPool(len(targets), concurrency, func(index int) {
		results[index] = s.uploadToAgent(osType, task.ID, targets[index], targetDir, files)
	})

	items := make([]UploadItem, 0, len(targets)*len(files))
	successMachines, failedMachines := 0, 0
	for _, machineItems := range results {
		allSuccess := len(machineItems) > 0
		for _, item := range machineItems {
			items = append(items, item)
			if item.Status != ItemSuccess {
				allSuccess = false
			}
		}
		if allSuccess {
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
		return tx.Model(&UploadTask{}).Where("id = ?", task.ID).Updates(map[string]any{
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

// prepareUploadFiles 校验文件并整理出安全的文件名列表。
func prepareUploadFiles(osType string, raw []UploadFile) ([]UploadFile, []string, int64, error) {
	files := make([]UploadFile, 0, len(raw))
	names := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	var totalBytes int64
	for _, file := range raw {
		name, err := sanitizeFileName(osType, file.Name)
		if err != nil {
			return nil, nil, 0, apperr.Invalid(err.Error())
		}
		if int64(len(file.Data)) > MaxUploadFileBytes {
			return nil, nil, 0, apperr.Invalid(fmt.Sprintf("文件 %s 超过单文件上限（%d MB）", name, MaxUploadFileBytes>>20))
		}
		if _, ok := seen[name]; ok {
			return nil, nil, 0, apperr.Invalid("存在重名文件：" + name)
		}
		seen[name] = struct{}{}
		totalBytes += int64(len(file.Data))
		files = append(files, UploadFile{Name: name, Data: file.Data})
		names = append(names, name)
	}
	return files, names, totalBytes, nil
}

// sanitizeFileName 取文件名基名并做跨平台安全校验。
func sanitizeFileName(osType, raw string) (string, error) {
	name := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	if index := strings.LastIndex(name, "/"); index >= 0 {
		name = name[index+1:]
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("文件名无效：%q", raw)
	}
	if strings.ContainsAny(name, "\x00\r\n") {
		return "", fmt.Errorf("文件名包含非法字符：%q", raw)
	}
	if osType == OSWindows {
		if err := validateWindowsFileName(name); err != nil {
			return "", err
		}
	}
	return name, nil
}

// normalizeTargetDir 按系统规范化目标目录。
func normalizeTargetDir(osType, dir string) (string, error) {
	if osType == OSWindows {
		return normalizeWindowsDir(dir)
	}
	return normalizeLinuxDir(dir)
}

// joinRemotePath 按系统拼接远端完整路径（用于记录展示与 Agent 本机写入）。
func joinRemotePath(osType, dir, name string) string {
	if osType == OSWindows {
		return joinWindowsPath(dir, name)
	}
	return joinLinuxPath(dir, name)
}

// mkdirCommand 按系统生成创建目录命令。
func mkdirCommand(osType, dir string) string {
	if osType == OSWindows {
		return windowsMkdirCommand(dir)
	}
	return linuxMkdirCommand(dir)
}

// uploadToAgent 在单台目标机上执行建目录并上传全部文件。
//
// 目录创建走与执行一致的统一通道（SSH 或 Agent 控制通道）；文件写入走 SFTP
// （SSH 优先，无 SSH 配置时自动降级 Agent 文件通道）。建目录失败时，该机器的
// 全部文件都记为失败并保留原因。
func (s *Service) uploadToAgent(osType string, taskID uint, target TargetAgent, dir string, files []UploadFile) []UploadItem {
	channel := s.resolveChannel(target.ID)
	items := make([]UploadItem, 0, len(files))

	_, exitCode, mkdirErr := s.remote.RunCommandWithExit(target.ID, mkdirCommand(osType, dir), mkdirTimeout)
	if mkdirErr == nil && exitCode != 0 {
		mkdirErr = fmt.Errorf("创建目标目录失败（退出码 %d）", exitCode)
	}
	if mkdirErr != nil {
		now := time.Now()
		for _, file := range files {
			items = append(items, UploadItem{
				TaskID:     taskID,
				AgentID:    target.ID,
				Hostname:   target.Hostname,
				OS:         osType,
				Channel:    channel,
				FileName:   file.Name,
				RemotePath: joinRemotePath(osType, dir, file.Name),
				Size:       int64(len(file.Data)),
				Status:     ItemFailed,
				Error:      "创建目录失败：" + mkdirErr.Error(),
				CreatedAt:  now,
			})
		}
		return items
	}

	for _, file := range files {
		started := time.Now()
		remotePath := joinRemotePath(osType, dir, file.Name)
		// SSH 通道的 Windows 路径需要转换为 OpenSSH SFTP 风格（/C:/...）；
		// Agent 通道使用本机原生路径（os.WriteFile 直接识别 C:\...）。
		transferPath := remotePath
		if osType == OSWindows && channel == ChannelSSH {
			transferPath = windowsSFTPPath(remotePath)
		}
		item := UploadItem{
			TaskID:     taskID,
			AgentID:    target.ID,
			Hostname:   target.Hostname,
			OS:         osType,
			Channel:    channel,
			FileName:   file.Name,
			RemotePath: remotePath,
			Size:       int64(len(file.Data)),
			Status:     ItemSuccess,
			CreatedAt:  started,
		}
		if err := s.remote.SFTPUpload(target.ID, transferPath, bytes.NewReader(file.Data)); err != nil {
			item.Status = ItemFailed
			item.Error = err.Error()
		}
		item.DurationMs = time.Since(started).Milliseconds()
		items = append(items, item)
	}
	return items
}
