package rdpnative

import (
	"bytes"
	"encoding/base64"
	"image/jpeg"
	"image/png"
	"testing"
)

// TestDrawBandSmallPNG 验证小块编码为 PNG 且带正确的通道掩码与坐标。
func TestDrawBandSmallPNG(t *testing.T) {
	enc := &encoder{}
	pix := make([]byte, 10*10*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = 0x10, 0x20, 0x30, 0xFF
	}
	opcode, args, ok, err := enc.drawBand(7, 9, 10, 10, pix, 10*4)
	if err != nil || !ok {
		t.Fatalf("drawBand 失败: ok=%v err=%v", ok, err)
	}
	if opcode != "png" {
		t.Fatalf("10x10 应用 PNG, got %s", opcode)
	}
	if args[0] != channelMaskOpaque || args[1] != guacLayerScreen || args[2] != "7" || args[3] != "9" {
		t.Fatalf("args = %+v", args[:4])
	}
	raw, err := base64.StdEncoding.DecodeString(args[4])
	if err != nil {
		t.Fatalf("payload 不是合法 base64: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("payload 不是合法 PNG: %v", err)
	}
}

// TestDrawBandLargeJPEG 验证大块编码为 JPEG。
func TestDrawBandLargeJPEG(t *testing.T) {
	enc := &encoder{}
	w, h := 200, 100 // 20000 px ≥ 64*64
	pix := make([]byte, w*h*4)
	opcode, args, ok, err := enc.drawBand(0, 0, w, h, pix, w*4)
	if err != nil || !ok {
		t.Fatalf("drawBand 失败: ok=%v err=%v", ok, err)
	}
	if opcode != "jpeg" {
		t.Fatalf("200x100 应用 JPEG, got %s", opcode)
	}
	raw, err := base64.StdEncoding.DecodeString(args[4])
	if err != nil {
		t.Fatalf("payload 不是合法 base64: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("payload 不是合法 JPEG: %v", err)
	}
}

// TestBGRAToOpaqueRGBA 验证带行间距的 BGRA → RGBA 转换与通道顺序。
func TestBGRAToOpaqueRGBA(t *testing.T) {
	// 两行、每行有效 2 像素，stride 按 3 像素给（每行行尾有 4 字节行距垃圾，
	// 不得泄漏进输出）。
	bgra := []byte{
		0x10, 0x20, 0x30, 0x00, 0x40, 0x50, 0x60, 0x00, 1, 2, 3, 4,
		0x70, 0x80, 0x90, 0x00, 0xA0, 0xB0, 0xC0, 0x00, 5, 6, 7, 8,
	}
	got := bgraToOpaqueRGBA(bgra, 12, 2, 2, nil)
	want := []byte{
		0x30, 0x20, 0x10, 0xFF, 0x60, 0x50, 0x40, 0xFF, // 第一行：BGR→RGB，A=255
		0x90, 0x80, 0x70, 0xFF, 0xC0, 0xB0, 0xA0, 0xFF, // 第二行
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("像素[%d] = 0x%02X, want 0x%02X", i, got[i], want[i])
		}
	}
	if len(got) != 2*2*4 {
		t.Fatalf("输出长度 = %d, want %d", len(got), 2*2*4)
	}
}

// TestDecodeBase64Text 验证入向剪贴板解码（含坏 base64 不 panic）。
func TestDecodeBase64Text(t *testing.T) {
	text, err := decodeBase64Text("aGVsbG8=")
	if err != nil || text != "hello" {
		t.Fatalf("decodeBase64Text = (%q, %v), want (hello, nil)", text, err)
	}
	if _, err := decodeBase64Text("!!!不是base64"); err == nil {
		t.Fatalf("坏 base64 应报错")
	}
}
