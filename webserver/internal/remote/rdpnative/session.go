package rdpnative

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"

	rdpcore "github.com/company/monitor-webserver/internal/rdpcore"
	"github.com/company/monitor-webserver/internal/rdpcore/protocol/pdu"
)

// ClientInstruction 是浏览器发来的一条 Guacamole 指令。
type ClientInstruction struct {
	Opcode string
	Args   []string
}

// rdpInput 是 session 用到的 rdpcore.Client 输入/剪贴板/分辨率能力的最小接口，
// 与 vncnative 的 transport 同一思路：测试用假实现替身，生产传 *rdpcore.Client。
type rdpInput interface {
	SendKeyboard(scancode uint16, pressed, repeat bool) error
	SendUnicode(codepoint uint16, pressed, repeat bool) error
	SendMouse(x, y int, buttons uint16) error
	SendMouseX(x, y int, flags uint16) error
	SendMouseWheel(x, y int, delta int, horizontal bool) error
	SetClipboard(text string) error
	CanResize() bool
	ResizeDisplay(width, height int, scale uint32) error
	FramebufferDims() (int, int)
	// ReadRectBGRA 从帧缓冲带读一个矩形（编码泵的画面来源）。
	ReadRectBGRA(buffer []byte, x, y, w, h, bandRows int, emit func(x, y, w, h int, pix []byte, stride int))
}

// session 把 rdpcore.Client 与脏矩形、浏览器输入粘在一起：
//   - 出向：库在 receiveLoop 协程里把像素画进自己的帧缓冲，回调只记录「哪里变了」
//     （syncSize/markDirty），编码泵按脏矩形用 ReadRectBGRA 带读出像素（见 serve.go）；
//   - 入向：浏览器的 mouse/key/clipboard 指令翻译成 rdpcore 的输入事件（见 handleInput）。
//
// 远端光标形状被刻意忽略：与 guacd 的 cursor=local / native VNC 的行为一致，
// 让浏览器画本地光标——远端嵌入光标在全透明主题下经常“看不见”。
// quality 画质指令运行期被忽略：rdpcore 不支持运行时切换，连接期已按默认画质
// （32 位色 + EGFX + RemoteFX/ClearCodec 位图更新）协商。
type session struct {
	client rdpInput

	// picture 是远端画面的唯一事实来源（rdpcore 帧缓冲）在本包的投影：
	// 只记尺寸与脏矩形，不存像素。Guarded by pictureMu。
	pictureMu     sync.Mutex
	width, height int
	sized         bool
	dirty         []rect
	// presentRects 是编码泵的脏矩形快照；可在批次间复用容量。
	presentRects []rect
	// bandScratch 是带读的暂存缓冲（rectBandRows 行 × 宽 × 4 字节），泵协程专用。
	bandScratch []byte

	// clipboardOut 承接服务端剪贴板（receiveLoop 协程回调写入，泵读取后发给浏览器）。
	clipboardMu   sync.Mutex
	clipboardText string

	// clipboardIn 暂存入向剪贴板流的 base64 分片（clipboard→blob×N→end）。
	// 浏览器同一时刻只有一条剪贴板流，无需按流号分桶。
	clipboardIn strings.Builder

	// notify 唤醒编码泵；notifyMu 保护通道本身（wake 可能在 client.Close 之后
	// 仍被回调触发，不能向已缓冲满的通道阻塞）。
	notifyMu sync.Mutex
	notify   chan struct{}

	// 输入翻译状态。浏览器指令只被输入协程处理（serve.go 的 inputLoop）；
	// 这些字段只被输入协程触碰，无需锁。
	// prevWheel 滚轮边缘检测：Guacamole 的滚轮是按钮位（8/16/32/64），按住不动
	// 会重复上报，必须只在「按下沿」发一次 RDP 滚轮事件，否则滚一格滚十页。
	prevWheel      uint32
	prevWheelValid bool
	// buttons 是远端此刻认为按下的鼠标按钮位；只有变化量才发按下/抬起事件。
	buttons uint32
	// shift 记录 Shift 键在远端眼中是否按下，供需要 Shift 的字符自动补按/补放。
	shift bool

	// mu 保护 err 与 closed；done 在会话结束时关闭（Close 或 OnDisconnect）。
	mu     sync.Mutex
	err    error
	closed bool
	done   chan struct{}
}

// maxDirty 与 motty 一致：脏矩形超过该数量后折叠成包围盒，
// 小矩形洪峰只花一次更大的读取代价。
const maxDirty = 16

// rectBandRows 是编码泵每次从帧缓冲带读的行数（暂存缓冲的行数，非画面行数）。
const rectBandRows = 64

// rect 是屏幕坐标系下的一个矩形（X, Y 为左上角）。
type rect struct {
	X, Y, Width, Height int
}

