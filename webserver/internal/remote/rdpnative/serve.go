package rdpnative

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	rdpcore "github.com/company/monitor-webserver/internal/rdpcore"
	"github.com/company/monitor-webserver/internal/rdpcore/protocol/nla"
)

// 会话结束原因（ServeResult.Close 的取值）。remote 层把它映射成审计表的 close_reason。
const (
	// CloseClient 浏览器一侧结束（WebSocket 断开/写失败/调用方取消）。
	CloseClient = "client"
	// CloseTarget 目标 RDP 会话结束（远端断开、协议错误、认证失败等）。
	CloseTarget = "target"
	// CloseIdle 空闲超时（画面长时间无变化）。
	CloseIdle = "idle"
)

// 流控参数。
const (
	// DefaultMinFrameInterval 两批画面之间的最小间隔（≈最高 50 帧/秒）。
	DefaultMinFrameInterval = 20 * time.Millisecond
	// DefaultHandshakeTimeout 覆盖拨号、安全协议协商、认证与能力交换全过程。
	// rdpcore 的协商探测矩阵（TLS 版本 × CredSSP 版本）可能开多条连接，取 motty
	// 同款 45 秒上限。
	DefaultHandshakeTimeout = 45 * time.Second
	// defaultDialTimeout 单次 TCP 拨号超时。
	defaultDialTimeout = 5 * time.Second
	// idleCheckInterval 空闲检查周期。
	idleCheckInterval = time.Second
)

