package vncnative

import (
	"encoding/base64"
	"strconv"
	"strings"
	"sync"

	"github.com/company/monitor-webserver/internal/rfb"
)

// ClientInstruction 是浏览器发来的一条 Guacamole 指令。
type ClientInstruction struct {
	Opcode string
	Args   []string
}

// transport 是对 rfb.Client 的最小抽象，测试用假实现替身。
type transport interface {
	SendPointer(x, y int, buttons uint8) error
	SendKey(keysym uint32, down bool) error
	SendClipboard(text string) error
	// SetQuality 运行中切换色深与编码偏好。rfb.Client 内部有防竞态处理：
	// 等待未决更新请求的应答后才发送新格式，并让服务端整屏重绘一次。
	SetQuality(format rfb.PixelFormat, encodings []int32) error
	Close() error
}

// session 把 rfb.Client 与帧缓冲、浏览器输入粘在一起：
//   - 出向：rfb.Run 把像素画进 frame（见 rfbSink），Flush 时唤醒编码泵；
//   - 入向：浏览器的 mouse/key/clipboard 指令翻译成 RFB 消息（见 handleInput）。
//
// 指针形状（encodingCursor）被刻意忽略：与 guacd 的 cursor=local 行为一致，
// 让浏览器画本地光标——远端嵌入光标在全透明主题下经常“看不见”。
type session struct {
	frame  *Frame
	client transport
	notify chan struct{}

	// clipboardOut 承接服务端剪贴板（rfb.Run 协程写入，泵读取后发给浏览器）。
	clipboardMu   sync.Mutex
	clipboardText string

	// clipboardIn 暂存入向剪贴板流的 base64 分片（clipboard→blob×N→end）。
	// 浏览器同一时刻只有一条剪贴板流，无需按流号分桶。
	clipboardIn strings.Builder

	// 滚轮边缘检测状态：Guacamole 的滚轮是按钮位（8/16），按住不动会重复上报，
	// 必须只在「按下沿」发一次 RFB 的滚轮 press+release，否则滚一格滚十页。
	prevWheel      uint16
	prevWheelValid bool
	// 指针去重：完全相同的 (x, y, buttons) 重复上报不转发（motty 同款做法）。
	hasPointerState    bool
	lastPointerX       int
	lastPointerY       int
	lastPointerButtons uint16
}

func newSession(client transport) *session {
	return &session{frame: NewFrame(), client: client, notify: make(chan struct{}, 1)}
}

