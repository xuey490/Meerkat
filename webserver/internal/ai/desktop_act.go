package ai

import (
	"fmt"
	"strings"

	"github.com/company/monitor-webserver/internal/remote/vncnative"
)

// keysymNames 是 desktop_act 的 key 名称 → X11 keysym 映射。
var keysymNames = map[string]uint32{
	"enter": 0xff0d, "return": 0xff0d,
	"tab": 0xff09,
	"esc": 0xff1b, "escape": 0xff1b,
	"backspace": 0xff08, "delete": 0xffff, "del": 0xffff,
	"home": 0xff50, "end": 0xff57,
	"pageup": 0xff55, "pagedown": 0xff56,
	"left": 0xff51, "up": 0xff52, "right": 0xff53, "down": 0xff54,
	"space": 0x20,
	"f1":    0xffbe, "f2": 0xffbf, "f3": 0xffc0, "f4": 0xffc1, "f5": 0xffc2,
	"f6": 0xffc3, "f7": 0xffc4, "f8": 0xffc5, "f9": 0xffc6, "f10": 0xffc7,
	"f11": 0xffc8, "f12": 0xffc9,
	"printscreen":     0xff61,
	"ctrl+alt+delete": 0xffff, // 组合键一期简化为 Delete；完整组合键在后续版本支持
}

// RunDesktopAct 执行一次桌面操作（action: click/double_click/right_click/move/type/key）。
// 由 app 装配层以闭包注入 ChatDeps.DesktopAct。
func RunDesktopAct(handle *vncnative.AISession, action, text, keyName string, x, y int) error {
	if handle == nil {
		return fmt.Errorf("VNC 会话不可用")
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "click", "double_click", "right_click":
		double := strings.EqualFold(action, "double_click")
		right := strings.EqualFold(action, "right_click")
		return handle.Click(x, y, double, right)
	case "move":
		return handle.Move(x, y)
	case "type":
		if text == "" {
			return fmt.Errorf("type 操作需要 text 参数")
		}
		return handle.TypeText(text)
	case "key":
		keysym, ok := keysymNames[strings.ToLower(strings.TrimSpace(keyName))]
		if !ok {
			// 单个可打印字符按 Latin-1 keysym 处理。
			runes := []rune(keyName)
			if len(runes) == 1 && runes[0] >= 0x20 && runes[0] <= 0xff {
				keysym = uint32(runes[0])
			} else {
				return fmt.Errorf("不支持的按键名: %s", keyName)
			}
		}
		return handle.Key(keysym)
	}
	return fmt.Errorf("不支持的桌面操作: %s", action)
}
