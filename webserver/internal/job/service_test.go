package job

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/company/monitor-webserver/internal/testutil/pgtest"
)

// 执行日志必须真的落库：job_message 是 varchar(500)，超长或被切断多字节字符的值会被
// PostgreSQL 拒绝（22001 / 22021），而写入错误此前被忽略——AI 任务的日志一条都没留下。
func TestExecuteWritesJobLogWithinColumnWidths(t *testing.T) {
	db := pgtest.Open(t)
	svc := New(db, db, "", "", "", "", t.TempDir(), PostgresConfig{})
	if err := svc.Migrate(); err != nil {
		t.Fatal(err)
	}
	// 1400 个汉字（4200 字节），远超 job_message 的 500 字符列宽。
	long := strings.Repeat("巡检结论正常；", 200)
	// 4900 个汉字，超过 exception_info 的 2000 字符列宽。
	longReason := strings.Repeat("失败原因说明；", 700)
	svc.taskRegistry["probeLong"] = func(context.Context, *Service) (string, error) { return long, nil }
	svc.taskRegistry["probeFails"] = func(context.Context, *Service) (string, error) { return "", errors.New(longReason) }

	svc.execute(Job{Name: "成功任务", Group: "DEFAULT", InvokeTarget: "probeLong"}, "test")
	svc.execute(Job{Name: "失败任务", Group: "DEFAULT", InvokeTarget: "probeFails"}, "test")

	var rows []JobLog
	if err := db.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("应写入两条执行日志, got %d", len(rows))
	}
	success, failure := rows[0], rows[1]
	if success.Status != "0" || !utf8.ValidString(success.JobMessage) ||
		utf8.RuneCountInString(success.JobMessage) > jobLogMessageMaxRunes || !strings.HasSuffix(success.JobMessage, "…") {
		t.Fatalf("成功日志未按列宽安全截断: status=%s runes=%d valid=%v", success.Status,
			utf8.RuneCountInString(success.JobMessage), utf8.ValidString(success.JobMessage))
	}
	if failure.Status != "1" || !strings.Contains(failure.JobMessage, "执行失败: ") ||
		!utf8.ValidString(failure.ExceptionInfo) || !strings.HasSuffix(failure.ExceptionInfo, "…") ||
		utf8.RuneCountInString(failure.ExceptionInfo) > jobLogExceptionMaxRunes {
		t.Fatalf("失败日志的异常信息未按列宽安全截断: status=%s runes=%d valid=%v", failure.Status,
			utf8.RuneCountInString(failure.ExceptionInfo), utf8.ValidString(failure.ExceptionInfo))
	}
}
