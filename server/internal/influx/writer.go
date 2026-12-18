package influx

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"strings"

	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	"github.com/influxdata/influxdb-client-go/v2/api"

	"monitor-server/internal/config"
)

type Writer struct {
	client influxdb2.Client
	org    string
	bucket string
	// writeAPIOverride 允许测试注入 api.WriteAPIBlocking 桩（nil 时走 client）。
	writeAPIOverride api.WriteAPIBlocking
}

func New(cfg config.InfluxConfig) *Writer {
	return &Writer{
		client: influxdb2.NewClient(cfg.URL, cfg.Token),
		org:    cfg.Organization,
		bucket: cfg.Bucket,
	}
}

func (w *Writer) Close() {
	w.client.Close()
}

func (w *Writer) writeAPI() api.WriteAPIBlocking {
	if w.writeAPIOverride != nil {
		return w.writeAPIOverride
	}
	return w.client.WriteAPIBlocking(w.org, w.bucket)
}

// DecodeLineProtocol 把 Agent 上报的指标 payload 归一为 InfluxDB line protocol
// 字符串（P1-5 gzip 契约，防御式处理）。
//
// 契约说明：proto 字段 gzip_line_protocol 暗示内容是 gzip 压缩的 line
// protocol，但当前 Agent 实际发送未压缩文本。服务端不做硬性假设，按
// magic bytes（0x1f 0x8b）自适应：gzip 开头的 payload 先解压再写，其余
// 原样使用。这样旧客户端（未压缩）与未来启用压缩的客户端都能正确入库。
func DecodeLineProtocol(payload []byte) (string, error) {
	if isGzip(payload) {
		reader, err := gzip.NewReader(bytes.NewReader(payload))
		if err != nil {
			return "", fmt.Errorf("decompress gzip metric payload: %w", err)
		}
		defer reader.Close()
		decompressed, err := io.ReadAll(reader)
		if err != nil {
			return "", fmt.Errorf("decompress gzip metric payload: %w", err)
		}
		payload = decompressed
	}
	return strings.TrimSpace(string(payload)), nil
}

// isGzip 检测 payload 是否以 gzip magic bytes（0x1f 0x8b）开头。
func isGzip(payload []byte) bool {
	return len(payload) >= 2 && payload[0] == 0x1f && payload[1] == 0x8b
}

// WriteLineProtocol 写入单个 line protocol payload（一次 HTTP 调用）。
func (w *Writer) WriteLineProtocol(ctx context.Context, payload []byte) error {
	record, err := DecodeLineProtocol(payload)
	if err != nil {
		return err
	}
	if record == "" {
		return fmt.Errorf("empty line protocol payload")
	}
	if err := w.writeAPI().WriteRecord(ctx, record); err != nil {
		return fmt.Errorf("write InfluxDB metrics: %w", err)
	}
	return nil
}

// WriteLines 把一批已解码的 line protocol 行合并为一次 InfluxDB 写入（P1-3）：
// WriteAPIBlocking.WriteRecord(ctx, lines...) 把各行以 "\n" 连成一个 batch、
// 单次 HTTP POST 发出——旧实现逐条 WriteRecord，100 条一批就是 100 次 HTTP。
func (w *Writer) WriteLines(ctx context.Context, lines []string) error {
	if len(lines) == 0 {
		return nil
	}
	if err := w.writeAPI().WriteRecord(ctx, lines...); err != nil {
		return fmt.Errorf("write InfluxDB metrics batch: %w", err)
	}
	return nil
}
