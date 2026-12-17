package perception

import (
	"fmt"
	"strings"
)

// 本文件对标 OpsMini internal/change/diff.go：行级 LCS unified diff。
//
// 正文刻意由「已脱敏」的文本生成——先 diff 后脱敏，三行上下文就会把
// 打码想删掉的密码原样带出去。

// maxDiffLines 限制参与对齐的行数。对齐是 O(n*m)，1500 行约 9MB 草稿内存
// 与几毫秒耗时，对配置文件足够。更大的文件按粗计数报告而不是逐行 diff。
const maxDiffLines = 1500

// maxDiffBytes 限制落库正文大小。
const maxDiffBytes = 32 * 1024

// MakeDiff 在两段已脱敏文本之间产出 unified 风格 diff 与增删行数。
func MakeDiff(before, after string) (body string, added, removed int, truncated bool) {
	bl := splitLines(before)
	al := splitLines(after)

	if len(bl) > maxDiffLines || len(al) > maxDiffLines {
		// 粗模式：不对齐，只给计数与短摘要。
		added, removed = coarseCounts(bl, al)
		body = fmt.Sprintf("(文件过大，仅统计变更：+%d −%d 行)\n", added, removed)
		return body, added, removed, true
	}

	ops := align(bl, al)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("@@ -1,%d +1,%d @@\n", len(bl), len(al)))
	for _, op := range ops {
		switch op.kind {
		case opSame:
			b.WriteString(" " + op.text + "\n")
		case opAdd:
			b.WriteString("+" + op.text + "\n")
			added++
		case opDel:
			b.WriteString("-" + op.text + "\n")
			removed++
		}
		if b.Len() > maxDiffBytes {
			truncated = true
			b.WriteString("... (截断)\n")
			return b.String(), added, removed, truncated
		}
	}
	return b.String(), added, removed, truncated
}

type opKind int

const (
	opSame opKind = iota
	opAdd
	opDel
)

type diffOp struct {
	kind opKind
	text string
}

// align 经典 LCS，输出 same/add/del 操作序列。
func align(a, b []string) []diffOp {
	n, m := len(a), len(b)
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

// coarseCounts 超大文件的兜底：按行多重集比较计数。
func coarseCounts(a, b []string) (added, removed int) {
	count := make(map[string]int, len(a))
	for _, l := range a {
		count[l]++
	}
	for _, l := range b {
		if count[l] > 0 {
			count[l]--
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

// splitLines 按 "\n" 切分；文件末尾的换行不产生多余的空行元素
// （否则每次变更都会多出一条幽灵 diff 行）。
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}
