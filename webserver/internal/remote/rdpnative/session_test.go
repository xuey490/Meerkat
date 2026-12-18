package rdpnative

import (
	"strings"
	"testing"

	"github.com/company/monitor-webserver/internal/rdpcore/protocol/pdu"
)

// fakeClient 记录 session 发出的全部输入事件，供输入翻译断言。
type fakeClient struct {
	mouseCalls   [][2]uint16 // 每次一条 (x? 不含坐标) 记录 flags；坐标另行累计
	mouseEvents  []mouseEvent
	wheelEvents  []wheelEvent
	keyEvents    []keyEvent
	unicodeCalls []unicodeEvent
	clipboards   []string
	resizes      []resizeCall
	canResize    bool
	dimsW, dimsH int
}

type mouseEvent struct {
	x, y  int
	flags uint16
}

type wheelEvent struct {
	x, y, delta int
	horizontal  bool
}

type keyEvent struct {
	code uint16
	down bool
}

type unicodeEvent struct {
	codepoint uint16
	down      bool
}

type resizeCall struct {
	width, height int
	scale         uint32
}

func (f *fakeClient) SendKeyboard(scancode uint16, pressed, _ bool) error {
	f.keyEvents = append(f.keyEvents, keyEvent{code: scancode, down: pressed})
	return nil
}

func (f *fakeClient) SendUnicode(codepoint uint16, pressed, _ bool) error {
	f.unicodeCalls = append(f.unicodeCalls, unicodeEvent{codepoint: codepoint, down: pressed})
	return nil
}

func (f *fakeClient) SendMouse(x, y int, buttons uint16) error {
	f.mouseEvents = append(f.mouseEvents, mouseEvent{x: x, y: y, flags: buttons})
	return nil
}

func (f *fakeClient) SendMouseX(_ int, _ int, _ uint16) error { return nil }

func (f *fakeClient) SendMouseWheel(x, y int, delta int, horizontal bool) error {
	f.wheelEvents = append(f.wheelEvents, wheelEvent{x: x, y: y, delta: delta, horizontal: horizontal})
	return nil
}

func (f *fakeClient) SetClipboard(text string) error {
	f.clipboards = append(f.clipboards, text)
	return nil
}

func (f *fakeClient) CanResize() bool { return f.canResize }

func (f *fakeClient) ResizeDisplay(width, height int, scale uint32) error {
	f.resizes = append(f.resizes, resizeCall{width: width, height: height, scale: scale})
	return nil
}

func (f *fakeClient) FramebufferDims() (int, int) { return f.dimsW, f.dimsH }

func (f *fakeClient) ReadRectBGRA(_ []byte, _, _, _, _, _ int, _ func(int, int, int, int, []byte, int)) {
}

// TestHandleMouseMovePressRelease 验证鼠标移动/按下/抬起只发变化量。
func TestHandleMouseMovePressRelease(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)

	// 纯移动：PtrFlagsMove。
	if err := s.handleMouse([]string{"10", "20", "0"}); err != nil {
		t.Fatalf("移动失败: %v", err)
	}
	if len(fake.mouseEvents) != 1 || fake.mouseEvents[0].flags != pdu.PtrFlagsMove {
		t.Fatalf("移动事件 = %+v, want 仅 PtrFlagsMove", fake.mouseEvents)
	}

	// 左键按下：Button1|Down，不带 PtrFlagsMove（带 MOVE 会被 Windows 当作纯移动而忽略按键）。
	if err := s.handleMouse([]string{"10", "20", "1"}); err != nil {
		t.Fatalf("按下失败: %v", err)
	}
	last := fake.mouseEvents[len(fake.mouseEvents)-1]
	if last.flags != pdu.PtrFlagsButton1|pdu.PtrFlagsDown {
		t.Fatalf("按下事件 flags = 0x%X, want 0x%X", last.flags, pdu.PtrFlagsButton1|pdu.PtrFlagsDown)
	}

	// 右键追加按下（按钮状态 1|4=5）：只发 Button3 的按下。
	if err := s.handleMouse([]string{"10", "20", "5"}); err != nil {
		t.Fatalf("右键按下失败: %v", err)
	}
	last = fake.mouseEvents[len(fake.mouseEvents)-1]
	if last.flags != pdu.PtrFlagsButton3|pdu.PtrFlagsDown {
		t.Fatalf("右键按下事件 flags = 0x%X, want 0x%X", last.flags, pdu.PtrFlagsButton3|pdu.PtrFlagsDown)
	}

	// 全部抬起（0）：只发两个抬起事件（Button1、Button3），无 Down 位。
	before := len(fake.mouseEvents)
	if err := s.handleMouse([]string{"10", "20", "0"}); err != nil {
		t.Fatalf("抬起失败: %v", err)
	}
	if len(fake.mouseEvents)-before != 2 {
		t.Fatalf("抬起事件数 = %d, want 2", len(fake.mouseEvents)-before)
	}
	for _, ev := range fake.mouseEvents[before:] {
		if ev.flags&pdu.PtrFlagsDown != 0 {
			t.Fatalf("抬起事件带 Down 位: 0x%X", ev.flags)
		}
	}
}

