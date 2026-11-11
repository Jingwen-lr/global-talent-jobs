// Package httpx is the crawler's HTTP client: JSON GETs with a rate limit per
// host, retries on 429/5xx/network errors, and exponential backoff with jitter.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const DefaultUserAgent = "global-talent-jobs/0.1 (+https://github.com/Jingwen-lr/global-talent-jobs)"

const maxBody = 50 << 20

type Options struct {
	UserAgent  string
	Timeout    time.Duration      // per attempt; default 30s
	MaxRetries int                // retries after the first attempt
	RPS        float64            // default requests/second per host; default 2
	Burst      int                // default 1
	HostRPS    map[string]float64 // per-host overrides
}

// StatusError is a non-200 response.
type StatusError struct {
	Code int
	URL  string
}

func (e *StatusError) Error() string { return fmt.Sprintf("GET %s: HTTP %d", e.URL, e.Code) }

// IsNotFound reports whether err is an HTTP 404.
func IsNotFound(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Code == http.StatusNotFound
}

type netError struct{ err error }

func (e *netError) Error() string { return e.err.Error() }
func (e *netError) Unwrap() error { return e.err }

type Client struct {
	hc       *http.Client
	opts     Options
	mu       sync.Mutex
	limiters map[string]*rate.Limiter
	sleep    func(ctx context.Context, d time.Duration) error
	rnd      func() float64
}

func New(o Options) *Client {
	if o.Timeout == 0 {
		o.Timeout = 30 * time.Second
	}
	if o.RPS == 0 {
		o.RPS = 2
	}
	if o.Burst == 0 {
		o.Burst = 1
	}
	if o.UserAgent == "" {
		o.UserAgent = DefaultUserAgent
	}
	return &Client{
		hc:       &http.Client{Timeout: o.Timeout},
		opts:     o,
		limiters: map[string]*rate.Limiter{},
		sleep:    sleepCtx,
		rnd:      rand.Float64,
	}
}

func (c *Client) limiter(host string) *rate.Limiter {
	c.mu.Lock()
	defer c.mu.Unlock()
	if l, ok := c.limiters[host]; ok {
		return l
	}
	rps := c.opts.RPS
	if v, ok := c.opts.HostRPS[host]; ok {
		rps = v
	}
	l := rate.NewLimiter(rate.Limit(rps), c.opts.Burst)
	c.limiters[host] = l
	return l
}

// GetJSON fetches rawURL and decodes the JSON body into v.
func (c *Client) GetJSON(ctx context.Context, rawURL string, v any) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	lim := c.limiter(u.Host)
	var lastErr error
	for attempt := 0; attempt <= c.opts.MaxRetries; attempt++ {
		if err := lim.Wait(ctx); err != nil {
			return err
		}
		retryAfter, err := c.once(ctx, rawURL, v)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retryable(ctx, err) || attempt == c.opts.MaxRetries {
			break
		}
		if err := c.sleep(ctx, Backoff(attempt, retryAfter, c.rnd)); err != nil {
			return err
		}
	}
	return lastErr
}

func (c *Client) once(ctx context.Context, rawURL string, v any) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", c.opts.UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, &netError{err}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			&StatusError{Code: resp.StatusCode, URL: rawURL}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(v); err != nil {
		return 0, fmt.Errorf("GET %s: decode JSON: %w", rawURL, err)
	}
	return 0, nil
}

func retryable(ctx context.Context, err error) bool {
	// Stop only when the caller's context is done; a per-attempt
	// http.Client.Timeout also wraps DeadlineExceeded and must be retried.
	if ctx.Err() != nil {
		return false
	}
	var se *StatusError
	if errors.As(err, &se) {
		return se.Code == http.StatusTooManyRequests || se.Code >= 500
	}
	var ne *netError
	return errors.As(err, &ne)
}

// Backoff returns the wait before retry number attempt+1. A server-provided
// Retry-After wins (capped at 5m); otherwise 500ms·2^attempt capped at 30s,
// scaled by a jitter factor in [0.5, 1].
func Backoff(attempt int, retryAfter time.Duration, rnd func() float64) time.Duration {
	if retryAfter > 0 {
		return min(retryAfter, 5*time.Minute)
	}
	d := 30 * time.Second
	if attempt < 10 {
		d = min(500*time.Millisecond<<attempt, 30*time.Second)
	}
	return time.Duration(float64(d) * (0.5 + 0.5*rnd()))
}

func parseRetryAfter(h string, now time.Time) time.Duration {
	if h == "" {
		return 0
	}
	if s, err := strconv.Atoi(h); err == nil && s > 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
