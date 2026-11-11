package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSeedRejectsNonPositiveWorkers(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://invalid/never-dialed") // validation must fail before any DB use
	f := filepath.Join(t.TempDir(), "companies.txt")
	if err := os.WriteFile(f, []byte("stripe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"0", "-3"} {
		var out, errb bytes.Buffer
		code := run(context.Background(), []string{"seed", "--companies", f, "--workers", w}, &out, &errb)
		if code == 0 || !strings.Contains(errb.String(), "invalid --workers") {
			t.Errorf("--workers %s: exit %d, stderr %q", w, code, errb.String())
		}
	}
}
