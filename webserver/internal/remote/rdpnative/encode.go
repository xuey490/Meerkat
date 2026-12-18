package rdpnative

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"strconv"
)

// 编码策略常量与 vncnative 保持一致（guacd 的做法一样：小块用无损 PNG 保文字
// 锐利，大块用 JPEG 控带宽）。
const (
	// jpegMinArea 超过该面积（像素数）的矩形用 JPEG，否则 PNG。
	jpegMinArea = 64 * 64
	// jpegQuality JPEG 压缩质量。
	jpegQuality = 80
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

// encoder 把一次带读出的 BGRA 像素带编码成 Guacamole 绘制指令。
// 像素直接来自 rdpcore 帧缓冲的带读（ReadRectBGRA 的 emit 回调），
// 本包不持有第二份画面拷贝。
type encoder struct {
	// rgba 复用的 RGBA 编码缓冲。
	rgba []byte
}

// drawBand 把一个像素带编码成一条绘制指令（png/jpeg：channelMask,layer,x,y,base64）。
// pix 是 BGRA 行紧排、alpha 已被 rdpcore 置 0xFF 的像素；stride 是行字节数。
// 空带返回 ok=false。
func (e *encoder) drawBand(x, y, width, height int, pix []byte, stride int) (opcode string, args []string, ok bool, err error) {
	if width <= 0 || height <= 0 {
		return "", nil, false, nil
	}
	e.rgba = bgraToOpaqueRGBA(pix, stride, width, height, e.rgba)
	args = []string{
		channelMaskOpaque,
		guacLayerScreen,
		strconv.Itoa(x),
		strconv.Itoa(y),
	}
	if width*height >= jpegMinArea {
		payload, encErr := encodeJPEG(e.rgba, width, height, jpegQuality)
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

// bgraToOpaqueRGBA 把（可能带行间距的）BGRA 像素转成行紧排 RGBA 且 alpha 强制 255。
// RDP 像素没有透明通道（rdpcore 的带读已把 alpha 置 0xFF），直接编码会出现全透明
// 画面（canvas copy 合成会把目标区域挖空），所以仍强制一遍不透明。
func bgraToOpaqueRGBA(bgra []byte, stride, width, height int, dst []byte) []byte {
	need := width * height * 4
	if cap(dst) < need {
		dst = make([]byte, need)
	}
	dst = dst[:need]
	for row := 0; row < height; row++ {
		src := bgra[row*stride:]
		out := dst[row*width*4:]
		for i := 0; i+3 < width*4; i += 4 {
			out[i] = src[i+2]   // R
			out[i+1] = src[i+1] // G
			out[i+2] = src[i]   // B
			out[i+3] = 0xFF     // A
		}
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

// decodeBase64Text 解码入向剪贴板的 base64 文本。
func decodeBase64Text(encoded string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
