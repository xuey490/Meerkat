package change

import (
	"testing"

	"github.com/company/monitor-webserver/internal/testutil/pgtest"
)

// TestPlatformDefaults 验证 Linux / Windows 两套默认规则互相独立。
func TestPlatformDefaults(t *testing.T) {
	linux := DefaultSettingsForPlatform("", PlatformLinux)
	if linux.Platform != PlatformLinux {
		t.Fatalf("platform = %q", linux.Platform)
	}
	if !containsString(linux.WatchDirs, "/etc") {
		t.Fatalf("Linux 默认监视目录缺少 /etc: %v", linux.WatchDirs)
	}
	for _, dir := range linux.WatchDirs {
		if dir == "C:/Windows/System32/drivers/etc" {
			t.Fatalf("Linux 默认不应包含 Windows 路径: %v", linux.WatchDirs)
		}
	}

	windows := DefaultSettingsForPlatform("", PlatformWindows)
	if windows.Platform != PlatformWindows {
		t.Fatalf("platform = %q", windows.Platform)
	}
	if !containsString(windows.WatchDirs, "C:/Windows/System32/drivers/etc") {
		t.Fatalf("Windows 默认监视目录缺少 drivers/etc: %v", windows.WatchDirs)
	}
	if !containsString(windows.ExcludeGlobs, "C:/ProgramData/ssh/logs/**") {
		t.Fatalf("Windows 默认排除缺少 ssh 日志目录: %v", windows.ExcludeGlobs)
	}
	for _, dir := range windows.WatchDirs {
		if dir == "/etc" {
			t.Fatalf("Windows 默认不应包含 Linux 路径: %v", windows.WatchDirs)
		}
	}
}

// TestPlatformMapping 验证 agents.os 到规则平台的映射。
func TestPlatformMapping(t *testing.T) {
	if got := PlatformOfOS("windows"); got != PlatformWindows {
		t.Fatalf("windows => %q", got)
	}
	if got := PlatformOfOS("Windows 11"); got != PlatformWindows {
		t.Fatalf("Windows 11 => %q", got)
	}
	if got := PlatformOfOS("linux"); got != PlatformLinux {
		t.Fatalf("linux => %q", got)
	}
	if got := PlatformOfOS(""); got != PlatformLinux {
		t.Fatalf("empty => %q", got)
	}
	if got := NormalizePlatform("WINDOWS"); got != PlatformWindows {
		t.Fatalf("NormalizePlatform(WINDOWS) => %q", got)
	}
}

// TestValidateSettingsWindowsPaths 验证 Windows 绝对路径可通过校验。
func TestValidateSettingsWindowsPaths(t *testing.T) {
	settings := DefaultSettingsForPlatform("", PlatformWindows)
	if err := ValidateSettings(&settings); err != nil {
		t.Fatalf("Windows 默认设置应通过校验: %v", err)
	}
	bad := DefaultSettingsForPlatform("", PlatformWindows)
	bad.WatchDirs = []string{"relative/path"}
	if err := ValidateSettings(&bad); err == nil {
		t.Fatalf("相对路径应被拒绝")
	}
	backslash := DefaultSettingsForPlatform("", PlatformWindows)
	backslash.WatchDirs = []string{`C:\Windows\System32\drivers\etc`}
	if err := ValidateSettings(&backslash); err != nil {
		t.Fatalf("反斜杠绝对路径应通过校验: %v", err)
	}
}

// TestLoadSettingsByPlatform 验证平台默认、全局平台设置与主机级配置的继承关系。
func TestLoadSettingsByPlatform(t *testing.T) {
	db := pgtest.Open(t)
	if err := db.Exec("CREATE TABLE agents (id text PRIMARY KEY, os text, last_heartbeat_at timestamptz)").Error; err != nil {
		t.Fatalf("创建 agents 表失败: %v", err)
	}
	if err := db.Exec("INSERT INTO agents (id, os) VALUES ('win-1', 'windows'), ('lin-1', 'linux')").Error; err != nil {
		t.Fatalf("写入 agents 失败: %v", err)
	}
	store, err := NewStore(db, 0)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := store.Migrate(); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	// Windows 主机没有单独配置时使用 Windows 平台默认，而不是 Linux 路径。
	win, err := store.LoadSettingsFor("win-1", "")
	if err != nil {
		t.Fatalf("LoadSettingsFor(win-1): %v", err)
	}
	if win.Platform != PlatformWindows || !containsString(win.WatchDirs, "C:/Windows/System32/drivers/etc") {
		t.Fatalf("Windows 主机默认规则不正确: platform=%q dirs=%v", win.Platform, win.WatchDirs)
	}
	if win.AgentID != "win-1" {
		t.Fatalf("agentId = %q", win.AgentID)
	}

	// 保存全局 Windows 默认：写入 platform:windows，不影响 Linux。
	customWindows := Settings{
		Platform:     PlatformWindows,
		WatchDirs:    []string{"C:/Windows/System32/drivers/etc", "D:/Custom/conf"},
		ExcludeGlobs: []string{"C:/ProgramData/ssh/logs/**"},
	}
	if err := store.SaveSettings(&customWindows); err != nil {
		t.Fatalf("SaveSettings windows: %v", err)
	}
	if customWindows.AgentID != "" || customWindows.Platform != PlatformWindows {
		t.Fatalf("保存后设置字段异常: agentId=%q platform=%q", customWindows.AgentID, customWindows.Platform)
	}
	win, err = store.LoadSettingsFor("win-1", "")
	if err != nil {
		t.Fatalf("LoadSettingsFor(win-1) after save: %v", err)
	}
	if !containsString(win.WatchDirs, "D:/Custom/conf") {
		t.Fatalf("Windows 主机应继承平台全局默认: %v", win.WatchDirs)
	}
	lin, err := store.LoadSettingsFor("", PlatformLinux)
	if err != nil {
		t.Fatalf("LoadSettingsFor(linux): %v", err)
	}
	if lin.Platform != PlatformLinux || !containsString(lin.WatchDirs, "/etc") {
		t.Fatalf("Linux 全局默认被 Windows 设置污染: platform=%q dirs=%v", lin.Platform, lin.WatchDirs)
	}

	// 主机级配置优先于平台默认。
	perAgent := Settings{
		AgentID:      "win-1",
		WatchDirs:    []string{"E:/OnlyThisHost"},
		ExcludeGlobs: []string{"E:/OnlyThisHost/*.tmp"},
	}
	if err := store.SaveSettings(&perAgent); err != nil {
		t.Fatalf("SaveSettings per agent: %v", err)
	}
	if perAgent.Platform != PlatformWindows {
		t.Fatalf("主机级配置应自动解析平台为 windows: %q", perAgent.Platform)
	}
	win, err = store.LoadSettingsFor("win-1", "")
	if err != nil {
		t.Fatalf("LoadSettingsFor(win-1) per agent: %v", err)
	}
	if len(win.WatchDirs) != 1 || win.WatchDirs[0] != "E:/OnlyThisHost" {
		t.Fatalf("主机级配置未生效: %v", win.WatchDirs)
	}
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
