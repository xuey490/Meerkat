package vncnative

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/company/monitor-webserver/internal/rfb"
)

// 会话结束原因（ServeResult.Close 的取值）。remote 层把它映射成审计表的 close_reason。
const (
	// CloseClient 浏览器一侧结束（WebSocket 断开/写失败/调用方取消）。
	CloseClient = "client"
	// CloseTarget 目标 VNC 会话结束（远端断开、协议错误、认证失败等）。
	CloseTarget = "target"
	// CloseIdle 空闲超时（画面长时间无变化）。
	CloseIdle = "idle"
)

// 流控参数。
const (
	// DefaultMinFrameInterval 两批画面之间的最小间隔（≈最高 50 帧/秒）。
	DefaultMinFrameInterval = 20 * time.Millisecond
	// syncAckTimeout 等浏览器 sync 确认的上限，超时放行下一批（慢客户端不拖死会话）。
	syncAckTimeout = 2 * time.Second
	// idleCheckInterval 空闲检查周期。
	idleCheckInterval = time.Second
)

// ServeOptions 配置一次 native VNC 会话。
type ServeOptions struct {
	// Address 目标 VNC 地址（host:port），拨号与 RA2 pins 记录用。
	Address string
	// Password VNC 密码（服务端权威注入，绝不进浏览器）。
	Password string
	// DialTimeout 拨号目标机的超时；<=0 取 5 秒。
	DialTimeout time.Duration
	// HandshakeTimeout RFB 握手超时；<=0 取 15 秒。
	HandshakeTimeout time.Duration
	// IdleTimeout 空闲超时（画面无变化多久后回收）；<=0 表示不限。
	IdleTimeout time.Duration
	// Pins RA2 服务器公钥信任记录；nil 时 RA2 会被拒绝（rfb.ErrServerKeyRequired）。
	Pins *HostPins
	// Write 向浏览器写一条 Guacamole 指令（文本帧）。调用方实现里应：
	// 首次调用前先发空 opcode 的会话号通知（与 guacd 模式一致），并做字节计数/录像落盘。
	Write func(opcode string, args ...string) error
	// MinFrameInterval 两批画面的最小间隔；<=0 取默认 20ms。
	MinFrameInterval time.Duration
	// OnAISession 在会话建立后回调 AI 受控句柄（截图/输入注入）；
	// Serve 返回后句柄失效。可为 nil。
	OnAISession func(*AISession)
}

// ServeResult 是一次会话的结束情况。
type ServeResult struct {
	// Close 结束侧：CloseClient / CloseTarget / CloseIdle。
	Close string
	// Err 底层错误（日志用；正常结束为 nil）。
	Err error
	// Connected 是否已向浏览器发出过画面指令——区分「建立失败」与「建立后断开」。
	Connected bool
}

