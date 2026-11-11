package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/store"
)

func init() { commands["migrate"] = cmdMigrate }

func dsn() (string, error) {
	if v := os.Getenv("DATABASE_URL"); v != "" {
		return v, nil
	}
	return "", errors.New("DATABASE_URL is not set")
}

func cmdMigrate(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	wait := fs.Duration("wait", 60*time.Second, "max time to wait for Postgres to accept connections")
	if err := fs.Parse(args); err != nil {
		return err
	}
	d, err := dsn()
	if err != nil {
		return err
	}
	if err := store.WaitReady(ctx, d, *wait); err != nil {
		return err
	}
	if err := store.Migrate(ctx, d); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, "migrations applied")
	return nil
}
