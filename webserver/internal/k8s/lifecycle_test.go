package k8s

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// TestCloseCancelsForegroundMutation 检查请求仍连接时，服务退出也能取消同步 drain 等操作。
func TestCloseCancelsForegroundMutation(t *testing.T) {
	db, mock := mockDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "k8s_clusters".*FOR UPDATE`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "access_agent_id"}).AddRow(1, "access"))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "k8s_ops"`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`INSERT INTO "k8s_ops"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	mock.ExpectCommit()
	mock.ExpectExec(`UPDATE "k8s_ops" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "k8s_ops" SET`).WillReturnResult(sqlmock.NewResult(0, 0))
	s := New(db, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		finished <- s.mutation(ctx, 1, "drain", func(execCtx context.Context, _ *Cluster) error {
			close(started)
			<-execCtx.Done()
			return ErrUncertain
		})
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("mutation did not start")
	}
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not cancel foreground mutation")
	}
	if err := <-finished; !errors.Is(err, ErrUncertain) {
		t.Fatalf("mutation lost uncertain result: %v", err)
	}
}
