-- name: StartCrawlRun :one
INSERT INTO crawl_runs (shard, shards, started_at)
VALUES (@shard, @shards, @started_at)
RETURNING id;

-- name: FinishCrawlRun :exec
UPDATE crawl_runs
SET finished_at = @finished_at, boards_ok = @boards_ok, boards_failed = @boards_failed,
    boards_incomplete = @boards_incomplete, boards_skipped = @boards_skipped,
    jobs_upserted = @jobs_upserted, jobs_closed = @jobs_closed
WHERE id = @id;

-- name: Stats :one
SELECT
    (SELECT count(*) FROM employers)::bigint AS employers,
    -- Same visibility rule as ListJobs: only boards read OK since fresh_after.
    (SELECT count(*) FROM jobs j JOIN boards b ON b.id = j.board_id
     WHERE j.status = 'open' AND b.last_ok_at > @fresh_after::timestamptz)::bigint AS open_jobs,
    (SELECT COALESCE(max(finished_at), 'epoch'::timestamptz) FROM crawl_runs)::timestamptz AS last_crawl_at;
