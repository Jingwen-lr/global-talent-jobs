package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
)

type listResp struct {
	Data []struct {
		ID       int64  `json:"id"`
		Title    string `json:"title"`
		Employer string `json:"employer"`
	} `json:"data"`
	NextCursor string `json:"next_cursor"`
}

func decode[T any](t *testing.T, r *http.Response) T {
	t.Helper()
	defer func() { _ = r.Body.Close() }()
	var v T
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestHealthAndStats(t *testing.T) {
	_, q := newTestDB(t)
	insertJobs(t, q, 3, func(int) string { return "Eng" }, "US", func(int) time.Time { return fixedNow })
	srv := newTestServer(t, q)
	hr := get(t, srv.URL+"/healthz")
	_ = hr.Body.Close()
	if hr.StatusCode != 200 {
		t.Fatalf("healthz %d", hr.StatusCode)
	}
	s := decode[map[string]any](t, get(t, srv.URL+"/v1/stats"))
	if s["open_jobs"].(float64) != 3 || s["employers"].(float64) != 1 {
		t.Fatalf("stats = %v", s)
	}
}

func TestJobsCursorPaginationWithTies(t *testing.T) {
	_, q := newTestDB(t)
	// 25 jobs, all with the SAME sort_at: ordering must fall back to id.
	insertJobs(t, q, 25, func(i int) string { return fmt.Sprintf("Eng %d", i) }, "US", func(int) time.Time { return fixedNow })
	srv := newTestServer(t, q)
	seen := map[int64]bool{}
	next := ""
	for page := 0; page < 10; page++ {
		u := srv.URL + "/v1/jobs?limit=10"
		if next != "" {
			u += "&cursor=" + url.QueryEscape(next)
		}
		lr := decode[listResp](t, get(t, u))
		for _, j := range lr.Data {
			if seen[j.ID] {
				t.Fatalf("job %d repeated", j.ID)
			}
			seen[j.ID] = true
		}
		if lr.NextCursor == "" {
			break
		}
		next = lr.NextCursor
	}
	if len(seen) != 25 {
		t.Fatalf("saw %d jobs, want 25", len(seen))
	}
}

func TestJobsFiltersAndSearchEscapesWildcards(t *testing.T) {
	_, q := newTestDB(t)
	titles := []string{"Engineer 100% remote", "Engineer 1000 remote", "Data_Scientist", "DataXScientist"}
	insertJobs(t, q, len(titles), func(i int) string { return titles[i] }, "CA",
		func(i int) time.Time { return fixedNow.Add(-time.Duration(i) * time.Hour) })
	srv := newTestServer(t, q)

	lr := decode[listResp](t, get(t, srv.URL+"/v1/jobs?q="+url.QueryEscape("100%")))
	if len(lr.Data) != 1 || lr.Data[0].Title != "Engineer 100% remote" {
		t.Fatalf("q=100%% matched %+v", lr.Data)
	}
	lr = decode[listResp](t, get(t, srv.URL+"/v1/jobs?q=Data_"))
	if len(lr.Data) != 1 || lr.Data[0].Title != "Data_Scientist" {
		t.Fatalf("q=Data_ matched %+v", lr.Data)
	}
	if lr = decode[listResp](t, get(t, srv.URL+"/v1/jobs?country=US")); len(lr.Data) != 0 {
		t.Fatalf("country filter leaked %d", len(lr.Data))
	}
	if lr = decode[listResp](t, get(t, srv.URL+"/v1/jobs?country=CA&role=swe&hire_type=new_grad")); len(lr.Data) != 4 {
		t.Fatalf("combined filters = %d", len(lr.Data))
	}
}

func TestJobsFiltersAreCaseInsensitive(t *testing.T) {
	_, q := newTestDB(t)
	insertJobs(t, q, 2, func(i int) string { return fmt.Sprintf("Eng %d", i) }, "US", func(int) time.Time { return fixedNow })
	srv := newTestServer(t, q)
	for _, qs := range []string{"country=us", "country=Us", "role=SWE", "work_mode=OnSite", "hire_type=NEW_GRAD",
		"country=us&role=Swe&work_mode=ONSITE&hire_type=New_Grad"} {
		if lr := decode[listResp](t, get(t, srv.URL+"/v1/jobs?"+qs)); len(lr.Data) != 2 {
			t.Errorf("%s matched %d, want 2", qs, len(lr.Data))
		}
	}
}

func TestJobsOfStaleBoardsAreHidden(t *testing.T) {
	_, q := newTestDB(t)
	ctx := t.Context()
	insertJobs(t, q, 2, func(i int) string { return fmt.Sprintf("Fresh %d", i) }, "US", func(int) time.Time { return fixedNow })
	emp, _ := q.UpsertEmployer(ctx, db.UpsertEmployerParams{DisplayName: "Gone", NormalizedName: "gone"})
	b, _ := q.UpsertBoard(ctx, db.UpsertBoardParams{EmployerID: emp, Ats: "greenhouse", Token: "gone-renamed"})
	markBoardOK(t, q, b, fixedNow.Add(-15*24*time.Hour)) // quarantined since: no OK read for 15 days
	if err := q.UpsertJob(ctx, db.UpsertJobParams{BoardID: b, ExternalID: "x", Title: "Stale", Url: "https://x",
		WorkMode: "onsite", RoleFamily: "swe", HireType: "new_grad", PostedAtSource: "inferred",
		Now: fixedNow, SortAt: fixedNow}); err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, q)
	lr := decode[listResp](t, get(t, srv.URL+"/v1/jobs"))
	if len(lr.Data) != 2 {
		t.Fatalf("jobs = %+v, want only the 2 fresh ones", lr.Data)
	}
	for _, j := range lr.Data {
		if j.Title == "Stale" {
			t.Fatalf("stale board's job listed: %+v", j)
		}
	}
	if s := decode[map[string]any](t, get(t, srv.URL+"/v1/stats")); s["open_jobs"].(float64) != 2 {
		t.Fatalf("open_jobs = %v, want 2", s["open_jobs"])
	}
}

