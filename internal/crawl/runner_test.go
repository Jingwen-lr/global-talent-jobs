package crawl_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Jingwen-lr/global-talent-jobs/internal/connectors"
	"github.com/Jingwen-lr/global-talent-jobs/internal/crawl"
	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
	"github.com/Jingwen-lr/global-talent-jobs/internal/testutil"
)

// scripted returns the next scripted result per call.
type scripted struct {
	results []model.Result
	errs    []error
	i       int
}

func (s *scripted) Fetch(context.Context, model.Board) (model.Result, error) {
	i := s.i
	s.i++
	if i < len(s.errs) && s.errs[i] != nil {
		return model.Result{}, s.errs[i]
	}
	return s.results[i], nil
}

func jobs(ids ...string) []model.RawJob {
	var out []model.RawJob
	for _, id := range ids {
		out = append(out, model.RawJob{ExternalID: id, Title: "Software Engineer " + id, URL: "https://x/" + id, Location: "Austin, TX", PostedAtSource: "inferred"})
	}
	return out
}

func status(t *testing.T, pool *pgxpool.Pool, id string) string {
	t.Helper()
	var s string
	if err := pool.QueryRow(context.Background(), `SELECT status FROM jobs WHERE external_id=$1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func setup(t *testing.T) (*pgxpool.Pool, *time.Time, func(conn connectors.Connector) *crawl.Runner) {
	ctx := context.Background()
	pool, err := store.Open(ctx, testutil.Postgres(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)
	emp, _ := q.UpsertEmployer(ctx, db.UpsertEmployerParams{DisplayName: "Acme", NormalizedName: "acme"})
	if _, err := q.UpsertBoard(ctx, db.UpsertBoardParams{EmployerID: emp, Ats: "greenhouse", Token: "acme"}); err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	mk := func(conn connectors.Connector) *crawl.Runner {
		return &crawl.Runner{Pool: pool, Conns: map[model.ATS]connectors.Connector{model.Greenhouse: conn},
			Workers: 2, Now: func() time.Time { return clock }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	}
	return pool, &clock, mk
}

func TestRunnerLifecycle(t *testing.T) {
	ctx := context.Background()
	pool, _, mk := setup(t)
	conn := &scripted{results: []model.Result{
		{Jobs: jobs("a", "b"), Complete: true}, // both open
		{Jobs: jobs("a"), Complete: true},      // b missed once
		{Jobs: nil, Complete: false},           // incomplete: no change
		{Jobs: jobs("a"), Complete: true},      // b closed
		{Jobs: jobs("a", "b"), Complete: true}, // b reopened
	}}
	r := mk(conn)
	st, err := r.Run(ctx, 0, 1)
	if err != nil || st.BoardsOK != 1 || st.JobsUpserted != 2 {
		t.Fatalf("run1 st=%+v err=%v", st, err)
	}
	if _, err := r.Run(ctx, 0, 1); err != nil {
		t.Fatal(err)
	}
	if status(t, pool, "b") != "open" {
		t.Fatal("b must stay open after one miss")
	}
	st, _ = r.Run(ctx, 0, 1)
	if st.BoardsIncomplete != 1 || status(t, pool, "b") != "open" {
		t.Fatalf("incomplete run changed state: %+v", st)
	}
	st, _ = r.Run(ctx, 0, 1)
	if st.JobsClosed != 1 || status(t, pool, "b") != "closed" {
		t.Fatalf("b must close after two complete misses: %+v", st)
	}
	if _, err := r.Run(ctx, 0, 1); err != nil {
		t.Fatal(err)
	}
	if status(t, pool, "b") != "open" {
		t.Fatal("b must reopen when it reappears")
	}
	var runs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM crawl_runs WHERE finished_at IS NOT NULL`).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if runs != 5 {
		t.Fatalf("crawl_runs finished = %d", runs)
	}
}

func TestRunnerQuarantinesFailingBoard(t *testing.T) {
	ctx := context.Background()
	pool, clock, mk := setup(t)
	boom := errors.New("boom")
	conn := &scripted{errs: []error{boom, boom, boom}}
	r := mk(conn)
	for i := 0; i < 3; i++ {
		if st, _ := r.Run(ctx, 0, 1); st.BoardsFailed != 1 {
			t.Fatalf("run %d: %+v", i, st)
		}
	}
	st, _ := r.Run(ctx, 0, 1)
	if st.BoardsSkipped != 1 || conn.i != 3 {
		t.Fatalf("quarantined board must be skipped without fetching: st=%+v calls=%d", st, conn.i)
	}
	var s string
	if err := pool.QueryRow(ctx, `SELECT status FROM boards`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	if s != "quarantined" {
		t.Fatalf("board status = %q", s)
	}
	*clock = clock.Add(time.Hour)
	conn.results = append(conn.results, model.Result{}, model.Result{}, model.Result{}, model.Result{Jobs: jobs("z"), Complete: true})
	if st, _ := r.Run(ctx, 0, 1); st.BoardsOK != 1 {
		t.Fatalf("board must be retried after cooldown: %+v", st)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM boards`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	if s != "active" {
		t.Fatalf("board status after success = %q", s)
	}
}

func TestRunnerStaleClose(t *testing.T) {
	ctx := context.Background()
	pool, clock, mk := setup(t)
	conn := &scripted{results: []model.Result{
		{Jobs: jobs("a"), Complete: true},
		{Jobs: nil, Complete: true}, // empty feed: not a miss, but stale after 14 days
	}}
	r := mk(conn)
	if _, err := r.Run(ctx, 0, 1); err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(15 * 24 * time.Hour)
	st, _ := r.Run(ctx, 0, 1)
	if st.JobsClosed != 1 || status(t, pool, "a") != "closed" {
		t.Fatalf("job unseen for 15 days must close as stale: %+v", st)
	}
}
