// Package crawl runs one shard of the hourly crawl.
package crawl

import "time"

const failureThreshold = 3

var cooldowns = []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour}

// Health is a board's circuit-breaker state.
type Health struct {
	Failures         int
	QuarantinedUntil *time.Time
}

// Eligible reports whether the board may be fetched at now.
func (h Health) Eligible(now time.Time) bool {
	return h.QuarantinedUntil == nil || !now.Before(*h.QuarantinedUntil)
}

// Failed records one failure; from the 3rd consecutive failure the board is
// quarantined for 1h, then 4h, then 24h (cap).
func (h Health) Failed(now time.Time) Health {
	h.Failures++
	if h.Failures >= failureThreshold {
		i := min(h.Failures-failureThreshold, len(cooldowns)-1)
		until := now.Add(cooldowns[i])
		h.QuarantinedUntil = &until
	}
	return h
}

// Succeeded resets the breaker.
func (h Health) Succeeded() Health { return Health{} }
