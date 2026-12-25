package remote

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"golang.org/x/crypto/ssh"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// newExecSSHTestServer 为单连接执行测试提供 SSH 服务；清理时关闭连接并等待服务协程退出。
func newExecSSHTestServer(t *testing.T, handler func(*ssh.ServerConn, <-chan ssh.NewChannel)) (string, *ssh.ClientConfig) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var connection net.Conn
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		mu.Lock()
		connection = conn
		mu.Unlock()
		defer conn.Close()
		serverConn, channels, requests, err := ssh.NewServerConn(conn, serverConfig)
		if err != nil {
			return
		}
		defer serverConn.Close()
		go ssh.DiscardRequests(requests)
		handler(serverConn, channels)
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		if connection != nil {
			_ = connection.Close()
		}
		mu.Unlock()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("SSH test server did not stop")
		}
	})
	return listener.Addr().String(), &ssh.ClientConfig{User: "test", HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())}
}

// TestSSHCommandContextCancellation 验证 session 建立、exec 请求与输出等待均受上下文控制。
func TestSSHCommandContextCancellation(t *testing.T) {
	for _, stage := range []string{"session", "start", "output"} {
		t.Run(stage, func(t *testing.T) {
			reached := make(chan struct{})
			addr, config := newExecSSHTestServer(t, func(conn *ssh.ServerConn, channels <-chan ssh.NewChannel) {
				newChannel, ok := <-channels
				if !ok {
					return
				}
				if stage == "session" {
					close(reached)
					_ = conn.Wait()
					return
				}
				channel, requests, err := newChannel.Accept()
				if err != nil {
					return
				}
				defer channel.Close()
				for request := range requests {
					if request.Type != "exec" {
						_ = request.Reply(false, nil)
						continue
					}
					if stage == "output" {
						_ = request.Reply(true, nil)
						_, _ = io.WriteString(channel, "partial")
					}
					close(reached)
					_ = conn.Wait()
					return
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			canceled := make(chan struct{})
			go func() {
				defer close(canceled)
				select {
				case <-reached:
					cancel()
				case <-ctx.Done():
				}
			}()
			_, code, err := runSSHCommandContext(ctx, addr, config, "test")
			<-canceled
			if code != -1 || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled %s = %d, %v", stage, code, err)
			}
		})
	}
}

// TestSSHCommandHandshakeCancellation 验证不发送 SSH 握手的对端也不会阻塞取消。
func TestSSHCommandHandshakeCancellation(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.Copy(io.Discard, conn)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	config := &ssh.ClientConfig{HostKeyCallback: func(string, net.Addr, ssh.PublicKey) error {
		return errors.New("unexpected host key during stalled handshake")
	}}
	_, code, err := runSSHCommandContext(ctx, listener.Addr().String(), config, "test")
	if code != -1 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("handshake cancellation = %d, %v", code, err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("canceled handshake connection remained open")
	}
}

// TestSSHCommandExitAndOutputBounds 验证非零退出仍正常返回，超限输出显式失败且受 4 MiB 限制。
func TestSSHCommandExitAndOutputBounds(t *testing.T) {
	for _, oversized := range []bool{false, true} {
		t.Run(map[bool]string{false: "nonzero", true: "oversized"}[oversized], func(t *testing.T) {
			addr, config := newExecSSHTestServer(t, func(conn *ssh.ServerConn, channels <-chan ssh.NewChannel) {
				newChannel, ok := <-channels
				if !ok {
					return
				}
				channel, requests, err := newChannel.Accept()
				if err != nil {
					return
				}
				defer channel.Close()
				for request := range requests {
					if request.Type != "exec" {
						_ = request.Reply(false, nil)
						continue
					}
					_ = request.Reply(true, nil)
					output := "stdout"
					if oversized {
						output = strings.Repeat("x", maxSSHExecOutput+1)
					}
					if _, err := io.WriteString(channel, output); err != nil {
						return
					}
					_, _ = io.WriteString(channel.Stderr(), "stderr")
					_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{7}))
					_ = channel.Close()
					_ = conn.Wait() // 等客户端读完 channel，避免 TCP 提前关闭丢掉尚未处理的输出。
					return
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			output, code, err := runSSHCommandContext(ctx, addr, config, "test")
			if oversized {
				if code != -1 || !errors.Is(err, errExecOutputTooLarge) || len(output) != maxSSHExecOutput {
					t.Fatalf("oversized SSH output = %d bytes, %d, %v", len(output), code, err)
				}
			} else if err != nil || code != 7 || !strings.Contains(output, "stdout") || !strings.Contains(output, "stderr") {
				t.Fatalf("SSH output = %q, %d, %v", output, code, err)
			}
		})
	}
}

// TestExecOutputBufferBoundary 验证恰好到达输出上限仍成功，下一字节触发截断错误。
func TestExecOutputBufferBoundary(t *testing.T) {
	closed := false
	output := &execOutputBuffer{close: func() error { closed = true; return nil }}
	if n, err := output.Write(make([]byte, maxSSHExecOutput)); n != maxSSHExecOutput || err != nil || closed {
		t.Fatalf("exact limit = %d, %v, closed=%v", n, err, closed)
	}
	if n, err := output.Write([]byte("x")); n != 0 || !errors.Is(err, errExecOutputTooLarge) || !closed || output.buf.Len() != maxSSHExecOutput {
		t.Fatalf("overflow = %d, %v, closed=%v, bytes=%d", n, err, closed, output.buf.Len())
	}
}

// TestRunCommandContextAlreadyCanceled 验证已取消请求不执行数据库或网络操作。
func TestRunCommandContextAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, code, err := (&Service{}).RunCommandWithExitContext(ctx, "a1", "test", time.Second); code != -1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled RunCommandWithExitContext = %d, %v", code, err)
	}
	if _, code, err := runSSHCommandContext(ctx, "127.0.0.1:1", &ssh.ClientConfig{}, "test"); code != -1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled SSH dial = %d, %v", code, err)
	}
}

// TestRunCommandContextRouting 验证包装方法保留 Agent 降级、非零退出和 SSH 失败不重试策略。
func TestRunCommandContextRouting(t *testing.T) {
	for _, sshEnabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "agent", true: "ssh_no_fallback"}[sshEnabled], func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				_, _ = io.WriteString(w, `{"output":"failed","exit_code":7}`)
			}))
			defer server.Close()
			client := NewAgentControlClient(server.URL, false, 10, "")
			defer client.execClient.CloseIdleConnections()
			service := &Service{db: db, agentCtl: client}
			count := 0
			if sshEnabled {
				count = 1
			}
			for _, execute := range []func() (string, int, error){
				func() (string, int, error) {
					return service.RunCommandWithExitContext(context.Background(), "a1", "test", time.Second)
				},
				func() (string, int, error) { return service.RunCommandWithExit("a1", "test", time.Second) },
			} {
				mock.ExpectQuery(`SELECT count\(\*\) FROM "remote_endpoints"`).
					WithArgs("a1", ProtocolSSH, true).
					WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(count))
				output, code, err := execute()
				if sshEnabled {
					if err == nil || code != -1 || output != "" {
						t.Fatalf("SSH without credentials = %q, %d, %v", output, code, err)
					}
				} else if err != nil || code != 7 || output != "failed" {
					t.Fatalf("Agent route = %q, %d, %v", output, code, err)
				}
			}
			want := 2
			if sshEnabled {
				want = 0
			}
			if int(requests.Load()) != want {
				t.Fatalf("Collector requests = %d, want %d", requests.Load(), want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
