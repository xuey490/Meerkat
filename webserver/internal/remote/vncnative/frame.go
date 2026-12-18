// Package vncnative 内置 VNC（RFB）远程桌面后端：不依赖 guacd，由 webserver
// 直接与目标机的 VNC 服务端对话，并把画面转成 Guacamole 指令推给浏览器。
//
// 协议层来自 internal/rfb（移植自 Apache-2.0 开源项目 motty，见 NOTICE）；
// 本包负责三件事：帧缓冲（frame.go）、RA2 服务器公钥固定（pins.go）、
// 以及「RFB 像素 → Guacamole 指令」的编码泵（session.go / serve.go）。
package vncnative

import "sync"

// Rect 是帧缓冲上的一个矩形区域。
type Rect struct{ X, Y, Width, Height int }

// Empty 判断矩形是否为空（宽或高 <= 0）。
func (r Rect) Empty() bool { return r.Width <= 0 || r.Height <= 0 }

// Union 返回包含两个矩形的最小矩形。
func (r Rect) Union(other Rect) Rect {
	if other.Width <= 0 || other.Height <= 0 {
		return r
	}
	if r.Width <= 0 || r.Height <= 0 {
		return other
	}
	x1, y1 := min(r.X, other.X), min(r.Y, other.Y)
	x2 := max(r.X+r.Width, other.X+other.Width)
	y2 := max(r.Y+r.Height, other.Y+other.Height)
	return Rect{X: x1, Y: y1, Width: x2 - x1, Height: y2 - y1}
}

// maxDirty 是脏矩形列表的上限：超过后折叠成包围盒，
// 让「洪泛式小块更新」退化成一次大拷贝，而不是无界增长。
const maxDirty = 16

// Frame 是远端桌面的像素容器：BGRA 四字节一行行紧排，
// 记录两次读取之间变化过的矩形。RFB 解码器写它（Update/Fill/Copy），
// 编码泵读它（Collect/CopyRect）。
type Frame struct {
	mu            sync.Mutex
	width, height int
	pix           []byte // width*height*4，行内紧排
	sized         bool   // 需要先给浏览器发 size 指令
	dirty         []Rect
}

// NewFrame 返回一个空帧。
func NewFrame() *Frame { return &Frame{} }

// Size 返回当前画面尺寸。
func (frame *Frame) Size() (int, int) {
	frame.mu.Lock()
	defer frame.mu.Unlock()
	return frame.width, frame.height
}

// Snapshot 拷贝当前整帧 BGRA 像素（画面未建立时返回空）。
func (frame *Frame) Snapshot() (bgra []byte, width, height int) {
	frame.mu.Lock()
	defer frame.mu.Unlock()
	if frame.width == 0 || frame.height == 0 || len(frame.pix) == 0 {
		return nil, 0, 0
	}
	out := make([]byte, len(frame.pix))
	copy(out, frame.pix)
	return out, frame.width, frame.height
}

// Resize 把画面重置为 width x height（全黑），并整体标记为已变化。
func (frame *Frame) Resize(width, height int) {
	frame.mu.Lock()
	frame.width, frame.height = width, height
	frame.pix = make([]byte, width*height*4)
	frame.sized = true
	frame.dirty = append(frame.dirty[:0], Rect{0, 0, width, height})
	frame.mu.Unlock()
}

// Update 在 (x, y) 处绘制 BGRA 像素（行间距 stride 字节）。
func (frame *Frame) Update(x, y, width, height int, pix []byte, stride int) {
	frame.mu.Lock()
	rect, ok := frame.clip(x, y, width, height)
	if ok && stride >= width*4 && height > 0 && len(pix) >= (height-1)*stride+width*4 {
		for row := rect.Y; row < rect.Y+rect.Height; row++ {
			source := pix[(row-y)*stride+(rect.X-x)*4:][:rect.Width*4]
			copy(frame.pix[(row*frame.width+rect.X)*4:], source)
		}
		frame.mark(rect)
	} else {
		ok = false
	}
	frame.mu.Unlock()
}

