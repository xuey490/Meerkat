package vncnative

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"strconv"
)

// 编码策略常量。guacd 的做法一样：小块用无损 PNG 保文字锐利，大块用 JPEG 控带宽。
const (
	// DefaultJPEGMinArea 超过该面积（像素数）的矩形用 JPEG，否则 PNG。
	DefaultJPEGMinArea = 64 * 64
	// DefaultJPEGQuality JPEG 压缩质量。
	DefaultJPEGQuality = 80
	// channelMaskOpaque 是 png/jpeg 绘制指令的通道掩码，取 Guacamole 协议里
	// 0xE（source-over）。
	//
	// 这里绝不能用 0xC（Guacamole.Layer.SRC）：guacamole-common-js 把它映射成
	// canvas 的 globalCompositeOperation = "copy"，而 Chromium 的 "copy" 语义是
	// 「先清空整块画布，只保留本次绘制的矩形」。表现为每一批更新都把上一批画好的
	// 画面擦掉，最终只剩最后一个小矩形——整屏发黑、拖动时闪现一块又消失，正是
	// 这个原因。bgraToOpaqueRGBA 已把 alpha 强制为 255，因此 source-over 在矩形
	// 内等价于覆盖，且不会波及矩形外的像素。
	channelMaskOpaque = "14"
	// guacLayerScreen 是屏幕层索引（layer 0）。
	guacLayerScreen = "0"
	// clipboardChunkSize 剪贴板 blob 分片的 base64 字符数（guacd 用 6048，同为 4 的倍数）。
	clipboardChunkSize = 6048
)

// encoder 把帧缓冲矩形编码成 Guacamole 绘制指令。
type encoder struct {
	frame       *Frame
	jpegMinArea int
	jpegQuality int
	// scratch 复用的 BGRA 暂存缓冲；rgba 复用的 RGBA 编码缓冲。
	scratch []byte
	rgba    []byte
}

func newEncoder(frame *Frame) *encoder {
	return &encoder{frame: frame, jpegMinArea: DefaultJPEGMinArea, jpegQuality: DefaultJPEGQuality}
}

// drawInstruction 编码一个矩形，返回绘制指令（opcode 与参数：
// png/jpeg 指令为 channelMask,layer,x,y,base64）。矩形为空时返回 ok=false。
func (e *encoder) drawInstruction(rect Rect) (opcode string, args []string, ok bool, err error) {
	scratch, width, height := e.frame.CopyRectBGRA(rect, e.scratch)
	e.scratch = scratch
	if width == 0 || height == 0 {
		return "", nil, false, nil
	}
	e.rgba = bgraToOpaqueRGBA(e.scratch, e.rgba)
	args = []string{
		channelMaskOpaque,
		guacLayerScreen,
		strconv.Itoa(rect.X),
		strconv.Itoa(rect.Y),
	}
	if width*height >= e.jpegMinArea {
		payload, encErr := encodeJPEG(e.rgba, width, height, e.jpegQuality)
		if encErr != nil {
			return "", nil, false, encErr
		}
		return "jpeg", append(args, payload), true, nil
	}
	payload, encErr := encodePNG(e.rgba, width, height)
	if encErr != nil {
		return "", nil, false, encErr
	}
	return "png", append(args, payload), true, nil
}

// bgraToOpaqueRGBA 把 BGRA 行紧排像素转成 RGBA 且 alpha 强制 255。
// VNC 像素没有透明通道（Frame 里第 4 字节恒为 0），直接编码会出现全透明画面
// （canvas copy 合成会把目标区域挖空），所以必须强制不透明。
func bgraToOpaqueRGBA(bgra []byte, dst []byte) []byte {
	if cap(dst) < len(bgra) {
		dst = make([]byte, len(bgra))
	}
	dst = dst[:len(bgra)]
	for i := 0; i+3 < len(bgra); i += 4 {
		dst[i] = bgra[i+2]   // R
		dst[i+1] = bgra[i+1] // G
		dst[i+2] = bgra[i]   // B
		dst[i+3] = 0xFF      // A
	}
	return dst
}

// encodePNG 编码 RGBA 像素为 base64 PNG。
func encodePNG(rgba []byte, width, height int) (string, error) {
	img := &image.RGBA{
		Pix:    rgba,
		Stride: width * 4,
		Rect:   image.Rect(0, 0, width, height),
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// encodeJPEG 编码 RGBA 像素为 base64 JPEG。
func encodeJPEG(rgba []byte, width, height int, quality int) (string, error) {
	img := &image.RGBA{
		Pix:    rgba,
		Stride: width * 4,
		Rect:   image.Rect(0, 0, width, height),
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// clipboardInstructions 把一段文本编码成剪贴板流指令序列
// （clipboard → blob×N → end），stream 索引由调用方给。
func clipboardInstructions(stream string, text string) []ClientInstruction {
	var out []ClientInstruction
	appendInstruction := func(opcode string, args ...string) {
		out = append(out, ClientInstruction{Opcode: opcode, Args: args})
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	appendInstruction("clipboard", stream, "text/plain")
	for len(encoded) > clipboardChunkSize {
		appendInstruction("blob", stream, encoded[:clipboardChunkSize])
		encoded = encoded[clipboardChunkSize:]
	}
	appendInstruction("blob", stream, encoded)
	appendInstruction("end", stream)
	return out
}
