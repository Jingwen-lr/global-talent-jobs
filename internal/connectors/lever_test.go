package connectors

import (
	"context"
	"testing"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

func TestLeverFetch(t *testing.T) {
	srv := serveFixture(t, "/v0/postings/acme", "lever_acme.json")
	l := &Lever{HTTP: fastHTTP(), BaseURL: srv.URL}
	res, err := l.Fetch(context.Background(), model.Board{Token: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Complete || len(res.Jobs) != 2 {
		t.Fatalf("complete=%v n=%d", res.Complete, len(res.Jobs))
	}
	j := res.Jobs[0]
	if j.ExternalID != "6ed76ce8-4156-4b60-b120-403538bd66cd" || j.Title != "Machine Learning Engineer" ||
		j.Location != "New York, NY" || j.CountryHint != "US" || j.WorkModeHint != "hybrid" {
		t.Fatalf("job = %+v", j)
	}
	if j.PostedAt == nil || !j.PostedAt.Equal(time.UnixMilli(1786469891368).UTC()) || j.PostedAtSource != "exact" {
		t.Fatalf("posted = %v", j.PostedAt)
	}
	if j.Description != "Build models.\n3+ years of experience required.\nWe sponsor visas." {
		t.Fatalf("desc = %q", j.Description)
	}
	if j.Salary == nil || j.Salary.Min != 150000 || j.Salary.Max != 190000 || j.Salary.Currency != "USD" || j.Salary.Period != "year" {
		t.Fatalf("salary = %+v", j.Salary)
	}
	if res.Jobs[1].WorkModeHint != "remote" || res.Jobs[1].Salary != nil {
		t.Fatalf("job2 = %+v", res.Jobs[1])
	}
}
