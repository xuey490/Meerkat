package perception

// 日志文本归一化的共享工具（正则与 itoa），logwatch 模板分析用。
// 抽到无构建标签的文件里：模板分析只在 Linux 上运行，但正则表编译一次
// 全局复用，Windows 构建引用也不报错。

import "regexp"

var (
	reDigits = regexp.MustCompile(`\d+`)
	reHex    = regexp.MustCompile(`0x[0-9a-fA-F]+`)
	reUUID   = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	reIP     = regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`)
	reSpaces = regexp.MustCompile(`\s+`)
)

// itoa64 是不依赖 fmt 的整数转字符串（信号路径上避免 fmt 分配）。
func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
