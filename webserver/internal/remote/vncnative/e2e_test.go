package vncnative

import (
	"context"
	"io"
	"os"
	"testing"
	"time"
)

// TestServeRealMachine 是真机端到端验收：对一台真实 VNC 服务端完成
// 连接、收画面（png/jpeg 指令）、收 size/sync 并能正常收尾。
//
// 默认跳过，通过环境变量驱动：
//
//	VNC_E2E_ADDR      host:port（如 192.168.1.18:5902）
//	VNC_E2E_PASSWORD  VNC 密码
//
// 用法示例：
//
//	VNC_E2E_ADDR=192.168.1.18:5902 VNC_E2E_PASSWORD=123456 go test ./internal/remote/vncnative/ -run TestServeRealMachine -v
func TestServeRealMachine(t *testing.T) {
	addr := os.Getenv("VNC_E2E_ADDR")
	password := os.Getenv("VNC_E2E_PASSWORD")
	if addr == "" || password == "" {
		t.Skip("未设置 VNC_E2E_ADDR / VNC_E2E_PASSWORD，跳过真机验收")
	}

	sent := make(chan ClientInstruction, 256)
	// fakeInput 模拟浏览器输入通道：验收期间不发任何输入，
	// serveReturned 关闭后 nextInput 返回 EOF 让 Serve 正常收尾。
	fakeInput := make(chan ClientInstruction)
	serveReturned := make(chan struct{})
	result := make(chan ServeResult, 1)

	go func() {
		result <- Serve(context.Background(), ServeOptions{
			Address:          addr,
			Password:         password,
			DialTimeout:      5 * time.Second,
			HandshakeTimeout: 15 * time.Second,
			IdleTimeout:      60 * time.Second,
			Pins:             LoadHostPins(t.TempDir() + "/pins.json"),
			Write: func(opcode string, args ...string) error {
				select {
				case sent <- ClientInstruction{Opcode: opcode, Args: args}:
					return nil
				case <-serveReturned:
					return io.EOF
				}
			},
		}, func() (ClientInstruction, error) {
			select {
			case <-serveReturned:
				return ClientInstruction{}, io.EOF
			case ins := <-fakeInput:
				return ins, nil
			}
		})
		// serveReturned 由测试主体关闭（触发收尾），这里不再重复关闭。
	}()

	var (
		sawReady   bool
		sawSize    bool
		sawSync    bool
		imageCount int
	)
	collectDeadline := time.Now().Add(10 * time.Second)
collect:
	for time.Now().Before(collectDeadline) {
		select {
		case ins := <-sent:
			switch ins.Opcode {
			case "ready":
				sawReady = true
			case "size":
				sawSize = true
				t.Logf("size 指令: %v", ins.Args)
			case "png", "jpeg":
				imageCount++
			case "sync":
				sawSync = true
			}
		case <-time.After(3 * time.Second):
			break collect
		}
	}

	if !sawReady {
		t.Fatal("未收到 ready 指令")
	}
	if !sawSize {
		t.Fatal("未收到 size 指令")
	}
	if imageCount == 0 {
		t.Fatal("未收到任何画面指令（png/jpeg）")
	}
	if !sawSync {
		t.Fatal("未收到 sync 指令")
	}
	t.Logf("验收通过：ready/size/sync 均收到，画面指令 %d 条", imageCount)

	// 收尾：关闭输入源让 Serve 正常结束。
	close(serveReturned)
	final := <-result
	if final.Close != CloseClient {
		t.Fatalf("收尾侧应为浏览器侧: %s", final.Close)
	}
}
