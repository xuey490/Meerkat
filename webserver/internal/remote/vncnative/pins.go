package vncnative

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// HostPins 是 RSA-AES（RealVNC RA2）服务器公钥的信任记录，按「host:port」存放
// 公钥的 SHA-256 指纹，语义与 SSH 的 known_hosts 一致：
//
//   - 首次连接（没有记录）：记录指纹并放行，同时打 Warn 日志留痕；
//   - 指纹一致：放行；
//   - 指纹变化：拒绝连接——公钥变了要么是主机重装，要么是中间人。
//
// 文件是 JSON 原子写（先写临时文件再改名），并发安全。
type HostPins struct {
	mu      sync.Mutex
	path    string
	entries map[string]string
}

// ErrPinnedKeyMismatch 是指纹变化时返回的错误，文案可直接给操作人看。
var ErrPinnedKeyMismatch = errors.New("目标主机的 RealVNC 服务器公钥与上次记录不一致，连接已拒绝（若主机确实重装过，请在服务器上删除 pins 文件中该主机的记录后重试）")

// LoadHostPins 从 path 读取信任记录；文件不存在时返回空记录（首次使用时创建）。
func LoadHostPins(path string) *HostPins {
	pins := &HostPins{path: path, entries: make(map[string]string)}
	data, err := os.ReadFile(path)
	if err != nil {
		return pins
	}
	_ = json.Unmarshal(data, &pins.entries)
	return pins
}

// Verify 校验服务器公钥（PKIX DER 编码）。实现 rfb.Config.VerifyServerKey 的语义。
func (pins *HostPins) Verify(address string, publicKeyDER []byte) error {
	sum := sha256.Sum256(publicKeyDER)
	fingerprint := "sha256:" + hex.EncodeToString(sum[:])

	pins.mu.Lock()
	defer pins.mu.Unlock()
	stored, ok := pins.entries[address]
	if !ok {
		pins.entries[address] = fingerprint
		if err := pins.saveLocked(); err != nil {
			// 保存失败不拦连接：信任语义已经在内存里生效，只是持久化没落盘。
			slog.Warn("保存 VNC 服务器公钥指纹失败", "address", address, "error", err)
		}
		slog.Warn("首次连接 RealVNC 加密主机，已记录其服务器公钥指纹（TOFU）",
			"address", address, "fingerprint", fingerprint)
		return nil
	}
	if stored != fingerprint {
		return fmt.Errorf("%w: address=%s 记录=%s 本次=%s", ErrPinnedKeyMismatch, address, stored, fingerprint)
	}
	return nil
}

// saveLocked 原子写回文件（调用方持锁）。
func (pins *HostPins) saveLocked() error {
	if pins.path == "" {
		return errors.New("pins 文件路径未配置")
	}
	if err := os.MkdirAll(filepath.Dir(pins.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(pins.entries, "", "  ")
	if err != nil {
		return err
	}
	tmp := pins.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, pins.path)
}
