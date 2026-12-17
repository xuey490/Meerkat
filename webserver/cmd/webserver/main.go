package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/company/monitor-webserver/internal/app"
)

func main() {
	configPath := flag.String("config", "configs/webserver.yaml", "path to webserver config")
	flag.Parse()
	// 密钥统一从仓库根目录 .env / 环境变量注入（评审 P0：yaml 不再保存任何密钥明文），
	// 必须在 LoadConfig 之前加载，环境变量覆盖才能生效。
	app.LoadDotEnv()
	cfg, err := app.LoadConfig(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	application, err := app.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer application.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go application.RunEventPublisher(ctx)
	// 主机安全中心后台巡检（FIM 60s / 威胁 5m）、AI 审批留痕清扫、
	// 外部 MCP 服务对账（每 2 分钟）、事件中心（信号源轮询 + 保留清理 + 封禁巡检）。
	go application.RunSecurityLoop(ctx)
	go application.RunAIHousekeeping(ctx)
	go application.RunMCPReconciler(ctx)
	go application.RunEventCenter(ctx)

	server := &http.Server{Addr: cfg.HTTPAddress, Handler: application.Router()}
	go func() {
		<-ctx.Done()
		_ = server.Shutdown(context.Background())
	}()
	ln, err := net.Listen("tcp", cfg.HTTPAddress)
	if err != nil {
		log.Fatal(err)
	}
	application.PrintStartup()
	if err := server.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
