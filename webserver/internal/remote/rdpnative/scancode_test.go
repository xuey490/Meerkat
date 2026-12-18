package rdpnative

import "testing"

// TestNamedKeysymCode 验证命名键 keysym → PC/AT set 1 扫描码映射。
func TestNamedKeysymCode(t *testing.T) {
	tests := []struct {
		name   string
		keysym uint32
		want   uint16
	}{
		{"Enter", 0xFF0D, 0x1C},
		{"Tab", 0xFF09, 0x0F},
		{"Backspace", 0xFF08, 0x0E},
		{"Escape", 0xFF1B, 0x01},
		{"Delete(扩展键)", 0xFFFF, extended | 0x53},
		{"Insert(扩展键)", 0xFF63, extended | 0x52},
		{"Home(扩展键)", 0xFF50, extended | 0x47},
		{"Left(扩展键)", 0xFF51, extended | 0x4B},
		{"Up(扩展键)", 0xFF52, extended | 0x48},
		{"PageDown(扩展键)", 0xFF56, extended | 0x51},
		{"ShiftL", 0xFFE1, 0x2A},
		{"ShiftR", 0xFFE2, 0x36},
		{"ControlR(扩展键)", 0xFFE4, extended | 0x1D},
		{"SuperL(Win键)", 0xFFEB, extended | 0x5B},
		{"KP5", 0xFFB5, 0x4C},
		{"KP7", 0xFFB7, 0x47},
		{"KPDivide(扩展键)", 0xFFAF, extended | 0x35},
		{"KPEnter(扩展键)", 0xFF8D, extended | 0x1C},
		{"F1", 0xFFBE, 0x3B},
		{"F5", 0xFFC2, 0x3F},
		{"F10", 0xFFC7, 0x44},
		{"F11", 0xFFC8, 0x57},
		{"F12", 0xFFC9, 0x58},
		{"未知字符键无映射", 0x0061, 0},
		{"Pause 刻意不映射", 0xFF13, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := namedKeysymCode(tt.keysym); got != tt.want {
				t.Fatalf("namedKeysymCode(0x%X) = 0x%X, want 0x%X", tt.keysym, got, tt.want)
			}
		})
	}
}

// TestRuneCode 验证美式键盘字符 → 扫描码（含上挡位 Shift 标记）。
func TestRuneCode(t *testing.T) {
	tests := []struct {
		r         rune
		wantCode  uint16
		wantShift bool
		wantOk    bool
	}{
		{'q', 0x10, false, true},
		{'1', 0x02, false, true},
		{'a', 0x1E, false, true},
		{'z', 0x2C, false, true},
		{' ', 0x39, false, true},
		{'A', 0x1E, true, true},
		{'Z', 0x2C, true, true},
		{'!', 0x02, true, true},
		{'@', 0x03, true, true},
		{'?', 0x35, true, true},
		{':', 0x27, true, true},
		{'~', 0x29, true, true},
		{'|', 0x2B, true, true},
		{'中', 0, false, false},
	}
	for _, tt := range tests {
		code, ok := runeCode(tt.r)
		if ok != tt.wantOk {
			t.Fatalf("runeCode(%q) ok = %v, want %v", tt.r, ok, tt.wantOk)
		}
		if !ok {
			continue
		}
		if code.code != tt.wantCode || code.shift != tt.wantShift {
			t.Fatalf("runeCode(%q) = {0x%X, shift=%v}, want {0x%X, shift=%v}",
				tt.r, code.code, code.shift, tt.wantCode, tt.wantShift)
		}
	}
}
