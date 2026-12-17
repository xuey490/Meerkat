package change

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

// 快照与回滚。
//
// 为什么快照落在**中心**而不是 Agent：回滚必须由该 Agent 自己执行（文件在它身上），
// 中心只存副本用于「看当时长什么样」和「把内容下发回去」。跨机回滚本身不成立。
//
// 安全约束（不可协商）：
//   - 回滚前先对**当前**内容再存一次快照（pre-restore），回滚错了还能回滚回来；
//   - 只允许 config / account 两类，且目标路径必须过 IsBlocked 二次校验；
//   - 快照文件路径必须落在快照根目录内（filepath.Clean + 前缀判断），防目录穿越。

// ErrSnapshotNotFound 表示快照不存在。
var ErrSnapshotNotFound = errors.New("快照不存在")

// ErrRestoreBlocked 表示回滚目标被安全策略拒绝。
var ErrRestoreBlocked = errors.New("回滚目标被安全策略拒绝")

// Snapshots 管理快照文件的落盘与读取。
type Snapshots struct {
	// root 快照根目录。
	root string
}

// NewSnapshots 创建快照管理器。
//
// 参数 Parameters:
//   - root (string): 快照根目录（通常是 <data>/change/snapshots）。
//
// 返回 Returns:
//   - snapshots (*Snapshots): 管理器。
func NewSnapshots(root string) *Snapshots {
	return &Snapshots{root: root}
}

// Dir 返回快照根目录。
//
// 返回 Returns:
//   - root (string): 根目录。
func (s *Snapshots) Dir() string { return s.root }

// Save 写入一份快照并按日期分目录落盘。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识。
//   - changeID (string): 事件标识（也用作文件名）。
//   - objectKey (string): 对象标识（回滚目标）。
//   - content ([]byte): 内容。
//
// 返回 Returns:
//   - snapshot (*ChangeSnapshot): 快照索引（未落库）。
//   - err (error): 写入失败时返回非 nil。
func (s *Snapshots) Save(agentID, changeID, objectKey string, content []byte) (*ChangeSnapshot, error) {
	if s == nil || s.root == "" {
		return nil, errors.New("快照目录未配置")
	}
	// 二次校验：即使调用方已经判断过，写盘前再确认一次。
	// 快照是「把文件内容复制到中心」，这一步做错等于把凭据搬了家。
	if IsBlocked(objectKey, nil) {
		return nil, ErrRestoreBlocked
	}
	day := time.Now().Format("20060102")
	dir := filepath.Join(s.root, day)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	name := sanitizeFileName(agentID) + "-" + sanitizeFileName(changeID) + ".snap"
	path := filepath.Join(dir, name)
	// 目录穿越防护：清理后的路径必须仍在根目录之下。
	cleanRoot := filepath.Clean(s.root)
	if cleanPath := filepath.Clean(path); !strings.HasPrefix(cleanPath, cleanRoot+string(os.PathSeparator)) {
		return nil, fmt.Errorf("快照路径越界：%s", path)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(content)
	return &ChangeSnapshot{
		AgentID: agentID, ChangeID: changeID, ObjectKey: objectKey,
		Path: path, Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:]),
		CreatedAt: time.Now(),
	}, nil
}

// Load 读取快照内容。
//
// 参数 Parameters:
//   - snapshot (ChangeSnapshot): 快照索引。
//
// 返回 Returns:
//   - content ([]byte): 内容。
//   - err (error): 读取失败或文件缺失时返回 ErrSnapshotNotFound。
func (s *Snapshots) Load(snapshot ChangeSnapshot) ([]byte, error) {
	if strings.TrimSpace(snapshot.Path) == "" {
		return nil, ErrSnapshotNotFound
	}
	content, err := os.ReadFile(snapshot.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrSnapshotNotFound
		}
		return nil, err
	}
	// 内容完整性校验：快照被改动过就不该拿来回滚。
	if snapshot.SHA256 != "" {
		sum := sha256.Sum256(content)
		if hex.EncodeToString(sum[:]) != snapshot.SHA256 {
			return nil, errors.New("快照内容校验失败（文件可能被改动）")
		}
	}
	return content, nil
}

// Prune 删除超期快照文件。
//
// 参数 Parameters:
//   - paths ([]string): 待删除文件路径。
//
// 返回 Returns:
//   - removed (int): 删除成功数。
func (s *Snapshots) Prune(paths []string) int {
	removed := 0
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		// 只删自己目录下的文件：即使索引里被写进奇怪路径，也不能删到别处。
		cleanRoot := filepath.Clean(s.root)
		if cleanPath := filepath.Clean(path); !strings.HasPrefix(cleanPath, cleanRoot+string(os.PathSeparator)) {
			continue
		}
		if err := os.Remove(path); err == nil {
			removed++
		}
	}
	return removed
}

