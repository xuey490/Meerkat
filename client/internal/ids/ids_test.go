package ids

import (
	"encoding/hex"
	"testing"
)

func TestNewHexID(t *testing.T) {
	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		id := New()
		if len(id) != 32 {
			t.Fatalf("id = %q, want 32 hex chars", id)
		}
		if _, err := hex.DecodeString(id); err != nil {
			t.Fatalf("id = %q not hex: %v", id, err)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}
