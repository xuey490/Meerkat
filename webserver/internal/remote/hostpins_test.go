package remote

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// testHostKey 生成一对 ed25519 密钥并转成 ssh.PublicKey。
func testHostKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("生成测试密钥失败: %v", err)
	}
	pub, err := ssh.NewPublicKey(priv.Public())
	if err != nil {
		t.Fatalf("转换 ssh 公钥失败: %v", err)
	}
	return pub
}

// callHostKeyCallback 直接调用回调，模拟一次 SSH 握手的主机密钥校验。
func callHostKeyCallback(t *testing.T, cb ssh.HostKeyCallback, hostPort string, key ssh.PublicKey) error {
	t.Helper()
	addr := &net.TCPAddr{IP: net.ParseIP("10.0.0.8"), Port: 22}
	return cb(hostPort, addr, key)
}

// TestSSHHostPinsTOFU 覆盖 TOFU 主流程：首次记录 → 二次一致放行 → 指纹变化拒绝。
func TestSSHHostPinsTOFU(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh-host-pins.json")
	pins := NewSSHHostPins(path)
	cb := pins.HostKeyCallback()

	key1 := testHostKey(t)
	key2 := testHostKey(t)

	// 首次连接：记录指纹并放行。
	if err := callHostKeyCallback(t, cb, "10.0.0.8:22", key1); err != nil {
		t.Fatalf("首次连接应放行，却返回错误: %v", err)
	}
	// 二次连接同一密钥：放行。
	if err := callHostKeyCallback(t, cb, "10.0.0.8:22", key1); err != nil {
		t.Fatalf("指纹一致应放行，却返回错误: %v", err)
	}
	// 同一主机换了密钥：拒绝，且错误应说明 MITM 风险与恢复方法。
	err := callHostKeyCallback(t, cb, "10.0.0.8:22", key2)
	if !errors.Is(err, ErrSSHHostKeyMismatch) {
		t.Fatalf("指纹变化应拒绝，却得到: %v", err)
	}
	if !strings.Contains(err.Error(), "中间人") || !strings.Contains(err.Error(), "pins") {
		t.Fatalf("拒绝文案应提示 MITM 风险与 pins 文件恢复方法，实际: %v", err)
	}
	// 不同主机各自独立记录，互不影响。
	if err := callHostKeyCallback(t, cb, "10.0.0.9:2222", key2); err != nil {
		t.Fatalf("另一主机的首次连接应放行，却返回错误: %v", err)
	}
}

// TestSSHHostPinsPersist 验证指纹落盘：新实例加载同一 pins 文件后，指纹变化仍被拒绝。
func TestSSHHostPinsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pins.json")
	key1 := testHostKey(t)
	key2 := testHostKey(t)

	pins := NewSSHHostPins(path)
	if err := callHostKeyCallback(t, pins.HostKeyCallback(), "h1:22", key1); err != nil {
		t.Fatalf("首次连接应放行: %v", err)
	}
	// 模拟重启：重新从文件加载。
	reloaded := NewSSHHostPins(path)
	if err := callHostKeyCallback(t, reloaded.HostKeyCallback(), "h1:22", key1); err != nil {
		t.Fatalf("重启后指纹一致应放行: %v", err)
	}
	if err := callHostKeyCallback(t, reloaded.HostKeyCallback(), "h1:22", key2); !errors.Is(err, ErrSSHHostKeyMismatch) {
		t.Fatalf("重启后指纹变化应拒绝，却得到: %v", err)
	}
}

// TestSSHHostPinsFingerprintFormat 验证记录格式与 OpenSSH 对齐（类型 + SHA256:base64 指纹）。
func TestSSHHostPinsFingerprintFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pins.json")
	key := testHostKey(t)
	pins := NewSSHHostPins(path)
	if err := callHostKeyCallback(t, pins.HostKeyCallback(), "h1:22", key); err != nil {
		t.Fatalf("首次连接应放行: %v", err)
	}
	stored, ok := pins.entries["h1:22"]
	if !ok {
		t.Fatalf("指纹未按 host:port 记录: %v", pins.entries)
	}
	if !strings.HasPrefix(stored, key.Type()+" SHA256:") {
		t.Fatalf("记录格式应为「密钥类型 SHA256:指纹」，实际: %s", stored)
	}
}

// TestSSHHostKeyPolicyInsecure 验证 insecure 策略：不装配 pins 时跳过校验（旧行为）。
func TestSSHHostKeyPolicyInsecure(t *testing.T) {
	svc := New(nil, "", "", GuacOptions{})
	// 显式关闭校验（insecure 策略的装配方式）：任意密钥都放行。
	svc.SetSSHHostPins(nil)
	cb := svc.sshHostKeyCallback()

	key1 := testHostKey(t)
	key2 := testHostKey(t)
	if err := callHostKeyCallback(t, cb, "h1:22", key1); err != nil {
		t.Fatalf("insecure 策略应放行: %v", err)
	}
	// 换一个密钥也放行——这正是 insecure 的「不校验」语义。
	if err := callHostKeyCallback(t, cb, "h1:22", key2); err != nil {
		t.Fatalf("insecure 策略应跳过指纹比对: %v", err)
	}
}

// TestServiceDefaultTOFU 验证默认装配（未显式配置策略）即为 TOFU：内存记录 + 变更拒绝。
func TestServiceDefaultTOFU(t *testing.T) {
	svc := New(nil, "", "", GuacOptions{})
	cb := svc.sshHostKeyCallback()

	key1 := testHostKey(t)
	key2 := testHostKey(t)
	if err := callHostKeyCallback(t, cb, "h1:22", key1); err != nil {
		t.Fatalf("首次连接应放行: %v", err)
	}
	if err := callHostKeyCallback(t, cb, "h1:22", key2); !errors.Is(err, ErrSSHHostKeyMismatch) {
		t.Fatalf("默认策略必须校验指纹：变化应拒绝，却得到: %v", err)
	}
}