// Serve 阻塞运行一次 native VNC 会话：拨号目标机 → RFB 握手（密码在服务端注入）
// → 把 RFB 像素编码成 Guacamole 指令推给浏览器 → 把浏览器的输入翻译回 RFB。
//
// nextInput 由调用方提供（通常从浏览器 WebSocket 逐帧解析）；返回错误即视为
// 浏览器断开。ctx 取消同样结束会话。
//
// 返回 Returns:
//   - result (ServeResult): 结束侧、错误与会话是否建立成功。
func Serve(ctx context.Context, opts ServeOptions, nextInput func() (ClientInstruction, error)) ServeResult {
	dialTimeout := opts.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = 5 * time.Second
	}
	handshakeTimeout := opts.HandshakeTimeout
	if handshakeTimeout <= 0 {
		handshakeTimeout = 15 * time.Second
	}
	minInterval := opts.MinFrameInterval
	if minInterval <= 0 {
		minInterval = DefaultMinFrameInterval
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// 1. 拨号目标机。
	raw, err := net.DialTimeout("tcp", opts.Address, dialTimeout)
	if err != nil {
		return ServeResult{Close: CloseTarget, Err: fmt.Errorf("连接目标 VNC(%s) 失败: %w", opts.Address, err)}
	}

	// 2. RFB 握手：认证类型协商（RA2 > VNC Auth > None）、密码注入都在这一步完成。
	config := rfb.Config{
		Password: opts.Password,
		Timeout:  handshakeTimeout,
	}
	if opts.Pins != nil {
		config.VerifyServerKey = func(publicKeyDER []byte) error {
			return opts.Pins.Verify(opts.Address, publicKeyDER)
		}
	}
	client, connectErr := rfb.Connect(raw, config)
	if connectErr != nil {
		_ = raw.Close()
		return ServeResult{Close: CloseTarget, Err: friendlyConnectError(connectErr)}
	}

	session := newSession(client)
	enc := newEncoder(session.frame)

	// AI 受控句柄：会话结束（任何返回路径）后失效。
	var aiSession *AISession
	if opts.OnAISession != nil {
		aiSession = &AISession{s: session}
		opts.OnAISession(aiSession)
		defer aiSession.closeAI()
	}

	// 3. 浏览器写入串行化：rfb.Run 协程（剪贴板）与编码泵（画面）都会写。
	var writeMu sync.Mutex
	emit := func(opcode string, args ...string) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return opts.Write(opcode, args...)
	}

	// 4. 握手成功即向浏览器发 ready/name（size 由首帧批次带上）。
	connectionID := newConnectionID()
	if err := emit("ready", connectionID); err != nil {
		_ = client.Close()
		return ServeResult{Close: CloseClient, Err: fmt.Errorf("发送 ready 失败: %w", err)}
	}
	if client.Name != "" {
		if err := emit("name", client.Name); err != nil {
			_ = client.Close()
			return ServeResult{Close: CloseClient, Err: fmt.Errorf("发送 name 失败: %w", err)}
		}
	}
	width, height := client.Size()
	slog.Info("native VNC 已连接",
		"address", opts.Address,
		"size", fmt.Sprintf("%dx%d", width, height),
		"security", client.Security,
		"encrypted", client.Encrypted,
		"protocol_version", client.Version)

	// 5. rfb 读循环：服务器消息 → 像素/剪贴板。连接关闭时返回。
	runErr := make(chan error, 1)
	go func() {
		runErr <- client.Run(session.rfbSink())
	}()

	// 6. 浏览器输入分发：mouse/key/clipboard/sync/ping。ping 需要回显——
	// guacamole-common-js 的隧道靠收到任意消息重置 receiveTimeout，静态画面下
	// 不回显 ping 会话会在 30 秒后被前端误判超时。
	syncAck := make(chan struct{}, 1)
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		for {
			select {
			case <-runCtx.Done():
				return
			default:
			}
			ins, err := nextInput()
			if err != nil {
				cancel()
				return
			}
			if ins.Opcode == "" && len(ins.Args) >= 1 && ins.Args[0] == "ping" {
				if err := emit("", ins.Args...); err != nil {
					cancel()
					return
				}
				continue
			}
			if err := session.handleInput(ins, syncAck); err != nil {
				// 输入翻译失败（如远端断开）按目标侧结束处理。
				cancel()
				_ = client.Close()
				return
			}
		}
	}()

	// 7. 编码泵：帧增量 → png/jpeg + sync，用浏览器 sync 确认做流控。
	result := pump(runCtx, pumpDeps{
		session:     session,
		enc:         enc,
		emit:        emit,
		runErr:      runErr,
		syncAck:     syncAck,
		idleTimeout: opts.IdleTimeout,
		minInterval: minInterval,
		inputDone:   inputDone,
		inputCancel: cancel,
		clientClose: client.Close,
	})
	return result
}

// pumpDeps 是编码泵的依赖集合（拆出来便于单测）。
type pumpDeps struct {
	session     *session
	enc         *encoder
	emit        func(opcode string, args ...string) error
	runErr      <-chan error
	syncAck     <-chan struct{}
	idleTimeout time.Duration
	minInterval time.Duration
	inputDone   <-chan struct{}
	// inputCancel 是输入协程的取消函数；泵结束时调用它收尾。
	inputCancel context.CancelFunc
	clientClose func() error
}

