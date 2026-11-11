package crawl

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Jingwen-lr/global-talent-jobs/internal/connectors"
	"github.com/Jingwen-lr/global-talent-jobs/internal/enrich"
	"github.com/Jingwen-lr/global-talent-jobs/internal/model"
	"github.com/Jingwen-lr/global-talent-jobs/internal/store/db"
)

// staleAfter closes jobs that a board has not listed for this long, covering
// boards whose feed went (suspiciously) empty and so never counts misses.
const staleAfter = 14 * 24 * time.Hour

type Runner struct {
	Pool    *pgxpool.Pool
	Conns   map[model.ATS]connectors.Connector
	Workers int
	Now     func() time.Time
	Log     *slog.Logger
}

type Stats struct {
	BoardsOK, BoardsFailed, BoardsIncomplete, BoardsSkipped int
	JobsUpserted, JobsClosed                                int
}

type boardResult struct {
	ok, failed, incomplete bool
	upserted, closed       int
}

func (s *Stats) add(r boardResult) {
	switch {
	case r.failed:
		s.BoardsFailed++
	case r.ok:
		s.BoardsOK++
	}
	if r.incomplete {
		s.BoardsIncomplete++
	}
	s.JobsUpserted += r.upserted
	s.JobsClosed += r.closed
}

// Run crawls every board with id % shards == shard.
func (r *Runner) Run(ctx context.Context, shard, shards int) (Stats, error) {
	q := db.New(r.Pool)
	runID, err := q.StartCrawlRun(ctx, db.StartCrawlRunParams{Shard: int32(shard), Shards: int32(shards), StartedAt: r.Now()})
	if err != nil {
		return Stats{}, fmt.Errorf("start run: %w", err)
	}
	boards, err := q.ListShardBoards(ctx, db.ListShardBoardsParams{Shard: int64(shard), Shards: int64(shards)})
	if err != nil {
		return Stats{}, fmt.Errorf("list boards: %w", err)
	}

	var (
		mu sync.Mutex
		st Stats
		wg sync.WaitGroup
	)
	work := make(chan db.Board)
	for i := 0; i < max(r.Workers, 1); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for b := range work {
				res := r.crawlBoard(ctx, q, b)
				mu.Lock()
				st.add(res)
				mu.Unlock()
			}
		}()
	}
	now := r.Now()
feed:
	for _, b := range boards {
		if !(Health{Failures: int(b.ConsecutiveFailures), QuarantinedUntil: b.QuarantinedUntil}).Eligible(now) {
			mu.Lock()
			st.BoardsSkipped++
			mu.Unlock()
			continue
		}
		select {
		case work <- b:
		case <-ctx.Done():
			break feed
		}
	}
	close(work)
	wg.Wait()

	finished := r.Now()
	if err := q.FinishCrawlRun(context.WithoutCancel(ctx), db.FinishCrawlRunParams{
		FinishedAt: &finished, BoardsOk: int32(st.BoardsOK), BoardsFailed: int32(st.BoardsFailed),
		BoardsIncomplete: int32(st.BoardsIncomplete), BoardsSkipped: int32(st.BoardsSkipped),
		JobsUpserted: int32(st.JobsUpserted), JobsClosed: int32(st.JobsClosed), ID: runID,
	}); err != nil {
		return st, fmt.Errorf("finish run: %w", err)
	}
	r.Log.Info("crawl finished", "shard", shard, "shards", shards, "stats", st)
	return st, ctx.Err()
}

func (r *Runner) crawlBoard(ctx context.Context, q *db.Queries, b db.Board) boardResult {
	log := r.Log.With("board", b.ID, "ats", b.Ats, "token", b.Token)
	h := Health{Failures: int(b.ConsecutiveFailures), QuarantinedUntil: b.QuarantinedUntil}
	conn, ok := r.Conns[model.ATS(b.Ats)]
	if !ok {
		log.Warn("no connector for ATS")
		return boardResult{failed: true}
	}
	res, err := conn.Fetch(ctx, model.Board{ID: b.ID, ATS: model.ATS(b.Ats), Token: b.Token})
	if err == nil {
		var out boardResult
		if out, err = r.persist(ctx, b, res); err == nil {
			now := r.Now()
			r.saveHealth(ctx, q, b.ID, h.Succeeded(), &now, log)
			out.ok, out.incomplete = true, !res.Complete
			return out
		}
	}
	log.Warn("board failed", "err", err)
	r.saveHealth(ctx, q, b.ID, h.Failed(r.Now()), b.LastOkAt, log)
	return boardResult{failed: true}
}

