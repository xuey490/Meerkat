package change

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Settings 是变更采集与保留的配置。
//
// 存在独立的 change_settings 表（每 agent 一行），而不是塞进 sa_system_config
// 的 key/value：这些配置是一个结构化的整体（目录清单、排除模式、保留期、配额），
// 拆成十几行反而更难校验与回滚。
type Settings struct {
	// AgentID 适用 Agent；空表示全局默认。
	AgentID string `gorm:"column:agent_id;size:128;primaryKey" json:"agentId"`
	// WatchDirs 监视目录清单。
	WatchDirs []string `gorm:"-" json:"watchDirs"`
	// ExcludeGlobs 排除模式（追加到代码级硬黑名单，不能覆盖）。
	ExcludeGlobs []string `gorm:"-" json:"excludeGlobs"`
	// Sources 六源独立开关（key: config/package/service/account/firewall/cron）。
	// 缺省或键不存在视为启用；关闭后该类型变更不再采集。
	Sources map[string]bool `gorm:"-" json:"sources"`
	// Realtime 是否启用实时（fsnotify）通道。
	Realtime bool `gorm:"-" json:"realtime"`
	// ScanIntervalSeconds 周期兜底扫描间隔（秒）。
	ScanIntervalSeconds int `gorm:"-" json:"scanIntervalSeconds"`
	// MaxFileBytes 单文件大小上限（超过只记存在性，不做内容对比）。
	MaxFileBytes int64 `gorm:"-" json:"maxFileBytes"`
	// MetaRetentionDays 事件元数据保留天数。
	MetaRetentionDays int `gorm:"-" json:"metaRetentionDays"`
	// DiffRetentionDays 差异正文保留天数。
	DiffRetentionDays int `gorm:"-" json:"diffRetentionDays"`
	// SnapshotRetentionDays 快照保留天数。
	SnapshotRetentionDays int `gorm:"-" json:"snapshotRetentionDays"`
	// DiffQuotaBytes 差异正文总配额（0 表示不限）。
	DiffQuotaBytes int64 `gorm:"-" json:"diffQuotaBytes"`
	// SettingsJSON 上面各字段的序列化形态（落库列）。
	SettingsJSON string `gorm:"column:settings_json;type:text" json:"-"`
	// UpdatedAt 更新时间。
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updatedAt"`
	// Platform 规则适用的操作系统平台（linux / windows）。不落库列，由服务端
	// 按 Agent 的 os 解析；全局默认规则按平台分别存储。
	Platform string `gorm:"-" json:"platform"`
}

// TableName 返回 change_settings 表名。
func (Settings) TableName() string { return "change_settings" }

// 默认值（与 OpsMini 对齐，另按我方部署路径调整）。
const (
	// DefaultScanIntervalSeconds 默认周期扫描间隔。
	DefaultScanIntervalSeconds = 300
	// DefaultMaxFileBytes 默认单文件大小上限（2MB）。
	DefaultMaxFileBytes = 2 << 20
	// DefaultMetaRetentionDays 默认元数据保留天数。
	DefaultMetaRetentionDays = 180
	// DefaultDiffRetentionDays 默认差异正文保留天数。
	DefaultDiffRetentionDays = 30
	// DefaultSnapshotRetentionDays 默认快照保留天数。
	DefaultSnapshotRetentionDays = 30
	// DefaultDiffQuotaBytes 默认差异正文配额（200MB）。
	DefaultDiffQuotaBytes = 200 << 20
)

// 平台标识（与 Agent 注册时上报的 agents.os 对齐）。
const (
	// PlatformLinux Linux 平台。
	PlatformLinux = "linux"
	// PlatformWindows Windows 平台。
	PlatformWindows = "windows"
	// platformSettingsPrefix 是平台级全局默认设置的存储键前缀：
	// agent_id = "platform:linux" / "platform:windows"。
	platformSettingsPrefix = "platform:"
)