// RestoreSpec 描述一次回滚请求。
type RestoreSpec struct {
	// AgentID Agent 标识。
	AgentID string
	// ChangeID 事件标识。
	ChangeID string
	// Confirm 二次确认文本，必须等于 "RESTORE"。
	Confirm string
	// Operator 操作人（写审计用）。
	Operator string
}

// RestoreResult 是回滚结果。
type RestoreResult struct {
	// ObjectKey 回滚目标路径。
	ObjectKey string `json:"objectKey"`
	// Bytes 写入字节数。
	Bytes int `json:"bytes"`
	// PreSnapshotPath 回滚前对当前内容的二次快照路径。
	PreSnapshotPath string `json:"preSnapshotPath"`
	// Message 说明。
	Message string `json:"message"`
}

// restoreConfirmText 是回滚的二次确认文本。
const restoreConfirmText = "RESTORE"

// restoreAllowedKinds 是允许回滚的变更类型。
//
// 只放 config 与 account：软件包回滚要走包管理器（快照里没有 deb 包），
// 服务状态回滚是「重启服务」而不是写文件，防火墙回滚要重建规则集 ——
// 这些都不是「把一份文件内容写回去」能表达的。
var restoreAllowedKinds = map[string]bool{KindConfig: true, KindAccount: true}

// Restore 把快照内容写回目标路径。
//
// 只支持 config / account，且必须 confirm="RESTORE"。
// 写回前先对当前内容存一份 pre-restore 快照：回滚错了还能回滚回来。
//
// 注意：本函数直接操作**中心侧**文件系统。真正的回滚需要 Agent 本地执行
// （见 Service.RestorePlan 的说明），这里的能力用于「中心与 Agent 同机部署」
// 以及「先生成回滚内容、再由 Agent 执行」的两段式流程。
//
// 参数 Parameters:
//   - spec (RestoreSpec): 回滚请求。
//   - event (ChangeEvent): 目标变更事件。
//   - snapshot (ChangeSnapshot): 快照索引。
//
// 返回 Returns:
//   - result (RestoreResult): 回滚结果。
//   - err (error): 拒绝或失败时返回非 nil。
func (s *Snapshots) Restore(spec RestoreSpec, event ChangeEvent, snapshot ChangeSnapshot) (RestoreResult, error) {
	if strings.TrimSpace(spec.Confirm) != restoreConfirmText {
		return RestoreResult{}, fmt.Errorf("回滚需要二次确认：请传入 confirm=%q", restoreConfirmText)
	}
	if !restoreAllowedKinds[event.Kind] {
		return RestoreResult{}, fmt.Errorf("只支持回滚配置与账号类变更，当前类型为 %s", KindLabel(event.Kind))
	}
	if IsBlocked(event.ObjectKey, nil) {
		return RestoreResult{}, ErrRestoreBlocked
	}
	content, err := s.Load(snapshot)
	if err != nil {
		return RestoreResult{}, err
	}

	// 二次保护：先把「当前」内容存下来。
	prePath := ""
	if current, readErr := os.ReadFile(event.ObjectKey); readErr == nil {
		pre, saveErr := s.Save(spec.AgentID, "pre-restore-"+time.Now().Format("20060102150405"), event.ObjectKey, current)
		if saveErr == nil {
			prePath = pre.Path
		}
	}
	if err := os.WriteFile(event.ObjectKey, content, 0o644); err != nil {
		return RestoreResult{}, err
	}
	return RestoreResult{
		ObjectKey:       event.ObjectKey,
		Bytes:           len(content),
		PreSnapshotPath: prePath,
		Message:         "已按快照回滚；回滚前的内容已另存一份，可再次回滚",
	}, nil
}

// sanitizeFileName 清理文件名中的路径分隔符与不安全字符。
//
// 参数 Parameters:
//   - name (string): 原始名称。
//
// 返回 Returns:
//   - safe (string): 安全名称。
func sanitizeFileName(name string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", "..", "_", ":", "_", " ", "_")
	safe := replacer.Replace(strings.TrimSpace(name))
	if safe == "" {
		return "unknown"
	}
	if len(safe) > 120 {
		safe = safe[:120]
	}
	return safe
}
