package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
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
