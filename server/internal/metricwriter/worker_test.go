package metricwriter

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"monitor-server/internal/config"
	"monitor-server/internal/state"
	"monitor-server/internal/testutil/pgtest"
)

// stubWriter 记录批量/单条写调用，按行内容与脚本决定返回错误。
type stubWriter struct {
	// batchErr 是 WriteLines 固定返回的错误（nil 表示成功）。
	batchErr error
	// poisonMarkers：单条写时 payload 包含任一标记 → 返回永久错误。
	poisonMarkers []string
	batchCalls    int
	batchLines    []string
	singleCalls   []string
}

func (s *stubWriter) WriteLineProtocol(_ context.Context, payload []byte) error {
	line := string(payload)
	for _, marker := range s.poisonMarkers {
		if strings.Contains(line, marker) {
			s.singleCalls = append(s.singleCalls, line)
			return errors.New("unable to parse points: field type conflict")
		}
	}
	s.singleCalls = append(s.singleCalls, line)
	return nil
}

func (s *stubWriter) WriteLines(_ context.Context, lines []string) error {
	s.batchCalls++
	s.batchLines = append(s.batchLines, lines...)
	return s.batchErr
}

// newTestWorker 构造绑定独立 schema 的 Worker（无 COLLECTOR_TEST_PG_DSN 时跳过）。
func newTestWorker(t *testing.T, writer *stubWriter) (*Worker, *gorm.DB) {
	t.Helper()
	db := pgtest.Open(t)
	if err := db.AutoMigrate(&state.OutboxEvent{}); err != nil {
		t.Fatalf("migrate test schema: %v", err)
	}
	store := state.NewStore(db, config.OutboxConfig{})
	return &Worker{store: store, writer: writer, logger: slog.Default()}, db
}

func publishMetricEvent(t *testing.T, db *gorm.DB, line string) {
	t.Helper()
	payload, err := json.Marshal(metricEvent{AgentID: "agent-1", Sequence: 1, Payload: []byte(line)})
	if err != nil {
		t.Fatal(err)
	}
	event := state.OutboxEvent{Topic: "metrics", Key: "agent-1", PayloadJSON: string(payload)}
	if err := db.Create(&event).Error; err != nil {
		t.Fatal(err)
	}
}

func outboxRemaining(t *testing.T, db *gorm.DB) []state.OutboxEvent {
	t.Helper()
	var events []state.OutboxEvent
	if err := db.Order("id").Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	return events
}

// TestConsumeBatchSuccessAcksAll 验证 P1-3 主路径：一批事件只调用一次批量写
// （一次 HTTP），成功后全部确认删除。
func TestConsumeBatchSuccessAcksAll(t *testing.T) {
	writer := &stubWriter{}
	worker, db := newTestWorker(t, writer)
	publishMetricEvent(t, db, `cpu,host=a usage=0.5 1700000000000000000`)
	publishMetricEvent(t, db, `cpu,host=b usage=0.7 1700000000000000000`)

	worker.consume(context.Background())

	if writer.batchCalls != 1 {
		t.Fatalf("batch calls = %d, want 1", writer.batchCalls)
	}
	if len(writer.batchLines) != 2 {
		t.Fatalf("batch lines = %d, want 2", len(writer.batchLines))
	}
	if remaining := outboxRemaining(t, db); len(remaining) != 0 {
		t.Fatalf("outbox has %d events after successful batch, want 0", len(remaining))
	}
}

// TestConsumeGzipPayloadDecoded 验证 gzip 契约贯通 worker：gzip payload
// 解压后进入批量写。
func TestConsumeGzipPayloadDecoded(t *testing.T) {
	writer := &stubWriter{}
	worker, db := newTestWorker(t, writer)
	const line = `cpu,host=gz usage=0.9 1700000000000000000`
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	if _, err := gzipWriter.Write([]byte(line)); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	publishMetricEvent(t, db, string(buffer.Bytes()))

	worker.consume(context.Background())

	if len(writer.batchLines) != 1 || writer.batchLines[0] != line {
		t.Fatalf("batch lines = %v, want decoded %q", writer.batchLines, line)
	}
	if remaining := outboxRemaining(t, db); len(remaining) != 0 {
		t.Fatalf("outbox has %d events, want 0", len(remaining))
	}
}

// TestConsumePermanentErrorDropsPoisonOnly 验证整批永久错误时的退化路径：
// 按事件逐条重试定位毒丸，毒丸确认丢弃、好事件照常确认。
func TestConsumePermanentErrorDropsPoisonOnly(t *testing.T) {
	writer := &stubWriter{
		batchErr:      errors.New("unable to parse points: field type conflict"),
		poisonMarkers: []string{"poison"},
	}
	worker, db := newTestWorker(t, writer)
	publishMetricEvent(t, db, `good,host=a usage=0.5 1700000000000000000`)
	publishMetricEvent(t, db, `poison,host=b usage=0.7 1700000000000000000`)

	worker.consume(context.Background())

	if writer.batchCalls != 1 {
		t.Fatalf("batch calls = %d, want 1", writer.batchCalls)
	}
	if len(writer.singleCalls) != 2 {
		t.Fatalf("single calls = %d, want 2 (整批永久错误应逐条定位毒丸)", len(writer.singleCalls))
	}
	if remaining := outboxRemaining(t, db); len(remaining) != 0 {
		t.Fatalf("outbox has %d events after per-event settle, want 0 (毒丸丢弃,好事件确认)", len(remaining))
	}
}

// TestConsumeTransientErrorReleasesWholeBatch 验证临时错误：整批释放，
// claimed_at 清空 + available_at 退避，事件不丢。
func TestConsumeTransientErrorReleasesWholeBatch(t *testing.T) {
	writer := &stubWriter{batchErr: errors.New("connection refused")}
	worker, db := newTestWorker(t, writer)
	publishMetricEvent(t, db, `cpu,host=a usage=0.5 1700000000000000000`)
	publishMetricEvent(t, db, `cpu,host=b usage=0.7 1700000000000000000`)

	worker.consume(context.Background())

	if writer.batchCalls != 1 || len(writer.singleCalls) != 0 {
		t.Fatalf("batch calls=%d single calls=%d, want 1/0 (临时错误不得触发逐条重试)", writer.batchCalls, len(writer.singleCalls))
	}
	remaining := outboxRemaining(t, db)
	if len(remaining) != 2 {
		t.Fatalf("outbox has %d events after transient failure, want 2 (整批保留重试)", len(remaining))
	}
	for _, event := range remaining {
		if event.ClaimedAt != nil {
			t.Fatalf("event %d claimed_at should be nil after release", event.ID)
		}
		if delta := time.Until(event.AvailableAt); delta < 3*time.Second || delta > 7*time.Second {
			t.Fatalf("event %d available_at delta = %v, want ~5s backoff", event.ID, delta)
		}
	}
}
