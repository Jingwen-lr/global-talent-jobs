// Package ratelimit enforces per-principal daily quotas (persisted) and a
// per-minute token bucket (in memory). Single API process: no Redis needed.
package ratelimit

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

type Store interface {
	GetUsage(ctx context.Context, principal string, day time.Time) (int, error)
	AddUsage(ctx context.Context, principal string, day time.Time, delta int) error
}

type Decision struct {
	Allowed    bool
	Limit      int
	Remaining  int
	Reset      time.Time
	RetryAfter time.Duration
}

type counter struct {
	day       time.Time
	count     int
	unflushed int
}

// minuteIdle is how long a per-minute bucket must be unused before Flush drops
// it; by then the bucket is full again, so a fresh one behaves identically.
const minuteIdle = 2 * time.Minute

type minuteLimiter struct {
	lim      *rate.Limiter
	lastUsed time.Time
}

type Limiter struct {
	store     Store
	now       func() time.Time
	perMinute int
	mu        sync.Mutex
	daily     map[string]*counter
	minute    map[string]*minuteLimiter
	pending   map[pkey]int // unflushed counts of past days
}

func New(store Store, now func() time.Time, perMinute int) *Limiter {
	return &Limiter{store: store, now: now, perMinute: perMinute,
		daily: map[string]*counter{}, minute: map[string]*minuteLimiter{}}
}

func utcDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Allow records one request for principal if both limits permit it.
func (l *Limiter) Allow(ctx context.Context, principal string, dailyLimit int) (Decision, error) {
	now := l.now()
	day := utcDay(now)
	reset := day.Add(24 * time.Hour)

	l.mu.Lock()
	c, ok := l.daily[principal]
	l.mu.Unlock()
	if !ok || !c.day.Equal(day) {
		// Load persisted usage outside the lock (first sight today / after restart).
		n, err := l.store.GetUsage(ctx, principal, day)
		if err != nil {
			return Decision{}, err
		}
		l.mu.Lock()
		if cur, ok := l.daily[principal]; !ok || !cur.day.Equal(day) {
			if ok && cur.unflushed > 0 {
				// Yesterday's tail is flushed by Flush via the pending map below.
				l.pendingAdd(principal, cur.day, cur.unflushed)
			}
			l.daily[principal] = &counter{day: day, count: n}
		}
		c = l.daily[principal]
		l.mu.Unlock()
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	d := Decision{Limit: dailyLimit, Reset: reset}
	if c.count >= dailyLimit {
		d.RetryAfter = reset.Sub(now)
		return d, nil
	}
	ml, ok := l.minute[principal]
	if !ok {
		ml = &minuteLimiter{lim: rate.NewLimiter(rate.Every(time.Minute/time.Duration(l.perMinute)), l.perMinute)}
		l.minute[principal] = ml
	}
	ml.lastUsed = now
	res := ml.lim.ReserveN(now, 1)
	if delay := res.DelayFrom(now); delay > 0 {
		res.CancelAt(now)
		d.Remaining = dailyLimit - c.count
		d.RetryAfter = delay
		return d, nil
	}
	c.count++
	c.unflushed++
	d.Allowed = true
	d.Remaining = dailyLimit - c.count
	return d, nil
}

// pendingAdd queues unflushed counts of a past day; caller holds mu.
func (l *Limiter) pendingAdd(principal string, day time.Time, n int) {
	if l.pending == nil {
		l.pending = map[pkey]int{}
	}
	l.pending[pkey{principal, day}] += n
}

type pkey struct {
	principal string
	day       time.Time
}

// Flush persists counts accumulated since the last flush and prunes state that
// can no longer matter (past-day counters, idle per-minute buckets).
func (l *Limiter) Flush(ctx context.Context) error {
	l.mu.Lock()
	batch := map[pkey]int{}
	for k, n := range l.pending {
		batch[k] += n
	}
	l.pending = nil
	now := l.now()
	today := utcDay(now)
	for p, c := range l.daily {
		if c.unflushed > 0 {
			batch[pkey{p, c.day}] += c.unflushed
			c.unflushed = 0
		}
		if c.day.Before(today) { // pending counts are in batch; safe to drop
			delete(l.daily, p)
		}
	}
	for p, ml := range l.minute {
		if now.Sub(ml.lastUsed) > minuteIdle {
			delete(l.minute, p)
		}
	}
	l.mu.Unlock()
	var errs []error
	for k, n := range batch {
		if err := l.store.AddUsage(ctx, k.principal, k.day, n); err != nil {
			l.mu.Lock()
			l.pendingAdd(k.principal, k.day, n) // retry on next flush
			l.mu.Unlock()
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
