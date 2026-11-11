package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func testClient(retries int) (*Client, *[]time.Duration) {
	var slept []time.Duration
	c := New(Options{MaxRetries: retries, RPS: 1000, Burst: 1000})
	c.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	c.rnd = func() float64 { return 1 }
	return c, &slept
}

func TestGetJSONRetriesOn429HonoringRetryAfter(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != DefaultUserAgent {
			t.Errorf("user-agent = %q", r.Header.Get("User-Agent"))
		}
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c, slept := testClient(3)
	var v struct{ OK bool }
	if err := c.GetJSON(context.Background(), srv.URL, &v); err != nil || !v.OK {
		t.Fatalf("err=%v v=%+v", err, v)
	}
	if len(*slept) != 1 || (*slept)[0] != 7*time.Second {
		t.Fatalf("slept %v, want [7s]", *slept)
	}
}

func TestGetJSONRetries5xxThenGivesUp(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c, _ := testClient(2)
	err := c.GetJSON(context.Background(), srv.URL, &struct{}{})
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 502 {
		t.Fatalf("err = %v", err)
	}
	if n.Load() != 3 {
		t.Fatalf("attempts = %d, want 3", n.Load())
	}
}

func TestGetJSON404NotRetried(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		http.NotFound(w, nil)
	}))
	defer srv.Close()
	c, _ := testClient(3)
	err := c.GetJSON(context.Background(), srv.URL, &struct{}{})
	if !IsNotFound(err) || n.Load() != 1 {
		t.Fatalf("err=%v attempts=%d", err, n.Load())
	}
}

func TestGetJSONHTMLBodyIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>Just a moment...</html>"))
	}))
	defer srv.Close()
	c, _ := testClient(0)
	if err := c.GetJSON(context.Background(), srv.URL, &struct{}{}); err == nil {
		t.Fatal("want decode error for HTML body, got nil")
	}
}

func TestBackoff(t *testing.T) {
	one := func() float64 { return 1 }
	if got := Backoff(0, 0, one); got != 500*time.Millisecond {
		t.Errorf("attempt0 = %v", got)
	}
	if got := Backoff(3, 0, one); got != 4*time.Second {
		t.Errorf("attempt3 = %v", got)
	}
	if got := Backoff(20, 0, one); got != 30*time.Second {
		t.Errorf("cap = %v", got)
	}
	if got := Backoff(0, time.Hour, one); got != 5*time.Minute {
		t.Errorf("retry-after cap = %v", got)
	}
	if got := Backoff(1, 0, func() float64 { return 0 }); got != 500*time.Millisecond {
		t.Errorf("jitter floor = %v", got)
	}
}

func TestPerHostLimiters(t *testing.T) {
	c := New(Options{RPS: 2, HostRPS: map[string]float64{"boards-api.greenhouse.io": 5}})
	a1, a2 := c.limiter("a.com"), c.limiter("a.com")
	if a1 != a2 || a1 == c.limiter("b.com") {
		t.Fatal("limiters must be per host and reused")
	}
	if got := c.limiter("boards-api.greenhouse.io").Limit(); got != rate.Limit(5) {
		t.Fatalf("override limit = %v", got)
	}
}

func TestGetJSONRetriesPerAttemptTimeout(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
			}
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c := New(Options{Timeout: 50 * time.Millisecond, MaxRetries: 2, RPS: 1000, Burst: 1000})
	c.sleep = func(context.Context, time.Duration) error { return nil }
	var v struct{ OK bool }
	if err := c.GetJSON(context.Background(), srv.URL, &v); err != nil || !v.OK {
		t.Fatalf("err=%v v=%+v", err, v)
	}
	if n.Load() != 2 {
		t.Fatalf("attempts = %d, want 2", n.Load())
	}
}

func TestGetJSONCallerCancelNotRetried(t *testing.T) {
	var n atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n.Add(1)
		cancel()
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c, _ := testClient(3)
	if err := c.GetJSON(ctx, srv.URL, &struct{}{}); err == nil {
		t.Fatal("want error")
	}
	if n.Load() != 1 {
		t.Fatalf("attempts = %d, want 1", n.Load())
	}
}
