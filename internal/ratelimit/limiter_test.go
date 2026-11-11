package ratelimit

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type memStore struct {
	mu sync.Mutex
	m  map[string]int
}

func key(p string, d time.Time) string { return p + "|" + d.Format("2006-01-02") }
func (s *memStore) GetUsage(_ context.Context, p string, d time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[key(p, d)], nil
}
func (s *memStore) AddUsage(_ context.Context, p string, d time.Time, delta int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key(p, d)] += delta
	return nil
}

func TestDailyLimitAndFlush(t *testing.T) {
	ctx := context.Background()
	st := &memStore{m: map[string]int{}}
	now := time.Date(2026, 10, 9, 10, 0, 0, 0, time.UTC)
	l := New(st, func() time.Time { return now }, 1000)
	for i := 0; i < 3; i++ {
		if d, _ := l.Allow(ctx, "ip:1.2.3.4", 3); !d.Allowed || d.Remaining != 2-i {
			t.Fatalf("call %d: %+v", i, d)
		}
	}
	d, _ := l.Allow(ctx, "ip:1.2.3.4", 3)
	if d.Allowed || d.RetryAfter != 14*time.Hour {
		t.Fatalf("4th call must be blocked until midnight UTC: %+v", d)
	}
	if err := l.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if st.m[key("ip:1.2.3.4", now)] != 3 {
		t.Fatalf("flushed %d, want 3 (blocked calls are not counted)", st.m[key("ip:1.2.3.4", now)])
	}
	_ = l.Flush(ctx)
	if st.m[key("ip:1.2.3.4", now)] != 3 {
		t.Fatal("second flush must not double count")
	}
}

func TestLimiterLoadsPersistedUsage(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 9, 10, 0, 0, 0, time.UTC)
	st := &memStore{m: map[string]int{key("key:7", now): 5}}
	l := New(st, func() time.Time { return now }, 1000) // fresh process (e.g. after restart)
	if d, _ := l.Allow(ctx, "key:7", 5); d.Allowed {
		t.Fatalf("usage persisted before restart must count: %+v", d)
	}
}

func TestLimiterResetsAtUTCMidnight(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 9, 23, 59, 0, 0, time.UTC)
	l := New(&memStore{m: map[string]int{}}, func() time.Time { return now }, 1000)
	_, _ = l.Allow(ctx, "ip:x", 1)
	if d, _ := l.Allow(ctx, "ip:x", 1); d.Allowed {
		t.Fatal("must be blocked at 23:59")
	}
	now = now.Add(2 * time.Minute)
	if d, _ := l.Allow(ctx, "ip:x", 1); !d.Allowed {
		t.Fatalf("must be allowed after UTC midnight: %+v", d)
	}
}

func TestPerMinuteBurst(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 9, 10, 0, 0, 0, time.UTC)
	l := New(&memStore{m: map[string]int{}}, func() time.Time { return now }, 2)
	_, _ = l.Allow(ctx, "ip:y", 100)
	_, _ = l.Allow(ctx, "ip:y", 100)
	d, _ := l.Allow(ctx, "ip:y", 100)
	if d.Allowed || d.RetryAfter <= 0 {
		t.Fatalf("3rd call within a minute must be blocked: %+v", d)
	}
	now = now.Add(31 * time.Second)
	if d, _ := l.Allow(ctx, "ip:y", 100); !d.Allowed {
		t.Fatalf("one token refills every 30s at 2/min: %+v", d)
	}
}

func TestFlushPrunesOldEntriesWithoutLosingPending(t *testing.T) {
	ctx := context.Background()
	st := &memStore{m: map[string]int{}}
	now := time.Date(2026, 10, 9, 23, 59, 0, 0, time.UTC)
	yesterday := utcDay(now)
	l := New(st, func() time.Time { return now }, 1000)
	_, _ = l.Allow(ctx, "ip:old", 5)
	_, _ = l.Allow(ctx, "ip:old", 5) // 2 unflushed on the old day
	_, _ = l.Allow(ctx, "ip:rolled", 5)

	now = now.Add(2 * time.Minute)      // past UTC midnight
	_, _ = l.Allow(ctx, "ip:rolled", 5) // rolls over: yesterday's tail goes to pending
	if err := l.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := st.m[key("ip:old", yesterday)]; got != 2 {
		t.Fatalf("old-day pending count lost by pruning: %d, want 2", got)
	}
	if got := st.m[key("ip:rolled", yesterday)]; got != 1 {
		t.Fatalf("rolled-over tail lost: %d, want 1", got)
	}
	l.mu.Lock()
	_, oldKept := l.daily["ip:old"]
	rolled := l.daily["ip:rolled"]
	l.mu.Unlock()
	if oldKept {
		t.Fatal("old-day counter must be pruned after Flush")
	}
	if rolled == nil || !rolled.day.Equal(utcDay(now)) {
		t.Fatalf("current-day counter must be kept: %+v", rolled)
	}

	// Idle per-minute limiters are dropped; recently used ones are kept.
	l.mu.Lock()
	_, haveMinute := l.minute["ip:old"]
	l.mu.Unlock()
	if !haveMinute {
		t.Fatal("limiter used 2 minutes ago still present before it is pruned")
	}
	now = now.Add(3 * time.Minute)
	_, _ = l.Allow(ctx, "ip:rolled", 5)
	if err := l.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	l.mu.Lock()
	_, idleKept := l.minute["ip:old"]
	_, activeKept := l.minute["ip:rolled"]
	l.mu.Unlock()
	if idleKept || !activeKept {
		t.Fatalf("idle limiter kept=%v (want false), active kept=%v (want true)", idleKept, activeKept)
	}

	// A failed flush keeps counts for retry even when the entry is pruned.
	fs := &failStore{memStore: st}
	l2 := New(fs, func() time.Time { return now }, 1000)
	_, _ = l2.Allow(ctx, "ip:z", 5)
	fs.fail = true
	if err := l2.Flush(ctx); err == nil {
		t.Fatal("expected flush error")
	}
	fs.fail = false
	if err := l2.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := st.m[key("ip:z", utcDay(now))]; got != 1 {
		t.Fatalf("count lost after failed flush: %d, want 1", got)
	}
}

type failStore struct {
	*memStore
	fail bool
}

func (s *failStore) AddUsage(ctx context.Context, p string, d time.Time, n int) error {
	if s.fail {
		return errors.New("boom")
	}
	return s.memStore.AddUsage(ctx, p, d, n)
}

type flakyStore struct {
	*memStore
	failFor string
}

func (s *flakyStore) AddUsage(ctx context.Context, p string, d time.Time, n int) error {
	if p == s.failFor {
		return errors.New("boom")
	}
	return s.memStore.AddUsage(ctx, p, d, n)
}

func TestFailedFlushKeepsEveryUnattemptedEntry(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 9, 10, 0, 0, 0, time.UTC)
	mem := &memStore{m: map[string]int{}}
	fs := &flakyStore{memStore: mem, failFor: "ip:b"}
	l := New(fs, func() time.Time { return now }, 1000)
	for _, p := range []string{"ip:a", "ip:b", "ip:c", "ip:d"} {
		_, _ = l.Allow(ctx, p, 10)
		_, _ = l.Allow(ctx, p, 10)
	}
	if err := l.Flush(ctx); err == nil {
		t.Fatal("expected flush error")
	}
	fs.failFor = ""
	if err := l.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"ip:a", "ip:b", "ip:c", "ip:d"} {
		if got := mem.m[key(p, now)]; got != 2 {
			t.Fatalf("%s persisted %d, want 2", p, got)
		}
	}
}
