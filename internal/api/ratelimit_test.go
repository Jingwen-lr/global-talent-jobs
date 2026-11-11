package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/ratelimit"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
)

func limitedServer(t *testing.T, q *db.Queries) *httptest.Server {
	l := ratelimit.New(PGUsageStore{Q: q}, func() time.Time { return fixedNow }, 1000)
	srv := httptest.NewServer(New(Deps{Q: q, Limiter: l, Now: func() time.Time { return fixedNow },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAnonymousQuotaAndHeaders(t *testing.T) {
	_, q := newTestDB(t)
	srv := limitedServer(t, q)
	for i := 0; i < AnonDailyLimit; i++ {
		r := get(t, srv.URL+"/v1/stats")
		if r.StatusCode != 200 {
			t.Fatalf("call %d = %d", i, r.StatusCode)
		}
		if i == 0 && (r.Header.Get("X-RateLimit-Limit") != "50" || r.Header.Get("X-RateLimit-Remaining") != "49") {
			t.Fatalf("headers %v", r.Header)
		}
	}
	r := get(t, srv.URL+"/v1/stats")
	if r.StatusCode != 429 || r.Header.Get("Retry-After") == "" {
		t.Fatalf("over quota = %d retry-after=%q", r.StatusCode, r.Header.Get("Retry-After"))
	}
	if r := get(t, srv.URL+"/healthz"); r.StatusCode != 200 {
		t.Fatal("healthz must never be rate limited")
	}
}

func TestBearerKey(t *testing.T) {
	pool, q := newTestDB(t)
	ctx := context.Background()
	sum := sha256.Sum256([]byte("gtj_good"))
	if _, err := pool.Exec(ctx, `INSERT INTO api_keys (email, key_hash, status, daily_quota) VALUES ('a@b.c', $1, 'active', 1000)`,
		hex.EncodeToString(sum[:])); err != nil {
		t.Fatal(err)
	}
	srv := limitedServer(t, q)
	r := get(t, srv.URL+"/v1/stats", "Authorization", "Bearer gtj_good")
	if r.StatusCode != 200 || r.Header.Get("X-RateLimit-Limit") != "1000" {
		t.Fatalf("valid key: %d limit=%s", r.StatusCode, r.Header.Get("X-RateLimit-Limit"))
	}
	if r := get(t, srv.URL+"/v1/stats", "Authorization", "Bearer gtj_bad"); r.StatusCode != 401 {
		t.Fatalf("unknown key = %d", r.StatusCode)
	}
}

func TestClientIPTrustProxy(t *testing.T) {
	mk := func(xff string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "9.9.9.9:1234"
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	s := &server{Deps{TrustProxy: true}}
	if got := s.clientIP(mk("1.2.3.4, 5.6.7.8")); got != "5.6.7.8" {
		t.Fatalf("spoofed XFF: got %s, want rightmost 5.6.7.8", got)
	}
	if got := s.clientIP(mk("not-an-ip")); got != "9.9.9.9" {
		t.Fatalf("garbage XFF: got %s, want RemoteAddr", got)
	}
	if got := s.clientIP(mk("")); got != "9.9.9.9" {
		t.Fatalf("no XFF: got %s", got)
	}
	if got := (&server{}).clientIP(mk("5.6.7.8")); got != "9.9.9.9" {
		t.Fatalf("untrusted proxy must ignore XFF: got %s", got)
	}
}

func TestRevokedKeyIs401(t *testing.T) {
	pool, q := newTestDB(t)
	sum := sha256.Sum256([]byte("gtj_revoked"))
	if _, err := pool.Exec(context.Background(), `INSERT INTO api_keys (email, key_hash, status, daily_quota) VALUES ('r@b.c', $1, 'revoked', 1000)`,
		hex.EncodeToString(sum[:])); err != nil {
		t.Fatal(err)
	}
	srv := limitedServer(t, q)
	if r := get(t, srv.URL+"/v1/stats", "Authorization", "Bearer gtj_revoked"); r.StatusCode != 401 {
		t.Fatalf("revoked key = %d", r.StatusCode)
	}
}

func TestInvalidKeysAreChargedToIP(t *testing.T) {
	_, q := newTestDB(t)
	srv := limitedServer(t, q)
	for i := 0; i < AnonDailyLimit; i++ {
		if r := get(t, srv.URL+"/v1/stats", "Authorization", "Bearer gtj_guess"); r.StatusCode != 401 {
			t.Fatalf("guess %d = %d, want 401", i, r.StatusCode)
		}
	}
	r := get(t, srv.URL+"/v1/stats", "Authorization", "Bearer gtj_guess")
	if r.StatusCode != 429 || r.Header.Get("Retry-After") == "" {
		t.Fatalf("after %d bad keys = %d, want 429", AnonDailyLimit, r.StatusCode)
	}
	if r := get(t, srv.URL+"/v1/stats"); r.StatusCode != 429 {
		t.Fatalf("anonymous call from same IP = %d, want 429 (shared ip principal)", r.StatusCode)
	}
}
