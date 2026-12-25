package remote

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestAgentOSContext 验证目标 OS 来源于资产元数据，缺失资产不猜测 Linux，取消保留错误链。
func TestAgentOSContext(t *testing.T) {
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		mock.ExpectClose()
		if err := raw.Close(); err != nil {
			t.Error(err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
	}()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{
		DisableAutomaticPing: true, Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{db: db}
	mock.ExpectQuery(`SELECT "os" FROM "agents"`).
		WillReturnRows(sqlmock.NewRows([]string{"os"}).AddRow(" Windows "))
	if got, err := s.AgentOSContext(context.Background(), "desktop"); err != nil || got != "windows" {
		t.Fatalf("Windows metadata: os=%s err=%v", got, err)
	}
	mock.ExpectQuery(`SELECT "os" FROM "agents"`).WillReturnRows(sqlmock.NewRows([]string{"os"}))
	if _, err := s.AgentOSContext(context.Background(), "missing"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing asset was guessed: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.AgentOSContext(ctx, "desktop"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}
