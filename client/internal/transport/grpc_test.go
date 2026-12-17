package transport

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"monitor-client/internal/config"
	"monitor-client/internal/perception"
	"monitor-client/internal/spool"
	"monitor-client/internal/systeminfo"
	"monitor-client/internal/telegraf"

	collectorv1 "monitor-client/collector/v1"
)

// ---- P2-1：退避计算（序列 1s→max 与 ±25% 抖动边界） --------------------------

func TestGrowBackoffSequence(t *testing.T) {
	// 序列：1s→2s→4s→8s→16s→32s 封顶到 30s，之后保持 30s。
	backoff := time.Second
	max := 30 * time.Second
	want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second,
		16 * time.Second, 30 * time.Second, 30 * time.Second}
	for i, w := range want {
		backoff = growBackoff(backoff, max)
		if backoff != w {
			t.Fatalf("step %d: backoff = %s, want %s", i, backoff, w)
		}
	}
	// max 小于 2s 时立即封顶。
	if got := growBackoff(time.Second, 1500*time.Millisecond); got != 1500*time.Millisecond {
		t.Fatalf("small cap: backoff = %s, want 1.5s", got)
	}
}

func TestJitteredBackoffBounds(t *testing.T) {
	bases := []time.Duration{time.Second, 2 * time.Second, 30 * time.Second}
	for _, base := range bases {
		half := int64(base / 2)
		// 抖动种子取下界 0 与上界 base/2：结果应落在 base±25% 的两个端点。
		if got := jitteredBackoff(base, 0); got != base-base/4 {
			t.Fatalf("base %s seed 0: got %s, want lower bound %s", base, got, base-base/4)
		}
		if got := jitteredBackoff(base, half); got != base+base/4 {
			t.Fatalf("base %s seed %d: got %s, want upper bound %s", base, half, got, base+base/4)
		}
		// 抽样种子（含边界、模数临界与跨模数值）都不得越出 [0.75×base, 1.25×base]。
		// 种子域与实现一致：time.Now().UnixNano() 恒为非负；逐纳秒枚举不可行，
		// 用边界点 + LCG 伪随机抽样覆盖。
		lower := base - base/4
		upper := base + base/4
		seeds := []int64{0, 1, half - 1, half, half + 1, base.Nanoseconds(), 2 * half, 2*half + 100,
			half / 2, half * 3, 1 << 40}
		state := uint64(base.Nanoseconds()) ^ 0x9E3779B97F4A7C15
		for i := 0; i < 5000; i++ {
			state = state*6364136223846793005 + 1442695040888963407
			seeds = append(seeds, int64(state>>16))
		}
		for _, seed := range seeds {
			got := jitteredBackoff(base, seed)
			if got < lower || got > upper {
				t.Fatalf("base %s seed %d: got %s outside [%s, %s]", base, seed, got, lower, upper)
			}
		}
	}
}

// ---- P2-1：积压令牌桶速率行为（假时钟） --------------------------------------

func TestBacklogBucketBurstThenRate(t *testing.T) {
	t0 := time.Unix(1700000000, 0).UTC()
	const rate = int64(1000)
	var b backlogBucket

	// 首次取用：桶以整个突发容量（rate 字节）起步。
	if wait := b.take(t0, 1000, rate); wait != 0 {
		t.Fatalf("first take: wait = %s, want 0 (full burst)", wait)
	}
	// 桶已空：1 字节按 1000 B/s 需要等 1ms，并按未来时间记账。
	if wait := b.take(t0, 1, rate); wait != time.Millisecond {
		t.Fatalf("empty take: wait = %s, want 1ms", wait)
	}
	// 上次记账在 t0+1ms；再过 500ms（t0+501ms 时钟）恰好补回 500 字节。
	if wait := b.take(t0.Add(501*time.Millisecond), 500, rate); wait != 0 {
		t.Fatalf("refill take: wait = %s, want 0", wait)
	}
	// 空闲 10s 后令牌补满并封顶在突发容量：1500 字节只欠 500 字节 → 0.5s。
	if wait := b.take(t0.Add(10*time.Second), 1500, rate); wait != 500*time.Millisecond {
		t.Fatalf("capped take: wait = %s, want 500ms", wait)
	}
}