// TestHandleMouseWheelEdge 验证滚轮只在按下沿发一格事件（按住不重复、抬起后可再滚）。
func TestHandleMouseWheelEdge(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)

	// 滚轮上（bit 8）按下沿：+120 垂直。
	if err := s.handleMouse([]string{"5", "6", "8"}); err != nil {
		t.Fatalf("滚轮上失败: %v", err)
	}
	if len(fake.wheelEvents) != 1 || fake.wheelEvents[0].delta != wheelNotch || fake.wheelEvents[0].horizontal {
		t.Fatalf("滚轮上事件 = %+v, want 一格 +120 垂直", fake.wheelEvents)
	}

	// 按住不动（同一掩码重复上报）：不发新事件。
	if err := s.handleMouse([]string{"5", "6", "8"}); err != nil {
		t.Fatalf("按住上报失败: %v", err)
	}
	if len(fake.wheelEvents) != 1 {
		t.Fatalf("按住重复发了滚轮事件: %+v", fake.wheelEvents)
	}

	// 抬起后再滚下（bit 16）：-120。
	if err := s.handleMouse([]string{"5", "6", "0"}); err != nil {
		t.Fatalf("抬起失败: %v", err)
	}
	if err := s.handleMouse([]string{"5", "6", "16"}); err != nil {
		t.Fatalf("滚轮下失败: %v", err)
	}
	if len(fake.wheelEvents) != 2 || fake.wheelEvents[1].delta != -wheelNotch {
		t.Fatalf("滚轮下事件 = %+v, want -120", fake.wheelEvents[1:])
	}

	// 水平滚轮（bit 32/64）：左负右正。
	if err := s.handleMouse([]string{"5", "6", "32"}); err != nil {
		t.Fatalf("滚轮左失败: %v", err)
	}
	if err := s.handleMouse([]string{"5", "6", "64"}); err != nil {
		t.Fatalf("滚轮右失败: %v", err)
	}
	if len(fake.wheelEvents) != 4 {
		t.Fatalf("水平滚轮事件数 = %d, want 4", len(fake.wheelEvents))
	}
	if !fake.wheelEvents[2].horizontal || fake.wheelEvents[2].delta != -wheelNotch {
		t.Fatalf("滚轮左事件 = %+v, want -120 水平", fake.wheelEvents[2])
	}
	if !fake.wheelEvents[3].horizontal || fake.wheelEvents[3].delta != wheelNotch {
		t.Fatalf("滚轮右事件 = %+v, want +120 水平", fake.wheelEvents[3])
	}
}

// TestHandleKeyNamed 验证命名键直发扫描码。
func TestHandleKeyNamed(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)

	if err := s.handleKey([]string{"65293", "1"}); err != nil { // 0xFF0D Enter
		t.Fatalf("Enter 失败: %v", err)
	}
	if len(fake.keyEvents) != 1 || fake.keyEvents[0].code != 0x1C || !fake.keyEvents[0].down {
		t.Fatalf("Enter 事件 = %+v, want 0x1C down", fake.keyEvents)
	}

	// Delete = 扩展键 0xE000|0x53。
	if err := s.handleKey([]string{"65535", "0"}); err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}
	if last := fake.keyEvents[len(fake.keyEvents)-1]; last.code != extended|0x53 || last.down {
		t.Fatalf("Delete 事件 = %+v, want 0xE053 up", last)
	}
}

