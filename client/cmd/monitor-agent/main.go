package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"monitor-client/internal/config"
	"monitor-client/internal/hostctl"
	"monitor-client/internal/logx"
	"monitor-client/internal/receiver"
	"monitor-client/internal/spool"
	"monitor-client/internal/systeminfo"
	"monitor-client/internal/telegraf"
	"monitor-client/internal/transport"
)

// version 是构建注入版本号的进程内别名，真实注入点是可导入包的
// config.BuildVersion（ldflags -X monitor-client/internal/config.BuildVersion=<版本>，
// 详见其注释：package main 的常量初始化包级变量会被编译器折叠，-X 会静默失效）。
// 源码构建（未注入）时为空串，agent_version 默认逻辑回退到 "dev"；优先级见
// config.ResolveAgentVersion（yaml 显式配置 > 注入值 > "dev"）。
var version = config.BuildVersion

// logWriter 是日志输出层接管点（P2-5）：std log 与 colorLog 双写控制台与
// 轮转文件（logs/agent.log，100MB/7 份/压缩），各包 log.Printf 调用点零改动。
var logWriter *logx.Writer

func main() {
	configPath := flag.String("config", "configs/agent.yaml", "path to agent YAML configuration")
	unattended := flag.Bool("u", false, "Windows: hide the console and continue as a background process")
	flag.Parse()
	if err := detachIfRequested(*unattended); err != nil {
		log.Fatal(err)
	}
	// P2-5：接管日志输出。之后任何包的 log.Printf 都同步落控制台与轮转文件；
	// 尽早设置，让配置加载失败这类早期错误也能进文件。
	logWriter = logx.Setup("logs")
	log.SetOutput(logWriter)
	defer func() {
		_ = logWriter.Close()
	}()
	log.Printf("monitor-agent %s starting (pid=%d config=%s)", versionLabel(version), os.Getpid(), *configPath)
	defer log.Printf("monitor-agent %s stopped (pid=%d)", versionLabel(version), os.Getpid())

	cfg, err := config.Load(*configPath, version)
	if err != nil {
		log.Fatal(err)
	}
	store, err := spool.OpenWithIdentity(cfg.StateDirectory, cfg.MaxSpoolBytes, cfg.AgentID, transport.BootID())
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()
	store.SetMaxAge(cfg.MaxSpoolAge)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	telegrafMonitor := telegraf.New(telegraf.Options{
		BinaryPath: cfg.TelegrafBinary, ServiceName: cfg.TelegrafService,
		CheckEvery: cfg.TelegrafCheck, AutoRecover: cfg.AutoRecoverTelegraf,
	})
	systemMonitor := systeminfo.New()
	systemMonitor.Refresh(ctx)
	printAgentReady(cfg)
	printSystemSummary(systemMonitor.Snapshot())
	go telegrafMonitor.Run(ctx)
	go systemMonitor.Run(ctx)
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := store.EnforceLimits(now.UTC()); err != nil {
					log.Printf("spool maintenance failed: %v", err)
				}
			}
		}
	}()
	server := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           receiver.NewWithMonitor(store, telegrafMonitor, cfg.AgentID),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		// P1-10：空闲连接复用上限。Telegraf 每 10s 推一次指标，60s 空闲
		// 足够覆盖正常 keep-alive 复用间隔，不会掐断活跃连接。
		IdleTimeout: 60 * time.Second,
	}
	// P1-10：health server 同样必须有读超时——之前无任何超时，任何一个
	// 不发完整请求头的连接都会永久占住一个 goroutine（慢速连接攻击/
	// 探活工具的半开连接都能耗尽资源）。只设 ReadHeaderTimeout + IdleTimeout，
	// 不设 Read/WriteTimeout：健康接口响应很小，没必要对慢客户端激进掐断。
	healthServer := &http.Server{
		Addr: cfg.HealthAddress,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			stats, statsErr := store.StatsDetailed()
			health := telegrafMonitor.Snapshot()
			system := systemMonitor.Snapshot()
			if r.URL.Path != "/healthz" && r.URL.Path != "/readyz" {
				http.NotFound(w, r)
				return
			}
			status := http.StatusOK
			if r.URL.Path == "/readyz" && statsErr != nil {
				status = http.StatusServiceUnavailable
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":         map[bool]string{true: "ok", false: "degraded"}[statsErr == nil],
				"agent_id":       cfg.AgentID,
				"uptime_seconds": time.Since(transport.StartedAt).Seconds(),
				"goroutines":     runtime.NumGoroutine(),
				"memory_bytes":   transport.RuntimeMemory(),
				"telegraf":       health,
				"system":         system,
				"queue":          stats,
			})
		}),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		colorLog("\x1b[36m", "accepting Telegraf metrics on "+cfg.ListenAddress)
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Printf("metrics receiver stopped: %v", err)
			stop()
		}
	}()
	go func() {
		if err := transport.Run(ctx, cfg, store, telegrafMonitor, systemMonitor); err != nil {
			log.Printf("gRPC transport stopped: %v", err)
			stop()
		}
	}()
	// 控制通道 Linux 与 Windows 都启用：没有 SSH 配置的主机由它承载处置动作与系统管理采集。
	if cfg.HostControl.Enabled && (runtime.GOOS == "linux" || runtime.GOOS == "windows") {
		controlMgr := hostctl.NewManager(hostctl.Config{
			Shell: cfg.HostControl.Shell, MaxSessions: cfg.HostControl.MaxSessions,
		})
		go func() {
			if err := transport.RunHostControl(ctx, cfg, controlMgr); err != nil {
				log.Printf("host control stopped: %v", err)
			}
		}()
	}
	go func() {
		colorLog("\x1b[35m", "health endpoint listening on "+cfg.HealthAddress)
		if err := healthServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Printf("health endpoint stopped: %v", err)
		}
	}()
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
	_ = healthServer.Shutdown(shutdownCtx)
}