func TestJobsBadParamsAreProblems(t *testing.T) {
	_, q := newTestDB(t)
	srv := newTestServer(t, q)
	for _, qs := range []string{"limit=0", "limit=500", "cursor=%25%25%25", "posted_after=yesterday", "max_yoe=x", "salary_min=abc", "salary_min=-5"} {
		r := get(t, srv.URL+"/v1/jobs?"+qs)
		if r.StatusCode != 400 || r.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s -> %d %s", qs, r.StatusCode, r.Header.Get("Content-Type"))
		}
	}
}

func TestJobDetailETagAnd404(t *testing.T) {
	pool, q := newTestDB(t)
	insertJobs(t, q, 1, func(int) string { return "Eng" }, "US", func(int) time.Time { return fixedNow })
	var id int64
	if err := pool.QueryRow(t.Context(), `SELECT id FROM jobs`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, q)
	r := get(t, fmt.Sprintf("%s/v1/jobs/%d", srv.URL, id))
	etag := r.Header.Get("ETag")
	if r.StatusCode != 200 || etag == "" {
		t.Fatalf("status %d etag %q", r.StatusCode, etag)
	}
	if r2 := get(t, fmt.Sprintf("%s/v1/jobs/%d", srv.URL, id), "If-None-Match", etag); r2.StatusCode != 304 {
		t.Fatalf("conditional GET = %d", r2.StatusCode)
	}
	if r3 := get(t, srv.URL+"/v1/jobs/999999"); r3.StatusCode != 404 {
		t.Fatalf("missing job = %d", r3.StatusCode)
	}
}

func TestRouterErrorsAreProblems(t *testing.T) {
	_, q := newTestDB(t)
	srv := newTestServer(t, q)
	r := get(t, srv.URL+"/nope")
	if r.StatusCode != 404 || r.Header.Get("Content-Type") != "application/problem+json" {
		t.Errorf("404: %d %s", r.StatusCode, r.Header.Get("Content-Type"))
	}
	resp, err := http.Post(srv.URL+"/v1/jobs", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 405 || resp.Header.Get("Content-Type") != "application/problem+json" || resp.Header.Get("Allow") == "" {
		t.Errorf("405: %d %s allow=%q", resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Allow"))
	}
}

func TestJobsCityAndSalaryFilters(t *testing.T) {
	_, q := newTestDB(t)
	ctx := t.Context()
	emp, _ := q.UpsertEmployer(ctx, db.UpsertEmployerParams{DisplayName: "Acme", NormalizedName: "acme"})
	b, _ := q.UpsertBoard(ctx, db.UpsertBoardParams{EmployerID: emp, Ats: "greenhouse", Token: "acme"})
	markBoardOK(t, q, b, fixedNow)
	s := func(v string) *string { return &v }
	f := func(v float64) *float64 { return &v }
	jobs := []struct {
		title, city string
		min, max    *float64
		period      *string
	}{
		{"A", "Toronto", f(100000), f(150000), s("year")},
		{"B", "Toronto", f(50000), f(60000), s("year")},
		{"C", "Vancouver", f(90), f(120), s("hour")},
		{"D", "Toronto", f(200000), nil, s("year")},
		{"E", "Toronto", nil, nil, nil},
	}
	for i, j := range jobs {
		err := q.UpsertJob(ctx, db.UpsertJobParams{
			BoardID: b, ExternalID: fmt.Sprint(i), Title: j.title, Url: "https://x", City: s(j.city),
			WorkMode: "onsite", RoleFamily: "swe", HireType: "new_grad", PostedAtSource: "inferred",
			Now: fixedNow, SortAt: fixedNow, SalaryMin: j.min, SalaryMax: j.max, SalaryPeriod: j.period,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	srv := newTestServer(t, q)
	titles := func(qs string) string {
		lr := decode[listResp](t, get(t, srv.URL+"/v1/jobs?"+qs))
		var out []string
		for _, d := range lr.Data {
			out = append(out, d.Title)
		}
		return strings.Join(out, ",")
	}
	if got := titles("city=toRONto"); got != "E,D,B,A" {
		t.Errorf("city = %q", got)
	}
	// hourly (C) and unknown-salary (E) rows never match; D uses salary_min as its only bound.
	if got := titles("salary_min=100000"); got != "D,A" {
		t.Errorf("salary_min = %q", got)
	}
	if got := titles("city=Vancouver&salary_min=1"); got != "" {
		t.Errorf("hourly job matched salary_min: %q", got)
	}
}
