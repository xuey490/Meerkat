package k8s

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// blockingExecutor 让身份与状态读取正常返回，仅阻塞变更命令直到上下文取消。
type blockingExecutor struct {
	fakeExecutor
	started chan struct{}
}

// AgentExecContext 在变更命令上等待取消，模拟请求已断开但接入机命令仍在执行。
func (f *blockingExecutor) AgentExecContext(ctx context.Context, agent, cmd string, _ time.Duration) (string, int, error) {
	if strings.Contains(cmd, "'drain'") {
		close(f.started)
		<-ctx.Done()
		return "", -1, ctx.Err()
	}
	return f.AgentExec(agent, cmd, 0)
}

// RunCommandWithExitContext 禁止变更路径进入 SSH。
func (f *blockingExecutor) RunCommandWithExitContext(context.Context, string, string, time.Duration) (string, int, error) {
	return "", -1, errors.New("mutation must never reach SSH")
}

// TestCloseCancelsRunningTask 检查服务退出会取消正在执行的 drain 任务，并把结果记为 unknown、保留锁。
func TestCloseCancelsRunningTask(t *testing.T) {
	db, mock := mockDB(t)
	expectStart(mock)
	last := ""
	expectStep(mock, "preflight", &last)
	expectStateWrite(mock, "unschedulable=false, 待驱逐 Pod=0", "")
	expectStep(mock, "drain", &last)
	expectFinish(mock, "unknown")
	mock.ExpectExec(`UPDATE "k8s_ops" SET "error"`).
		WithArgs("服务退出；必须核对远端状态", "unknown", sqlmock.AnyArg(), "owner", "pending", "running").
		WillReturnResult(sqlmock.NewResult(0, 0))
	f := &blockingExecutor{started: make(chan struct{})}
	f.run = func(_, _, cmd string) (string, int, error) {
		switch {
		case strings.Contains(cmd, "'kube-system'"):
			return `{"metadata":{"uid":"cluster-uid"}}`, 0, nil
		case strings.Contains(cmd, "'get' 'node' 'worker'"):
			return `{"kind":"Node","metadata":{"name":"worker"},"spec":{"unschedulable":false}}`, 0, nil
		default:
			return `{"kind":"PodList","items":[]}`, 0, nil
		}
	}
	s := New(db, f)
	s.owner = "owner"
	if _, err := s.NodeAction(context.Background(), 1, "worker", "drain", testActor, false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-f.started:
	case <-time.After(time.Second):
		t.Fatal("mutation did not start")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
