package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Jingwen-lr/global-talent-jobs/internal/store"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
	"github.com/Jingwen-lr/global-talent-jobs/internal/testutil"
)

var fixedNow = time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)

func newTestDB(t *testing.T) (*pgxpool.Pool, *db.Queries) {
	t.Helper()
	pool, err := store.Open(context.Background(), testutil.Postgres(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, db.New(pool)
}

// insertJobs creates n open jobs for employer "Acme"; sortAt(i) gives each job's sort time.
func insertJobs(t *testing.T, q *db.Queries, n int, title func(i int) string, country string, sortAt func(i int) time.Time) {
	t.Helper()
	ctx := context.Background()
	emp, _ := q.UpsertEmployer(ctx, db.UpsertEmployerParams{DisplayName: "Acme", NormalizedName: "acme"})
	b, _ := q.UpsertBoard(ctx, db.UpsertBoardParams{EmployerID: emp, Ats: "greenhouse", Token: "acme"})
	markBoardOK(t, q, b, fixedNow)
	for i := 0; i < n; i++ {
		c := country
		err := q.UpsertJob(ctx, db.UpsertJobParams{
			BoardID: b, ExternalID: fmt.Sprint(i), Title: title(i), Url: fmt.Sprintf("https://x/%d", i),
			Country: &c, WorkMode: "onsite", RoleFamily: "swe", HireType: "new_grad",
			PostedAtSource: "inferred", Now: fixedNow, SortAt: sortAt(i),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// markBoardOK records a successful read of board b at time at; the API only
// shows jobs of boards read OK within the last 14 days.
func markBoardOK(t *testing.T, q *db.Queries, b int64, at time.Time) {
	t.Helper()
	if err := q.UpdateBoardHealth(context.Background(), db.UpdateBoardHealthParams{Status: "active", LastOkAt: &at, ID: b}); err != nil {
		t.Fatal(err)
	}
}

func newTestServer(t *testing.T, q *db.Queries) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(New(Deps{Q: q, Now: func() time.Time { return fixedNow },
		BaseURL: "http://test", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}))
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string, hdr ...string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
