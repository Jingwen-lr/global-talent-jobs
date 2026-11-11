package connectors

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/httpx"
	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

// serveFixture serves testdata/<file> at path and 404 elsewhere.
func serveFixture(t *testing.T, path, file string) *httptest.Server {
	t.Helper()
	body, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fastHTTP() *httpx.Client { return httpx.New(httpx.Options{RPS: 1000, Burst: 1000}) }

func TestGreenhouseFetch(t *testing.T) {
	srv := serveFixture(t, "/v1/boards/acme/jobs", "greenhouse_acme.json")
	g := &Greenhouse{HTTP: fastHTTP(), BaseURL: srv.URL}
	res, err := g.Fetch(context.Background(), model.Board{ATS: model.Greenhouse, Token: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Complete || len(res.Jobs) != 2 {
		t.Fatalf("complete=%v jobs=%d", res.Complete, len(res.Jobs))
	}
	j := res.Jobs[0]
	if j.ExternalID != "8172487" || j.Title != "Software Engineer, New Grad" || j.Location != "San Francisco, CA" {
		t.Fatalf("job = %+v", j)
	}
	want := time.Date(2026, 9, 3, 17, 30, 34, 0, time.UTC)
	if j.PostedAt == nil || !j.PostedAt.Equal(want) || j.PostedAtSource != "exact" {
		t.Fatalf("posted = %v %s", j.PostedAt, j.PostedAtSource)
	}
	if j.Description != "Who we are\nWe build & ship.\nGo\nPostgres" {
		t.Fatalf("description = %q", j.Description)
	}
	if res.Jobs[1].PostedAt != nil || res.Jobs[1].PostedAtSource != "inferred" {
		t.Fatalf("missing first_published must be inferred: %+v", res.Jobs[1])
	}
}

func TestGreenhouseTruncatedIsIncomplete(t *testing.T) {
	srv := serveFixture(t, "/v1/boards/acme/jobs", "greenhouse_truncated.json")
	g := &Greenhouse{HTTP: fastHTTP(), BaseURL: srv.URL}
	res, err := g.Fetch(context.Background(), model.Board{Token: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Complete {
		t.Fatal("meta.total > len(jobs) must be incomplete")
	}
}

func TestGreenhouseUnknownBoardIs404(t *testing.T) {
	srv := serveFixture(t, "/v1/boards/acme/jobs", "greenhouse_acme.json")
	g := &Greenhouse{HTTP: fastHTTP(), BaseURL: srv.URL}
	_, err := g.Fetch(context.Background(), model.Board{Token: "nope"})
	if !httpx.IsNotFound(err) {
		t.Fatalf("err = %v, want 404", err)
	}
}

func TestHTMLToText(t *testing.T) {
	got := HTMLToText("<p>Hello&nbsp;<b>world</b></p><br/><div>  x  </div>")
	if got != "Hello world\nx" {
		t.Fatalf("got %q", got)
	}
}