// TestHandleKeyShiftedChar 验证上挡位字符自动补按/补放 Shift。
func TestHandleKeyShiftedChar(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)

	// 'A'（keysym 0x41）在美式键盘 = 0x1E + Shift。
	if err := s.handleKey([]string{"65", "1"}); err != nil {
		t.Fatalf("按下 A 失败: %v", err)
	}
	if len(fake.keyEvents) != 2 {
		t.Fatalf("按下 A 应发 Shift+按键两个事件, got %+v", fake.keyEvents)
	}
	if fake.keyEvents[0].code != shiftCode || !fake.keyEvents[0].down {
		t.Fatalf("补按 Shift 事件 = %+v, want 0x2A down", fake.keyEvents[0])
	}
	if fake.keyEvents[1].code != 0x1E || !fake.keyEvents[1].down {
		t.Fatalf("A 按键事件 = %+v, want 0x1E down", fake.keyEvents[1])
	}

	if err := s.handleKey([]string{"65", "0"}); err != nil {
		t.Fatalf("抬起 A 失败: %v", err)
	}
	if len(fake.keyEvents) != 4 {
		t.Fatalf("抬起 A 应发按键+Shift 两个事件, got %+v", fake.keyEvents[2:])
	}
	if fake.keyEvents[2].code != 0x1E || fake.keyEvents[2].down {
		t.Fatalf("A 抬起事件 = %+v, want 0x1E up", fake.keyEvents[2])
	}
	if fake.keyEvents[3].code != shiftCode || fake.keyEvents[3].down {
		t.Fatalf("补放 Shift 事件 = %+v, want 0x2A up", fake.keyEvents[3])
	}
}

// TestHandleKeyShiftHeld 验证 Shift 已按下时不重复补按（组合键 Ctrl+A 场景）。
func TestHandleKeyShiftHeld(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)

	// 先按下 Shift_L（0xFFE1）。
	if err := s.handleKey([]string{"65505", "1"}); err != nil {
		t.Fatalf("按下 Shift 失败: %v", err)
	}
	if !s.shift {
		t.Fatalf("Shift 状态未被跟踪")
	}
	before := len(fake.keyEvents)
	if err := s.handleKey([]string{"65", "1"}); err != nil {
		t.Fatalf("按下 A 失败: %v", err)
	}
	if len(fake.keyEvents)-before != 1 {
		t.Fatalf("Shift 已按住时补发了 Shift: %+v", fake.keyEvents[before:])
	}

	// 抬起时也不应补放（Shift 仍被用户按住）。
	if err := s.handleKey([]string{"65", "0"}); err != nil {
		t.Fatalf("抬起 A 失败: %v", err)
	}
	if len(fake.keyEvents)-before != 2 {
		t.Fatalf("Shift 已按住时补放了 Shift: %+v", fake.keyEvents[before:])
	}
}

// TestHandleKeyUnicode 验证非拉丁字符走 Unicode 事件。
func TestHandleKeyUnicode(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)

	// '中' U+4E00 → Unicode keysym 0x01004E00 = 16797184。
	if err := s.handleKey([]string{"16797184", "1"}); err != nil {
		t.Fatalf("Unicode 按键失败: %v", err)
	}
	if len(fake.unicodeCalls) != 1 || fake.unicodeCalls[0].codepoint != 0x4E00 || !fake.unicodeCalls[0].down {
		t.Fatalf("Unicode 事件 = %+v, want 0x4E00 down", fake.unicodeCalls)
	}
}

// TestHandleResize 验证 size 指令走 disp 通道且宽度取偶。
func TestHandleResize(t *testing.T) {
	fake := &fakeClient{canResize: true}
	s := newSession(fake)

	if err := s.handleResize([]string{"1921", "1080"}); err != nil {
		t.Fatalf("resize 失败: %v", err)
	}
	if len(fake.resizes) != 1 || fake.resizes[0].width != 1920 || fake.resizes[0].height != 1080 {
		t.Fatalf("ResizeDisplay = %+v, want 1920x1080（宽度取偶）", fake.resizes)
	}

	// CanResize=false：忽略。
	fake2 := &fakeClient{canResize: false}
	s2 := newSession(fake2)
	if err := s2.handleResize([]string{"1920", "1080"}); err != nil {
		t.Fatalf("resize 失败: %v", err)
	}
	if len(fake2.resizes) != 0 {
		t.Fatalf("disp 未就绪时不应发送 resize: %+v", fake2.resizes)
	}

	// 越界尺寸：忽略。
	if err := s.handleResize([]string{"100", "100"}); err != nil {
		t.Fatalf("小尺寸失败: %v", err)
	}
	if len(fake.resizes) != 1 {
		t.Fatalf("越界尺寸不应发送 resize: %+v", fake.resizes)
	}
}