// pump 驱动画面推送，直到任一侧结束。返回会话结束结果（Connected 恒 true——
// 能进泵说明 ready 已发出）。
//
// 流控模型：发出一批（size/img…/sync）后进入 paced，直到浏览器回 sync 确认
// 或 minInterval 到时才放行下一批；没有新内容时不空转、不刷新空闲计时。
func pump(ctx context.Context, deps pumpDeps) ServeResult {
	var lastWrite time.Time
	lastTimestamp := int64(0)
	paced := false
	var pacedTimer *time.Timer
	var pacedTimerC <-chan time.Time
	stopPaced := func() {
		if pacedTimer != nil {
			pacedTimer.Stop()
			pacedTimer = nil
			pacedTimerC = nil
		}
	}
	defer stopPaced()

	idleTicker := time.NewTicker(idleCheckInterval)
	defer idleTicker.Stop()

	streamIndex := 0

	// sendBatch 推送一批画面/剪贴板；返回是否真的发出过内容。
	sendBatch := func() (bool, error) {
		sent := false
		collected, hasFrame := deps.session.frame.Collect()
		clipboard, hasClipboard := deps.session.serverClipboard()
		if !hasFrame && !hasClipboard {
			return false, nil
		}
		if collected.Sized {
			width, height := deps.session.frame.Size()
			if err := deps.emit("size", "0", strconv.Itoa(width), strconv.Itoa(height)); err != nil {
				return sent, err
			}
			sent = true
		}
		for _, rect := range collected.Rects {
			opcode, args, drawable, err := deps.enc.drawInstruction(rect)
			if err != nil {
				return sent, fmt.Errorf("编码画面矩形失败: %w", err)
			}
			if !drawable {
				continue
			}
			if err := deps.emit(opcode, args...); err != nil {
				return sent, err
			}
			sent = true
		}
		if hasClipboard {
			streamIndex++
			for _, ins := range clipboardInstructions(strconv.Itoa(streamIndex), clipboard) {
				if err := deps.emit(ins.Opcode, ins.Args...); err != nil {
					return sent, err
				}
			}
			sent = true
		}
		// sync 的时间戳用墙钟毫秒并保证单调递增：guacamole-common-js 只在
		// 时间戳变化时回 ack；录像回放（SessionRecording）也用它推导时间轴。
		ts := time.Now().UnixMilli()
		if ts <= lastTimestamp {
			ts = lastTimestamp + 1
		}
		lastTimestamp = ts
		if err := deps.emit("sync", strconv.Itoa(int(ts))); err != nil {
			return sent, err
		}
		return true, nil
	}

	for {
		if !paced {
			sent, err := sendBatch()
			if err != nil {
				deps.inputCancel()
				_ = deps.clientClose()
				return ServeResult{Close: CloseClient, Err: fmt.Errorf("向浏览器发送画面失败: %w", err), Connected: true}
			}
			if sent {
				lastWrite = time.Now()
				paced = true
				pacedTimer = time.NewTimer(deps.minInterval)
				pacedTimerC = pacedTimer.C
			}
		}

		select {
		case <-ctx.Done():
			// 调用方取消（浏览器断开或进程收尾）。
			_ = deps.clientClose()
			return ServeResult{Close: CloseClient, Err: ctx.Err(), Connected: true}
		case <-deps.inputDone:
			// 输入协程退出：浏览器已断开或输入处理失败。
			_ = deps.clientClose()
			return ServeResult{Close: CloseClient, Connected: true}
		case err := <-deps.runErr:
			deps.inputCancel()
			return ServeResult{Close: CloseTarget, Err: fmt.Errorf("目标 VNC 会话结束: %w", err), Connected: true}
		case <-deps.session.notify:
			// 有新内容，立刻尝试下一批（是否真发由 sendBatch 判断）。
		case <-deps.syncAck:
			paced = false
		case <-pacedTimerC:
			paced = false
		case <-idleTicker.C:
			if deps.idleTimeout > 0 && !lastWrite.IsZero() && time.Since(lastWrite) > deps.idleTimeout {
				deps.inputCancel()
				_ = deps.clientClose()
				return ServeResult{Close: CloseIdle, Connected: true}
			}
		}
		stopPaced()
	}
}

// friendlyConnectError 把 rfb 握手错误翻译成给操作人看的文案。
func friendlyConnectError(err error) error {
	if err == nil {
		return nil
	}
	var refusal *rfb.ServerError
	switch {
	case errors.Is(err, rfb.ErrAuthFailed):
		return fmt.Errorf("VNC 认证失败：请检查连接信息中的密码（经典 VNC 认证最长 8 字符）。服务器原因：%w", err)
	case errors.Is(err, rfb.ErrAuthRequired):
		return fmt.Errorf("目标 VNC 需要密码，但该服务器的连接信息未配置密码: %w", err)
	case errors.Is(err, rfb.ErrServerKeyRequired):
		return fmt.Errorf("目标使用 RealVNC 加密认证（RA2），但服务器公钥校验不可用: %w", err)
	case errors.As(err, &refusal):
		return fmt.Errorf("目标 VNC 拒绝连接：%s", refusal.Reason)
	default:
		return fmt.Errorf("RFB 握手失败: %w", err)
	}
}

// newConnectionID 生成 guacamole 风格的连接 ID（$ + 32 位随机 hex）。
func newConnectionID() string {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	return "$" + hex.EncodeToString(buf[:])
}
