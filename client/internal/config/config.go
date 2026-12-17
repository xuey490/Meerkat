package config

import (
	"fmt"
	"os"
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
	MaxBacklogBatches   int               `yaml:"max_backlog_batches"`
	MaxBacklogParallel  int               `yaml:"max_backlog_parallel"`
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

func Load(path string) (Config, error) {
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
		MaxBacklogBatches   int               `yaml:"max_backlog_batches"`
		MaxBacklogParallel  int               `yaml:"max_backlog_parallel"`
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
	cfg.MaxBacklogBatches = raw.MaxBacklogBatches
	cfg.MaxBacklogParallel = raw.MaxBacklogParallel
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
	if cfg.MaxBacklogBatches == 0 {
		cfg.MaxBacklogBatches = 10
	}
	if cfg.MaxBacklogParallel == 0 {
		cfg.MaxBacklogParallel = 1
	}
	if cfg.BacklogRateBytes == 0 {
		cfg.BacklogRateBytes = 1 << 20
	}
	if cfg.HealthAddress == "" {
		cfg.HealthAddress = "127.0.0.1:9511"
	}
	if cfg.AgentVersion == "" {
		cfg.AgentVersion = "dev"
	}
	if cfg.ConfigVersion == "" {
		cfg.ConfigVersion = "local-1"
	}
	return cfg, nil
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
