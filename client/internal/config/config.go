package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	AgentID             string            `yaml:"agent_id"`
	AgentVersion        string            `yaml:"agent_version"`
	ConfigVersion       string            `yaml:"config_version"`
	Labels              map[string]string `yaml:"labels"`
	ListenAddress       string            `yaml:"listen_address"`
	ServerAddress       string            `yaml:"server_address"`
	ReportIP            string            `yaml:"report_ip"`
	InsecureTLS         bool              `yaml:"insecure_tls"`
	CAFile              string            `yaml:"ca_file"`
	CertFile            string            `yaml:"cert_file"`
	KeyFile             string            `yaml:"key_file"`
	StateDirectory      string            `yaml:"state_directory"`
	HeartbeatInterval   time.Duration     `yaml:"heartbeat_interval"`
	ReconnectMax        time.Duration     `yaml:"reconnect_max"`
	MaxSpoolBytes       int64             `yaml:"max_spool_bytes"`
	MaxSpoolAge         time.Duration     `yaml:"max_spool_age"`
	BacklogRateBytes    int64             `yaml:"backlog_rate_bytes_per_second"`
	RetryBase           time.Duration     `yaml:"retry_base"`
	RetryMax            time.Duration     `yaml:"retry_max"`
	HealthAddress       string            `yaml:"health_address"`
	TelegrafBinary      string            `yaml:"telegraf_binary"`
	TelegrafService     string            `yaml:"telegraf_service"`
	TelegrafCheck       time.Duration     `yaml:"telegraf_check_interval"`
	AutoRecoverTelegraf bool              `yaml:"auto_recover_telegraf"`
	// Perception 态势感知采集（v1.6 新增）：关键文件/防火墙/服务/软件包/账号快照
	// 对比 + 登录日志解析，信号经既有 mTLS 通道上报事件中心。
	Perception PerceptionConfig `yaml:"perception"`
	// HostControl 本机控制通道（免配置终端 / 主机事实查询）。
	// 默认启用；仅 Linux 生效（Windows 暂不提供 pty 控制）。
	HostControl HostControlConfig `yaml:"host_control"`
}

// HostControlConfig 是本机控制通道的配置段。
type HostControlConfig struct {
	// Enabled 是否启用控制通道（默认 true）；显式 false 可关闭免配置终端。
	Enabled bool `yaml:"enabled"`
	// Shell 本机 pty 使用的 shell；空表示自动选择 /bin/bash → /bin/sh。
	Shell string `yaml:"shell"`
	// MaxSessions 并发 pty 会话上限（默认 8）。
	MaxSessions int `yaml:"max_sessions"`
}

// PerceptionConfig 是感知采集的配置段。
type PerceptionConfig struct {
	// Enabled 总开关（默认 true）。
	Enabled bool `yaml:"enabled"`
	// Interval 快照对比周期（默认 5m）。
	Interval time.Duration `yaml:"interval"`
	// ExtraFiles 额外监视的文件/目录（目录展开一层）。
	ExtraFiles []string `yaml:"extra_files"`
	// AuthFailBurst 登录失败爆发阈值（默认 20 次/小时/源 IP）。
	AuthFailBurst int `yaml:"auth_fail_burst"`
	// LogPaths 日志增长检测扫描根目录（仅 Linux；默认 /var/log）。
	LogPaths []string `yaml:"log_paths"`
	// WebRoots WebShell 检测文档根目录（仅 Linux；默认 /var/www 等）。
	WebRoots []string `yaml:"web_roots"`
	// LogGrowthBytesPerMin 日志增长硬阈值 bytes/min（默认 20MB）。
	LogGrowthBytesPerMin int64 `yaml:"log_growth_bytes_per_min"`
}

