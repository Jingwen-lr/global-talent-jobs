package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	netmail "net/mail" // aliased: internal/mail is also imported in this package (server.go)
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
)

const verifyTTL = 24 * time.Hour

func (s *server) registerKeys(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/keys", s.createKey)
	mux.HandleFunc("GET /v1/keys/verify", s.verifyKey)
}

func randomToken() string {
	b := make([]byte, 32)
	rand.Read(b) // never returns an error (Go ≥1.24)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *server) createKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		writeProblem(w, http.StatusBadRequest, "Invalid body", `expected {"email": "you@example.com"}`)
		return
	}
	addr, err := netmail.ParseAddress(in.Email)
	if err != nil || addr.Address != in.Email {
		writeProblem(w, http.StatusBadRequest, "Invalid email", "provide a plain address like you@example.com")
		return
	}
	token := randomToken()
	if _, err := s.Q.CreatePendingKey(r.Context(), db.CreatePendingKeyParams{
		Email: addr.Address, VerifyTokenHash: hashKey(token), VerifyExpiresAt: s.Now().Add(verifyTTL),
	}); err != nil {
		s.internal(w, err)
		return
	}
	link := fmt.Sprintf("%s/v1/keys/verify?token=%s", s.BaseURL, url.QueryEscape(token))
	body := "Open this link within 24 hours to get your free global-talent-jobs API key (shown once):\n\n" + link
	if err := s.Mailer.Send(r.Context(), addr.Address, "Your global-talent-jobs API key", body); err != nil {
		s.internal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, r, http.StatusAccepted, map[string]string{"status": "verification_sent"})
}

func (s *server) verifyKey(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		writeProblem(w, http.StatusBadRequest, "Missing token", "")
		return
	}
	key := "gtj_" + randomToken()
	row, err := s.Q.ActivateKey(r.Context(), db.ActivateKeyParams{Now: s.Now(), KeyHash: hashKey(key), TokenHash: hashKey(token)})
	if errors.Is(err, pgx.ErrNoRows) {
		writeProblem(w, http.StatusBadRequest, "Invalid or expired link", "request a new key with POST /v1/keys")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, r, http.StatusOK, map[string]any{
		"api_key": key, "daily_quota": row.DailyQuota,
		"note": "Store this key now. It will not be shown again. Send it as 'Authorization: Bearer <key>'.",
	})
}
