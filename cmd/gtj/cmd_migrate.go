package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/Jingwen-lr/global-talent-jobs/internal/store"
)

func init() { commands["migrate"] = cmdMigrate }

func dsn() (string, error) {
	if v := os.Getenv("DATABASE_URL"); v != "" {
		return v, nil
	}
	return "", errors.New("DATABASE_URL is not set")
}

func cmdMigrate(ctx context.Context, _ []string, stdout io.Writer) error {
	d, err := dsn()
	if err != nil {
		return err
	}
	if err := store.Migrate(ctx, d); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, "migrations applied")
	return nil
}
