package eventcenter

import (
	"encoding/json"
	"testing"
)

func TestDefaultPoliciesAllowToolsAreJSONArrays(t *testing.T) {
	for _, p := range defaultPolicies() {
		for _, field := range []struct {
			name string
			val  string
		}{
			{"allow", p.AllowTools},
			{"deny", p.DenyTools},
			{"auto", p.AutoTools},
		} {
			if field.val == "" {
				continue
			}
			var arr []string
			if err := json.Unmarshal([]byte(field.val), &arr); err != nil {
				t.Fatalf("%s %s 不是 JSON 数组: %s (%v)", p.Name, field.name, field.val, err)
			}
			if field.name == "allow" && len(arr) == 0 {
				t.Fatalf("%s allow_tools 为空", p.Name)
			}
		}
		if err := ValidatePolicy(&p); err != nil {
			t.Fatalf("%s ValidatePolicy: %v", p.Name, err)
		}
	}
}

func TestJSONToolArrayOKRejectsConcatBug(t *testing.T) {
	bad := `["sys_overview","list_network"],"block_ip"`
	if jsonToolArrayOK(bad) {
		t.Fatal("旧拼接产物应判定为非法 JSON")
	}
	if !jsonToolArrayOK(`["sys_overview","block_ip"]`) {
		t.Fatal("合法数组应通过")
	}
}
