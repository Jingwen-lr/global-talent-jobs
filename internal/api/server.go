// Package api serves the public HTTP API.
package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/mail"
	"github.com/Jingwen-lr/global-talent-jobs/internal/ratelimit"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
)

type Deps struct {
	Q          *db.Queries
	Limiter    *ratelimit.Limiter // nil disables rate limiting (tests only)
	Mailer     mail.Mailer
	Now        func() time.Time
	BaseURL    string // public base URL used in verification links
	Log        *slog.Logger
	TrustProxy bool // take client IP from X-Forwarded-For (behind Traefik)
}

type server struct{ Deps }

// New returns the API handler.
func New(d Deps) http.Handler {
	s := &server{d}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /v1/stats", s.stats)
	mux.HandleFunc("GET /v1/jobs", s.listJobs)
	mux.HandleFunc("GET /v1/jobs/{id}", s.getJob)
	s.registerKeys(mux)                    // Task 12
	return s.rateLimit(problemRouter(mux)) // Task 11
}

// problemRouter turns the mux's own 404 (no route) and 405 (wrong method)
// plain-text responses into RFC 9457 problem documents.
func problemRouter(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if allow := rec.Header().Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		switch rec.Code {
		case http.StatusMethodNotAllowed:
			writeProblem(w, http.StatusMethodNotAllowed, "Method not allowed", "this path does not support "+r.Method)
		default:
			writeProblem(w, http.StatusNotFound, "Not found", "no such endpoint")
		}
	})
}

// writeJSON writes v with a strong ETag; GETs honor If-None-Match.
func writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		writeProblem(w, http.StatusInternalServerError, "Encoding failed", err.Error())
		return
	}
	sum := sha256.Sum256(buf.Bytes())
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("ETag", etag)
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	if r.Method == http.MethodGet && r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// writeProblem writes an RFC 9457 problem document.
func writeProblem(w http.ResponseWriter, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": title, "status": status, "detail": detail})
}

func encodeCursor(t time.Time, id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d", t.UnixNano(), id)))
}

func decodeCursor(s string) (time.Time, int64, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, 0, err
	}
	ts, idStr, ok := strings.Cut(string(b), ":")
	if !ok {
		return time.Time{}, 0, errors.New("malformed cursor")
	}
	ns, err1 := strconv.ParseInt(ts, 10, 64)
	id, err2 := strconv.ParseInt(idStr, 10, 64)
	if err1 != nil || err2 != nil {
		return time.Time{}, 0, errors.New("malformed cursor")
	}
	return time.Unix(0, ns).UTC(), id, nil
}

// escapeLike makes s match literally inside an ILIKE pattern.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
