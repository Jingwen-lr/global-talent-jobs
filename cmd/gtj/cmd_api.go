package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/api"
	"github.com/Jingwen-lr/global-talent-jobs/internal/mail"
	"github.com/Jingwen-lr/global-talent-jobs/internal/ratelimit"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
)

func init() { commands["api"] = cmdAPI }

func cmdAPI(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("api", flag.ContinueOnError)
	addr := fs.String("addr", envOr("GTJ_ADDR", ":8080"), "listen address")
	if err := fs.Parse(args); err != nil {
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
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	q := db.New(pool)
	lim := ratelimit.New(api.PGUsageStore{Q: q}, time.Now, api.PerMinute)

	go func() { // flush daily counters every 10s
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := lim.Flush(ctx); err != nil {
					log.Error("flush usage", "err", err)
				}
			}
		}
	}()

	srv := &http.Server{
		Addr: *addr,
		Handler: api.New(api.Deps{
			Q: q, Limiter: lim, Mailer: mail.LogMailer{Log: log}, Now: time.Now, Log: log,
			BaseURL: envOr("GTJ_BASE_URL", "http://localhost:8080"), TrustProxy: os.Getenv("GTJ_TRUST_PROXY") == "1",
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	_, _ = fmt.Fprintf(stdout, "listening on %s\n", *addr)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdown)
	if ferr := lim.Flush(shutdown); ferr != nil {
		log.Error("final flush", "err", ferr)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