func TestBacklogBucketConsecutiveBatches(t *testing.T) {
	// 两个 1500 字节批次、速率 1000 B/s：第一批补 500ms，第二批按剩余量再补。
	t0 := time.Unix(1700000000, 0).UTC()
	var b backlogBucket
	if wait := b.take(t0, 1500, 1000); wait != 500*time.Millisecond {
		t.Fatalf("first: wait = %s, want 500ms", wait)
	}
	if wait := b.take(t0.Add(500*time.Millisecond), 1500, 1000); wait != 1500*time.Millisecond {
		t.Fatalf("second: wait = %s, want 1.5s", wait)
	}
}

// resetBacklog 复位包级令牌桶状态，避免用例间串扰。
func resetBacklog(t *testing.T) {
	t.Helper()
	backlogMu.Lock()
	backlog = backlogBucket{}
	backlogMu.Unlock()
	t.Cleanup(func() {
		backlogMu.Lock()
		backlog = backlogBucket{}
		backlogRateBytesPerSecond = 1 << 20
		backlogMu.Unlock()
	})
}

func TestWaitBacklogLocalRate(t *testing.T) {
	resetBacklog(t)
	backlogMu.Lock()
	backlogRateBytesPerSecond = 0 // 无中心下发：使用本地 backlog_rate_bytes_per_second
	backlogMu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 速率 200 B/s：首帧 100 字节从满桶突发直接走（不等待）。
	before := time.Now()
	if err := waitBacklog(ctx, 100, 200); err != nil {
		t.Fatalf("first: %v", err)
	}
	// 第二帧 150 字节：桶里剩 100，欠 50 字节 → 250ms 记账为未来时刻。
	if err := waitBacklog(ctx, 150, 200); err != nil {
		t.Fatalf("second: %v", err)
	}
	ahead := backlog.lastRefill.Sub(before)
	if ahead < 150*time.Millisecond || ahead > 350*time.Millisecond {
		t.Fatalf("local rate not applied: lastRefill ahead = %s, want ~250ms", ahead)
	}
}

func TestWaitBacklogServerRateOverride(t *testing.T) {
	resetBacklog(t)
	backlogMu.Lock()
	backlogRateBytesPerSecond = 100 // 中心响应下发的 BacklogMaxBytesPerSecond 覆盖本地配置
	backlogMu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	before := time.Now()
	if err := waitBacklog(ctx, 100, 1<<20); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := waitBacklog(ctx, 50, 1<<20); err != nil {
		t.Fatalf("second: %v", err)
	}
	// 生效速率必须是中心下发的 100 B/s：欠 50 字节 → 0.5s（而非本地 1MB/s 的 0ms）。
	ahead := backlog.lastRefill.Sub(before)
	if ahead < 400*time.Millisecond || ahead > 600*time.Millisecond {
		t.Fatalf("server rate not applied: lastRefill ahead = %s, want ~500ms", ahead)
	}
}