// linuxWatchDirs 是 Linux 缺省监视清单。
//
// 与 OpsMini 一致覆盖 /etc 与 /usr/local/etc；另外补 root 的 per-user crontab
// （在 /etc 之外）。/root/.ssh/ 属代码级硬黑名单，不列入监视清单。
var linuxWatchDirs = []string{
	"/etc",
	"/usr/local/etc",
	"/var/spool/cron/crontabs",
}

// linuxExcludeGlobs 是 Linux 默认排除的「高频噪音」文件（与 OpsMini 及 Agent 侧一致）。
//
// 这些文件被系统频繁改写（mtab 每次挂载、ld.so.cache 每次装包、resolv.conf
// 被 DHCP 改写），不排除会每轮都产出无意义变更，淹没真正值得看的配置改动。
var linuxExcludeGlobs = []string{
	"/etc/mtab",
	"/etc/ld.so.cache",
	"/etc/adjtime",
	"/etc/resolv.conf",
	"/etc/hosts.allow",
	"/etc/hosts.deny",
}

// windowsWatchDirs 是 Windows 缺省监视清单（与 Agent 侧默认规则一致）。
//
// Windows 没有 /etc 树，文件源只盯高价值配置目录：
//   - drivers/etc：hosts、lmhosts、networks、protocol、services；
//   - ProgramData/ssh：sshd_config、administrators_authorized_keys；
//   - Program Files/OpenSSH：OpenSSH 安装目录下的默认配置。
//
// 路径统一用 "/" 分隔：中心与 Agent 的 glob 匹配都按 POSIX 语义分段，
// Windows API 本身也接受正斜杠。
var windowsWatchDirs = []string{
	"C:/Windows/System32/drivers/etc",
	"C:/ProgramData/ssh",
	"C:/Program Files/OpenSSH",
}

// windowsExcludeGlobs 是 Windows 默认排除的高频噪音。
//
// OpenSSH 的日志目录会被持续追加写入，不排除会每次扫描都报变更。
var windowsExcludeGlobs = []string{
	"C:/ProgramData/ssh/logs/**",
}

// NormalizePlatform 把平台标识收敛为 linux / windows（未知按 linux 处理）。
//
// 参数 Parameters:
//   - platform (string): 平台标识。
//
// 返回 Returns:
//   - normalized (string): 规整后的平台标识。
func NormalizePlatform(platform string) string {
	if strings.EqualFold(strings.TrimSpace(platform), PlatformWindows) {
		return PlatformWindows
	}
	return PlatformLinux
}

// PlatformOfOS 把 agents.os（runtime.GOOS）映射为规则平台。
//
// 参数 Parameters:
//   - osName (string): 操作系统名（linux / windows / darwin …）。
//
// 返回 Returns:
//   - platform (string): linux 或 windows。
func PlatformOfOS(osName string) string {
	if strings.Contains(strings.ToLower(strings.TrimSpace(osName)), "win") {
		return PlatformWindows
	}
	return PlatformLinux
}

// platformDefaults 返回指定平台的默认监视目录与排除模式副本。
func platformDefaults(platform string) (watchDirs []string, excludeGlobs []string) {
	if NormalizePlatform(platform) == PlatformWindows {
		return append([]string{}, windowsWatchDirs...), append([]string{}, windowsExcludeGlobs...)
	}
	return append([]string{}, linuxWatchDirs...), append([]string{}, linuxExcludeGlobs...)
}

// platformSettingsKey 返回平台级全局默认设置的存储键。
func platformSettingsKey(platform string) string {
	return platformSettingsPrefix + NormalizePlatform(platform)
}

// defaultSourceSwitches 返回六源全开的默认开关表。
//
// 返回 Returns:
//   - sources (map[string]bool): 开关表。
func defaultSourceSwitches() map[string]bool {
	return map[string]bool{
		KindConfig:   true,
		KindPackage:  true,
		KindService:  true,
		KindAccount:  true,
		KindFirewall: true,
		KindCron:     true,
	}
}