// colorLog 控制台彩色日志（保持原视觉）；经 logx.Color 同步写去色行到
// 轮转文件（P2-5 输出层接管，调用点零改动）。
func colorLog(color, message string) {
	logWriter.Color(color, message)
}

// versionLabel 供启动/退出日志使用：未注入版本时显示 dev。
func versionLabel(v string) string {
	if v == "" {
		return "dev"
	}
	return v
}

func printAgentReady(cfg config.Config) {
	hostname, _ := os.Hostname()
	reportIP := cfg.ReportIP
	if reportIP == "" {
		reportIP = systeminfo.PrimaryIPv4()
	}
	fmt.Print("\x1b]0;Monitor Agent\x07")
	colorLog("\x1b[93m", "agent端启动成功")
	colorLog("\x1b[93m", fmt.Sprintf("agent_id=%s  hostname=%s  ip=%s  os=%s/%s  version=%s  metrics=%s  health=%s",
		cfg.AgentID, hostname, reportIP, runtime.GOOS, runtime.GOARCH, versionLabel(version), cfg.ListenAddress, cfg.HealthAddress))
}

func printSystemSummary(snapshot systeminfo.Snapshot) {
	colorLog("\x1b[32m", fmt.Sprintf(
		"agent %s | time=%s | memory=%s/%s | processes=%d | listening_ports=%d | load1=%.2f",
		snapshot.OSVersion,
		snapshot.SystemTime.Format(time.RFC3339),
		formatBytes(snapshot.MemoryUsedBytes),
		formatBytes(snapshot.MemoryTotalBytes),
		snapshot.ProcessCount,
		snapshot.ListeningPortCount,
		snapshot.Load1,
	))
}

func formatBytes(value uint64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	div, exp := uint64(unit), 0
	for value >= div*unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(div), "KMGTPE"[exp])
}
