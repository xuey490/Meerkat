package vncnative

import (
	"bytes"
	"image"
	"image/png"
	"sync/atomic"
)

// AISession 是 AI 助手访问一个 native VNC 会话的受控句柄：只暴露截图与输入注入，
// 会话结束后句柄自动失效（方法返回 ErrSessionClosed）。
type AISession struct {
	s      *session
	closed atomic.Bool
}

// ErrSessionClosed 表示 VNC 会话已结束，句柄不可用。
type ErrSessionClosed struct{}

func (ErrSessionClosed) Error() string { return "VNC 会话已结束" }

// closeAI 使句柄失效（Serve 结束时调用）。
func (a *AISession) closeAI() { a.closed.Store(true) }

// available 判断句柄是否可用。
func (a *AISession) available() bool { return a != nil && !a.closed.Load() }

// ScreenshotPNG 抓取当前整帧并编码为 PNG（BGRA → RGB，强制不透明）。
func (a *AISession) ScreenshotPNG() (pngBytes []byte, width, height int, err error) {
	if !a.available() {
		return nil, 0, 0, ErrSessionClosed{}
	}
	bgra, w, h := a.s.frame.Snapshot()
	if w == 0 || h == 0 {
		return nil, 0, 0, ErrSessionClosed{}
	}
	rgb := make([]byte, w*h*3)
	for i := 0; i < w*h; i++ {
		rgb[i*3+0] = bgra[i*4+2] // R
		rgb[i*3+1] = bgra[i*4+1] // G
		rgb[i*3+2] = bgra[i*4+0] // B
	}
	img := &image.RGBA{Pix: make([]byte, w*h*4), Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	for i := 0; i < w*h; i++ {
		img.Pix[i*4+0] = rgb[i*3+0]
		img.Pix[i*4+1] = rgb[i*3+1]
		img.Pix[i*4+2] = rgb[i*3+2]
		img.Pix[i*4+3] = 0xff
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), w, h, nil
}

// Click 在 (x, y) 执行一次鼠标点击（left/right，double 传两次按下沿）。
func (a *AISession) Click(x, y int, double, right bool) error {
	if !a.available() {
		return ErrSessionClosed{}
	}
	buttons := "1"
	if right {
		buttons = "4"
	}
	clicks := 1
	if double {
		clicks = 2
	}
	for i := 0; i < clicks; i++ {
		if err := a.s.handleMouse([]string{itoa(x), itoa(y), buttons}); err != nil {
			return err
		}
		if err := a.s.handleMouse([]string{itoa(x), itoa(y), "0"}); err != nil {
			return err
		}
	}
	return nil
}

// Move 把指针移动到 (x, y)（不按键）。
func (a *AISession) Move(x, y int) error {
	if !a.available() {
		return ErrSessionClosed{}
	}
	return a.s.handleMouse([]string{itoa(x), itoa(y), "0"})
}

// Key 发送一次按键（X11 keysym，按下并抬起）。
func (a *AISession) Key(keysym uint32) error {
	if !a.available() {
		return ErrSessionClosed{}
	}
	if err := a.s.handleKey([]string{itoa(int(keysym)), "1"}); err != nil {
		return err
	}
	return a.s.handleKey([]string{itoa(int(keysym)), "0"})
}

// TypeText 输入一段文本：ASCII 直接映射 keysym，控制符与扩展字符按
// 常用特殊键处理（Enter/Tab/Backspace/Escape），其余忽略。
func (a *AISession) TypeText(text string) error {
	if !a.available() {
		return ErrSessionClosed{}
	}
	for _, r := range text {
		switch r {
		case '\r', '\n':
			if err := a.Key(keysymEnter); err != nil {
				return err
			}
			continue
		case '\t':
			if err := a.Key(keysymTab); err != nil {
				return err
			}
			continue
		case 0x08:
			if err := a.Key(keysymBackspace); err != nil {
				return err
			}
			continue
		case 0x1b:
			if err := a.Key(keysymEscape); err != nil {
				return err
			}
			continue
		}
		keysym, ok := latinKeysym(r)
		if !ok {
			continue
		}
		if err := a.Key(keysym); err != nil {
			return err
		}
	}
	return nil
}

// X11 keysym 常用值。
const (
	keysymEnter     = 0xff0d
	keysymTab       = 0xff09
	keysymBackspace = 0xff08
	keysymEscape    = 0xff1b
)

// latinKeysym 把 Latin-1 区间的可打印字符映射为 keysym（Unicode=keysym）。
func latinKeysym(r rune) (uint32, bool) {
	if r >= 0x20 && r <= 0xff {
		return uint32(r), true
	}
	return 0, false
}

// itoa 小工具，避免到处 strconv。
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var digits [20]byte
	i := len(digits)
	for v > 0 {
		i--
		digits[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		digits[i] = '-'
	}
	return string(digits[i:])
}