// wake 唤醒编码泵（合并多次唤醒）。
func (s *session) wake() {
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// serverClipboard 取走服务端剪贴板文本（有则 ok=true）。
func (s *session) serverClipboard() (string, bool) {
	s.clipboardMu.Lock()
	defer s.clipboardMu.Unlock()
	if s.clipboardText == "" {
		return "", false
	}
	text := s.clipboardText
	s.clipboardText = ""
	return text, true
}

// rfbSink 实现 rfb.Sink：像素进 frame，剪贴板进 session，Flush 唤醒泵。
func (s *session) rfbSink() rfbSink { return rfbSink{session: s} }

type rfbSink struct{ session *session }

func (sink rfbSink) Resize(width, height int) { sink.session.frame.Resize(width, height) }

func (sink rfbSink) Update(x, y, width, height int, pix []byte, stride int) {
	sink.session.frame.Update(x, y, width, height, pix, stride)
}

func (sink rfbSink) Copy(x, y, width, height, fromX, fromY int) {
	sink.session.frame.Copy(x, y, width, height, fromX, fromY)
}

func (sink rfbSink) Fill(x, y, width, height int, blue, green, red byte) {
	sink.session.frame.Fill(x, y, width, height, blue, green, red)
}

func (sink rfbSink) Flush() { sink.session.wake() }

// Bell 响铃：服务端终端 bel。浏览器侧没有对应语义，忽略。
func (sink rfbSink) Bell() {}

// Cursor 光标形状：cursor=local 语义，忽略远端光标。
func (sink rfbSink) Cursor(hotX, hotY, width, height int, bgra []byte) {}

func (sink rfbSink) ServerText(text string) {
	sink.session.clipboardMu.Lock()
	sink.session.clipboardText = text
	sink.session.clipboardMu.Unlock()
	sink.session.wake()
}

// guacamole 鼠标按钮位（Guacamole 协议 mouse 指令的第三个参数）。
const (
	guacButtonLeft       = 1 << 0
	guacButtonMiddle     = 1 << 1
	guacButtonRight      = 1 << 2
	guacButtonWheelUp    = 1 << 3
	guacButtonWheelDown  = 1 << 4
	guacButtonWheelLeft  = 1 << 5
	guacButtonWheelRight = 1 << 6
)

// rfb 指针按钮位（RFB PointerEvent 的 buttons 字节）。
const (
	rfbButtonLeft       = 1 << 0
	rfbButtonMiddle     = 1 << 1
	rfbButtonRight      = 1 << 2
	rfbButtonWheelUp    = 1 << 3
	rfbButtonWheelDown  = 1 << 4
	rfbButtonWheelLeft  = 1 << 5
	rfbButtonWheelRight = 1 << 6
)

// handleInput 处理浏览器的一条指令。
//
// 浏览器指令形态（guacamole-common-js 1.5.0 实测）：
//
//	mouse,x,y,buttons;        指针移动/按键
//	key,keysym,1|0;           键盘按下/抬起
//	clipboard,stream,mime;    剪贴板流开始（后随 blob/end）
//	blob,stream,base64;       流数据（入向只可能是剪贴板内容）
//	end,stream;               流结束
//	size,w,h[,dpi];           浏览器显示尺寸变化（VNC 改不了远端分辨率，忽略）
//	sync,timestamp;           画面同步确认（流控信号）
//	nop / 空 opcode ping;     保活，忽略（ping 的回显由调用方处理）
//
// syncAck 收到画面同步确认时投递一枚信号（编码泵用它做流控）。
func (s *session) handleInput(ins ClientInstruction, syncAck chan<- struct{}) error {
	switch ins.Opcode {
	case "mouse":
		return s.handleMouse(ins.Args)
	case "key":
		return s.handleKey(ins.Args)
	case "clipboard":
		// 流开始：清掉上一条未完成的残留。
		s.clipboardIn.Reset()
		return nil
	case "blob":
		if len(ins.Args) >= 2 {
			s.clipboardIn.WriteString(ins.Args[1])
		}
		return nil
	case "end":
		return s.sendInboundClipboard()
	case "quality":
		return s.handleQuality(ins.Args)
	case "sync":
		select {
		case syncAck <- struct{}{}:
		default:
		}
		return nil
	default:
		// size / nop / 未知指令一律忽略：浏览器与库版本差异不应弄断会话。
		return nil
	}
}

// sendInboundClipboard 在剪贴板流结束时解码内容并发给远端。
func (s *session) sendInboundClipboard() error {
	encoded := s.clipboardIn.String()
	s.clipboardIn.Reset()
	if encoded == "" {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		// 剪贴板内容坏了不值得断会话。
		return nil
	}
	return s.client.SendClipboard(string(data))
}

// handleMouse 翻译鼠标指令。滚轮位做按下沿检测（press+release 一次）。
func (s *session) handleMouse(args []string) error {
	if len(args) < 3 {
		return nil
	}
	x, errX := strconv.Atoi(args[0])
	y, errY := strconv.Atoi(args[1])
	buttons, errB := strconv.ParseUint(args[2], 10, 16)
	if errX != nil || errY != nil || errB != nil {
		return nil
	}
	mask := uint16(buttons)
	if s.hasPointerState && s.lastPointerX == x && s.lastPointerY == y && s.lastPointerButtons == mask {
		return nil
	}
	s.hasPointerState = true
	s.lastPointerX, s.lastPointerY, s.lastPointerButtons = x, y, mask
	steady := uint8(0)
	if mask&guacButtonLeft != 0 {
		steady |= rfbButtonLeft
	}
	if mask&guacButtonMiddle != 0 {
		steady |= rfbButtonMiddle
	}
	if mask&guacButtonRight != 0 {
		steady |= rfbButtonRight
	}
	// 滚轮按下沿：本次新增的滚轮位各发一次 press+release。
	wheel := mask & (guacButtonWheelUp | guacButtonWheelDown | guacButtonWheelLeft | guacButtonWheelRight)
	fresh := wheel
	if s.prevWheelValid {
		fresh = wheel &^ s.prevWheel
	}
	s.prevWheel, s.prevWheelValid = wheel, true
	wheelBits := []struct {
		guac uint16
		rfb  uint8
	}{
		{guacButtonWheelUp, rfbButtonWheelUp},
		{guacButtonWheelDown, rfbButtonWheelDown},
		{guacButtonWheelLeft, rfbButtonWheelLeft},
		{guacButtonWheelRight, rfbButtonWheelRight},
	}
	for _, bit := range wheelBits {
		if fresh&bit.guac == 0 {
			continue
		}
		if err := s.client.SendPointer(x, y, steady|bit.rfb); err != nil {
			return err
		}
		if err := s.client.SendPointer(x, y, steady); err != nil {
			return err
		}
		return nil
	}
	return s.client.SendPointer(x, y, steady)
}

// handleKey 翻译键盘指令。
func (s *session) handleKey(args []string) error {
	if len(args) < 2 {
		return nil
	}
	keysym, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil {
		return nil
	}
	return s.client.SendKey(uint32(keysym), args[1] == "1")
}

// handleQuality 处理画质切换指令：quality,<colorDepth>,<encoding>;。
//
// colorDepth 取 32 / 16 / 8（其它值按 32 处理）；encoding 取 auto / zrle /
// hextile / raw（其它值按 auto 处理，即 rfb 默认编码偏好序）。
// rfb.Client.SetQuality 自带防竞态：等未决更新请求的应答后才发送新格式，
// 并让服务端用新格式整屏重绘一次，编码泵无需额外动作。
func (s *session) handleQuality(args []string) error {
	if len(args) < 2 {
		return nil
	}
	var format rfb.PixelFormat
	switch args[0] {
	case "16":
		format = rfb.Pixel16
	case "8":
		format = rfb.Pixel8
	default:
		format = rfb.Pixel32
	}
	var encodings []int32
	switch strings.ToLower(strings.TrimSpace(args[1])) {
	case "zrle":
		encodings = rfb.PreferEncoding(rfb.EncodingZRLE)
	case "hextile":
		encodings = rfb.PreferEncoding(rfb.EncodingHextile)
	case "raw":
		encodings = rfb.PreferEncoding(rfb.EncodingRaw)
	}
	return s.client.SetQuality(format, encodings)
}