func TestWaitBacklogCancelledCtx(t *testing.T) {
	resetBacklog(t)
	backlogMu.Lock()
	backlogRateBytesPerSecond = 0 // 隔离中心下发速率
	backlogMu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// size 超出突发容量：等待时长非零，取消的 ctx 必须立即从 select 返回。
	done := make(chan error, 1)
	go func() { done <- waitBacklog(ctx, 2<<20, 1<<20) }()
	select {
	case err := <-done:
		if err != context.Canceled {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waitBacklog did not return on cancelled ctx")
	}
}

func TestWaitBacklogShortSleep(t *testing.T) {
	resetBacklog(t)
	backlogMu.Lock()
	backlogRateBytesPerSecond = 0 // 隔离中心下发速率，使用本地小速率
	backlogMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// 小速率 + 短睡眠：速率 2000 B/s，突发 2000，欠 1000 字节 → 约 0.5s 后返回。
	start := time.Now()
	if err := waitBacklog(ctx, 3000, 2000); err != nil {
		t.Fatalf("waitBacklog: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed < 400*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("elapsed = %s, want ~500ms", elapsed)
	}
	// 睡眠期间令牌按记账时刻补回：紧跟的小批次立即可发。
	if err := waitBacklog(ctx, 500, 2000); err != nil {
		t.Fatalf("follow-up: %v", err)
	}
}

// ---- P2-1：Register / Heartbeat / Metrics 消息字段正确性 ---------------------

func TestRegisterMessage(t *testing.T) {
	cfg := config.Config{
		AgentID: "agent-1", AgentVersion: "9.9.9", ConfigVersion: "cfg-7",
		Labels:      map[string]string{"site": "shanghai"},
		HostControl: config.HostControlConfig{Enabled: true},
	}
	msg := registerMessage(cfg, "host-1", "10.0.0.2")
	reg := msg.GetRegister()
	if reg == nil {
		t.Fatal("payload is not Register")
	}
	if reg.AgentId != "agent-1" || reg.BootId != BootID() || reg.Hostname != "host-1" ||
		reg.IpAddress != "10.0.0.2" || reg.Os != runtime.GOOS || reg.Architecture != runtime.GOARCH ||
		reg.AgentVersion != "9.9.9" || reg.ConfigVersion != "cfg-7" ||
		reg.Labels["site"] != "shanghai" {
		t.Fatalf("register fields: %+v", reg)
	}
	// mTLS 模式不声明 insecure-transport。
	for _, c := range reg.Capabilities {
		if c == "insecure-transport" {
			t.Fatalf("insecure-transport declared in TLS mode: %v", reg.Capabilities)
		}
	}
	if len(reg.Capabilities) == 0 || reg.Capabilities[0] != "hostctl" {
		t.Fatalf("capabilities = %v, want [hostctl]", reg.Capabilities)
	}

	// P0-8：明文模式在 capabilities 追加 insecure-transport，且不覆盖已有能力。
	cfg.InsecureTLS = true
	insecureMsg := registerMessage(cfg, "host-1", "10.0.0.2").GetRegister()
	var foundHostctl, foundInsecure bool
	for _, c := range insecureMsg.Capabilities {
		switch c {
		case "hostctl":
			foundHostctl = true
		case "insecure-transport":
			foundInsecure = true
		}
	}
	if !foundHostctl || !foundInsecure {
		t.Fatalf("capabilities = %v, want hostctl + insecure-transport", insecureMsg.Capabilities)
	}
}

func TestHeartbeatMessageFields(t *testing.T) {
	now := time.Unix(1700000000, 500*time.Millisecond.Nanoseconds()).UTC()
	stats := spool.QueueStats{Bytes: 1234, Dropped: 3, Capacity: 1 << 20, Usage: 0.001, AlertLevel: "ok"}
	health := telegraf.Snapshot{Running: true, PID: 42, Version: "tg-1.1", LastMetricAt: now.Add(-time.Second)}
	system := systeminfo.Snapshot{
		OSVersion: "Windows Server 2022", SystemTime: now,
		MemoryTotalBytes: 100, MemoryUsedBytes: 40,
		ProcessCount: 7, ListeningPortCount: 2, Load1: 1.5, UptimeSeconds: 99,
		CPUModel: "Test CPU", PhysicalCPUCores: 4, LogicalCPUCores: 8, HardwareTempC: 55.5,
		Processes:    []systeminfo.Process{{PID: 1, Name: "a", Memory: 10}, {PID: 2, Name: "b", Memory: 20}},
		Temperatures: []systeminfo.Temperature{{Name: "cpu", Celsius: 55.5}},
		EventMetrics: map[string]float64{"oom_count": 2},
	}
	msg, detailsAt := heartbeatMessage(heartbeatInput{
		agentID: "agent-1", stats: stats, health: health, system: system,
		lastDetailsAt: time.Time{}, now: now, worker: nil,
	})
	hb := msg.GetHeartbeat()
	if hb == nil {
		t.Fatal("payload is not Heartbeat")
	}
	if hb.AgentId != "agent-1" || hb.BootId != BootID() ||
		hb.SentAtUnixNano != now.UTC().UnixNano() ||
		hb.AgentStartedAtUnixNano != StartedAt.UnixNano() {
		t.Fatalf("identity/timestamp fields: %+v", hb)
	}
	if hb.TelegrafState != "healthy" || hb.TelegrafVersion != "tg-1.1" || !hb.TelegrafRunning ||
		hb.TelegrafPid != 42 || hb.TelegrafLastMetricUnixNano != now.Add(-time.Second).UnixNano() {
		t.Fatalf("telegraf fields: %+v", hb)
	}
	if hb.QueueBytes != 1234 || hb.DroppedMetricBatches != 3 || hb.QueueCapacityBytes != 1<<20 ||
		hb.QueueUsagePercent != 0.001 || hb.QueueAlertLevel != "ok" {
		t.Fatalf("queue fields: %+v", hb)
	}
	if hb.AgentMemoryBytes == 0 || hb.AgentGoroutines == 0 {
		t.Fatalf("runtime fields: mem=%d goroutines=%d", hb.AgentMemoryBytes, hb.AgentGoroutines)
	}
	if hb.OsVersion != "Windows Server 2022" || hb.SystemTimeUnixNano != now.UnixNano() ||
		hb.MemoryTotalBytes != 100 || hb.MemoryUsedBytes != 40 || hb.ProcessCount != 7 ||
		hb.ListeningPortCount != 2 || hb.Load1 != 1.5 || hb.SystemUptimeSeconds != 99 ||
		hb.CpuModel != "Test CPU" || hb.PhysicalCpuCores != 4 || hb.LogicalCpuCores != 8 ||
		hb.HardwareTemperatureC != 55.5 {
		t.Fatalf("system fields: %+v", hb)
	}
	// 首帧带明细：进程/温度原样映射。
	if len(hb.Processes) != 2 || hb.Processes[0].Pid != 1 || hb.Processes[0].Name != "a" ||
		hb.Processes[0].MemoryBytes != 10 || hb.Processes[1].Pid != 2 {
		t.Fatalf("processes: %+v", hb.Processes)
	}
	if len(hb.Temperatures) != 1 || hb.Temperatures[0].Name != "cpu" || hb.Temperatures[0].Celsius != 55.5 {
		t.Fatalf("temperatures: %+v", hb.Temperatures)
	}
	if hb.EventMetricsJson != `{"oom_count":2}` {
		t.Fatalf("event metrics json: %q", hb.EventMetricsJson)
	}
	// worker 未启用：源状态为空串，能力表为空串（中心回退按平台推断）。
	if hb.ChangeSourcesJson != "" || hb.PerceptionCapabilitiesJson != "" {
		t.Fatalf("perception json: sources=%q caps=%q", hb.ChangeSourcesJson, hb.PerceptionCapabilitiesJson)
	}
	if !detailsAt.Equal(now) {
		t.Fatalf("detailsAt = %s, want %s (details included)", detailsAt, now)
	}
}

func TestHeartbeatMessageDetailThrottle(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	system := systeminfo.Snapshot{
		Processes:    []systeminfo.Process{{PID: 1, Name: "a", Memory: 1}},
		Temperatures: []systeminfo.Temperature{{Name: "cpu", Celsius: 1}},
	}
	in := func(at time.Time) heartbeatInput {
		return heartbeatInput{agentID: "a", now: at, lastDetailsAt: now, system: system}
	}
	// 30s 内的后续心跳：明细被抑制（进程/温度置空），明细时间不前进。
	msg, detailsAt := heartbeatMessage(in(now.Add(10 * time.Second)))
	hb := msg.GetHeartbeat()
	if len(hb.Processes) != 0 || len(hb.Temperatures) != 0 {
		t.Fatalf("details not suppressed within 30s: %+v", hb.Processes)
	}
	if !detailsAt.Equal(now) {
		t.Fatalf("detailsAt moved to %s, want %s", detailsAt, now)
	}
	// 超过 30s：明细恢复上报。
	msg, detailsAt = heartbeatMessage(in(now.Add(31 * time.Second)))
	hb = msg.GetHeartbeat()
	if len(hb.Processes) != 1 || len(hb.Temperatures) != 1 {
		t.Fatalf("details not restored after 30s")
	}
	if !detailsAt.Equal(now.Add(31 * time.Second)) {
		t.Fatalf("detailsAt = %s, want %s", detailsAt, now.Add(31*time.Second))
	}
}

func TestMetricMessage(t *testing.T) {
	created := time.Unix(1700000000, 0).UTC()
	// BootID 为空的历史批次：回退当前 bootID。
	msg := metricMessage("agent-1", &spool.Batch{Sequence: 7, CreatedAt: created, Payload: []byte("gzip")})
	m := msg.GetMetrics()
	if m == nil {
		t.Fatal("payload is not Metrics")
	}
	if m.AgentId != "agent-1" || m.BootId != BootID() || m.Sequence != 7 ||
		m.CollectedAtUnixNano != created.UnixNano() || string(m.GzipLineProtocol) != "gzip" {
		t.Fatalf("metrics fields: %+v", m)
	}
	// 带 BootID 的批次：原样保留（离线期换机重启后仍能对上中心时序）。
	msg = metricMessage("agent-1", &spool.Batch{BootID: "boot-old", Sequence: 8})
	if m := msg.GetMetrics(); m.BootId != "boot-old" || m.Sequence != 8 {
		t.Fatalf("boot fallback: %+v", msg.GetMetrics())
	}
}

func TestProcessAndTemperatureMessages(t *testing.T) {
	processes := processMessages([]systeminfo.Process{
		{PID: 12, Name: "nginx", Memory: 4096}, {PID: 0, Name: "", Memory: 0},
	})
	if len(processes) != 2 || processes[0].Pid != 12 || processes[0].Name != "nginx" ||
		processes[0].MemoryBytes != 4096 {
		t.Fatalf("processes: %+v", processes)
	}
	temps := temperatureMessages([]systeminfo.Temperature{{Name: "nvme", Celsius: 41.5}})
	if len(temps) != 1 || temps[0].Name != "nvme" || temps[0].Celsius != 41.5 {
		t.Fatalf("temperatures: %+v", temps)
	}
}

func TestEncodeEventMetrics(t *testing.T) {
	if got := encodeEventMetrics(nil); got != "" {
		t.Fatalf("nil map: %q, want empty string (not {})", got)
	}
	if got := encodeEventMetrics(map[string]float64{"oom_count": 3, "ntp_offset": 1.5}); got != `{"ntp_offset":1.5,"oom_count":3}` {
		t.Fatalf("map: %q", got)
	}
	// NaN 无法序列化：回退空串而不是带毒帧上报。
	if got := encodeEventMetrics(map[string]float64{"bad": math.NaN()}); got != "" {
		t.Fatalf("nan: %q, want empty string", got)
	}
	var decoded map[string]float64
	if err := json.Unmarshal([]byte(encodeEventMetrics(map[string]float64{"k": 1})), &decoded); err != nil {
		t.Fatalf("output is not valid json: %v", err)
	}
}

// ---- P2-1：clientCredentials（缺 ca/cert/key 时的错误文案） ------------------

// makeTestCerts 在 dir 生成测试用 CA 与客户端证书（ca.pem / client.pem / client-key.pem）。
func makeTestCerts(t *testing.T, dir string) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "test-client"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"localhost"},
	}
	clientDER, err := x509.CreateCertificate(rand.Reader, clientTmpl, caTmpl, &clientKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	clientKeyDER, err := x509.MarshalECPrivateKey(clientKey)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"ca.pem":         pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}),
		"client.pem":     pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: clientDER}),
		"client-key.pem": pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: clientKeyDER}),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClientCredentialsInsecure(t *testing.T) {
	creds, err := clientCredentials(config.Config{InsecureTLS: true})
	if err != nil {
		t.Fatalf("insecure_tls: %v", err)
	}
	// 明文链路：返回 insecure 凭据，不触碰任何证书文件。
	if got := creds.Info().SecurityProtocol; got != "insecure" {
		t.Fatalf("security protocol = %q, want insecure", got)
	}
}