// contains 报告 r 是否完整覆盖 other。
func (r rect) contains(other rect) bool {
	return other.X >= r.X && other.Y >= r.Y &&
		other.X+other.Width <= r.X+r.Width && other.Y+other.Height <= r.Y+r.Height
}

// union 返回 r 与 other 的包围盒。
func (r rect) union(other rect) rect {
	minX := min(r.X, other.X)
	minY := min(r.Y, other.Y)
	maxX := max(r.X+r.Width, other.X+other.Width)
	maxY := max(r.Y+r.Height, other.Y+other.Height)
	return rect{X: minX, Y: minY, Width: maxX - minX, Height: maxY - minY}
}

func newSession(client rdpInput) *session {
	return &session{client: client, notify: make(chan struct{}, 1), done: make(chan struct{})}
}

// wake 唤醒编码泵（合并多次唤醒）。
func (s *session) wake() {
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// finish 在远端会话结束时记录错误（只记第一次）并关闭 done。
// OnDisconnect 回调与主动 Close 都会到达这里；主动 Close 传 nil。
func (s *session) finish(err error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if s.err == nil {
		s.err = err
	}
	s.closed = true
	s.mu.Unlock()
	close(s.done)
	s.wake()
}

// Err 返回远端会话的结束错误（未结束或主动关闭时为 nil）。
func (s *session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// syncSize 跟随库的屏幕尺寸：一次 resize 意味着远端会整屏重绘，整屏标记为脏。
// 在 receiveLoop 协程的回调里调用。
func (s *session) syncSize() {
	w, h := s.client.FramebufferDims()
	if w <= 0 || h <= 0 {
		return
	}
	s.pictureMu.Lock()
	if s.width == w && s.height == h {
		s.pictureMu.Unlock()
		return
	}
	s.width, s.height = w, h
	s.sized = true
	s.dirty = append(s.dirty[:0], rect{X: 0, Y: 0, Width: w, Height: h})
	s.pictureMu.Unlock()
	s.wake()
}

// markDirty 记录一个变化矩形；超过 maxDirty 后折叠为包围盒。
// 已被现有矩形覆盖的矩形不再记录，覆盖了现有矩形的矩形会替换它们，
// 连续整屏更新始终保持为一次读。在 receiveLoop 协程的回调里调用。
func (s *session) markDirty(x, y, width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	r := rect{X: x, Y: y, Width: width, Height: height}
	s.pictureMu.Lock()
	for _, other := range s.dirty {
		if other.contains(r) {
			s.pictureMu.Unlock()
			return
		}
	}
	kept := s.dirty[:0]
	for _, other := range s.dirty {
		if !r.contains(other) {
			kept = append(kept, other)
		}
	}
	s.dirty = kept
	if len(s.dirty) >= maxDirty {
		u := r
		for _, other := range s.dirty {
			u = u.union(other)
		}
		s.dirty = append(s.dirty[:0], u)
	} else {
		s.dirty = append(s.dirty, r)
	}
	s.pictureMu.Unlock()
	s.wake()
}

// collect 取走待绘制内容：尺寸变化、脏矩形快照与服务端剪贴板文本。
// 没有任何待发内容时 has=false。只有编码泵协程调用。
func (s *session) collect() (sized bool, width, height int, rects []rect, clipboard string, has bool) {
	s.pictureMu.Lock()
	if s.width <= 0 || s.height <= 0 || (!s.sized && len(s.dirty) == 0) {
		s.pictureMu.Unlock()
		text, ok := s.takeServerClipboard()
		return false, 0, 0, nil, text, ok
	}
	width, height, sized = s.width, s.height, s.sized
	s.presentRects = append(s.presentRects[:0], s.dirty...)
	s.dirty = s.dirty[:0]
	s.sized = false
	s.pictureMu.Unlock()
	text, hasText := s.takeServerClipboard()
	return sized, width, height, s.presentRects, text, sized || len(s.presentRects) > 0 || hasText
}

// takeServerClipboard 取走服务端剪贴板文本（有则 ok=true）。泵协程专用。
func (s *session) takeServerClipboard() (string, bool) {
	s.clipboardMu.Lock()
	defer s.clipboardMu.Unlock()
	if s.clipboardText == "" {
		return "", false
	}
	text := s.clipboardText
	s.clipboardText = ""
	return text, true
}

// storeServerClipboard 暂存服务端剪贴板文本并唤醒泵。
// 在 receiveLoop 协程的 OnClipboardText 回调里调用。
func (s *session) storeServerClipboard(text string) {
	s.clipboardMu.Lock()
	s.clipboardText = text
	s.clipboardMu.Unlock()
	s.wake()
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

// wheelNotch 是 RDP 滚轮一格的 delta（MS-RDPBCGR 约定 0x78 = 120）。
const wheelNotch = 120

// maxWheelNotches 限制一次滚动手势最多发送的格数。
const maxWheelNotches = 10

// handleInput 处理浏览器的一条指令。
//
// 浏览器指令形态（guacamole-common-js 1.5.0 实测）：
//
//	mouse,x,y,buttons;        指针移动/按键
//	key,keysym,1|0;           键盘按下/抬起
//	clipboard,stream,mime;    剪贴板流开始（后随 blob/end）
//	blob,stream,base64;       流数据（入向只可能是剪贴板内容）
//	end,stream;               流结束
//	size,w,h[,dpi];           浏览器显示尺寸变化 → 走 disp 通道改远端分辨率
//	sync,timestamp;           画面同步确认（流控信号）
//	quality,...;              画质切换（运行期忽略，见类型注释）
//	nop / 空 opcode ping;     ping 由 serve.go 回显，其余保活指令忽略
//
// syncAck 收到画面同步确认时投递一枚信号（编码泵用它做流控）。
// 返回错误表示远端已断开（ErrNotConnected），输入协程应结束。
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
	case "size":
		return s.handleResize(ins.Args)
	case "sync":
		select {
		case syncAck <- struct{}{}:
		default:
		}
		return nil
	default:
		// quality / nop / 未知指令一律忽略：浏览器与库版本差异不应弄断会话。
		return nil
	}
}

// sendInboundClipboard 在剪贴板流结束时解码内容并发给远端。
func (s *session) sendInboundClipboard() error {
	text, err := decodeBase64Text(s.clipboardIn.String())
	s.clipboardIn.Reset()
	if err != nil || text == "" {
		// 剪贴板内容坏了不值得断会话。
		return nil
	}
	return s.client.SetClipboard(text)
}

// handleMouse 翻译鼠标指令。滚轮位做按下沿检测（一格一次 wheel 事件），
// 普通按钮只发变化量（Guacamole 上报按钮状态全集，RDP 是事件流）。
func (s *session) handleMouse(args []string) error {
	if len(args) < 3 {
		return nil
	}
	x, errX := strconv.Atoi(args[0])
	y, errY := strconv.Atoi(args[1])
	buttons, errB := strconv.ParseUint(args[2], 10, 32)
	if errX != nil || errY != nil || errB != nil {
		return nil
	}
	mask := uint32(buttons)
	x, y = clampCoordinate(x), clampCoordinate(y)

	// 滚轮按下沿：本次新增的滚轮位各发一次 wheel 事件。
	wheel := mask & (guacButtonWheelUp | guacButtonWheelDown | guacButtonWheelLeft | guacButtonWheelRight)
	fresh := wheel
	if s.prevWheelValid {
		fresh = wheel &^ s.prevWheel
	}
	s.prevWheel, s.prevWheelValid = wheel, true
	if fresh != 0 {
		if err := s.sendWheelEvents(x, y, fresh); err != nil {
			return err
		}
	}

	// 普通按钮：只发变化量；纯移动事件里带当前位置（PtrFlagsMove）。
	steady := mask &^ wheel
	changed := s.buttons ^ steady
	s.buttons = steady
	if changed == 0 {
		if wheel == 0 {
			return s.client.SendMouse(x, y, pdu.PtrFlagsMove)
		}
		return nil
	}
	for _, entry := range mouseButtonFlags {
		if changed&entry.guac == 0 {
			continue
		}
		// 按钮事件只带按钮位（+Down），【不能】带 PtrFlagsMove：Windows RDP 服务端
		// 会把带 MOVE 位的事件当成纯移动，按键状态被忽略——表现为鼠标能移动、
		// 悬停有高亮，但单击/双击全部无效（与 motty SendPointer 的写法一致）。
		flags := entry.rdp
		if steady&entry.guac != 0 {
			flags |= pdu.PtrFlagsDown
		}
		if err := s.client.SendMouse(x, y, flags); err != nil {
			return err
		}
	}
	return nil
}

// mouseButtonFlags 把 Guacamole 按钮位映射到 RDP 指针按钮标志。
var mouseButtonFlags = []struct {
	guac uint32
	rdp  uint16
}{
	{guacButtonLeft, pdu.PtrFlagsButton1},
	{guacButtonMiddle, pdu.PtrFlagsButton2},
	{guacButtonRight, pdu.PtrFlagsButton3},
}

// sendWheelEvents 为按下沿的每个滚轮位发一格滚轮事件。
// RDP 的正向滚动是「远离用户」（向上）；水平滚轮左为负。
func (s *session) sendWheelEvents(x, y int, fresh uint32) error {
	if fresh&guacButtonWheelUp != 0 {
		if err := s.client.SendMouseWheel(x, y, clampNotches(wheelNotch), false); err != nil {
			return err
		}
	}
	if fresh&guacButtonWheelDown != 0 {
		if err := s.client.SendMouseWheel(x, y, clampNotches(-wheelNotch), false); err != nil {
			return err
		}
	}
	if fresh&guacButtonWheelLeft != 0 {
		if err := s.client.SendMouseWheel(x, y, clampNotches(-wheelNotch), true); err != nil {
			return err
		}
	}
	if fresh&guacButtonWheelRight != 0 {
		if err := s.client.SendMouseWheel(x, y, clampNotches(wheelNotch), true); err != nil {
			return err
		}
	}
	return nil
}

// clampNotches 把 delta 限制在 ±maxWheelNotches 格内。
func clampNotches(delta int) int {
	limit := maxWheelNotches * wheelNotch
	return max(-limit, min(delta, limit))
}

// clampCoordinate 把坐标限制在 RDP 指针事件的有效范围。
func clampCoordinate(value int) int {
	return max(0, min(value, 0xFFFF))
}

// handleResize 处理浏览器 size 指令：走 disp 通道请求远端改分辨率。
// 显示通道未就绪时静默忽略；rdpcore 会把请求排队到能力协商完成后发送。
// 这是原生 RDP 比 guacd 的 resize-method 更进一步的地方：
// 浏览器窗口变化能真正改变远端桌面分辨率。
func (s *session) handleResize(args []string) error {
	if len(args) < 2 {
		return nil
	}
	width, errW := strconv.Atoi(args[0])
	height, errH := strconv.Atoi(args[1])
	if errW != nil || errH != nil {
		return nil
	}
	// RDP 位图宽度必须为偶数，奇数宽度向下取偶。
	if width%2 != 0 {
		width--
	}
	if width < 200 || height < 200 || width > rdpcore.MaxDesktopSize || height > rdpcore.MaxDesktopSize {
		return nil
	}
	if !s.client.CanResize() {
		return nil
	}
	// ErrResizeUnsupported 之外的错误说明链路有问题，向上传。
	if err := s.client.ResizeDisplay(width, height, 0); err != nil && !errors.Is(err, rdpcore.ErrResizeUnsupported) {
		return err
	}
	return nil
}

// handleKey 翻译键盘指令：keysym → PC/AT set 1 扫描码（美式键盘布局），
// 美式键盘上没有的字符（中文等）走 Unicode 事件兜底。
func (s *session) handleKey(args []string) error {
	if len(args) < 2 {
		return nil
	}
	keysym, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil {
		return nil
	}
	return s.sendKeysym(uint32(keysym), args[1] == "1")
}

// sendKeysym 把一个 X11 keysym 的按下/抬起事件发给远端。
func (s *session) sendKeysym(keysym uint32, down bool) error {
	// 命名键：功能键/修饰键/方向键等。
	if code := namedKeysymCode(keysym); code != 0 {
		if keysym == keysymShiftL || keysym == keysymShiftR {
			s.shift = down
		}
		return s.client.SendKeyboard(code, down, false)
	}
	r := rune(keysym)
	if keysym >= 0x01000000 && keysym <= 0x0110FFFF {
		// Unicode keysym（0x01000000 + 码点）：CJK 等非拉丁字符走这里。
		r = rune(keysym - 0x01000000)
	}
	if r < 0x20 || r == 0x7F {
		// 控制字符区没有对应按键（Enter 等已由命名键覆盖），忽略。
		return nil
	}
	if code, ok := runeCode(r); ok {
		// "!" 这类字符在美式键盘上需要 Shift：远端 Shift 没按住时自动补按，
		// 抬起后再补放——布局不同的输入源也能打出正确字符（motty 同名逻辑）。
		addShift := code.shift && !s.shift
		if addShift && down {
			if err := s.client.SendKeyboard(shiftCode, true, false); err != nil {
				return err
			}
		}
		err := s.client.SendKeyboard(code.code, down, false)
		if addShift && !down {
			if releaseErr := s.client.SendKeyboard(shiftCode, false, false); err == nil {
				err = releaseErr
			}
		}
		return err
	}
	return s.typeRune(r, down)
}

// typeRune 用 Unicode 事件发送一个字符（BMP 外的字符拆成 UTF-16 代理对）。
func (s *session) typeRune(r rune, down bool) error {
	if r < 0x20 || r == 0x7F || r > 0x10FFFF {
		return nil
	}
	high, low := utf16.EncodeRune(r)
	if high == 0xFFFD && low == 0xFFFD { // 在 BMP 内
		return s.client.SendUnicode(uint16(r), down, false)
	}
	if err := s.client.SendUnicode(uint16(high), down, false); err != nil {
		return err
	}
	return s.client.SendUnicode(uint16(low), down, false)
}
