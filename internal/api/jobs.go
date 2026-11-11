package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
)

// FreshWindow hides jobs whose board has had no successful read for this long
// (e.g. a renamed token that 404s forever): they are not closed, only hidden.
const FreshWindow = 14 * 24 * time.Hour

func (s *server) freshAfter() time.Time { return s.Now().Add(-FreshWindow) }

func (s *server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := s.Q.Stats(r.Context(), s.freshAfter())
	if err != nil {
		s.internal(w, err)
		return
	}
	var last *time.Time
	if st.LastCrawlAt.After(time.Unix(0, 0)) {
		last = &st.LastCrawlAt
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"employers": st.Employers, "open_jobs": st.OpenJobs, "last_crawl_at": last})
}

func (s *server) listJobs(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	p := db.ListJobsParams{Lim: 20, FreshAfter: s.freshAfter()}
	opt := func(key string, norm func(string) string) *string {
		if v := norm(strings.TrimSpace(qs.Get(key))); v != "" {
			return &v
		}
		return nil
	}
	same := func(v string) string { return v }
	// Stored values: country is upper-case ISO alpha-2; tags are lower-case.
	p.Country, p.Role = opt("country", strings.ToUpper), opt("role", strings.ToLower)
	p.WorkMode, p.HireType, p.City = opt("work_mode", strings.ToLower), opt("hire_type", strings.ToLower), opt("city", same)
	if v := qs.Get("q"); v != "" {
		e := escapeLike(v)
		p.Q = &e
	}
	if v := qs.Get("limit"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 1 || n > 100 {
			writeProblem(w, http.StatusBadRequest, "Invalid limit", "limit must be an integer between 1 and 100")
			return
		}
		p.Lim = int32(n)
	}
	if v := qs.Get("max_yoe"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 0 {
			writeProblem(w, http.StatusBadRequest, "Invalid max_yoe", "max_yoe must be a non-negative integer")
			return
		}
		m := int32(n)
		p.MaxYoe = &m
	}
	// salary_min matches only annual salaries and compares the raw number
	// against the job's own currency: there is no currency conversion.
	if v := qs.Get("salary_min"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeProblem(w, http.StatusBadRequest, "Invalid salary_min", "salary_min must be a non-negative integer (annual salary, no currency conversion)")
			return
		}
		p.SalaryMin = &n
	}
	if v := qs.Get("posted_after"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "Invalid posted_after", "posted_after must be RFC 3339, e.g. 2026-10-01T00:00:00Z")
			return
		}
		p.PostedAfter = &t
	}
	if v := qs.Get("cursor"); v != "" {
		t, id, err := decodeCursor(v)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "Invalid cursor", "use next_cursor from a previous response")
			return
		}
		// cursor_at and cursor_id must always be set together.
		p.CursorAt, p.CursorID = &t, &id
	}
	rows, err := s.Q.ListJobs(r.Context(), p)
	if err != nil {
		s.internal(w, err)
		return
	}
	next := ""
	if len(rows) == int(p.Lim) {
		last := rows[len(rows)-1]
		next = encodeCursor(last.SortAt, last.ID)
	}
	if rows == nil {
		rows = []db.ListJobsRow{}
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"data": rows, "next_cursor": next})
}

func (s *server) getJob(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "Job not found", "")
		return
	}
	j, err := s.Q.GetJob(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeProblem(w, http.StatusNotFound, "Job not found", "")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, r, http.StatusOK, j)
}

func (s *server) internal(w http.ResponseWriter, err error) {
	s.Log.Error("internal error", "err", err)
	writeProblem(w, http.StatusInternalServerError, "Internal error", "")
}
