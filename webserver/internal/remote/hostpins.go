package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/crypto/ssh"
)

// SSH 主机密钥校验策略（评审 P1-4）。
//
//   - tofu（默认）：首次连接记录主机指纹（Trust On First Use），之后指纹不符即拒绝，
//     防止 SSH 连接被中间人（MITM）劫持；
//   - insecure：跳过校验（历史行为）。只有显式配置 remote.ssh_host_key_policy=insecure
//     才会降级，配置加载时会打 WARN 留痕。
const (
	// SSHHostKeyPolicyTOFU 首次记录指纹、变更拒绝（默认）。
	SSHHostKeyPolicyTOFU = "tofu"
	// SSHHostKeyPolicyInsecure 不校验主机密钥（旧行为，仅显式配置时生效）。
	SSHHostKeyPolicyInsecure = "insecure"
)

// ErrSSHHostKeyMismatch 是指纹与首次记录不一致时返回的错误，文案可直接给操作人看。
var ErrSSHHostKeyMismatch = errors.New("SSH 主机指纹与首次连接时不一致，连接已拒绝：" +
	"可能正遭遇中间人（MITM）攻击，也可能是目标主机重装/更换了 SSH 服务端密钥。" +
	"确认主机身份后，在 pins 文件中删除该主机的记录即可重新建立信任")

// SSHHostPins 是 SSH 服务器主机公钥的信任记录，按「host:port」存放
// 「密钥类型 + SHA256 指纹」，语义与 OpenSSH known_hosts 一致：
//
//   - 首次连接（没有记录）：记录指纹并放行，打 INFO 日志留痕（TOFU）；
//   - 指纹一致：放行；
//   - 指纹变化：拒绝连接——主机密钥变了要么是重装，要么是中间人。
//
// 指纹格式与 OpenSSH 对齐（ssh.FingerprintSHA256 输出 "SHA256:" + base64），
// 便于和 `ssh-keygen -lf` 的输出人工比对。文件是 JSON 原子写（先写临时文件再改名），
// 并发安全；path 为空时只记录在内存（用于未配置落盘路径的装配，如测试）。
type SSHHostPins struct {
	mu      sync.Mutex
	path    string
	entries map[string]string
}

// NewSSHHostPins 从 path 读取信任记录；文件不存在时返回空记录（首次使用时创建）。
// path 为空时创建仅存在于内存的记录（不落盘）。
func NewSSHHostPins(path string) *SSHHostPins {
	pins := &SSHHostPins{path: path, entries: make(map[string]string)}
	if path == "" {
		return pins
	}
	data, err := os.ReadFile(path)
	if err != nil {
		// 文件不存在（首次使用）或暂不可读：按空记录继续，首次连接时重建。
		return pins
	}
	_ = json.Unmarshal(data, &pins.entries)
	return pins
}

// HostKeyCallback 返回可直接放进 ssh.ClientConfig.HostKeyCallback 的校验函数。
//
// 键名使用 x/crypto/ssh 传给回调的地址（即 ssh.Dial 的 "host:port" 连接串，
// IPv6 为 "[::1]:22" 形态），保存与比对使用同一形态，天然一致。
func (pins *SSHHostPins) HostKeyCallback() ssh.HostKeyCallback {
	return func(hostPort string, _ net.Addr, key ssh.PublicKey) error {
		return pins.verify(hostPort, key)
	}
}

// verify 执行 TOFU 校验：首次记录、一致放行、不一致拒绝。
func (pins *SSHHostPins) verify(hostPort string, key ssh.PublicKey) error {
	// 与 OpenSSH 一致的指纹格式（SHA256:base64，无填充），附上密钥类型便于人工比对：
	// 服务端换用不同类型的密钥同样表现为指纹变化，会被拒绝。
	fingerprint := key.Type() + " " + ssh.FingerprintSHA256(key)

	pins.mu.Lock()
	defer pins.mu.Unlock()
	stored, ok := pins.entries[hostPort]
	if !ok {
		pins.entries[hostPort] = fingerprint
		if err := pins.saveLocked(); err != nil {
			// 保存失败不拦连接：信任语义已经在内存里生效，只是持久化没落盘。
			slog.Warn("保存 SSH 主机指纹失败", "host", hostPort, "error", err)
		}
		slog.Info("首次连接 SSH 主机，已记录其主机密钥指纹（TOFU）",
			"host", hostPort, "fingerprint", fingerprint, "pins_file", pins.path)
		return nil
	}
	if stored != fingerprint {
		return fmt.Errorf("%w: host=%s 记录=%s 本次=%s pins文件=%s",
			ErrSSHHostKeyMismatch, hostPort, stored, fingerprint, pins.path)
	}
	return nil
}

// saveLocked 原子写回文件（调用方持锁）；path 为空表示仅内存记录，直接跳过。
func (pins *SSHHostPins) saveLocked() error {
	if pins.path == "" {
		return nil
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

// SetSSHHostPins 装配 SSH 主机密钥信任记录（TOFU 校验的数据来源）。
//
// 参数 Parameters:
//   - pins (*SSHHostPins): 信任记录；传 nil 显式关闭校验（insecure 策略）。
func (s *Service) SetSSHHostPins(pins *SSHHostPins) {
	s.sshPins = pins
}

// sshHostKeyCallback 返回本服务 SSH 拨号统一使用的主机密钥回调。
//
// 五处 SSH 连接点（终端 / 命令执行 / SFTP / 事件中心处置）共用同一个回调，
// 保证指纹记录只有一份、策略只有一个开关。未装配 pins（insecure 策略）时
// 返回旧行为的 InsecureIgnoreHostKey。
func (s *Service) sshHostKeyCallback() ssh.HostKeyCallback {
	if s.sshPins == nil {
		return ssh.InsecureIgnoreHostKey()
	}
	return s.sshPins.HostKeyCallback()
}