func TestClientCredentialsMissingFiles(t *testing.T) {
	_, err := clientCredentials(config.Config{})
	if err == nil {
		t.Fatal("empty cert config: want error")
	}
	for _, key := range []string{"ca_file", "cert_file", "key_file"} {
		if !strings.Contains(err.Error(), key) {
			t.Fatalf("error %q does not mention %s", err.Error(), key)
		}
	}
	if !strings.Contains(err.Error(), "缺少客户端证书") || !strings.Contains(err.Error(), "agent.yaml") {
		t.Fatalf("error text: %q", err.Error())
	}
}

func TestClientCredentialsNonexistentPaths(t *testing.T) {
	dir := t.TempDir()
	_, err := clientCredentials(config.Config{
		CAFile:   filepath.Join(dir, "missing-ca.pem"),
		CertFile: filepath.Join(dir, "missing-cert.pem"),
		KeyFile:  filepath.Join(dir, "missing-key.pem"),
	})
	if err == nil {
		t.Fatal("nonexistent cert paths: want error")
	}
	// 文件不存在与未配置同样按缺失处理：三个键都要点出来。
	for _, key := range []string{"ca_file", "cert_file", "key_file"} {
		if !strings.Contains(err.Error(), key) {
			t.Fatalf("error %q does not mention %s", err.Error(), key)
		}
	}
}

