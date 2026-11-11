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
    (SELECT count(*) FROM jobs WHERE status = 'open')::bigint AS open_jobs,
    (SELECT COALESCE(max(finished_at), 'epoch'::timestamptz) FROM crawl_runs)::timestamptz AS last_crawl_at;