func (r *Runner) saveHealth(ctx context.Context, q *db.Queries, id int64, h Health, lastOK *time.Time, log *slog.Logger) {
	status := "active"
	if h.QuarantinedUntil != nil {
		status = "quarantined"
	}
	if err := q.UpdateBoardHealth(ctx, db.UpdateBoardHealthParams{
		ConsecutiveFailures: int32(h.Failures), QuarantinedUntil: h.QuarantinedUntil,
		Status: status, LastOkAt: lastOK, ID: id,
	}); err != nil {
		log.Error("save board health", "err", err)
	}
}

func (r *Runner) persist(ctx context.Context, b db.Board, res model.Result) (boardResult, error) {
	var out boardResult
	err := pgx.BeginFunc(ctx, r.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		now := r.Now()
		fetched := make(map[string]bool, len(res.Jobs))
		for _, j := range res.Jobs {
			if j.ExternalID == "" || fetched[j.ExternalID] {
				continue
			}
			fetched[j.ExternalID] = true
			if err := q.UpsertJob(ctx, upsertParams(b, j, now)); err != nil {
				return fmt.Errorf("upsert job %s: %w", j.ExternalID, err)
			}
			out.upserted++
		}
		rows, err := q.ListOpenJobs(ctx, b.ID)
		if err != nil {
			return err
		}
		open := make([]OpenJob, len(rows))
		for i, row := range rows {
			open[i] = OpenJob{ExternalID: row.ExternalID, Missed: int(row.MissedCompleteReads)}
		}
		d := Reconcile(open, fetched, res.Complete)
		for id, m := range d.Missed {
			if err := q.SetMissed(ctx, db.SetMissedParams{Missed: int32(m), BoardID: b.ID, ExternalID: id}); err != nil {
				return err
			}
		}
		for _, id := range d.Close {
			if err := q.CloseJob(ctx, db.CloseJobParams{Reason: "gone-from-feed", Missed: closeAfterMisses, BoardID: b.ID, ExternalID: id}); err != nil {
				return err
			}
		}
		out.closed = len(d.Close)
		if res.Complete { // an incomplete read never closes anything, not even stale jobs
			stale, err := q.CloseStaleJobs(ctx, db.CloseStaleJobsParams{BoardID: b.ID, Before: now.Add(-staleAfter)})
			if err != nil {
				return err
			}
			out.closed += int(stale)
		}
		return nil
	})
	return out, err
}

func upsertParams(b db.Board, j model.RawJob, now time.Time) db.UpsertJobParams {
	f := enrich.Enrich(b.EmployerID, j)
	sortAt := now
	if j.PostedAt != nil && !j.PostedAt.After(now) {
		sortAt = *j.PostedAt
	}
	sum := sha256.Sum256([]byte(j.Description))
	p := db.UpsertJobParams{
		BoardID: b.ID, ExternalID: j.ExternalID, Title: j.Title, Url: j.URL, LocationRaw: j.Location,
		Country: f.Country, City: f.City, WorkMode: f.WorkMode, RoleFamily: f.RoleFamily,
		HireType: f.HireType, YoeMin: f.YoeMin, YoeMax: f.YoeMax,
		PostedAt: j.PostedAt, PostedAtSource: j.PostedAtSource, Now: now, SortAt: sortAt,
		Description: j.Description, DescriptionHash: hex.EncodeToString(sum[:]), GroupKey: f.GroupKey,
	}
	if s := f.Salary; s != nil {
		p.SalaryMin, p.SalaryMax = &s.Min, &s.Max
		p.SalaryCurrency, p.SalaryPeriod = &s.Currency, &s.Period
	}
	return p
}