// DefaultSettings 返回默认配置（Linux 平台，保留旧调用兼容）。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全局默认）。
//
// 返回 Returns:
//   - settings (Settings): 默认配置。
func DefaultSettings(agentID string) Settings {
	return DefaultSettingsForPlatform(agentID, PlatformLinux)
}

// DefaultSettingsForPlatform 返回指定平台的默认配置。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全局默认）。
//   - platform (string): 平台（linux / windows）。
//
// 返回 Returns:
//   - settings (Settings): 默认配置。
func DefaultSettingsForPlatform(agentID, platform string) Settings {
	platform = NormalizePlatform(platform)
	watchDirs, excludeGlobs := platformDefaults(platform)
	return Settings{
		AgentID:               agentID,
		Platform:              platform,
		WatchDirs:             watchDirs,
		ExcludeGlobs:          excludeGlobs,
		Sources:               defaultSourceSwitches(),
		Realtime:              true,
		ScanIntervalSeconds:   DefaultScanIntervalSeconds,
		MaxFileBytes:          DefaultMaxFileBytes,
		MetaRetentionDays:     DefaultMetaRetentionDays,
		DiffRetentionDays:     DefaultDiffRetentionDays,
		SnapshotRetentionDays: DefaultSnapshotRetentionDays,
		DiffQuotaBytes:        DefaultDiffQuotaBytes,
	}
}

// normalize 补齐零值并收敛越界项。
//
// 参数 Parameters:
//   - s (*Settings): 待规整的配置。
func (s *Settings) normalize() {
	s.Platform = NormalizePlatform(s.Platform)
	if len(s.WatchDirs) == 0 {
		// 空清单按当前平台默认补齐：Windows 配置不能回落到 Linux 的 /etc。
		watchDirs, _ := platformDefaults(s.Platform)
		s.WatchDirs = watchDirs
	}
	if s.ScanIntervalSeconds <= 0 {
		s.ScanIntervalSeconds = DefaultScanIntervalSeconds
	}
	if s.ScanIntervalSeconds < 30 {
		// 低于 30 秒的周期扫描会把机器读得很重，且与实时通道重复。
		s.ScanIntervalSeconds = 30
	}
	if s.MaxFileBytes <= 0 {
		s.MaxFileBytes = DefaultMaxFileBytes
	}
	if s.MetaRetentionDays <= 0 {
		s.MetaRetentionDays = DefaultMetaRetentionDays
	}
	if s.DiffRetentionDays <= 0 {
		s.DiffRetentionDays = DefaultDiffRetentionDays
	}
	if s.SnapshotRetentionDays <= 0 {
		s.SnapshotRetentionDays = DefaultSnapshotRetentionDays
	}
	if s.DiffQuotaBytes < 0 {
		s.DiffQuotaBytes = 0
	}
	s.WatchDirs = dedupeStrings(s.WatchDirs)
	s.ExcludeGlobs = dedupeStrings(s.ExcludeGlobs)
	if len(s.Sources) == 0 {
		s.Sources = defaultSourceSwitches()
	}
}

