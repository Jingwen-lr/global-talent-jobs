package connectors

import (
	"context"
	"testing"

	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
)

func TestAshbyFetch(t *testing.T) {
	srv := serveFixture(t, "/posting-api/job-board/acme", "ashby_acme.json")
	a := &Ashby{HTTP: fastHTTP(), BaseURL: srv.URL}
	res, err := a.Fetch(context.Background(), model.Board{Token: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Complete || len(res.Jobs) != 2 {
		t.Fatalf("unlisted job must be skipped: complete=%v n=%d", res.Complete, len(res.Jobs))
	}
	j := res.Jobs[0]
	if j.CountryHint != "United States" || j.WorkModeHint != "" || j.PostedAtSource != "exact" || j.PostedAt == nil {
		t.Fatalf("job = %+v", j)
	}
	if j.Salary == nil || j.Salary.Min != 257000 || j.Salary.Max != 335000 || j.Salary.Period != "year" {
		t.Fatalf("salary must come from the Salary component: %+v", j.Salary)
	}
	if res.Jobs[1].WorkModeHint != "remote" {
		t.Fatalf("job2 = %+v", res.Jobs[1])
	}
}

func TestRegistryHasAllATS(t *testing.T) {
	reg := NewRegistry(fastHTTP())
	for _, a := range []model.ATS{model.Greenhouse, model.Lever, model.Ashby} {
		if reg[a] == nil {
			t.Errorf("missing connector for %s", a)
		}
	}
}
