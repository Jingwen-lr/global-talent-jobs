package store_test

import (
	"context"
	"testing"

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