// ValidateSettings 校验配置合法性。
//
// 参数 Parameters:
//   - s (*Settings): 待校验配置。
//
// 返回 Returns:
//   - err (error): 非法时返回带具体原因的错误。
func ValidateSettings(s *Settings) error {
	if s == nil {
		return errors.New("配置为空")
	}
	for _, dir := range s.WatchDirs {
		if !isAbsoluteWatchPath(dir) {
			return errors.New("监视目录必须是绝对路径（如 /etc 或 C:/Windows/...）：" + dir)
		}
	}
	for _, pattern := range s.ExcludeGlobs {
		if err := ValidateGlob(pattern); err != nil {
			return errors.New("排除模式语法错误（" + pattern + "）：" + err.Error())
		}
		// 硬黑名单不可通过配置解除：用户若想「排除 shadow」，
		// 说明他误解了这个功能 —— shadow 本来就不会被读取。
		if IsHardBlocked(pattern) {
			return errors.New("不能排除代码级屏蔽路径（该路径本就不会被读取）：" + pattern)
		}
	}
	for kind := range s.Sources {
		if KindLabels[kind] == "" {
			return errors.New("未知的采集源：" + kind)
		}
	}
	if s.MetaRetentionDays > 3650 || s.DiffRetentionDays > 3650 {
		return errors.New("保留天数不应超过 3650 天")
	}
	if s.DiffQuotaBytes > 0 && s.DiffQuotaBytes < 1<<20 {
		return errors.New("差异正文配额不应小于 1MB（设为 0 表示不限制）")
	}
	return nil
}

// isAbsoluteWatchPath 判断监视目录是否为绝对路径（兼容 Linux 与 Windows）。
//
// 支持：/etc、/usr/local/etc、C:/Windows/...、C:\Windows\... 以及 UNC 路径 \\host\share。
func isAbsoluteWatchPath(p string) bool {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) {
		return true
	}
	if len(p) >= 3 && p[1] == ':' && (p[2] == '/' || p[2] == '\\') {
		c := p[0]
		return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	}
	return false
}

// LoadSettings 读取某 agent 的采集配置（不存在时返回默认值）。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全局默认）。
//
// 返回 Returns:
//   - settings (Settings): 配置。
//   - err (error): 读取失败时返回非 nil。
func (s *Store) LoadSettings(agentID string) (Settings, error) {
	return s.LoadSettingsFor(agentID, "")
}

// LoadSettingsFor 按平台读取采集配置。
//
// 解析顺序：
//  1. 指定了 agentID：先读该主机自己的配置；没有则继承所属平台的全局默认；
//     平台取 agents.os（查询不到时用传入 platform 兜底）；都没有则用内置平台默认。
//  2. agentID 为空（全局默认）：按 platform 读取 platform:linux / platform:windows
//     对应的全局默认行；没有则返回内置平台默认。
//
// 参数 Parameters:
//   - agentID (string): Agent 标识（空表示全局默认）。
//   - platform (string): 期望平台（linux / windows；agentID 非空时以 agents.os 为准）。
//
// 返回 Returns:
//   - settings (Settings): 配置。
//   - err (error): 读取失败时返回非 nil。
func (s *Store) LoadSettingsFor(agentID, platform string) (Settings, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID != "" {
		if detected := s.agentPlatform(agentID); detected != "" {
			platform = detected
		}
	}
	platform = NormalizePlatform(platform)

	if agentID == "" {
		settings, ok, err := s.loadSettingsRow(platformSettingsKey(platform), "", platform)
		if err != nil {
			return settings, err
		}
		if ok {
			return settings, nil
		}
		// 兼容旧版全局默认行（agent_id=""）：仅 Linux 沿用，避免把 Linux
		// 路径当作 Windows 平台的默认规则。
		if platform == PlatformLinux {
			if legacy, legacyOK, legacyErr := s.loadSettingsRow("", "", platform); legacyErr == nil && legacyOK {
				return legacy, nil
			}
		}
		return settings, nil
	}

	settings, ok, err := s.loadSettingsRow(agentID, agentID, platform)
	if err != nil {
		return settings, err
	}
	if ok {
		return settings, nil
	}
	// 主机没有单独配置：继承平台默认行；没有则用内置平台默认。
	if inherited, inheritedOK, inheritedErr := s.loadSettingsRow(platformSettingsKey(platform), agentID, platform); inheritedErr == nil && inheritedOK {
		return inherited, nil
	}
	return settings, nil
}

