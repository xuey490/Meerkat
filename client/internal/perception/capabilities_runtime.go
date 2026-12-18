package perception

import "runtime"

// runtimeSupported 报告某类信号采集在当前运行平台上是否有实现。
//
// 与能力声明分开：Capability 还会叠加管理员开关与运行时可用性，这一层只回答
// 「这个平台上有没有写这个采集器」。
func runtimeSupported(kind string) bool {
	switch runtime.GOOS {
	case "linux":
		// Linux 六路全通：/var/log、auth.log、/proc/net/tcp 都在预期位置。
		return true
	case "windows":
		switch kind {
		case SignalKindLog:
			// Windows 日志在事件日志（.evtx），文本 tail 实现不适用（对齐 OpsMini）。
			return false
		default:
			return true
		}
	default:
		switch kind {
		case SignalKindNet, SignalKindAuth, SignalKindLog:
			return false
		default:
			return true
		}
	}
}