func TestClientCredentialsPartiallyMissing(t *testing.T) {
	dir := t.TempDir()
	makeTestCerts(t, dir)
	// 只缺 key_file：「当前缺」列表只点名 key_file（配置提示里的键名模板不算）。
	_, err := clientCredentials(config.Config{
		CAFile:   filepath.Join(dir, "ca.pem"),
		CertFile: filepath.Join(dir, "client.pem"),
		KeyFile:  filepath.Join(dir, "nope.pem"),
	})
	if err == nil {
		t.Fatal("missing key: want error")
	}
	if !strings.Contains(err.Error(), "当前缺 key_file") || strings.Contains(err.Error(), "当前缺 key_file/") {
		t.Fatalf("error should name only key_file as missing: %q", err.Error())
	}
}

func TestClientCredentialsTLSHappyPath(t *testing.T) {
	dir := t.TempDir()
	makeTestCerts(t, dir)
	creds, err := clientCredentials(config.Config{
		CAFile:   filepath.Join(dir, "ca.pem"),
		CertFile: filepath.Join(dir, "client.pem"),
		KeyFile:  filepath.Join(dir, "client-key.pem"),
	})
	if err != nil {
		t.Fatalf("valid certs: %v", err)
	}
	// TLS 链路：返回 TLS 凭据（grpc 新版 tlsCreds 未导出，经 ProtocolInfo 验证类型）。
	if got := creds.Info().SecurityProtocol; got != "tls" {
		t.Fatalf("security protocol = %q, want tls", got)
	}
}