// Fill 把一个矩形涂成单色。
func (frame *Frame) Fill(x, y, width, height int, blue, green, red byte) {
	frame.mu.Lock()
	rect, ok := frame.clip(x, y, width, height)
	if ok {
		for row := rect.Y; row < rect.Y+rect.Height; row++ {
			line := frame.pix[(row*frame.width+rect.X)*4:][:rect.Width*4]
			for offset := 0; offset < len(line); offset += 4 {
				line[offset], line[offset+1], line[offset+2], line[offset+3] = blue, green, red, 0
			}
		}
		frame.mark(rect)
	}
	frame.mu.Unlock()
}

// Copy 在画面内搬运一个矩形；源和目标可以重叠（CopyRect 编码用）。
func (frame *Frame) Copy(x, y, width, height, fromX, fromY int) {
	frame.mu.Lock()
	destination, ok := frame.clip(x, y, width, height)
	source, sourceOK := frame.clip(fromX, fromY, width, height)
	if ok && sourceOK && destination.Width == width && destination.Height == height && source.Width == width && source.Height == height {
		rows := func(first, last, step int) {
			for row := first; row != last; row += step {
				from := frame.pix[((fromY+row)*frame.width+fromX)*4:][:width*4]
				copy(frame.pix[((y+row)*frame.width+x)*4:], from)
			}
		}
		// 按「不会覆盖还没读的行」的顺序拷贝。
		if y > fromY {
			rows(height-1, -1, -1)
		} else {
			rows(0, height, 1)
		}
		frame.mark(destination)
	}
	frame.mu.Unlock()
}

// Collected 是一次待推送的帧增量。
type Collected struct {
	// Sized 表示画面尺寸自上次推送后变过，编码泵要先发 size 指令。
	Sized bool
	// Rects 本次变化的矩形列表（已折叠）。
	Rects []Rect
	// Resized 表示发生了 DesktopSize 变化（不是首次），要整屏重画。
	Resized bool
}

// Collect 取走累计的脏矩形并清空标记。返回是否有内容可推。
func (frame *Frame) Collect() (Collected, bool) {
	frame.mu.Lock()
	defer frame.mu.Unlock()
	if !frame.sized && len(frame.dirty) == 0 {
		return Collected{}, false
	}
	collected := Collected{
		Sized: frame.sized,
		Rects: append(make([]Rect, 0, len(frame.dirty)), frame.dirty...),
	}
	frame.sized = false
	frame.dirty = frame.dirty[:0]
	return collected, true
}

// CopyRectBGRA 把 rect 区域的 BGRA 像素拷进 dst（按行紧排），返回实际尺寸。
// dst 不足时按需扩容。调用方随后要自己把 BGRA 转成 RGBA 并强制不透明。
func (frame *Frame) CopyRectBGRA(rect Rect, dst []byte) ([]byte, int, int) {
	frame.mu.Lock()
	defer frame.mu.Unlock()
	rect, _ = frame.clip(rect.X, rect.Y, rect.Width, rect.Height)
	need := rect.Width * rect.Height * 4
	if cap(dst) < need {
		dst = make([]byte, need)
	}
	dst = dst[:need]
	for row := 0; row < rect.Height; row++ {
		src := frame.pix[((rect.Y+row)*frame.width+rect.X)*4:][:rect.Width*4]
		copy(dst[row*rect.Width*4:], src)
	}
	return dst, rect.Width, rect.Height
}

// mark 记录一个变化矩形（调用方持锁）。
func (frame *Frame) mark(rect Rect) {
	if rect.Empty() {
		return
	}
	if len(frame.dirty) >= maxDirty {
		union := rect
		for _, other := range frame.dirty {
			union = union.Union(other)
		}
		frame.dirty = append(frame.dirty[:0], union)
		return
	}
	frame.dirty = append(frame.dirty, rect)
}

// clip 把矩形裁剪到画面内；超出部分返回 false。
func (frame *Frame) clip(x, y, width, height int) (Rect, bool) {
	left, top := max(x, 0), max(y, 0)
	right, bottom := min(x+width, frame.width), min(y+height, frame.height)
	if right <= left || bottom <= top {
		return Rect{}, false
	}
	return Rect{left, top, right - left, bottom - top}, true
}
