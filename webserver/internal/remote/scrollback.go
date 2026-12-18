package remote

import (
	"strings"
	"sync"
)

// ScrollbackMaxLines 是 AI 读屏缓冲保留的最大行数（同 Motty 的 terminal_read 上限量级）。
const ScrollbackMaxLines = 500

// Scrollback 是一个终端会话的纯文本滚动缓冲：旁路接收原始 pty 输出，剥离 ANSI
// 转义序列后按行保留最近 N 行，供 AI 助手读屏（问答上下文与 terminal_read 工具）。
//
// 这是整屏的近似视图：不解析光标定位等全屏语义（如 vim），遇到全屏程序时内容
// 以追加文本呈现，供语言模型理解足够的状态线索。
type Scrollback struct {
	mu      sync.Mutex
	lines   []string
	max     int
	pending strings.Builder // 末尾未成行的内容
}

// NewScrollback 创建保留 max 行的滚动缓冲（<=0 用默认 500）。
func NewScrollback(max int) *Scrollback {
	if max <= 0 {
		max = ScrollbackMaxLines
	}
	return &Scrollback{max: max}
}

// ansiEscape 判断是否处于 CSI/OSC 转义序列中所需的终点集合。
// 采用轻量状态机而非正则：pty 输出热路径上正则分配开销不可忽视。
type ansiState int

const (
	ansiText ansiState = iota
	ansiEsc            // 收到 ESC
	ansiCSI            // ESC[ ... 参数字节
	ansiOSC            // ESC] ... 字符串（BEL 或 ST 结束）
)

// stripANSI 剥离 ANSI 转义序列与控制字符（保留换行），把 \r\n 归一为 \n。
func stripANSI(input string) string {
	var b strings.Builder
	b.Grow(len(input))
	state := ansiText
	for i := 0; i < len(input); i++ {
		c := input[i]
		switch state {
		case ansiText:
			switch {
			case c == 0x1b:
				state = ansiEsc
			case c == '\r':
				// \r\n 归一；孤立的 \r 视为回行首（覆盖式刷新）——丢弃。
				if i+1 < len(input) && input[i+1] == '\n' {
					b.WriteByte('\n')
					i++
				}
			case c == '\b' || c == 0x07:
				// 退格与响铃不进入文本。
			case c < 0x20 && c != '\n' && c != '\t':
				// 其余控制字符丢弃。
			default:
				b.WriteByte(c)
			}
		case ansiEsc:
			switch c {
			case '[':
				state = ansiCSI
			case ']':
				state = ansiOSC
			case '(', ')', '=', '>':
				// 字符集切换等两字节序列，直接吞掉。
				state = ansiText
			default:
				state = ansiText
			}
		case ansiCSI:
			// 参数字节 0x30-0x3F、中间字节 0x20-0x2F，终点 0x40-0x7E。
			if c >= 0x40 && c <= 0x7e {
				state = ansiText
			}
		case ansiOSC:
			if c == 0x07 { // BEL
				state = ansiText
			} else if c == 0x1b && i+1 < len(input) && input[i+1] == '\\' { // ST
				i++
				state = ansiText
			}
		}
	}
	return b.String()
}

// Write 旁路写入一段原始终端输出。
func (s *Scrollback) Write(p []byte) {
	if len(p) == 0 {
		return
	}
	text := stripANSI(string(p))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.consume(text)
}

// consume 把已剥离 ANSI 的文本按行并入缓冲。
func (s *Scrollback) consume(text string) {
	if text == "" {
		return
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if i == len(lines)-1 {
			// 最后一段可能是未完成的行。
			if text == "" || strings.HasSuffix(text, "\n") {
				s.pushLine(line)
			} else {
				s.pending.WriteString(line)
			}
			continue
		}
		s.pending.WriteString(line)
		s.pushLine(s.pending.String())
		s.pending.Reset()
	}
}

// pushLine 追加一个完整行并维持窗口大小。
func (s *Scrollback) pushLine(line string) {
	line = strings.TrimRight(line, " \t")
	s.lines = append(s.lines, line)
	if len(s.lines) > s.max {
		s.lines = s.lines[len(s.lines)-s.max:]
	}
}

// Tail 返回末尾 lines 行文本（lines<=0 取全部保留行）。scope 为 "scrollback" 时
// 同样返回最近的行；本缓冲即滚动历史，可见屏与回滚共用一个视图。
func (s *Scrollback) Tail(lines int, scope string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := make([]string, 0, len(s.lines)+1)
	all = append(all, s.lines...)
	if pending := s.pending.String(); pending != "" {
		all = append(all, pending)
	}
	if len(all) == 0 {
		return ""
	}
	if lines <= 0 || lines > len(all) {
		lines = len(all)
	}
	out := all[len(all)-lines:]
	_ = scope
	return strings.Join(out, "\n")
}

// CaptureOutput 旁路消费原始 pty 输出：AI 命令执行期间先过探针（剥掉完成标记，
// 用户侧滚动缓冲只见命令本身），平时直接写滚动缓冲。
func (t *Terminal) CaptureOutput(p []byte) {
	if t.screen == nil {
		return
	}
	t.tapMu.Lock()
	tap := t.tap
	t.tapMu.Unlock()
	if tap != nil {
		display, _ := tap.Feed(p)
		if len(display) > 0 {
			t.screen.Write(display)
		}
		return
	}
	t.screen.Write(p)
}

// ScreenText 返回终端最近若干行的纯文本（AI 读屏）。
// lines<=0 取缓冲内全部；scope 仅作语义标注（screen/scrollback 共用同一缓冲）。
func (t *Terminal) ScreenText(lines int, scope string) string {
	if t.screen == nil {
		return ""
	}
	return t.screen.Tail(lines, scope)
}

// WriteScrollback 把探针摘除时剩下的残余显示并入滚动缓冲（保持用户视角完整）。
func (t *Terminal) WriteScrollback(p []byte) {
	if t.screen != nil && len(p) > 0 {
		t.screen.Write(p)
	}
}
