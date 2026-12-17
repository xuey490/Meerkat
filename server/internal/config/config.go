package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	GRPCAddress string `yaml:"grpc_address"`
	// HTTPAddress HTTPS 管理 API 的监听地址。
	//
	// 默认 :18080 而不是 :8080：8080 在开发机上会被其它服务占用（本机实际发生过冲突），
	// 且该端口原本是硬编码在 collector 的 main 里、无法按环境调整。
	HTTPAddress string `yaml:"http_address"`
	// AdminToken 管理 API 访问令牌（请求头 X-Collector-Token）。
	// 为空时管理 API（/api/v1/*）仅允许回环地址访问；webserver 与 Collector
	// 不同机部署时必须配置。可用环境变量 MONITOR_COLLECTOR_ADMIN_TOKEN 覆盖
	// （建议放仓库根目录 .env，启动时由 config.LoadDotEnv 自动加载）。
	// 校验说明：不强制非空——为空时管理 API 退化为仅回环可访问（401 提示
	// 设置 admin_token），不会以未认证状态暴露给远程调用方。
	AdminToken string         `yaml:"admin_token"`
	Postgres   PostgresConfig `yaml:"postgres"`
	Outbox     OutboxConfig   `yaml:"outbox"`
	Influx     InfluxConfig   `yaml:"influx"`
	TLS        TLSConfig      `yaml:"tls"`
}

type PostgresConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	Database string `yaml:"database"`
	SSLMode  string `yaml:"ssl_mode"`
	// MaxOpenConns 连接池最大打开连接数（0 走默认 20）。
	MaxOpenConns int `yaml:"max_open_conns"`
	// MaxIdleConns 连接池最大空闲连接数（0 走默认 5）。
	MaxIdleConns int `yaml:"max_idle_conns"`
	// ConnMaxLifetimeSeconds 连接最长复用时长（秒，0 走默认 1800 = 30 分钟）。
	ConnMaxLifetimeSeconds int `yaml:"conn_max_lifetime_seconds"`
}

// OutboxConfig 是 outbox_events 可靠投递的可调参数。
type OutboxConfig struct {
	// ClaimTimeoutSeconds 认领超时回收（秒，默认 300 = 5 分钟）：
	// claimed_at 超过该时长的 outbox 事件视为上次 worker 已死，
	// 可被重新认领，避免 worker 崩溃后事件永久卡在 claimed 状态。
	ClaimTimeoutSeconds int `yaml:"claim_timeout_seconds"`
}

type InfluxConfig struct {
	URL          string `yaml:"url"`
	Token        string `yaml:"token"`
	Organization string `yaml:"organization"`
	Bucket       string `yaml:"bucket"`
}

type TLSConfig struct {
	CAFile   string `yaml:"ca_file"`
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`
	// EnforceAgentIdentity 是否强制 mTLS 证书身份与 agent_id 绑定（默认 false）。
	//
	// 开启后，gRPC Connect 的 Register 帧与主机控制流的 Hello 帧中声明的
	// agent_id 必须与对端 client 证书的 CN 完全一致，否则拒绝注册——防止
	// 任何持有合法 client 证书的主机冒充任意 agent_id。开启前需为每台 Agent
	// 签发 CN=agent_id 的独立证书。
	EnforceAgentIdentity bool `yaml:"enforce_agent_identity"`
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read server configuration: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse server configuration: %w", err)
	}
	cfg.applyEnvironment()
	cfg.setDefaults()
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) applyEnvironment() {
	set := func(key string, destination *string) {
		if value := os.Getenv(key); value != "" {
			*destination = value
		}
	}
	set("MONITOR_POSTGRES_PASSWORD", &c.Postgres.Password)
	set("MONITOR_INFLUX_TOKEN", &c.Influx.Token)
	set("MONITOR_COLLECTOR_ADMIN_TOKEN", &c.AdminToken)
}

func (c *Config) setDefaults() {
	if c.GRPCAddress == "" {
		c.GRPCAddress = ":9500"
	}
	if c.HTTPAddress == "" {
		c.HTTPAddress = ":18080"
	}
	if c.Postgres.Port == 0 {
		c.Postgres.Port = 5432
	}
	if c.Postgres.SSLMode == "" {
		c.Postgres.SSLMode = "disable"
	}
	if c.Postgres.Database == "" {
		c.Postgres.Database = "postgres"
	}
	if c.Postgres.MaxOpenConns == 0 {
		c.Postgres.MaxOpenConns = 20
	}
	if c.Postgres.MaxIdleConns == 0 {
		c.Postgres.MaxIdleConns = 5
	}
	if c.Postgres.ConnMaxLifetimeSeconds == 0 {
		c.Postgres.ConnMaxLifetimeSeconds = 1800
	}
	if c.Outbox.ClaimTimeoutSeconds == 0 {
		c.Outbox.ClaimTimeoutSeconds = 300
	}
}

func (c Config) validate() error {
	switch {
	case c.Postgres.Host == "" || c.Postgres.User == "":
		return fmt.Errorf("postgres host and user are required")
	case c.Influx.URL == "" || c.Influx.Organization == "" || c.Influx.Bucket == "":
		return fmt.Errorf("influx url, organization, and bucket are required")
	case c.Influx.Token == "" || strings.HasPrefix(c.Influx.Token, "replace-"):
		return fmt.Errorf("a valid InfluxDB API token is required (MONITOR_INFLUX_TOKEN is preferred)")
	case c.TLS.CAFile == "" || c.TLS.CertFile == "" || c.TLS.KeyFile == "":
		return fmt.Errorf("TLS CA, certificate, and private key paths are required")
	}
	return nil
}
