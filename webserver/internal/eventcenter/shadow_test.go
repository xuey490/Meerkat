package eventcenter

import (
	"testing"
	"time"
)

func TestShadowWindowStartNilClosedAt(t *testing.T) {
	updated := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	got := shadowWindowStart(Incident{UpdatedAt: updated})
	if !got.Equal(updated) {
		t.Fatalf("未闭环事件应使用 updated_at, got %v", got)
	}
}

func TestShadowWindowStartUsesClosedAt(t *testing.T) {
	updated := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	closed := time.Date(2026, 12, 23, 20, 10, 0, 0, time.UTC)
	got := shadowWindowStart(Incident{UpdatedAt: updated, ClosedAt: &closed})
	if !got.Equal(closed) {
		t.Fatalf("已闭环事件应使用 closed_at, got %v", got)
	}
}
