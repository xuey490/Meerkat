package app

import (
	"os"
	"path/filepath"
	"testing"
)

// guacTestYaml 是 LoadConfig 的最小可用配置（只含必填项与 guac 段）。
func guacTestYaml(guac string) string {
	return `jwt:
  secret: "test-jwt-secret-not-legacy"
remote:
  secret_key: "test-secret-key"
` + guac
}

// TestLoadConfigGuacRDPDefaults 验证 guac.rdp_mode / rdp_standard_fallback 的归一化：
// 留空默认 native+回落开启，非法值回退 native。
func TestLoadConfigGuacRDPDefaults(t *testing.T) {
	tests := []struct {
		name         string
		guac         string
		wantMode     string
		wantFallback bool
	}{
		{"全留空", "", "native", true},
		{"显式 native", `guac:
  rdp_mode: "native"
`, "native", true},
		{"显式 guacd", `guac:
  rdp_mode: "guacd"
`, "guacd", true},
		{"非法值回退 native", `guac:
  rdp_mode: "bogus"
`, "native", true},
		{"显式关闭回落", `guac:
  rdp_standard_fallback: false
`, "native", false},
		{"guacd 模式且关闭回落", `guac:
  rdp_mode: "guacd"
  rdp_standard_fallback: false
`, "guacd", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "webserver.yaml")
			if err := os.WriteFile(path, []byte(guacTestYaml(tt.guac)), 0o600); err != nil {
				t.Fatalf("写临时配置失败: %v", err)
			}
			cfg, err := LoadConfig(path)
			if err != nil {
				t.Fatalf("LoadConfig 失败: %v", err)
			}
			if cfg.Guac.RDPMode != tt.wantMode {
				t.Fatalf("rdp_mode = %q, want %q", cfg.Guac.RDPMode, tt.wantMode)
			}
			if cfg.Guac.RDPStandardFallback == nil {
				t.Fatalf("rdp_standard_fallback 归一化后不应为 nil")
			}
			if *cfg.Guac.RDPStandardFallback != tt.wantFallback {
				t.Fatalf("rdp_standard_fallback = %v, want %v", *cfg.Guac.RDPStandardFallback, tt.wantFallback)
			}
		})
	}
}

// TestLoadConfigGuacVNCModeDefaults 验证 vnc_mode 归一化不受 rdp_mode 影响。
func TestLoadConfigGuacVNCModeDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "webserver.yaml")
	yamlText := guacTestYaml(`guac:
  vnc_mode: "guacd"
  rdp_mode: "guacd"
`)
	if err := os.WriteFile(path, []byte(yamlText), 0o600); err != nil {
		t.Fatalf("写临时配置失败: %v", err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig 失败: %v", err)
	}
	if cfg.Guac.VNCMode != "guacd" || cfg.Guac.RDPMode != "guacd" {
		t.Fatalf("vnc_mode/rdp_mode = %q/%q, want guacd/guacd", cfg.Guac.VNCMode, cfg.Guac.RDPMode)
	}
}
