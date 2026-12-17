package vncnative

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"image/png"
	"strings"
	"testing"

	"github.com/company/monitor-webserver/internal/rfb"
)

// ---------------------------------------------------------------- Frame

func TestFrameCollectSizedAndRects(t *testing.T) {
	frame := NewFrame()
	if _, ok := frame.Collect(); ok {
		t.Fatal("空帧不应有内容可推")
	}
	frame.Resize(320, 240)
	collected, ok := frame.Collect()
	if !ok || !collected.Sized {
		t.Fatalf("Resize 后应有 sized 标记: ok=%v sized=%v", ok, collected.Sized)
	}
	if len(collected.Rects) != 1 || collected.Rects[0] != (Rect{0, 0, 320, 240}) {
		t.Fatalf("Resize 后应整屏变脏: %v", collected.Rects)
	}
	// 取走后再 Collect 应为空。
	if _, ok := frame.Collect(); ok {
		t.Fatal("Collect 应清空标记")
	}
}

func TestFrameUpdateClipAndCopyRect(t *testing.T) {
	frame := NewFrame()
	frame.Resize(10, 10)
	// 画一个 2x2 红块在 (3,3)：BGRA = [B,G,R,0]。
	red := []byte{0, 0, 255, 0, 0, 0, 255, 0, 0, 0, 255, 0, 0, 0, 255, 0}
	frame.Update(3, 3, 2, 2, red, 8)
	buf, width, height := frame.CopyRectBGRA(Rect{3, 3, 2, 2}, nil)
	if width != 2 || height != 2 {
		t.Fatalf("CopyRectBGRA 尺寸错误: %dx%d", width, height)
	}
	if !bytes.Equal(buf, red) {
		t.Fatalf("BGRA 内容不一致: %v", buf)
	}
	// 越界矩形被裁剪到空。
	_, width, height = frame.CopyRectBGRA(Rect{9, 9, 8, 8}, buf)
	if width != 1 || height != 1 {
		t.Fatalf("越界矩形应被裁剪: %dx%d", width, height)
	}
}

func TestFrameDirtyCollapse(t *testing.T) {
	frame := NewFrame()
	frame.Resize(1000, 1000)
	for i := 0; i < 30; i++ {
		frame.Fill(i*10, 0, 5, 5, 1, 2, 3)
	}
	collected, ok := frame.Collect()
	if !ok {
		t.Fatal("应有脏矩形")
	}
	// 超过 maxDirty(16) 触发折叠；折叠后继续累积属于正常振荡，
	// 不变量是「列表有界」且「并集覆盖全部更新」。
	if len(collected.Rects) > maxDirty {
		t.Fatalf("脏矩形应保持有界: %d", len(collected.Rects))
	}
	union := collected.Rects[0]
	for _, other := range collected.Rects[1:] {
		union = union.Union(other)
	}
	if union.X != 0 || union.Width < 290 || union.Height < 5 {
		t.Fatalf("并集应覆盖全部更新: %v", union)
	}
}

// ---------------------------------------------------------------- Encoder

func TestBGRAToOpaqueRGBA(t *testing.T) {
	in := []byte{10, 20, 30, 0, 40, 50, 60, 0}
	out := bgraToOpaqueRGBA(in, nil)
	want := []byte{30, 20, 10, 255, 60, 50, 40, 255}
	if !bytes.Equal(out, want) {
		t.Fatalf("BGRA→RGBA 转换错误: got %v want %v", out, want)
	}
}

