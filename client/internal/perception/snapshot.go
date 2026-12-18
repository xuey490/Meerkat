package perception

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 变更前快照（本机保存，供回滚使用）。
//
// 与 OpsMini 的差异：OpsMini 是单机面板，快照与回滚都在本进程；我方是
// 「中心 + 多 Agent」，文件在 Agent 本机，因此快照落在 Agent 的 state 目录，
// 中心只保存快照索引（snapshotId），回滚时经 ChangeRestoreRequest 下发由
// Agent 自己写回——中心永远不直接改被管主机的文件系统。
//
// 安全约束（与 OpsMini 一致）：
//   - 只有「未发生脱敏」的文件才保存快照（含密码/私钥的文件绝不落明文副本）；
//   - 快照文件名只用快照 ID（受控字符集），防目录穿越；
//   - 回滚前先对当前内容另存一份 pre-restore 快照，回滚错了还能再回滚回来；
//   - 目标路径二次过 IsBlocked 校验。
const (
	// snapshotMaxPerDay 单日快照数量上限。
	snapshotMaxPerDay = 200
	// snapshotMaxTotal 快照目录总容量上限（500MB）。
	snapshotMaxTotal = 500 << 20
	// snapshotRetentionDays 快照保留天数。
	snapshotRetentionDays = 30
)

// snapshotStore 管理本机快照目录。
type snapshotStore struct {
	dir string
}

// newSnapshotStore 创建快照存储（目录：<state>/snapshots）。
func newSnapshotStore(stateDir string) *snapshotStore {
	return &snapshotStore{dir: filepath.Join(stateDir, "snapshots")}
}

// validSnapshotID 校验快照 ID 字符集（只允许字母数字下划线连字符）。
func validSnapshotID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// Save 保存一份变更前快照，返回快照 ID。
//
// 参数 Parameters:
//   - objectKey (string): 目标绝对路径。
//   - content ([]byte): 变更前内容（已脱敏且未发生打码，等价原文）。
//
// 返回 Returns:
//   - id (string): 快照 ID（形如 snap_xxxxxxxxxxxx）。
//   - err (error): 写入失败或超出配额时返回非 nil。
func (s *snapshotStore) Save(objectKey string, content []byte) (string, error) {
	if s == nil || s.dir == "" || strings.TrimSpace(objectKey) == "" {
		return "", errors.New("快照存储未就绪")
	}
	if IsBlocked(objectKey) {
		return "", errors.New("目标路径被安全策略屏蔽")
	}
	day := time.Now().Format("2006-01-02")
	dayDir := filepath.Join(s.dir, day)
	if err := os.MkdirAll(dayDir, 0o700); err != nil {
		return "", err
	}
	// 配额：单日数量 + 总量。
	if entries, err := os.ReadDir(dayDir); err == nil && len(entries) >= snapshotMaxPerDay {
		return "", errors.New("单日快照配额已满")
	}
	if total, err := snapshotDirSize(s.dir); err == nil && total+int64(len(content)) > snapshotMaxTotal {
		return "", errors.New("快照总容量配额已满")
	}
	seed := fmt.Sprintf("%s|%d|%d", objectKey, time.Now().UnixNano(), len(content))
	sum := sha256.Sum256([]byte(seed))
	id := "snap_" + hex.EncodeToString(sum[:8])
	meta := fmt.Sprintf("# path: %s\n# saved: %s\n", objectKey, time.Now().Format(time.RFC3339))
	target := filepath.Join(dayDir, id+".snap")
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, append([]byte(meta), content...), 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return id, nil
}

// Load 读取一份快照，返回记录的路径与正文。
func (s *snapshotStore) Load(id string) (string, []byte, error) {
	if s == nil || !validSnapshotID(id) {
		return "", nil, errors.New("快照 ID 无效")
	}
	matches, _ := filepath.Glob(filepath.Join(s.dir, "*", id+".snap"))
	if len(matches) == 0 {
		return "", nil, errors.New("快照不存在")
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		return "", nil, err
	}
	text := string(raw)
	path := ""
	bodyStart := 0
	if strings.HasPrefix(text, "# path: ") {
		if i := strings.Index(text, "\n"); i >= 0 {
			path = strings.TrimSpace(strings.TrimPrefix(text[:i], "# path: "))
			bodyStart = i + 1
			// 第二行是 # saved: ...
			if j := strings.Index(text[bodyStart:], "\n"); j >= 0 {
				bodyStart += j + 1
			}
		}
	}
	return path, raw[bodyStart:], nil
}

// Restore 把快照写回本机目标路径（回滚）。
//
// 参数 Parameters:
//   - objectKey (string): 目标绝对路径（必须与快照内记录一致）。
//   - snapshotID (string): 快照 ID。
//   - confirm (string): 二次确认文本，必须为 "RESTORE"。
//
// 返回 Returns:
//   - preID (string): 回滚前对当前内容另存的快照 ID（为空表示当前文件不可读）。
//   - err (error): 校验失败或写入失败时返回非 nil。
func (s *snapshotStore) Restore(objectKey, snapshotID, confirm string) (string, error) {
	if confirm != "RESTORE" {
		return "", errors.New("回滚需要 confirm=\"RESTORE\" 确认")
	}
	if strings.TrimSpace(objectKey) == "" {
		return "", errors.New("缺少目标路径")
	}
	if IsBlocked(objectKey) {
		return "", errors.New("目标路径被安全策略屏蔽")
	}
	path, content, err := s.Load(snapshotID)
	if err != nil {
		return "", err
	}
	if path != "" && path != objectKey {
		return "", fmt.Errorf("快照记录路径（%s）与目标路径不一致", path)
	}
	// 二次保护：先把当前内容另存一份。
	preID := ""
	if current, readErr := os.ReadFile(objectKey); readErr == nil {
		if id, saveErr := s.Save(objectKey, current); saveErr == nil {
			preID = id
		}
	}
	mode := os.FileMode(0o644)
	if st, statErr := os.Stat(objectKey); statErr == nil {
		mode = st.Mode().Perm()
	}
	tmp := objectKey + ".meerkat-restore"
	if err := os.WriteFile(tmp, content, mode); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, objectKey); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return preID, nil
}

// Prune 清理超过保留期的快照目录。
func (s *snapshotStore) Prune(days int) {
	if s == nil || s.dir == "" || days <= 0 {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		day, parseErr := time.ParseInLocation("2006-01-02", entry.Name(), time.Local)
		if parseErr != nil || !day.Before(cutoff) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(s.dir, entry.Name()))
	}
}

// snapshotDirSize 统计目录总字节数。
func snapshotDirSize(dir string) (int64, error) {
	var total int64
	err := filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		total += info.Size()
		return nil
	})
	return total, err
}
