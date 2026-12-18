package rdpnative

// scancode.go 把 Guacamole 的 X11 keysym 翻译成 PC/AT set 1 扫描码。
// RDP 服务端按会话告知的键盘布局（美式英语）把扫描码映射回字符。
// 扩展键（方向键、Home、Win 键等灰色键）用 0xE000 前缀表示，
// 即 rdpcore.Client.SendKeyboard 接受的形式。
// 移植自 motty internal/desktop/rdp/scancode.go（见项目 NOTICE）。

// keysym 常量（X11）。
const (
	keysymShiftL      = 0xFFE1
	keysymShiftR      = 0xFFE2
	extended          = 0xE000
	shiftCode         = 0x2A // 左 Shift 的扫描码，供需要 Shift 的字符补按
	keysymUnicodeBase = 0x01000000
)

// scancode 是一个键的扫描码，以及打出它时 Shift 是否需要按下
// （美式布局下该字符位于上挡位）。
type scancode struct {
	code  uint16
	shift bool
}

// namedKeysyms 是非字符键的 keysym → 扫描码映射。
var namedKeysyms = map[uint32]uint16{
	0xFF08: 0x0E,            // Backspace
	0xFF09: 0x0F,            // Tab
	0xFF0D: 0x1C,            // Enter
	0xFF1B: 0x01,            // Escape
	0xFFFF: extended | 0x53, // Delete
	0xFF14: 0x46,            // Scroll Lock
	// Pause 与 PrintScreen 的键盘序列是 6 字节特殊序列（E1 14 45 E1 9D C6 等），
	// SendKeyboard 的单扫描码形式表达不了，刻意不映射。
	0xFF50: extended | 0x47, // Home
	0xFF51: extended | 0x4B, // Left
	0xFF52: extended | 0x48, // Up
	0xFF53: extended | 0x4D, // Right
	0xFF54: extended | 0x50, // Down
	0xFF55: extended | 0x49, // Page Up
	0xFF56: extended | 0x51, // Page Down
	0xFF57: extended | 0x4F, // End
	0xFF63: extended | 0x52, // Insert
	0xFF67: extended | 0x5D, // Menu（右键菜单键）
	0xFF7F: 0x45,            // Num Lock
	0xFFE1: 0x2A,            // Shift Left
	0xFFE2: 0x36,            // Shift Right
	0xFFE3: 0x1D,            // Control Left
	0xFFE4: extended | 0x1D, // Control Right
	0xFFE5: 0x3A,            // Caps Lock
	0xFFE9: 0x38,            // Alt Left
	0xFFEA: extended | 0x38, // Alt Right
	0xFFEB: extended | 0x5B, // Super Left（Win 键）
	0xFFEC: extended | 0x5C, // Super Right
	// 小键盘。
	0xFF8D: extended | 0x1C, // KP Enter
	0xFFAA: 0x37,            // KP Multiply
	0xFFAB: 0x4E,            // KP Add
	0xFFAD: 0x4A,            // KP Subtract
	0xFFAE: 0x53,            // KP Decimal
	0xFFAF: extended | 0x35, // KP Divide
	0xFFB0: 0x52,            // KP 0
	0xFFB1: 0x4F,            // KP 1
	0xFFB2: 0x50,            // KP 2
	0xFFB3: 0x51,            // KP 3
	0xFFB4: 0x4B,            // KP 4
	0xFFB5: 0x4C,            // KP 5
	0xFFB6: 0x4D,            // KP 6
	0xFFB7: 0x47,            // KP 7
	0xFFB8: 0x48,            // KP 8
	0xFFB9: 0x49,            // KP 9
}

// funcKeysyms 是 F1..F24 的 keysym 起点（XK_F1 = 0xFFBE）。
const funcKeysymBase = 0xFFBE

// namedKeysymCode 返回命名键的扫描码，没有映射时返回 0。
func namedKeysymCode(keysym uint32) uint16 {
	if keysym >= funcKeysymBase && keysym < funcKeysymBase+24 {
		index := int(keysym - funcKeysymBase)
		if index < 10 {
			return 0x3B + uint16(index) // F1..F10
		}
		return 0x57 + uint16(index) - 10 // F11、F12
	}
	return namedKeysyms[keysym]
}

// usRows 是美式键盘的字符行：起始扫描码，以及该行不按/按住 Shift 时的字符。
// 移植自 motty internal/desktop/rdp/scancode.go。
var usRows = [...]struct {
	first          uint16
	plain, shifted string
}{
	{0x02, "1234567890-=", "!@#$%^&*()_+"},
	{0x10, "qwertyuiop[]", "QWERTYUIOP{}"},
	{0x1E, "asdfghjkl;'`", "ASDFGHJKL:\"~"},
	{0x2B, "\\", "|"},
	{0x2C, "zxcvbnm,./", "ZXCVBNM<>?"},
	{0x39, " ", " "},
}

// runeCodes 是字符 → 扫描码表（进程期建一次）。
var runeCodes = func() map[rune]scancode {
	table := make(map[rune]scancode, 100)
	for _, row := range usRows {
		for index, r := range row.plain {
			table[r] = scancode{code: row.first + uint16(index)}
		}
		for index, r := range row.shifted {
			if _, taken := table[r]; !taken {
				table[r] = scancode{code: row.first + uint16(index), shift: true}
			}
		}
	}
	return table
}()

// runeCode 返回在美式键盘上打出 r 的按键；该键不存在时 ok=false。
func runeCode(r rune) (scancode, bool) {
	code, ok := runeCodes[r]
	return code, ok
}
