package change

import (
	"fmt"
	"strings"
)

// maxDiffLines 限制参与对齐的行数。对齐是 O(n*m)，1500 行大约占 9MB 临时内存、
// 耗时几毫秒，对配置文件足够。更大的文件退化为「只给增删行数」的粗粒度结果。
const maxDiffLines = 1500

// maxDiffBytes 限制落库正文大小。一个 100MB 的「配置文件」不能把数据库撑爆。
const maxDiffBytes = 64 * 1024

// MakeDiff 生成两段**已脱敏**文本之间的 unified 风格差异。
//
// 正文刻意由脱敏后的输入产生：若先 diff 再脱敏，diff 的三行上下文会把
// 脱敏刚删掉的密钥原样带出来。
//
// 参数 Parameters:
//   - before (string): 变更前正文（已脱敏）。
//   - after (string): 变更后正文（已脱敏）。
//
// 返回 Returns:
//   - body (string): unified diff 正文。
//   - added (int): 新增行数。
//   - removed (int): 删除行数。
//   - truncated (bool): 是否因超限被截断。
func MakeDiff(before, after string) (body string, added, removed int, truncated bool) {
	bl := splitDiffLines(before)
	al := splitDiffLines(after)

	if len(bl) > maxDiffLines || len(al) > maxDiffLines {
		// 粗粒度模式：不对齐，只统计行数并给一段说明。
		added, removed = coarseCounts(bl, al)
		body = fmt.Sprintf("(文件过大，仅统计变更：+%d −%d 行)\n", added, removed)
		return body, added, removed, true
	}

	ops := alignLines(bl, al)
	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("@@ -1,%d +1,%d @@\n", len(bl), len(al)))
	for _, op := range ops {
		switch op.kind {
		case opSame:
			builder.WriteString(" " + op.text + "\n")
		case opAdd:
			builder.WriteString("+" + op.text + "\n")
			added++
		case opDel:
			builder.WriteString("-" + op.text + "\n")
			removed++
		}
		if builder.Len() > maxDiffBytes {
			truncated = true
			builder.WriteString("... (截断)\n")
			return builder.String(), added, removed, truncated
		}
	}
	return builder.String(), added, removed, truncated
}

// opKind 是差异操作类型。
type opKind int

const (
	// opSame 未变化行。
	opSame opKind = iota
	// opAdd 新增行。
	opAdd
	// opDel 删除行。
	opDel
)

// diffOp 是一条差异操作。
type diffOp struct {
	// kind 操作类型。
	kind opKind
	// text 行内容。
	text string
}

// alignLines 用经典 LCS 对齐两个行序列，产出 same/add/del 操作流。
//
// 参数 Parameters:
//   - a ([]string): 变更前行。
//   - b ([]string): 变更后行。
//
// 返回 Returns:
//   - ops ([]diffOp): 操作流。
func alignLines(a, b []string) []diffOp {
	n, m := len(a), len(b)
	// dp[i][j] = a[i:] 与 b[j:] 的 LCS 长度。
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	ops := make([]diffOp, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			ops = append(ops, diffOp{opSame, a[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			ops = append(ops, diffOp{opDel, a[i]})
			i++
		} else {
			ops = append(ops, diffOp{opAdd, b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{opDel, a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{opAdd, b[j]})
	}
	return ops
}

// coarseCounts 是超大文件的退化方案：按行多重集比较。
//
// 参数 Parameters:
//   - a ([]string): 变更前行。
//   - b ([]string): 变更后行。
//
// 返回 Returns:
//   - added (int): 新增行数。
//   - removed (int): 删除行数。
func coarseCounts(a, b []string) (added, removed int) {
	count := make(map[string]int, len(a))
	for _, line := range a {
		count[line]++
	}
	for _, line := range b {
		if count[line] > 0 {
			count[line]--
		} else {
			added++
		}
	}
	for _, v := range count {
		if v > 0 {
			removed += v
		}
	}
	return added, removed
}

// splitDiffLines 按 "\n" 切分，且不把「文件末尾的换行」产生成空元素
// （否则每一次变更都会多出一行伪差异）。
//
// 参数 Parameters:
//   - s (string): 正文。
//
// 返回 Returns:
//   - lines ([]string): 行列表。
func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

// ContentChanged 是廉价的「到底变了没」判断：内容相同绝不能产生事件
// （touch、chmod、备份还原都落在这里）。
//
// 参数 Parameters:
//   - before (string): 变更前正文。
//   - after (string): 变更后正文。
//
// 返回 Returns:
//   - changed (bool): 是否真的变了。
func ContentChanged(before, after string) bool {
	return before != after
}
