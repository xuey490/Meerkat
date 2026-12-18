// Package ids 收编客户端各处重复的随机 ID 生成（P2-3）：原先 spool 批次 ID、
// perception 信号 ID、transport boot ID 三份各自实现了同一段「16 字节
// crypto/rand → hex」代码，此处统一为一个入口。
package ids

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// New 返回 32 字符小写 hex 随机 ID（16 字节熵）。
//
// crypto/rand 失败时回退纳秒时间戳字符串，保证 ID 永不为空（仅降级为
// 可预测且可能碰撞，正常环境不会走到；原三处实现的回退格式略有差异，
// 统一取多数派的十进制形式，回退路径本身没有格式契约）。
func New() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw)
}