func TestEncoderSmallRectUsesPNG(t *testing.T) {
	frame := NewFrame()
	frame.Resize(32, 32)
	frame.Fill(0, 0, 8, 8, 1, 2, 3)
	enc := newEncoder(frame)
	opcode, args, ok, err := enc.drawInstruction(Rect{0, 0, 8, 8})
	if err != nil || !ok {
		t.Fatalf("编码失败: ok=%v err=%v", ok, err)
	}
	if opcode != "png" {
		t.Fatalf("8x8 小矩形应用 PNG: %s", opcode)
	}
	if args[0] != channelMaskOpaque || args[1] != guacLayerScreen {
		t.Fatalf("channelMask/layer 参数错误: %v", args[:2])
	}
	// 掩码必须是 0xE（source-over）：0xC 会被 guacamole-common-js 映射成 canvas 的
	// "copy"，而 Chromium 的 copy 会清空整块画布，导致每批更新只剩最后一个小矩形
	// （现场表现为整屏发黑、拖动时闪现一块再消失）。
	if args[0] != "14" {
		t.Fatalf("通道掩码必须是 14(source-over)，得到 %q", args[0])
	}
	data, err := base64.StdEncoding.DecodeString(args[4])
	if err != nil {
		t.Fatalf("base64 解码失败: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("PNG 解码失败: %v", err)
	}
	// 抽查 (2,2) 应为 RGB(3,2,1)。
	r, g, b, a := img.At(2, 2).RGBA()
	if r>>8 != 3 || g>>8 != 2 || b>>8 != 1 || a>>8 != 255 {
		t.Fatalf("像素不符: r=%d g=%d b=%d a=%d", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestEncoderLargeRectUsesJPEG(t *testing.T) {
	frame := NewFrame()
	frame.Resize(200, 200)
	frame.Fill(0, 0, 100, 100, 9, 9, 9)
	enc := newEncoder(frame)
	opcode, _, ok, err := enc.drawInstruction(Rect{0, 0, 100, 100})
	if err != nil || !ok {
		t.Fatalf("编码失败: ok=%v err=%v", ok, err)
	}
	if opcode != "jpeg" {
		t.Fatalf("100x100 大矩形应用 JPEG: %s", opcode)
	}
}

func TestClipboardInstructionsChunked(t *testing.T) {
	text := strings.Repeat("甲", 5000) // UTF-8 3 字节/字 → base64 后约 20k 字符
	instructions := clipboardInstructions("7", text)
	if len(instructions) < 3 {
		t.Fatalf("长文本应产生多片 blob: %d", len(instructions))
	}
	if instructions[0].Opcode != "clipboard" || instructions[0].Args[0] != "7" {
		t.Fatalf("第一条应是 clipboard 流开始: %+v", instructions[0])
	}
	var joined string
	for _, ins := range instructions[1:] {
		if ins.Opcode == "blob" {
			joined += ins.Args[1]
		}
	}
	data, err := base64.StdEncoding.DecodeString(joined)
	if err != nil {
		t.Fatalf("base64 拼接解码失败: %v", err)
	}
	if string(data) != text {
		t.Fatalf("剪贴板内容不一致")
	}
	if instructions[len(instructions)-1].Opcode != "end" {
		t.Fatalf("最后一条应是 end")
	}
}

// ---------------------------------------------------------------- Session / 输入翻译

// fakeTransport 记录所有输入调用。
type fakeTransport struct {
	pointers []string
	keys     []string
	clip     string
	quality  string
}

func (f *fakeTransport) SendPointer(x, y int, buttons uint8) error {
	f.pointers = append(f.pointers, string(rune('0'+x))+","+string(rune('0'+y))+","+string(rune('0'+buttons)))
	return nil
}

func (f *fakeTransport) SendKey(keysym uint32, down bool) error {
	state := "0"
	if down {
		state = "1"
	}
	f.keys = append(f.keys, strconvItoaTest(keysym)+"="+state)
	return nil
}

func (f *fakeTransport) SendClipboard(text string) error {
	f.clip = text
	return nil
}

func (f *fakeTransport) SetQuality(format rfb.PixelFormat, encodings []int32) error {
	first := int32(0)
	if len(encodings) > 0 {
		first = encodings[0]
	}
	f.quality = fmt.Sprintf("format=%d firstEnc=%d", format, first)
	return nil
}

func (f *fakeTransport) Close() error { return nil }

func strconvItoaTest(v uint32) string {
	return base64.StdEncoding.EncodeToString([]byte{byte(v)})
}

func TestMouseWheelEdgeDetection(t *testing.T) {
	fake := &fakeTransport{}
	s := newSession(fake)
	ack := make(chan struct{}, 1)
	// 滚轮上滚：buttons=8 → 应发 press(8|0)+release(0)，共 2 条 pointer。
	if err := s.handleInput(ClientInstruction{Opcode: "mouse", Args: []string{"5", "6", "8"}}, ack); err != nil {
		t.Fatal(err)
	}
	if len(fake.pointers) != 2 {
		t.Fatalf("滚轮按下沿应发 press+release 两条: %d", len(fake.pointers))
	}
	// 停留（同状态重复上报）不应再发。
	if err := s.handleInput(ClientInstruction{Opcode: "mouse", Args: []string{"5", "6", "8"}}, ack); err != nil {
		t.Fatal(err)
	}
	if len(fake.pointers) != 2 {
		t.Fatalf("同状态重复上报不应再发滚轮: %d", len(fake.pointers))
	}
	// 松开（buttons=0）不发滚轮。
	if err := s.handleInput(ClientInstruction{Opcode: "mouse", Args: []string{"5", "6", "0"}}, ack); err != nil {
		t.Fatal(err)
	}
	if len(fake.pointers) != 3 {
		t.Fatalf("松开只应发一条稳态: %d", len(fake.pointers))
	}
}

func TestMouseLeftButtonSteady(t *testing.T) {
	fake := &fakeTransport{}
	s := newSession(fake)
	ack := make(chan struct{}, 1)
	// 按下左键（1）→ 一条 press；松开 → 一条 release。无滚轮额外事件。
	_ = s.handleInput(ClientInstruction{Opcode: "mouse", Args: []string{"1", "2", "1"}}, ack)
	_ = s.handleInput(ClientInstruction{Opcode: "mouse", Args: []string{"1", "2", "0"}}, ack)
	if len(fake.pointers) != 2 {
		t.Fatalf("左键按下/松开各一条: %d", len(fake.pointers))
	}
}

func TestKeyInput(t *testing.T) {
	fake := &fakeTransport{}
	s := newSession(fake)
	ack := make(chan struct{}, 1)
	// keysym 65 (A) 按下与抬起。
	if err := s.handleInput(ClientInstruction{Opcode: "key", Args: []string{"65", "1"}}, ack); err != nil {
		t.Fatal(err)
	}
	if err := s.handleInput(ClientInstruction{Opcode: "key", Args: []string{"65", "0"}}, ack); err != nil {
		t.Fatal(err)
	}
	if len(fake.keys) != 2 {
		t.Fatalf("应有两条按键: %d", len(fake.keys))
	}
}

func TestClipboardStreamToServer(t *testing.T) {
	fake := &fakeTransport{}
	s := newSession(fake)
	ack := make(chan struct{}, 1)
	payload := base64.StdEncoding.EncodeToString([]byte("你好 monitor"))
	_ = s.handleInput(ClientInstruction{Opcode: "clipboard", Args: []string{"3", "text/plain"}}, ack)
	_ = s.handleInput(ClientInstruction{Opcode: "blob", Args: []string{"3", payload[:4]}}, ack)
	_ = s.handleInput(ClientInstruction{Opcode: "blob", Args: []string{"3", payload[4:]}}, ack)
	if err := s.handleInput(ClientInstruction{Opcode: "end", Args: []string{"3"}}, ack); err != nil {
		t.Fatal(err)
	}
	if fake.clip != "你好 monitor" {
		t.Fatalf("剪贴板内容不一致: %q", fake.clip)
	}
}

func TestSyncAckSignal(t *testing.T) {
	fake := &fakeTransport{}
	s := newSession(fake)
	ack := make(chan struct{}, 1)
	if err := s.handleInput(ClientInstruction{Opcode: "sync", Args: []string{"123"}}, ack); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ack:
	default:
		t.Fatal("sync 指令应触发 ack 信号")
	}
}

func TestQualityInstruction(t *testing.T) {
	fake := &fakeTransport{}
	s := newSession(fake)
	ack := make(chan struct{}, 1)

	// 16 位色 + ZRLE：SetQuality 应收到 Pixel16(=1) 与 ZRLE(=16) 编码。
	if err := s.handleInput(ClientInstruction{Opcode: "quality", Args: []string{"16", "zrle"}}, ack); err != nil {
		t.Fatal(err)
	}
	if fake.quality != "format=1 firstEnc=16" {
		t.Fatalf("16/zrle 的画质切换不符: %q", fake.quality)
	}

	// 8 位色 + Raw。
	if err := s.handleInput(ClientInstruction{Opcode: "quality", Args: []string{"8", "raw"}}, ack); err != nil {
		t.Fatal(err)
	}
	if fake.quality != "format=2 firstEnc=0" {
		t.Fatalf("8/raw 的画质切换不符: %q", fake.quality)
	}

	// 非法值按默认处理（32/auto）。
	if err := s.handleInput(ClientInstruction{Opcode: "quality", Args: []string{"999", "bogus"}}, ack); err != nil {
		t.Fatal(err)
	}
	if fake.quality != "format=0 firstEnc=0" {
		t.Fatalf("非法画质参数应回退默认: %q", fake.quality)
	}

	// 参数不足：静默忽略。
	if err := s.handleInput(ClientInstruction{Opcode: "quality", Args: []string{"32"}}, ack); err != nil {
		t.Fatal(err)
	}
}

// ---------------------------------------------------------------- Pins

func TestHostPinsTOFU(t *testing.T) {
	path := t.TempDir() + "/pins.json"
	pins := LoadHostPins(path)
	key1 := []byte("server-key-v1")
	key2 := []byte("server-key-v2")

	if err := pins.Verify("h1:5900", key1); err != nil {
		t.Fatalf("首次连接应放行: %v", err)
	}
	if err := pins.Verify("h1:5900", key1); err != nil {
		t.Fatalf("同密钥应放行: %v", err)
	}
	if err := pins.Verify("h1:5900", key2); ErrPinnedKeyMismatch == nil || err == nil {
		t.Fatalf("密钥变化应拒绝: %v", err)
	}
	// 持久化验证：重新加载后仍拒绝新密钥、放行旧密钥。
	reloaded := LoadHostPins(path)
	if err := reloaded.Verify("h1:5900", key1); err != nil {
		t.Fatalf("重载后同密钥应放行: %v", err)
	}
	if err := reloaded.Verify("h1:5900", key2); err == nil {
		t.Fatal("重载后密钥变化应拒绝")
	}
	// 不同主机互不影响。
	if err := pins.Verify("h2:5902", key2); err != nil {
		t.Fatalf("另一台主机首次连接应放行: %v", err)
	}
}

// zlibUnused 防止 compress/zlib 依赖在重构时被误删（ZRLE 解码路径在 rfb 包内）。
var _ = zlib.NewReader
