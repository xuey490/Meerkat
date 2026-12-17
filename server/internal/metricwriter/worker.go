package metricwriter

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"monitor-server/internal/influx"
	"monitor-server/internal/state"
)

type metricEvent struct {
	AgentID  string `json:"agent_id"`
	Sequence uint64 `json:"sequence"`
	Payload  []byte `json:"payload"`
}

// decodedEvent 是一个已通过外层 JSON 解码、待写 InfluxDB 的 outbox 事件。
type decodedEvent struct {
	id      uint
	payload []byte
}

// lineWriter 抽象 InfluxDB 写入（*influx.Writer 满足该接口），
// 便于测试时替换为桩实现。
type lineWriter interface {
	WriteLineProtocol(ctx context.Context, payload []byte) error
	WriteLines(ctx context.Context, lines []string) error
}

type Worker struct {
	store  *state.Store
	writer lineWriter
	logger *slog.Logger
}

func New(store *state.Store, writer *influx.Writer, logger *slog.Logger) *Worker {
	return &Worker{store: store, writer: writer, logger: logger}
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.consume(ctx)
		}
	}
}

// consume 一轮消费：claim 100 条 outbox 事件，合并为一次 InfluxDB 写入
// （P1-3：旧实现每批 100 条就是 100 次 HTTP）。
//
// 语义与旧版保持一致（按事件粒度）：
//   - 事件 payload JSON 解码失败 → 确认丢弃（毒丸不入库）；
//   - 整批写入成功 → 全部确认；
//   - 整批写入遇到临时错误（网络/5xx）→ 整批 ReleaseEvents（5s 退避重试）；
//   - 整批写入遇到永久错误（schema 冲突 / 422，重试不可能成功）→ 无法从
//     整批错误定位坏行，退化为逐事件写入定位毒丸事件：毒丸确认丢弃，
//     好事件照常确认，其余临时错误按事件释放重试。该退化路径每个事件
//     一次 HTTP，仅在出现永久错误时发生（罕见）。
func (w *Worker) consume(ctx context.Context) {
	events, err := w.store.ClaimEvents("metrics", 100)
	if err != nil {
		w.logger.Error("claim metric events", "error", err)
		return
	}
	if len(events) == 0 {
		return
	}
	acked := make([]uint, 0, len(events))
	batch := make([]decodedEvent, 0, len(events))
	lines := make([]string, 0, len(events))
	for _, event := range events {
		var payload metricEvent
		if err := json.Unmarshal([]byte(event.PayloadJSON), &payload); err != nil {
			w.logger.Error("decode metric event", "event_id", event.ID, "error", err)
			acked = append(acked, event.ID)
			continue
		}
		// P1-5 gzip 契约：payload 可能是 gzip 压缩或未压缩的 line protocol，
		// 解码失败（如损坏的 gzip）属于永久错误，确认丢弃避免无限重试。
		line, err := influx.DecodeLineProtocol(payload.Payload)
		if err != nil {
			w.logger.Error("decode metric payload", "event_id", event.ID, "error", err)
			acked = append(acked, event.ID)
			continue
		}
		if line == "" {
			w.logger.Warn("drop empty metric payload", "event_id", event.ID)
			acked = append(acked, event.ID)
			continue
		}
		batch = append(batch, decodedEvent{id: event.ID, payload: payload.Payload})
		lines = append(lines, line)
	}
	if len(batch) == 0 {
		if err := w.store.AckEvents(acked); err != nil {
			w.logger.Error("ack metric events", "error", err)
		}
		return
	}
	if err := w.writer.WriteLines(ctx, lines); err != nil {
		if isPermanentWriteError(err) {
			w.logger.Warn("metric batch permanently rejected, settling per event",
				"count", len(batch), "error", err)
			acked = append(acked, w.settleIndividually(ctx, batch)...)
		} else {
			// 临时错误：整批释放退避重试，与旧版 ReleaseEvents 语义一致。
			w.logger.Warn("write metric batch", "count", len(batch), "error", err)
			if err := w.store.ReleaseEvents(idsOf(batch)); err != nil {
				w.logger.Error("release metric events", "error", err)
			}
		}
	} else {
		acked = append(acked, idsOf(batch)...)
	}
	if err := w.store.AckEvents(acked); err != nil {
		w.logger.Error("ack metric events", "error", err)
	}
}

// settleIndividually 整批被永久拒绝后按事件逐条写入，定位毒丸事件：
// 毒丸（永久错误）确认丢弃，好事件照常确认，临时错误按事件释放重试。
func (w *Worker) settleIndividually(ctx context.Context, batch []decodedEvent) (acked []uint) {
	for _, item := range batch {
		if err := w.writer.WriteLineProtocol(ctx, item.payload); err != nil {
			if isPermanentWriteError(err) {
				// 毒丸事件：重试不可能成功，确认丢弃，避免阻塞新指标。
				w.logger.Warn("drop poison metric event", "event_id", item.id, "error", err)
			} else {
				w.logger.Warn("write metric event", "event_id", item.id, "error", err)
				if err := w.store.ReleaseEvents([]uint{item.id}); err != nil {
					w.logger.Error("release metric event", "event_id", item.id, "error", err)
				}
				continue
			}
		}
		acked = append(acked, item.id)
	}
	return acked
}

func idsOf(batch []decodedEvent) []uint {
	ids := make([]uint, len(batch))
	for i := range batch {
		ids[i] = batch[i].id
	}
	return ids
}

func isPermanentWriteError(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "field type conflict") ||
		strings.Contains(message, "unprocessable entity")
}
