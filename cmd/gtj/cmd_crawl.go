package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/connectors"
	"github.com/Jingwen-lr/global-talent-jobs/internal/crawl"
	"github.com/Jingwen-lr/global-talent-jobs/internal/httpx"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store"
)

func init() { commands["crawl"] = cmdCrawl }

// validateShard rejects arguments that would make ListShardBoards divide by
// zero or select no boards.
func validateShard(shard, shards int) error {
	if shards < 1 || shard < 0 || shard >= shards {
		return fmt.Errorf("invalid shard %d of %d: need shards >= 1 and 0 <= shard < shards", shard, shards)
	}
	return nil
}

func cmdCrawl(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("crawl", flag.ContinueOnError)
	shard := fs.Int("shard", envIntOr("JOB_COMPLETION_INDEX", 0), "this shard's index")
	shards := fs.Int("shards", envIntOr("GTJ_SHARDS", 1), "total shards")
	workers := fs.Int("workers", 16, "concurrent boards per shard")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := validateShard(*shard, *shards); err != nil {
		return err
	}
	d, err := dsn()
	if err != nil {
		return err
	}
	pool, err := store.Open(ctx, d)
	if err != nil {
		return err
	}
	defer pool.Close()
	client := httpx.New(httpx.Options{MaxRetries: 3, RPS: 2, Burst: 2, HostRPS: map[string]float64{
		"boards-api.greenhouse.io": 5, "api.lever.co": 5, "api.ashbyhq.com": 5,
	}})
	r := &crawl.Runner{
		Pool: pool, Conns: connectors.NewRegistry(client), Workers: *workers,
		Now: time.Now, Log: slog.New(slog.NewJSONHandler(os.Stderr, nil)),
	}
	st, err := r.Run(ctx, *shard, *shards)
	_, _ = fmt.Fprintf(stdout, "%+v\n", st)
	return err
}