func TestClientCredentialsBrokenArtifacts(t *testing.T) {
	dir := t.TempDir()
	makeTestCerts(t, dir)
	// CA 文件是垃圾内容：报 parse CA。
	badCA := filepath.Join(dir, "bad-ca.pem")
	if err := os.WriteFile(badCA, []byte("not a pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := clientCredentials(config.Config{
		CAFile: badCA, CertFile: filepath.Join(dir, "client.pem"), KeyFile: filepath.Join(dir, "client-key.pem"),
	})
	if err == nil || !strings.Contains(err.Error(), "parse CA certificate") {
		t.Fatalf("bad CA: err = %v, want parse CA certificate", err)
	}
	// 证书与私钥不配对：报 load client certificate。
	_, err = clientCredentials(config.Config{
		CAFile:   filepath.Join(dir, "ca.pem"),
		CertFile: badCA,
		KeyFile:  filepath.Join(dir, "client-key.pem"),
	})
	if err == nil || !strings.Contains(err.Error(), "load client certificate") {
		t.Fatalf("bad keypair: err = %v, want load client certificate", err)
	}
}

// ---- P2-1：AgentCapabilities 与下行设置应用 ---------------------------------

func TestAgentCapabilities(t *testing.T) {
	enabled := config.Config{HostControl: config.HostControlConfig{Enabled: true}}
	if got := AgentCapabilities(enabled); len(got) != 1 || got[0] != "hostctl" {
		t.Fatalf("enabled: %v, want [hostctl]", got)
	}
	disabled := config.Config{HostControl: config.HostControlConfig{Enabled: false}}
	if got := AgentCapabilities(disabled); got != nil {
		t.Fatalf("disabled: %v, want nil", got)
	}
}