// TestMarkDirtyCollapse 验证脏矩形超过 maxDirty 后折叠成包围盒。
func TestMarkDirtyCollapse(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)
	fake.dimsW, fake.dimsH = 800, 600
	s.syncSize()
	// 先消费掉 syncSize 的整屏脏矩形，再专门测折叠。
	sized, _, _, rects, _, has := s.collect()
	if !has || !sized || len(rects) != 1 {
		t.Fatalf("首帧 collect = (sized=%v, %d rects, has=%v), want sized + 整屏", sized, len(rects), has)
	}
	for x := 0; x <= maxDirty; x++ {
		s.markDirty(10+x*10, 10, 5, 5)
	}
	_, _, _, rects, _, has = s.collect()
	if !has || len(rects) != 1 {
		t.Fatalf("折叠后脏矩形数 = %d (has=%v), want 1", len(rects), has)
	}
	// 折叠结果应是这批矩形的包围盒（x: 10..10+maxDirty*10+5）。
	wantWidth := maxDirty*10 + 5
	if rects[0].X != 10 || rects[0].Width != wantWidth {
		t.Fatalf("包围盒 = %+v, want x=10 宽=%d", rects[0], wantWidth)
	}
}

// TestMarkDirtyContainment 验证被覆盖的矩形去重、覆盖别人的矩形替换。
func TestMarkDirtyContainment(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)
	fake.dimsW, fake.dimsH = 1000, 800
	s.syncSize()
	_, _, _, _, _, _ = s.collect() // 消费整屏脏矩形

	s.markDirty(100, 100, 50, 50)
	s.markDirty(110, 110, 10, 10) // 被覆盖，不新增
	_, _, _, rects, _, has := s.collect()
	if !has || len(rects) != 1 || rects[0].X != 100 {
		t.Fatalf("被覆盖矩形应去重: %+v (has=%v)", rects, has)
	}

	s.markDirty(100, 100, 50, 50)
	s.markDirty(90, 90, 80, 80) // 覆盖前者，替换
	_, _, _, rects, _, _ = s.collect()
	if len(rects) != 1 || rects[0].X != 90 || rects[0].Width != 80 {
		t.Fatalf("覆盖矩形应替换: %+v", rects)
	}
}

// TestCollectSized 验证 resize 后首帧带 size 标记与整屏矩形。
func TestCollectSized(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)
	fake.dimsW, fake.dimsH = 1920, 1080
	s.syncSize()
	sized, width, height, rects, _, has := s.collect()
	if !has || !sized || width != 1920 || height != 1080 || len(rects) != 1 {
		t.Fatalf("首帧 collect = (sized=%v, %dx%d, %d rects, has=%v)",
			sized, width, height, len(rects), has)
	}
}

// TestClipboardRoundTrip 验证服务端剪贴板入站（SetClipboard）与出站流编码。
func TestClipboardRoundTrip(t *testing.T) {
	fake := &fakeClient{}
	s := newSession(fake)

	// 入站：clipboard → blob(base64 "hello rdp") → end。
	encoded := "aGVsbG8gcmRw" // "hello rdp"
	for _, ins := range []ClientInstruction{
		{Opcode: "clipboard", Args: []string{"0", "text/plain"}},
		{Opcode: "blob", Args: []string{"0", encoded}},
		{Opcode: "end", Args: []string{"0"}},
	} {
		if err := s.handleInput(ins, nil); err != nil {
			t.Fatalf("入站剪贴板指令失败: %v", err)
		}
	}
	if len(fake.clipboards) != 1 || fake.clipboards[0] != "hello rdp" {
		t.Fatalf("入站剪贴板 = %+v, want [hello rdp]", fake.clipboards)
	}

	// 出站：OnClipboardText → collect 带出文本。
	s.storeServerClipboard(strings.Repeat("字", 5000)) // 15000 字节 UTF-8
	_, _, _, _, clipboard, has := s.collect()
	if !has || clipboard == "" {
		t.Fatalf("出站剪贴板未被 collect 带出")
	}
	instructions := clipboardInstructions("1", clipboard)
	if instructions[0].Opcode != "clipboard" || instructions[len(instructions)-1].Opcode != "end" {
		t.Fatalf("出站流首尾指令错误: %s ... %s", instructions[0].Opcode, instructions[len(instructions)-1].Opcode)
	}
	blobCount := 0
	for _, ins := range instructions {
		if ins.Opcode == "blob" {
			blobCount++
			if len(ins.Args[1]) > clipboardChunkSize {
				t.Fatalf("blob 分片超长: %d", len(ins.Args[1]))
			}
		}
	}
	if blobCount < 2 {
		t.Fatalf("15000 字节应有多个分片, got %d", blobCount)
	}
}
