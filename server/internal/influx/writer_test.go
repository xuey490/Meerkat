package influx

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/influxdata/influxdb-client-go/v2/api/write"
)

func gzipBytes(t *testing.T, data string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write([]byte(data)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// TestDecodeLineProtocolGzipContract 验证 P1-5 契约：按 magic bytes 自适应，
// gzip payload 解压、未压缩 payload 原样返回（当前 Agent 实际发送未压缩文本）。
func TestDecodeLineProtocolGzipContract(t *testing.T) {
	const line = `cpu,host=a usage=0.5 1700000000000000000`

	compressed := gzipBytes(t, line)
	decoded, err := DecodeLineProtocol(compressed)
	if err != nil {
		t.Fatalf("decode gzip payload: %v", err)
	}
	if decoded != line {
		t.Fatalf("decoded = %q, want %q", decoded, line)
	}

	plain, err := DecodeLineProtocol([]byte(line + "\n"))
	if err != nil {
		t.Fatalf("decode plain payload: %v", err)
	}
	if plain != line {
		t.Fatalf("plain = %q, want trimmed %q", plain, line)
	}

	// gzip magic bytes 但内容损坏 → 报错而不是把坏数据写进 InfluxDB。
	corrupt := []byte{0x1f, 0x8b, 0x00, 0x01, 0x02}
	if _, err := DecodeLineProtocol(corrupt); err == nil {
		t.Fatal("corrupt gzip payload should error")
	}

	// 少于 2 字节 / 空数据：不算 gzip，原样返回。
	if got, err := DecodeLineProtocol([]byte("x")); err != nil || got != "x" {
		t.Fatalf("tiny payload = %q err=%v", got, err)
	}
	if got, err := DecodeLineProtocol(nil); err != nil || got != "" {
		t.Fatalf("nil payload = %q err=%v", got, err)
	}
}

func TestIsGzip(t *testing.T) {
	if isGzip(nil) || isGzip([]byte{0x1f}) || isGzip([]byte{0x1f, 0x00}) {
		t.Fatal("non-gzip prefixes must not be detected as gzip")
	}
	if !isGzip([]byte{0x1f, 0x8b}) || !isGzip(gzipBytes(t, "data")) {
		t.Fatal("gzip magic bytes not detected")
	}
}

// stubWriteAPI 拦截 WriteRecord 调用，验证批量写一批只发一次调用（一次 HTTP）。
type stubWriteAPI struct {
	calls   int
	lines   []string
	failErr error
}

func (s *stubWriteAPI) WriteRecord(_ context.Context, line ...string) error {
	s.calls++
	s.lines = append(s.lines, line...)
	return s.failErr
}

func (s *stubWriteAPI) WritePoint(_ context.Context, _ ...*write.Point) error { return s.failErr }
func (s *stubWriteAPI) EnableBatching()                                       {}
func (s *stubWriteAPI) Flush(_ context.Context) error                         { return s.failErr }

// TestWriteLinesSingleHTTPCall 验证 P1-3：N 行合并为一次 WriteRecord 调用
// （influxdb-client-go 对变参 WriteRecord 做单次 batch POST）。
func TestWriteLinesSingleHTTPCall(t *testing.T) {
	stub := &stubWriteAPI{}
	writer := &Writer{org: "o", bucket: "b", writeAPIOverride: stub}
	lines := []string{
		`cpu,host=a usage=0.5 1700000000000000000`,
		`cpu,host=b usage=0.7 1700000000000000000`,
		`mem,host=c used=100 1700000000000000000`,
	}
	if err := writer.WriteLines(context.Background(), lines); err != nil {
		t.Fatal(err)
	}
	if stub.calls != 1 {
		t.Fatalf("WriteRecord calls = %d, want 1 (一批一次 HTTP)", stub.calls)
	}
	if len(stub.lines) != 3 {
		t.Fatalf("recorded lines = %d, want 3", len(stub.lines))
	}
	if strings.Count(strings.Join(stub.lines, "\n"), "\n") != 2 {
		t.Fatalf("lines should be joined verbatim, got %v", stub.lines)
	}

	// 空批不发起调用。
	if err := writer.WriteLines(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if stub.calls != 1 {
		t.Fatalf("empty batch must not write, calls = %d", stub.calls)
	}

	// 失败错误透出（metricwriter 依赖错误文本判断永久/临时）。
	stub.failErr = errors.New("field type conflict")
	if err := writer.WriteLines(context.Background(), lines); err == nil ||
		!strings.Contains(err.Error(), "field type conflict") {
		t.Fatalf("write error should propagate, got %v", err)
	}
}

// TestWriteLineProtocolDecodesBeforeWrite 验证单条写入口也走 gzip 自适应解码。
func TestWriteLineProtocolDecodesBeforeWrite(t *testing.T) {
	stub := &stubWriteAPI{}
	writer := &Writer{org: "o", bucket: "b", writeAPIOverride: stub}
	const line = `cpu,host=a usage=0.5 1700000000000000000`
	if err := writer.WriteLineProtocol(context.Background(), gzipBytes(t, line)); err != nil {
		t.Fatal(err)
	}
	if stub.calls != 1 || len(stub.lines) != 1 || stub.lines[0] != line {
		t.Fatalf("calls=%d lines=%v, want decoded %q", stub.calls, stub.lines, line)
	}
	if err := writer.WriteLineProtocol(context.Background(), []byte("   \n")); err == nil {
		t.Fatal("empty payload should error")
	}
}
