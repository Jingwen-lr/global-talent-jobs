package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

type captureMailer struct {
	mu   sync.Mutex
	to   []string
	body []string
}

func (m *captureMailer) Send(_ context.Context, to, _, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.to, m.body = append(m.to, to), append(m.body, body)
	return nil
}

func post(t *testing.T, u, body string) *http.Response {
	t.Helper()
	r, err := http.Post(u, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestKeySignupVerifyShownOnce(t *testing.T) {
	_, q := newTestDB(t)
	m := &captureMailer{}
	srv := httptest.NewServer(New(Deps{Q: q, Mailer: m, Now: func() time.Time { return fixedNow },
		BaseURL: "https://api.example", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}))
	defer srv.Close()

	if r := post(t, srv.URL+"/v1/keys", `{"email":"not-an-email"}`); r.StatusCode != 400 {
		t.Fatalf("bad email = %d", r.StatusCode)
	}
	if r := post(t, srv.URL+"/v1/keys", `{"email":"dev@example.com"}`); r.StatusCode != 202 {
		t.Fatalf("signup = %d", r.StatusCode)
	}
	if len(m.to) != 1 || m.to[0] != "dev@example.com" {
		t.Fatalf("mail to %v", m.to)
	}
	link := regexp.MustCompile(`https://api\.example/v1/keys/verify\?token=\S+`).FindString(m.body[0])
	if link == "" {
		t.Fatalf("no verify link in %q", m.body[0])
	}
	u, _ := url.Parse(link)
	verify := srv.URL + "/v1/keys/verify?" + u.RawQuery

	r := get(t, verify)
	got := decode[map[string]any](t, r)
	key, _ := got["api_key"].(string)
	if r.StatusCode != 200 || !strings.HasPrefix(key, "gtj_") || r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("verify = %d %v cache=%q", r.StatusCode, got, r.Header.Get("Cache-Control"))
	}
	if r2 := get(t, verify); r2.StatusCode != 400 {
		t.Fatalf("second verify must fail (key shown once): %d", r2.StatusCode)
	}
	k, err := q.GetKeyByHash(context.Background(), hashKey(key))
	if err != nil || k.Status != "active" {
		t.Fatalf("stored key: %+v %v", k, err)
	}
}

func TestVerifyExpiredToken(t *testing.T) {
	_, q := newTestDB(t)
	m := &captureMailer{}
	now := fixedNow
	srv := httptest.NewServer(New(Deps{Q: q, Mailer: m, Now: func() time.Time { return now },
		BaseURL: "https://api.example", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}))
	defer srv.Close()
	post(t, srv.URL+"/v1/keys", `{"email":"dev@example.com"}`)
	u, _ := url.Parse(regexp.MustCompile(`https://\S+`).FindString(m.body[0]))
	now = now.Add(25 * time.Hour)
	if r := get(t, srv.URL+"/v1/keys/verify?"+u.RawQuery); r.StatusCode != 400 {
		t.Fatalf("expired token = %d", r.StatusCode)
	}
}
