package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Jingwen-lr/global-talent-jobs/internal/ratelimit"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
)

const (
	AnonDailyLimit = 50
	PerMinute      = 60
)

// PGUsageStore persists daily usage in api_usage.
type PGUsageStore struct{ Q *db.Queries }

func (s PGUsageStore) GetUsage(ctx context.Context, principal string, day time.Time) (int, error) {
	n, err := s.Q.GetUsage(ctx, db.GetUsageParams{Principal: principal, Day: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return int(n), err
}

func (s PGUsageStore) AddUsage(ctx context.Context, principal string, day time.Time, delta int) error {
	return s.Q.AddUsage(ctx, db.AddUsageParams{Principal: principal, Day: day, Delta: int32(delta)})
}

func hashKey(k string) string {
	sum := sha256.Sum256([]byte(k))
	return hex.EncodeToString(sum[:])
}

func (s *server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		// Traefik is the single trusted hop and appends the peer it saw, so the
		// rightmost entry is the only one a client cannot forge.
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1])); err == nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Limiter == nil || r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		principal, quota := "ip:"+s.clientIP(r), AnonDailyLimit
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			k, err := s.Q.GetKeyByHash(r.Context(), hashKey(strings.TrimPrefix(auth, "Bearer ")))
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				s.internal(w, err)
				return
			}
			if err != nil || k.Status != "active" {
				// Charge the failed lookup to the caller's IP so key guessing is
				// throttled like anonymous traffic (and ends in 429, not endless 401s).
				d, err := s.Limiter.Allow(r.Context(), principal, quota)
				if err != nil {
					s.internal(w, err)
					return
				}
				if !d.Allowed {
					s.tooMany(w, d)
					return
				}
				writeProblem(w, http.StatusUnauthorized, "Invalid API key", "the key is unknown or revoked")
				return
			}
			principal, quota = "key:"+strconv.FormatInt(k.ID, 10), int(k.DailyQuota)
		}
		d, err := s.Limiter.Allow(r.Context(), principal, quota)
		if err != nil {
			s.internal(w, err)
			return
		}
		if !d.Allowed {
			s.tooMany(w, d)
			return
		}
		setRateHeaders(w, d)
		next.ServeHTTP(w, r)
	})
}

func setRateHeaders(w http.ResponseWriter, d ratelimit.Decision) {
	h := w.Header()
	h.Set("X-RateLimit-Limit", strconv.Itoa(d.Limit))
	h.Set("X-RateLimit-Remaining", strconv.Itoa(d.Remaining))
	h.Set("X-RateLimit-Reset", strconv.FormatInt(d.Reset.Unix(), 10))
}

func (s *server) tooMany(w http.ResponseWriter, d ratelimit.Decision) {
	setRateHeaders(w, d)
	w.Header().Set("Retry-After", strconv.Itoa(int(d.RetryAfter.Seconds()+0.999)))
	writeProblem(w, http.StatusTooManyRequests, "Rate limit exceeded",
		"anonymous: 50 requests/day; with a free API key: 1,000/day. POST /v1/keys to get one")
}
