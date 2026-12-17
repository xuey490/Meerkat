package policy

import (
	"testing"

	"github.com/company/monitor-webserver/internal/ai/tools"
)

// TestDecide 覆盖按工具覆盖表与固有风险等级的决策矩阵。
func TestDecide(t *testing.T) {
	readonly := tools.Spec{Name: "read_file", Kind: tools.KindRead, Risk: tools.RiskReadonly}
	externalReadonly := tools.Spec{Name: "mcp__s__t", Kind: tools.KindRead, Risk: tools.RiskReadonly, External: true}
	lowWrite := tools.Spec{Name: "clean_temp", Kind: tools.KindExec, Risk: tools.RiskLowWrite}
	highWrite := tools.Spec{Name: "terminal_exec", Kind: tools.KindExec, Risk: tools.RiskHighWrite}
	tests := []struct {
		name       string
		spec       tools.Spec
		overrides  Map
		wantAction string
		wantSource string
	}{
		{"只读-默认自动", readonly, nil, DecideAuto, SourceRisk},
		{"外部只读-默认需确认", externalReadonly, nil, DecideConfirm, SourceExternal},
		{"外部只读-覆盖auto", externalReadonly, Map{"mcp__s__t": DecideAuto}, DecideAuto, SourceOverride},
		{"低危写-默认需确认", lowWrite, nil, DecideConfirm, SourceRisk},
		{"低危写-覆盖auto", lowWrite, Map{"clean_temp": DecideAuto}, DecideAuto, SourceOverride},
		{"高危写-默认需确认", highWrite, nil, DecideConfirm, SourceRisk},
		{"高危写-覆盖auto生效", highWrite, Map{"terminal_exec": DecideAuto}, DecideAuto, SourceOverride},
		{"高危写-覆盖confirm", highWrite, Map{"terminal_exec": DecideConfirm}, DecideConfirm, SourceOverride},
		{"高危写-覆盖deny", highWrite, Map{"terminal_exec": DecideDeny}, DecideDeny, SourceOverride},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Decide(tt.spec, tt.overrides)
			if got.Action != tt.wantAction || got.Source != tt.wantSource {
				t.Fatalf("Decide() = %+v, want action=%q source=%q", got, tt.wantAction, tt.wantSource)
			}
		})
	}
}