// loadSettingsRow 读取一行设置并按列内容还原；found 表示该行是否存在。
func (s *Store) loadSettingsRow(rowKey, agentID, platform string) (Settings, bool, error) {
	defaults := DefaultSettingsForPlatform(agentID, platform)
	if s == nil || s.db == nil {
		return defaults, false, nil
	}
	var row Settings
	tx := s.db.Where("agent_id = ?", rowKey).Limit(1).Find(&row)
	if tx.Error != nil {
		// 表不存在时回退默认值而不是报错：这类「迁移漏了一张表」的问题
		// 只该让设置页展示默认值，不该把整个忽略规则面板一起拖成空白
		// （前端 Promise.all 一个失败全失败）。真正的建表错误会在 Migrate 阶段暴露。
		if isUndefinedTable(tx.Error) {
			return defaults, false, nil
		}
		return defaults, false, tx.Error
	}
	if tx.RowsAffected == 0 {
		return defaults, false, nil
	}
	settings := defaults
	if strings.TrimSpace(row.SettingsJSON) != "" {
		if err := json.Unmarshal([]byte(row.SettingsJSON), &settings); err != nil {
			// 配置损坏时回退默认值而不是报错：采集不该因为一条坏配置停摆。
			return defaults, false, nil
		}
	}
	settings.AgentID = agentID
	settings.Platform = NormalizePlatform(platform)
	settings.normalize()
	return settings, true, nil
}

// agentPlatform 查询主机所属平台（agents.os）；查不到时返回空串。
func (s *Store) agentPlatform(agentID string) string {
	if s == nil || s.db == nil || strings.TrimSpace(agentID) == "" {
		return ""
	}
	var rows []struct{ OS string }
	if err := s.db.Table("agents").Select("os").Where("id = ?", agentID).Limit(1).Find(&rows).Error; err != nil || len(rows) == 0 {
		return ""
	}
	return PlatformOfOS(rows[0].OS)
}

// SaveSettings 保存采集配置。
//
// 全局设置（AgentID 为空）按平台分别落库（platform:linux / platform:windows），
// 避免一份目录清单同时套在 Linux 与 Windows 主机上。
//
// 参数 Parameters:
//   - settings (*Settings): 配置。
//
// 返回 Returns:
//   - err (error): 写入失败时返回非 nil。
func (s *Store) SaveSettings(settings *Settings) error {
	if settings == nil {
		return errors.New("配置为空")
	}
	agentID := strings.TrimSpace(settings.AgentID)
	platform := ""
	if agentID != "" {
		platform = s.agentPlatform(agentID)
	}
	if platform == "" {
		platform = NormalizePlatform(settings.Platform)
	}
	settings.AgentID = agentID
	settings.Platform = platform
	settings.normalize()
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	rowKey := agentID
	if agentID == "" {
		rowKey = platformSettingsKey(platform)
	}
	row := Settings{
		AgentID:      rowKey,
		SettingsJSON: string(raw),
		UpdatedAt:    time.Now(),
	}
	return s.db.Save(&row).Error
}

// ExcludePatterns 返回该 agent 生效的排除模式（用户规则）。
//
// 只返回用户规则：代码级硬黑名单由 IsBlocked 内置，不经过这里，
// 避免「配置能删掉硬黑名单」这种误解。
//
// 参数 Parameters:
//   - settings (Settings): 采集配置。
//
// 返回 Returns:
//   - patterns ([]string): 排除模式。
func ExcludePatterns(settings Settings) []string {
	return dedupeStrings(settings.ExcludeGlobs)
}

// isUndefinedTable 判断错误是否为「表不存在」（PostgreSQL SQLSTATE 42P01）。
//
// 按错误文本判断而不引入 pgconn 类型断言：这里只需要区分「迁移漏表」
// 与「数据库连不上」——前者可降级，后者必须报错。
//
// 参数 Parameters:
//   - err (error): 数据库错误。
//
// 返回 Returns:
//   - undefined (bool): 是否表不存在。
func isUndefinedTable(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "42P01") || strings.Contains(message, "does not exist")
}
