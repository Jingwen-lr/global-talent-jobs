package crawl

import (
	"testing"
	"time"
)

func TestBreakerQuarantineSchedule(t *testing.T) {
	now := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	h := Health{}
	h = h.Failed(now)
	h = h.Failed(now)
	if !h.Eligible(now) || h.QuarantinedUntil != nil {
		t.Fatalf("2 failures must not quarantine: %+v", h)
	}
	want := []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour, 24 * time.Hour}
	for i, d := range want {
		h = h.Failed(now)
		if h.QuarantinedUntil == nil || !h.QuarantinedUntil.Equal(now.Add(d)) {
			t.Fatalf("failure %d: until=%v want +%v", i+3, h.QuarantinedUntil, d)
		}
		if h.Eligible(now) || !h.Eligible(now.Add(d)) {
			t.Fatalf("eligibility wrong around +%v", d)
		}
	}
	if s := h.Succeeded(); s.Failures != 0 || s.QuarantinedUntil != nil {
		t.Fatalf("success must reset: %+v", s)
	}
}
