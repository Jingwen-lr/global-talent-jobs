package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/Jingwen-lr/global-talent-jobs/internal/connectors"
	"github.com/Jingwen-lr/global-talent-jobs/internal/httpx"
	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
	"github.com/Jingwen-lr/global-talent-jobs/internal/seed"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
)

func init() { commands["seed"] = cmdSeed }

func cmdSeed(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	file := fs.String("companies", "", "file with one company slug per line")
	workers := fs.Int("workers", 8, "concurrent probes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *file == "" {
		return fmt.Errorf("--companies is required")
	}
	if *workers < 1 {
		return fmt.Errorf("invalid --workers %d: must be >= 1", *workers)
	}
	f, err := os.Open(*file)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	slugs, err := seed.ReadSlugs(f)
	if err != nil {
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
	q := db.New(pool)
	p := seed.Prober{
		Conns: connectors.NewRegistry(httpx.New(httpx.Options{MaxRetries: 2, RPS: 4})),
		Order: []model.ATS{model.Greenhouse, model.Ashby, model.Lever},
	}

	var (
		mu                   sync.Mutex
		found, missing, errs int
		wg                   sync.WaitGroup
	)
	ch := make(chan string)
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for slug := range ch {
				ats, ok, err := p.Probe(ctx, slug)
				mu.Lock()
				switch {
				case err != nil:
					errs++
					_, _ = fmt.Fprintf(stdout, "error  %s: %v\n", slug, err)
				case !ok:
					missing++
					_, _ = fmt.Fprintf(stdout, "absent %s\n", slug)
				default:
					emp, err1 := q.UpsertEmployer(ctx, db.UpsertEmployerParams{DisplayName: seed.DisplayName(slug), NormalizedName: strings.ToLower(slug)})
					_, err2 := q.UpsertBoard(ctx, db.UpsertBoardParams{EmployerID: emp, Ats: string(ats), Token: slug})
					if err1 != nil || err2 != nil {
						errs++
						_, _ = fmt.Fprintf(stdout, "error  %s: %v %v\n", slug, err1, err2)
					} else {
						found++
						_, _ = fmt.Fprintf(stdout, "ok     %s -> %s\n", slug, ats)
					}
				}
				mu.Unlock()
			}
		}()
	}
	for _, s := range slugs {
		ch <- s
	}
	close(ch)
	wg.Wait()
	_, _ = fmt.Fprintf(stdout, "seed done: %d found, %d absent, %d errors\n", found, missing, errs)
	return nil
}
