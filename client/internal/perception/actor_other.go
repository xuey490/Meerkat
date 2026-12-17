//go:build !linux

// Windows 的操作者归因占位：Phase 2 走会话查询 API（klist/quser）。
package perception

// inferActor Windows 占位：恒 unknown。
func inferActor() Actor { return Actor{Kind: "unknown", Confidence: "unknown"} }