// ServeOptions 配置一次原生 RDP 会话。
type ServeOptions struct {
	// Address 目标 RDP 地址（host:port），拨号与日志用。
	Address string
	// Username 登录用户名；可带 DOMAIN\user 写法，Serve 会拆成 Domain+Username
	// （NLA/CredSSP 的 domain 与 username 是两个独立字段，整串塞 username 会在
	// 登录前被目标机直接断开——与 guacd 模式同样的坑）。
	Username string
	// Password 登录密码（服务端权威注入，绝不进浏览器）。
	Password string
	// StandardSecurityFallback 目标机只提供标准 RDP 安全层时是否允许回落
	// （等价 FreeRDP security=any 的最后一段）。回落只在 TLS+NLA 都被拒后发生，
	// 不构成主动降级；标准安全层的服务器 RSA 公钥不做证书校验（与 guacd 模式
	// ignore-cert=true 的信任级别一致）。
	StandardSecurityFallback bool
	// TLSFallback 目标机在 CredSSP/NLA 握手阶段拒绝客户端（凭据已发送后服务端断开，
	// 典型是未开 NLA 或只接受 TLS 的 Windows 配置）时，是否回退为仅 TLS 重连一次。
	// 与 guacd/FreeRDP security=any 的 NLA→TLS 回落一致；仍由 TLS 之上的 RDP 登录
	// 校验同一份凭据，不降级到标准 RDP 安全层。
	TLSFallback bool
	// DialTimeout 单次拨号超时；<=0 取 5 秒。
	DialTimeout time.Duration
	// HandshakeTimeout 整个连接建立过程的上限；<=0 取 45 秒。
	HandshakeTimeout time.Duration
	// IdleTimeout 空闲超时（画面无变化多久后回收）；<=0 表示不限。
	IdleTimeout time.Duration
	// Logger 传给 rdpcore 的协议日志；nil 用丢弃处理器。
	Logger *slog.Logger
	// Write 向浏览器写一条 Guacamole 指令（文本帧）。调用方实现里应：
	// 首次调用前先发空 opcode 的会话号通知（与 guacd 模式一致），并做字节计数/录像落盘。
	Write func(opcode string, args ...string) error
	// MinFrameInterval 两批画面的最小间隔；<=0 取默认 20ms。
	MinFrameInterval time.Duration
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

// Serve 阻塞运行一次原生 RDP 会话：rdpcore 直连目标机 3389（安全协议按服务端
// 能力协商：TLS+NLA → TLS → 可选标准 RDP 安全层），把 rdpcore 帧缓冲的脏矩形
// 编码成 Guacamole 指令推给浏览器，把浏览器的输入翻译回 RDP 事件。
//
// nextInput 由调用方提供（通常从浏览器 WebSocket 逐帧解析）；返回错误即视为
// 浏览器断开。ctx 取消同样结束会话。
//
// 返回 Returns:
//   - result (ServeResult): 结束侧、错误与会话是否建立成功。
func Serve(ctx context.Context, opts ServeOptions, nextInput func() (ClientInstruction, error)) ServeResult {
	dialTimeout := opts.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}
	handshakeTimeout := opts.HandshakeTimeout
	if handshakeTimeout <= 0 {
		handshakeTimeout = DefaultHandshakeTimeout
	}
	minInterval := opts.MinFrameInterval
	if minInterval <= 0 {
		minInterval = DefaultMinFrameInterval
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// 1. 连接参数。host:port 拨号失败直接失败——guacd 模式里这两个值来自
	// 结构化端点，不会出现畸形地址；这里防御一次。
	options, tracker, err := buildOptions(opts, dialTimeout, runCtx)
	if err != nil {
		return ServeResult{Close: CloseTarget, Err: err}
	}

	// 2. 建客户端并注册回调。像素由库画进自己的帧缓冲；回调只记录脏矩形。
	// newClient 会被调用两次（首次协商失败后 TLS-only 回退时重建客户端）。
	newClient := func(o *rdpcore.Options) (*rdpcore.Client, *session, error) {
		client, err := rdpcore.NewClient(o)
		if err != nil {
			return nil, nil, fmt.Errorf("创建 RDP 客户端失败: %w", err)
		}
		session := newSession(client)
		client.OnBitmap(func(u *rdpcore.BitmapUpdate) {
			session.syncSize()
			session.markDirty(u.X, u.Y, u.Width, u.Height)
		})
		client.OnStridedBitmap(func(x, y, w, h int, _ []byte, _ int) {
			session.syncSize()
			session.markDirty(x, y, w, h)
		})
		client.OnResize(func(int, int) {
			session.syncSize()
		})
		client.OnClipboardText(func(text string) {
			session.storeServerClipboard(text)
		})
		client.OnDisconnect(func(err error) {
			session.finish(err)
		})
		return client, session, nil
	}
	client, session, err := newClient(options)
	if err != nil {
		return ServeResult{Close: CloseTarget, Err: err}
	}

	// 3. 阻塞建立连接（拨号 → X.224/TLS/CredSSP 探测 → MCS → 能力协商）。
	// Connect 可能先后开多条 TCP 连接做探测，rdpcore 断开时未必关掉它们，
	// 超时/取消时由 dialTracker 统一收口。
	connectOnce := func(c *rdpcore.Client) (connectErr error, closeSide string) {
		connectResult := make(chan error, 1)
		go func() { connectResult <- c.Connect() }()
		select {
		case connectErr = <-connectResult:
			return connectErr, CloseTarget
		case <-time.After(handshakeTimeout):
			tracker.abort()
			_ = c.Close()
			return fmt.Errorf("RDP 连接超时（上限 %s）：目标机无响应或安全协商不收敛", handshakeTimeout), CloseTarget
		case <-runCtx.Done():
			tracker.abort()
			_ = c.Close()
			return runCtx.Err(), CloseClient
		}
	}
	connectErr, closeSide := connectOnce(client)
	if connectErr != nil {
		// 目标机在 CredSSP/NLA 阶段拒绝了本客户端的 NLA 握手（凭据已发送后服务端断开，
		// 典型是未开 NLA 或只接受 TLS 的旧配置）。这与 guacd/FreeRDP security=any
		// 的行为对齐：NLA 走不通时回退为仅 TLS（不降级到标准 RDP 安全层），
		// 由 TLS 之上的 RDP 登录再次校验同一份凭据。
		if closeSide == CloseTarget && runCtx.Err() == nil && opts.TLSFallback && errors.Is(connectErr, nla.ErrCredentialsSent) {
			slog.Warn("目标机拒绝了 NLA/CredSSP 握手，回退为仅 TLS 重连",
				"address", opts.Address, "error", connectErr)
			_ = client.Close()
			tlsOptions := *options
			tlsOptions.Security = rdpcore.SecurityTLSOnly
			client, session, err = newClient(&tlsOptions)
			if err != nil {
				tracker.abort()
				return ServeResult{Close: CloseTarget, Err: err}
			}
			connectErr, closeSide = connectOnce(client)
		}
		if connectErr != nil {
			tracker.abort()
			_ = client.Close()
			if closeSide == CloseClient {
				return ServeResult{Close: CloseClient, Err: connectErr}
			}
			return ServeResult{Close: CloseTarget, Err: friendlyConnectError(opts.Address, connectErr)}
		}
	}

	// 浏览器写入串行化：rdpcore 回调（剪贴板）与编码泵（画面）都会写。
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
	if err := emit("name", opts.Address); err != nil {
		_ = client.Close()
		return ServeResult{Close: CloseClient, Err: fmt.Errorf("发送 name 失败: %w", err)}
	}
	width, height := client.FramebufferDims()
	security := "tls/nla"
	if client.StandardSecurity() {
		security = "standard-rc4"
	}
	slog.Info("原生 RDP 已连接",
		"address", opts.Address,
		"size", fmt.Sprintf("%dx%d", width, height),
		"security", security,
		"user", opts.Username)

	// 5. 浏览器输入分发：mouse/key/clipboard/size/sync/ping。ping 需要回显——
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
			case <-session.done:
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

	// 6. 编码泵：帧缓冲脏矩形 → 带读 → png/jpeg + sync，用浏览器 sync 确认做流控。
	result := rdpPump(runCtx, pumpDeps{
		session:     session,
		emit:        emit,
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
	emit        func(opcode string, args ...string) error
	syncAck     <-chan struct{}
	idleTimeout time.Duration
	minInterval time.Duration
	inputDone   <-chan struct{}
	// inputCancel 是输入协程的取消函数；泵结束时调用它收尾。
	inputCancel context.CancelFunc
	clientClose func() error
}

// rdpPump 驱动画面推送，直到任一侧结束。返回会话结束结果（Connected 恒 true——
// 能进泵说明 ready 已发出）。
//
// 流控模型与 native VNC 一致：发出一批（size/img…/sync）后进入 paced，
// 直到浏览器回 sync 确认或 minInterval 到时才放行下一批；
// 没有新内容时不空转、不刷新空闲计时。
func rdpPump(ctx context.Context, deps pumpDeps) ServeResult {
	enc := &encoder{}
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
	// 像素经 ReadRectBGRA 带读（一次一块，读期间帧缓冲写入被库的帧锁挡住）。
	// 回调里只做编码（纯 CPU），【绝不直接写浏览器】：WebSocket 写入发生在
	// 锁释放之后——慢客户端的写阻塞不能拖住 rdpcore 的 receiveLoop 画面管线。
	sendBatch := func() (bool, error) {
		sent := false
		sized, width, height, rects, clipboard, has := deps.session.collect()
		if !has {
			return false, nil
		}
		if sized {
			if err := deps.emit("size", "0", strconv.Itoa(width), strconv.Itoa(height)); err != nil {
				return sent, err
			}
			sent = true
		}
		var pending []ClientInstruction
		for _, r := range rects {
			need := r.Width * rectBandRows * 4
			if cap(deps.session.bandScratch) < need {
				deps.session.bandScratch = make([]byte, need)
			}
			batchErr := error(nil)
			pending = pending[:0]
			deps.session.client.ReadRectBGRA(deps.session.bandScratch[:need], r.X, r.Y, r.Width, r.Height, rectBandRows,
				func(x, y, w, h int, pix []byte, stride int) {
					if batchErr != nil {
						return
					}
					opcode, args, ok, encErr := enc.drawBand(x, y, w, h, pix, stride)
					if encErr != nil {
						batchErr = fmt.Errorf("编码画面矩形失败: %w", encErr)
						return
					}
					if !ok {
						return
					}
					pending = append(pending, ClientInstruction{Opcode: opcode, Args: args})
				})
			if batchErr != nil {
				return sent, batchErr
			}
			for _, ins := range pending {
				if err := deps.emit(ins.Opcode, ins.Args...); err != nil {
					return sent, err
				}
				sent = true
			}
		}
		if clipboard != "" {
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
		case <-deps.session.done:
			// 远端会话结束（网络断开/协议错误/服务端注销）。
			deps.inputCancel()
			_ = deps.clientClose()
			return ServeResult{Close: CloseTarget, Err: targetCloseError(deps.session.Err()), Connected: true}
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

// targetCloseError 把远端结束原因包装成给日志看的错误；正常结束返回 nil。
func targetCloseError(err error) error {
	if err == nil {
		return errors.New("目标 RDP 会话结束")
	}
	return fmt.Errorf("目标 RDP 会话结束: %w", err)
}

// buildOptions 从 ServeOptions 构造 rdpcore.Options 与拨号追踪器。
// tracker.abort 在握手超时/取消时关闭探测期间打开的所有连接
// （rdpcore 的协商探测失败后可能留着打开的 socket，见 motty closeTransport 同款问题）。
func buildOptions(opts ServeOptions, dialTimeout time.Duration, runCtx context.Context) (*rdpcore.Options, *dialTracker, error) {
	host, portText, err := net.SplitHostPort(opts.Address)
	if err != nil {
		return nil, nil, fmt.Errorf("目标 RDP 地址非法（应为 host:port）: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port <= 0 || port > 65535 {
		return nil, nil, fmt.Errorf("目标 RDP 端口非法: %s", portText)
	}

	// DOMAIN\user 整串塞 username 会在 NLA 阶段被目标机直接断开，
	// 与 guacd 模式（guacd.go BuildConnectPlan）保持同样的拆分。
	username := opts.Username
	domain := ""
	if d, u, ok := strings.Cut(username, `\`); ok {
		domain, username = d, u
	}

	options := rdpcore.DefaultOptions()
	options.Host = host
	options.Port = port
	options.Username = username
	options.Password = opts.Password
	options.Domain = domain
	// 安全协商：默认 SecurityNegotiate（TLS+NLA → TLS，全部被拒时报
	// ErrStandardSecurityOnly）；StandardSecurityFallback 允许最后回落标准 RDP
	// 安全层——两者组合等价 FreeRDP 的 security=any。
	options.StandardSecurityFallback = opts.StandardSecurityFallback
	// 画面：EGFX 打开；不注册 H.264 解码器（NoAVC），服务端自动改用
	// RemoteFX/ClearCodec 位图更新——v1 不引入平台视频解码依赖。
	options.GFX = true
	options.NoAVC = true
	// 剪贴板文本重定向；扫描码键盘（美式布局），无 US 键的字符走 Unicode 兜底。
	options.Clipboard = true
	options.KeyboardMode = rdpcore.KeyboardScancode
	if opts.Logger != nil {
		options.Logger = opts.Logger
	}
	// Dial 经由拨号追踪器：rdpcore 的安全探测可能先后开多条连接，
	// 断开时未必关闭它们，超时/取消时统一收口。
	tracker := &dialTracker{dialTimeout: dialTimeout, ctx: runCtx}
	options.Dial = tracker.dial
	return options, tracker, nil
}

// dialTracker 追踪 rdpcore 探测期间打开的 TCP 连接，支持一键收口。
type dialTracker struct {
	mu          sync.Mutex
	conns       []net.Conn
	dialTimeout time.Duration
	ctx         context.Context
}

// dial 建立 TCP 连接并登记；连接关闭时自动从追踪表移除。
// 超时取 dialTimeout，且随 runCtx 取消——保证握手超时能打断进行中的拨号。
func (t *dialTracker) dial(ctx context.Context, network, address string) (net.Conn, error) {
	dialCtx, cancel := context.WithTimeout(t.ctx, t.dialTimeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(dialCtx, network, address)
	if err != nil {
		// 调用方取消优先于底层报错，日志语义更直白。
		if t.ctx.Err() != nil {
			return nil, t.ctx.Err()
		}
		return nil, err
	}
	tracked := &trackedConn{Conn: raw, tracker: t}
	t.mu.Lock()
	t.conns = append(t.conns, tracked)
	t.mu.Unlock()
	return tracked, nil
}

// abort 关闭并清空当前追踪的所有连接（rdpcore 探测失败后可能留着打开的 socket）。
func (t *dialTracker) abort() {
	t.mu.Lock()
	conns := t.conns
	t.conns = nil
	t.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

// trackedConn 在底层连接上包装「关闭时从追踪表移除」。
type trackedConn struct {
	net.Conn
	tracker *dialTracker
	once    sync.Once
}

// Close 关闭底层连接并从追踪表移除（幂等）。
func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() {
		c.tracker.mu.Lock()
		for i, conn := range c.tracker.conns {
			if conn == c {
				c.tracker.conns = append(c.tracker.conns[:i], c.tracker.conns[i+1:]...)
				break
			}
		}
		c.tracker.mu.Unlock()
	})
	return err
}

// friendlyConnectError 把 rdpcore 连接错误翻译成给操作人看的文案。
func friendlyConnectError(address string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, rdpcore.ErrAuthFailed):
		return fmt.Errorf("目标机拒绝了凭据（NLA/CredSSP 认证失败）：请检查用户名与密码；本地账户的用户名可能需要「机器名\\用户」格式。服务器原因：%w", err)
	case errors.Is(err, rdpcore.ErrStandardSecurityOnly):
		return fmt.Errorf("目标机只提供标准 RDP 安全层，且服务端未开启回落：可在 webserver 配置中设置 guac.rdp_standard_fallback: true。底层原因：%w", err)
	case errors.Is(err, rdpcore.ErrTLSFailed):
		return fmt.Errorf("与目标机(%s)的 TLS 握手失败：其 TLS 配置不受支持。底层原因：%w", address, err)
	case errors.Is(err, rdpcore.ErrNegotiationFailed):
		return fmt.Errorf("与目标机(%s)的安全协议协商失败。底层原因：%w", address, err)
	case errors.Is(err, rdpcore.ErrNoHost):
		return fmt.Errorf("连接配置缺少目标地址: %w", err)
	case errors.Is(err, rdpcore.ErrCertificateRejected):
		return fmt.Errorf("目标机(%s)的证书被拒绝: %w", address, err)
	default:
		return fmt.Errorf("连接目标 RDP(%s) 失败: %w", address, err)
	}
}

// newConnectionID 生成 guacamole 风格的连接 ID（$ + 32 位随机 hex）。
func newConnectionID() string {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	return "$" + hex.EncodeToString(buf[:])
}
