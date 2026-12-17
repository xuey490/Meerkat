package batch

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/company/monitor-webserver/internal/remote"
	"github.com/company/monitor-webserver/internal/testutil/pgtest"
)

// newBatchTestService 创建带独立测试 schema 的批量服务，并准备 agents 表。
func newBatchTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db := pgtest.Open(t)
	if err := db.Exec(`CREATE TABLE agents (
		id TEXT PRIMARY KEY,
		hostname TEXT,
		current_ip TEXT,
		os TEXT,
		online_state TEXT
	)`).Error; err != nil {
		t.Fatalf("创建 agents 测试表失败: %v", err)
	}
	if err := db.Exec(`INSERT INTO agents (id, hostname, current_ip, os, online_state) VALUES
		('linux-1', 'linux-node-1', '10.0.0.1', 'linux', 'online'),
		('linux-2', 'linux-node-2', '10.0.0.2', 'linux', 'offline'),
		('win-1', 'win-node-1', '10.0.0.3', 'windows', 'online')`).Error; err != nil {
		t.Fatalf("写入测试 agents 失败: %v", err)
	}
	svc := New(db, remote.New(db, "", "", remote.GuacOptions{}))
	if err := svc.Migrate(); err != nil {
		t.Fatalf("批量表迁移失败: %v", err)
	}
	return svc, db
}

func TestListAgentsFiltersByOS(t *testing.T) {
	svc, _ := newBatchTestService(t)
	linuxAgents, err := svc.ListAgents("linux")
	if err != nil {
		t.Fatalf("ListAgents linux 失败: %v", err)
	}
	if len(linuxAgents) != 2 {
		t.Fatalf("linux 主机数量应为 2，实际 %d", len(linuxAgents))
	}
	windowsAgents, err := svc.ListAgents("windows")
	if err != nil {
		t.Fatalf("ListAgents windows 失败: %v", err)
	}
	if len(windowsAgents) != 1 || windowsAgents[0].ID != "win-1" {
		t.Fatalf("windows 主机列表异常: %+v", windowsAgents)
	}
	if _, err := svc.ListAgents("darwin"); err == nil {
		t.Fatal("非法系统类型应返回错误")
	}
}

func TestUploadRejectsCrossOSAndInvalidInput(t *testing.T) {
	svc, _ := newBatchTestService(t)
	files := []UploadFile{{Name: "demo.txt", Data: []byte("hello")}}

	// Linux 任务选 Windows 机器：拒绝。
	if _, err := svc.Upload(UploadRequest{
		OS: OSLinux, AgentIDs: []string{"win-1"}, TargetDir: "/tmp/demo", Files: files,
	}); err == nil {
		t.Fatal("Linux 任务选择 Windows 主机应被拒绝")
	}
	// Linux 目标目录必须是绝对路径。
	if _, err := svc.Upload(UploadRequest{
		OS: OSLinux, AgentIDs: []string{"linux-1"}, TargetDir: "relative/dir", Files: files,
	}); err == nil {
		t.Fatal("Linux 相对路径应被拒绝")
	}
	// Windows 任务不允许 Linux 机器。
	if _, err := svc.Upload(UploadRequest{
		OS: OSWindows, AgentIDs: []string{"linux-1"}, TargetDir: `C:\demo`, Files: files,
	}); err == nil {
		t.Fatal("Windows 任务选择 Linux 主机应被拒绝")
	}
	// 重名文件拒绝。
	if _, err := svc.Upload(UploadRequest{
		OS: OSLinux, AgentIDs: []string{"linux-1"}, TargetDir: "/tmp/demo",
		Files: []UploadFile{{Name: "a.txt", Data: []byte("1")}, {Name: "a.txt", Data: []byte("2")}},
	}); err == nil {
		t.Fatal("重名文件应被拒绝")
	}
	// 不存在的机器拒绝。
	if _, err := svc.Upload(UploadRequest{
		OS: OSLinux, AgentIDs: []string{"missing"}, TargetDir: "/tmp/demo", Files: files,
	}); err == nil {
		t.Fatal("不存在的服务器应被拒绝")
	}
}

func TestExecRejectsInvalidInput(t *testing.T) {
	svc, _ := newBatchTestService(t)
	if _, err := svc.Exec(ExecRequest{OS: OSLinux, AgentIDs: []string{"linux-1"}, ScriptType: "ruby", Script: "puts 1"}); err == nil {
		t.Fatal("非法脚本类型应被拒绝")
	}
	if _, err := svc.Exec(ExecRequest{OS: OSLinux, AgentIDs: []string{"linux-1"}, ScriptType: ScriptShell, Script: "   "}); err == nil {
		t.Fatal("空脚本应被拒绝")
	}
	if _, err := svc.Exec(ExecRequest{OS: OSWindows, AgentIDs: []string{"linux-1"}, ScriptType: ScriptShell, Script: "dir"}); err == nil {
		t.Fatal("Windows 任务选择 Linux 主机应被拒绝")
	}
}