// Load 读取并规范化 agent 配置。buildVersion 是构建期经 ldflags 注入到
// cmd/monitor-agent.version 的版本号（P2-6），用于 agent_version 的默认值
// 优先级：yaml 显式配置 > 构建注入值 > "dev"。
// BuildVersion 是构建期经 ldflags 注入的版本号（P2-6），注入方式：
//
//	go build -ldflags "-X monitor-client/internal/config.BuildVersion=<版本>" ./cmd/monitor-agent
//
// 注意注入点不能放在 cmd/monitor-agent（package main）：package main 无法被
// 其他包导入，编译器能看全部引用，会把「常量初始化的包级变量」的读取点直接
// 折叠成常量——链接器 -X 写入的数据符号运行时没人读，注入静默失效（本机
// go1.27.3 实测复现，含 main 内取地址等变体）。放在可导入包里，编译器必须
// 假设其他包会引用它，读取点保留真实的运行时 load。
// 生效优先级见 ResolveAgentVersion：yaml 显式配置 > 注入值 > "dev"。
var BuildVersion = ""

func Load(path, buildVersion string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	var raw struct {
		AgentID             string            `yaml:"agent_id"`
		AgentVersion        string            `yaml:"agent_version"`
		ConfigVersion       string            `yaml:"config_version"`
		Labels              map[string]string `yaml:"labels"`
		ListenAddress       string            `yaml:"listen_address"`
		ServerAddress       string            `yaml:"server_address"`
		ReportIP            string            `yaml:"report_ip"`
		InsecureTLS         bool              `yaml:"insecure_tls"`
		CAFile              string            `yaml:"ca_file"`
		CertFile            string            `yaml:"cert_file"`
		KeyFile             string            `yaml:"key_file"`
		StateDirectory      string            `yaml:"state_directory"`
		HeartbeatInterval   string            `yaml:"heartbeat_interval"`
		ReconnectMax        string            `yaml:"reconnect_max"`
		MaxSpoolBytes       int64             `yaml:"max_spool_bytes"`
		MaxSpoolAge         string            `yaml:"max_spool_age"`
		BacklogRateBytes    int64             `yaml:"backlog_rate_bytes_per_second"`
		RetryBase           string            `yaml:"retry_base"`
		RetryMax            string            `yaml:"retry_max"`
		HealthAddress       string            `yaml:"health_address"`
		TelegrafBinary      string            `yaml:"telegraf_binary"`
		TelegrafService     string            `yaml:"telegraf_service"`
		TelegrafCheck       string            `yaml:"telegraf_check_interval"`
		AutoRecoverTelegraf bool              `yaml:"auto_recover_telegraf"`
		Perception          struct {
			// Enabled 指针区分「未配置（默认启用）」与「显式 false（关闭）」。
			Enabled              *bool    `yaml:"enabled"`
			Interval             string   `yaml:"interval"`
			ExtraFiles           []string `yaml:"extra_files"`
			AuthFailBurst        int      `yaml:"auth_fail_burst"`
			LogPaths             []string `yaml:"log_paths"`
			WebRoots             []string `yaml:"web_roots"`
			LogGrowthBytesPerMin int64    `yaml:"log_growth_bytes_per_min"`
		} `yaml:"perception"`
		HostControl struct {
			Enabled     *bool  `yaml:"enabled"`
			Shell       string `yaml:"shell"`
			MaxSessions int    `yaml:"max_sessions"`
		} `yaml:"host_control"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	raw.AgentID, raw.AgentVersion, raw.ConfigVersion, raw.Labels, err = ensureIdentity(
		path, raw.AgentID, raw.AgentVersion, raw.ConfigVersion, raw.Labels)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{AgentID: raw.AgentID, AgentVersion: raw.AgentVersion, ConfigVersion: raw.ConfigVersion,
		Labels: raw.Labels, ListenAddress: raw.ListenAddress,
		ServerAddress: raw.ServerAddress, ReportIP: raw.ReportIP, InsecureTLS: raw.InsecureTLS, CAFile: raw.CAFile,
		CertFile: raw.CertFile, KeyFile: raw.KeyFile, StateDirectory: raw.StateDirectory,
		MaxSpoolBytes: raw.MaxSpoolBytes}
	cfg.MaxSpoolAge = parseDuration(raw.MaxSpoolAge, 24*time.Hour)
	cfg.RetryBase = parseDuration(raw.RetryBase, time.Second)
	cfg.RetryMax = parseDuration(raw.RetryMax, 5*time.Minute)
	cfg.HealthAddress = raw.HealthAddress
	cfg.TelegrafBinary = raw.TelegrafBinary
	cfg.TelegrafService = raw.TelegrafService
	cfg.TelegrafCheck = parseDuration(raw.TelegrafCheck, 5*time.Second)
	cfg.BacklogRateBytes = raw.BacklogRateBytes
	cfg.AutoRecoverTelegraf = raw.AutoRecoverTelegraf
	// 感知采集：未写 enabled 时默认启用；显式 false 才关闭（指针区分两种状态）。
	cfg.Perception = PerceptionConfig{
		Enabled:              raw.Perception.Enabled == nil || *raw.Perception.Enabled,
		Interval:             parseDuration(raw.Perception.Interval, 5*time.Minute),
		ExtraFiles:           raw.Perception.ExtraFiles,
		AuthFailBurst:        raw.Perception.AuthFailBurst,
		LogPaths:             raw.Perception.LogPaths,
		WebRoots:             raw.Perception.WebRoots,
		LogGrowthBytesPerMin: raw.Perception.LogGrowthBytesPerMin,
	}
	cfg.HostControl = HostControlConfig{
		Enabled:     raw.HostControl.Enabled == nil || *raw.HostControl.Enabled,
		Shell:       raw.HostControl.Shell,
		MaxSessions: raw.HostControl.MaxSessions,
	}
	if cfg.HostControl.MaxSessions <= 0 {
		cfg.HostControl.MaxSessions = 8
	}
	if raw.HeartbeatInterval != "" {
		if cfg.HeartbeatInterval, err = time.ParseDuration(raw.HeartbeatInterval); err != nil {
			return Config{}, fmt.Errorf("parse heartbeat_interval: %w", err)
		}
	}
	if raw.ReconnectMax != "" {
		if cfg.ReconnectMax, err = time.ParseDuration(raw.ReconnectMax); err != nil {
			return Config{}, fmt.Errorf("parse reconnect_max: %w", err)
		}
	}
	if cfg.ServerAddress == "" {
		return Config{}, fmt.Errorf("server_address is required")
	}
	if cfg.ListenAddress == "" {
		cfg.ListenAddress = "127.0.0.1:9510"
	}
	if cfg.StateDirectory == "" {
		cfg.StateDirectory = "./state"
	}
	if cfg.HeartbeatInterval == 0 {
		cfg.HeartbeatInterval = 5 * time.Second
	}
	if cfg.ReconnectMax == 0 {
		cfg.ReconnectMax = 30 * time.Second
	}
	if cfg.MaxSpoolBytes == 0 {
		cfg.MaxSpoolBytes = 1 << 30
	}
	if cfg.MaxSpoolAge == 0 {
		cfg.MaxSpoolAge = 24 * time.Hour
	}
	if cfg.BacklogRateBytes == 0 {
		cfg.BacklogRateBytes = 1 << 20
	}
	if cfg.HealthAddress == "" {
		cfg.HealthAddress = "127.0.0.1:9511"
	}
	// P2-6：yaml 为空（ensureIdentity 已补 "dev"）或显式 "dev" 都视为「跟随
	// 构建注入」；yaml 写了具体版本（模板默认 1.0.0 / 运维手改）则优先。
	cfg.AgentVersion = ResolveAgentVersion(raw.AgentVersion, buildVersion)
	if cfg.ConfigVersion == "" {
		cfg.ConfigVersion = "local-1"
	}
	return cfg, nil
}

// ResolveAgentVersion 决定上报中心的 agent_version（P2-6）：yaml 显式配置
// （非空且非 "dev"）> ldflags 注入到 cmd/monitor-agent.version 的构建值 > "dev"。
// yaml 留空或写 "dev" 都表示「跟随构建注入」，构建未注入时回退 "dev"。
func ResolveAgentVersion(yamlVersion, buildVersion string) string {
	switch strings.TrimSpace(yamlVersion) {
	case "", "dev":
		if v := strings.TrimSpace(buildVersion); v != "" {
			return v
		}
		return "dev"
	default:
		return strings.TrimSpace(yamlVersion)
	}
}

func parseDuration(value string, fallback time.Duration) time.Duration {
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}