func TestApplyChangeSettings(t *testing.T) {
	worker := perception.NewWorker(perception.DefaultOptions(t.TempDir()))
	settings := &collectorv1.ChangeSettings{
		Revision:            7,
		WatchDirs:           []string{"/etc/monitor"},
		ExcludeGlobs:        []string{"*.tmp"},
		Realtime:            true,
		IgnorePatterns:      []string{"secret*"},
		ScanIntervalSeconds: 120,
		MaxFileBytes:        4096,
		DisabledSources:     []string{perception.ChangeKindCron, perception.SignalKindFile},
	}
	applyChangeSettings(worker, settings)
	opts := worker.Options()
	if len(opts.WatchDirs) != 1 || opts.WatchDirs[0] != "/etc/monitor" {
		t.Fatalf("watch dirs: %v", opts.WatchDirs)
	}
	if len(opts.ExcludeGlobs) != 1 || opts.ExcludeGlobs[0] != "*.tmp" {
		t.Fatalf("exclude globs: %v", opts.ExcludeGlobs)
	}
	if !opts.Realtime {
		t.Fatal("realtime not applied")
	}
	if len(opts.IgnorePatterns) != 1 || opts.IgnorePatterns[0] != "secret*" {
		t.Fatalf("ignore patterns: %v", opts.IgnorePatterns)
	}
	if opts.Interval != 2*time.Minute || opts.MaxFileBytes != 4096 {
		t.Fatalf("interval/max: %s %d", opts.Interval, opts.MaxFileBytes)
	}
	// disabled_sources 里列出的源关闭，未列出的启用。
	if opts.Sources[perception.ChangeKindCron] != false {
		t.Fatalf("cron should be disabled: %v", opts.Sources)
	}
	if opts.Sources[perception.SignalKindFile] != false {
		t.Fatalf("file signal should be disabled: %v", opts.Sources)
	}
	if opts.Sources[perception.ChangeKindConfig] != true || opts.Sources[perception.ChangeKindPackage] != true ||
		opts.Sources[perception.ChangeKindService] != true || opts.Sources[perception.ChangeKindAccount] != true ||
		opts.Sources[perception.ChangeKindFirewall] != true || opts.Sources[perception.SignalKindProc] != true {
		t.Fatalf("unlisted sources should stay enabled: %v", opts.Sources)
	}
	// nil 入参不得 panic。
	applyChangeSettings(nil, settings)
	applyChangeSettings(worker, nil)
}
