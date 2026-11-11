package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestCrawlRejectsInvalidShards(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://invalid/never-dialed") // validation must fail before any DB use
	for _, args := range [][]string{
		{"--shards", "0"},
		{"--shards", "-1"},
		{"--shard", "-1", "--shards", "2"},
		{"--shard", "2", "--shards", "2"},
	} {
		var out, errb bytes.Buffer
		code := run(context.Background(), append([]string{"crawl"}, args...), &out, &errb)
		if code == 0 || !strings.Contains(errb.String(), "invalid shard") {
			t.Errorf("args %v: exit %d, stderr %q", args, code, errb.String())
		}
	}
	if err := validateShard(1, 2); err != nil {
		t.Errorf("valid shard rejected: %v", err)
	}
}
