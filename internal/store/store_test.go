package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/store"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
	"github.com/Jingwen-lr/global-talent-jobs/internal/testutil"
)

func TestUpsertBoardIsIdempotentAndSharded(t *testing.T) {
	ctx := context.Background()
	pool, err := store.Open(ctx, testutil.Postgres(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	q := db.New(pool)

	emp, err := q.UpsertEmployer(ctx, db.UpsertEmployerParams{DisplayName: "Stripe", NormalizedName: "stripe"})
	if err != nil {
		t.Fatal(err)
	}
	p := db.UpsertBoardParams{EmployerID: emp, Ats: "greenhouse", Token: "stripe"}
	id1, err := q.UpsertBoard(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := q.UpsertBoard(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("upsert not idempotent: %d vs %d", id1, id2)
	}

	mine, err := q.ListShardBoards(ctx, db.ListShardBoardsParams{Shard: id1 % 2, Shards: 2})
	if err != nil {
		t.Fatal(err)
	}
	other, err := q.ListShardBoards(ctx, db.ListShardBoardsParams{Shard: (id1 + 1) % 2, Shards: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 1 || mine[0].ID != id1 || len(other) != 0 {
		t.Fatalf("shard split wrong: mine=%v other=%v", mine, other)
	}
}

func TestMigrateConcurrent(t *testing.T) {
	ctx := context.Background()
	dsn := testutil.Postgres(t) // already migrated once; use a fresh schema-less DB below
	admin, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.Exec(ctx, "DROP SCHEMA public CASCADE; CREATE SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 4)
	for range 4 {
		go func() { errs <- store.Migrate(ctx, dsn) }()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent migrate: %v", err)
		}
	}
}

func TestWaitReadyRetriesThenFails(t *testing.T) {
	start := time.Now()
	err := store.WaitReady(context.Background(), "postgres://x:x@127.0.0.1:1/x?sslmode=disable", 1500*time.Millisecond)
	if err == nil {
		t.Fatal("expected error")
	}
	if el := time.Since(start); el < time.Second {
		t.Fatalf("gave up too early (%s), no retries", el)
	}
}

func TestWaitReadyHonoursCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.WaitReady(ctx, "postgres://x:x@127.0.0.1:1/x?sslmode=disable", time.Minute); err == nil {
		t.Fatal("expected error")
	}
}

func TestUpsertJobKeepsDescriptionWhenHashUnchanged(t *testing.T) {
	ctx := context.Background()
	pool, err := store.Open(ctx, testutil.Postgres(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	q := db.New(pool)
	emp, _ := q.UpsertEmployer(ctx, db.UpsertEmployerParams{DisplayName: "Acme", NormalizedName: "acme"})
	b, err := q.UpsertBoard(ctx, db.UpsertBoardParams{EmployerID: emp, Ats: "greenhouse", Token: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	upsert := func(desc, hash string, at time.Time) {
		t.Helper()
		if err := q.UpsertJob(ctx, db.UpsertJobParams{BoardID: b, ExternalID: "1", Title: "Eng", Url: "https://x",
			WorkMode: "onsite", RoleFamily: "swe", HireType: "experienced", PostedAtSource: "inferred",
			Now: at, SortAt: at, Description: desc, DescriptionHash: hash}); err != nil {
			t.Fatal(err)
		}
	}
	read := func() (desc, status string, missed int32, last time.Time) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT description, status, missed_complete_reads, last_seen_at FROM jobs WHERE board_id = $1 AND external_id = '1'`, b).
			Scan(&desc, &status, &missed, &last); err != nil {
			t.Fatal(err)
		}
		return
	}
	upsert("original", "h1", now)
	// Same hash, different text: proves the column is not rewritten.
	if err := q.CloseJob(ctx, db.CloseJobParams{Reason: "gone-from-feed", Missed: 2, BoardID: b, ExternalID: "1"}); err != nil {
		t.Fatal(err)
	}
	upsert("rewritten", "h1", now.Add(time.Hour))
	if d, st, m, last := read(); d != "original" || st != "open" || m != 0 || !last.Equal(now.Add(time.Hour)) {
		t.Fatalf("same hash: desc=%q status=%s missed=%d last=%v", d, st, m, last)
	}
	upsert("changed", "h2", now.Add(2*time.Hour))
	if d, _, _, _ := read(); d != "changed" {
		t.Fatalf("new hash: desc=%q, want changed", d)
	}
}