func TestRecordsQueryDetailAndDelete(t *testing.T) {
	svc, db := newBatchTestService(t)
	now := time.Now()
	finished := now.Add(2 * time.Second)

	upload := UploadTask{
		Operator: "alice", OS: OSLinux, TargetDir: "/opt/demo", FilesJSON: `["a.txt","b.txt"]`,
		FileCount: 2, TotalBytes: 10, Concurrency: 2, Total: 2, SuccessCount: 1, FailedCount: 1,
		Status: StatusPartial, StartedAt: now, FinishedAt: &finished, DurationMs: 2000,
	}
	if err := db.Create(&upload).Error; err != nil {
		t.Fatalf("创建上传记录失败: %v", err)
	}
	uploadItems := []UploadItem{
		{TaskID: upload.ID, AgentID: "linux-1", Hostname: "linux-node-1", OS: OSLinux, Channel: ChannelAgent, FileName: "a.txt", RemotePath: "/opt/demo/a.txt", Size: 5, Status: ItemSuccess, CreatedAt: now},
		{TaskID: upload.ID, AgentID: "linux-2", Hostname: "linux-node-2", OS: OSLinux, Channel: ChannelSSH, FileName: "b.txt", RemotePath: "/opt/demo/b.txt", Size: 5, Status: ItemFailed, Error: "boom", CreatedAt: now},
	}
	if err := db.Create(&uploadItems).Error; err != nil {
		t.Fatalf("创建上传明细失败: %v", err)
	}

	list, total, err := svc.ListUploads(RecordQuery{OS: OSLinux, Keyword: "alice", Page: 1, Size: 10})
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("查询上传记录异常: total=%d len=%d err=%v", total, len(list), err)
	}
	if len(list[0].Files) != 2 || list[0].Files[0] != "a.txt" {
		t.Fatalf("Files 未正确解析: %+v", list[0].Files)
	}
	detail, err := svc.GetUpload(upload.ID)
	if err != nil || len(detail.Items) != 2 {
		t.Fatalf("上传详情异常: err=%v items=%d", err, len(detail.Items))
	}
	if removed, err := svc.DeleteUploads([]uint{upload.ID}); err != nil || removed != 1 {
		t.Fatalf("删除上传记录失败: removed=%d err=%v", removed, err)
	}
	var itemCount int64
	db.Model(&UploadItem{}).Where("task_id = ?", upload.ID).Count(&itemCount)
	if itemCount != 0 {
		t.Fatalf("上传明细应随记录一起删除，剩余 %d", itemCount)
	}
	if _, err := svc.GetUpload(upload.ID); err == nil {
		t.Fatal("删除后查询应返回不存在")
	}

	execTask := ExecTask{
		Operator: "bob", OS: OSWindows, ScriptType: ScriptShell, Script: "Get-Date",
		TimeoutSeconds: 30, Concurrency: 1, Total: 1, SuccessCount: 1,
		Status: StatusSuccess, StartedAt: now, FinishedAt: &finished, DurationMs: 1000,
	}
	if err := db.Create(&execTask).Error; err != nil {
		t.Fatalf("创建执行记录失败: %v", err)
	}
	if err := db.Create(&ExecItem{
		TaskID: execTask.ID, AgentID: "win-1", Hostname: "win-node-1", OS: OSWindows,
		Channel: ChannelAgent, Status: ItemSuccess, ExitCode: 0, Output: "ok", DurationMs: 900, CreatedAt: now,
	}).Error; err != nil {
		t.Fatalf("创建执行明细失败: %v", err)
	}
	execList, execTotal, err := svc.ListExecutions(RecordQuery{OS: OSWindows, Status: StatusSuccess, Page: 1, Size: 10})
	if err != nil || execTotal != 1 || len(execList) != 1 {
		t.Fatalf("查询执行记录异常: total=%d len=%d err=%v", execTotal, len(execList), err)
	}
	execDetail, err := svc.GetExecution(execTask.ID)
	if err != nil || len(execDetail.Items) != 1 || execDetail.Items[0].ExitCode != 0 {
		t.Fatalf("执行详情异常: err=%v", err)
	}
	if removed, err := svc.DeleteExecutions([]uint{execTask.ID}); err != nil || removed != 1 {
		t.Fatalf("删除执行记录失败: removed=%d err=%v", removed, err)
	}
}

func TestMigrateMarksInterruptedRunningTasksFailed(t *testing.T) {
	svc, db := newBatchTestService(t)
	upload := UploadTask{Operator: "ops", OS: OSLinux, Status: StatusRunning, StartedAt: time.Now()}
	execTask := ExecTask{Operator: "ops", OS: OSWindows, ScriptType: ScriptShell, Status: StatusRunning, StartedAt: time.Now()}
	if err := db.Create(&upload).Error; err != nil {
		t.Fatalf("创建上传任务失败: %v", err)
	}
	if err := db.Create(&execTask).Error; err != nil {
		t.Fatalf("创建执行任务失败: %v", err)
	}
	if err := svc.Migrate(); err != nil {
		t.Fatalf("再次迁移失败: %v", err)
	}
	var uploadAfter UploadTask
	var execAfter ExecTask
	db.First(&uploadAfter, upload.ID)
	db.First(&execAfter, execTask.ID)
	if uploadAfter.Status != StatusFailed || uploadAfter.FinishedAt == nil {
		t.Fatalf("中断的上传任务应标记为 failed: %+v", uploadAfter)
	}
	if execAfter.Status != StatusFailed || execAfter.FinishedAt == nil {
		t.Fatalf("中断的执行任务应标记为 failed: %+v", execAfter)
	}
}
