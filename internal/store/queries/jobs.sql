-- name: UpsertJob :exec
INSERT INTO jobs (
    board_id, external_id, title, url, location_raw, country, city, work_mode,
    role_family, hire_type, yoe_min, yoe_max, salary_min, salary_max,
    salary_currency, salary_period, posted_at, posted_at_source,
    first_seen_at, last_seen_at, sort_at, status, missed_complete_reads,
    description, description_hash, group_key
) VALUES (
    @board_id, @external_id, @title, @url, @location_raw, @country, @city, @work_mode,
    @role_family, @hire_type, @yoe_min, @yoe_max, @salary_min, @salary_max,
    @salary_currency, @salary_period, @posted_at, @posted_at_source,
    @now, @now, @sort_at, 'open', 0,
    @description, @description_hash, @group_key
)
ON CONFLICT (board_id, external_id) DO UPDATE SET
    title = EXCLUDED.title, url = EXCLUDED.url, location_raw = EXCLUDED.location_raw,
    country = EXCLUDED.country, city = EXCLUDED.city, work_mode = EXCLUDED.work_mode,
    role_family = EXCLUDED.role_family, hire_type = EXCLUDED.hire_type,
    yoe_min = EXCLUDED.yoe_min, yoe_max = EXCLUDED.yoe_max,
    salary_min = EXCLUDED.salary_min, salary_max = EXCLUDED.salary_max,
    salary_currency = EXCLUDED.salary_currency, salary_period = EXCLUDED.salary_period,
    posted_at = EXCLUDED.posted_at, posted_at_source = EXCLUDED.posted_at_source,
    last_seen_at = EXCLUDED.last_seen_at,
    sort_at = CASE WHEN EXCLUDED.posted_at IS NOT NULL AND EXCLUDED.posted_at <= EXCLUDED.last_seen_at
                   THEN EXCLUDED.posted_at ELSE jobs.first_seen_at END,
    status = 'open', closed_reason = NULL, missed_complete_reads = 0,
    -- Rewrite the (large) description only when its hash changed: avoids WAL
    -- churn and TOAST bloat from re-writing identical text every crawl.
    description = CASE WHEN jobs.description_hash IS NOT DISTINCT FROM EXCLUDED.description_hash
                       THEN jobs.description ELSE EXCLUDED.description END,
    description_hash = EXCLUDED.description_hash,
    group_key = EXCLUDED.group_key;

-- name: ListOpenJobs :many
SELECT external_id, missed_complete_reads FROM jobs
WHERE board_id = @board_id AND status = 'open';

-- name: SetMissed :exec
UPDATE jobs SET missed_complete_reads = @missed
WHERE board_id = @board_id AND external_id = @external_id;

-- name: CloseJob :exec
UPDATE jobs SET status = 'closed', closed_reason = @reason::text, missed_complete_reads = @missed
WHERE board_id = @board_id AND external_id = @external_id;

-- name: CloseStaleJobs :execrows
UPDATE jobs SET status = 'closed', closed_reason = 'stale'
WHERE board_id = @board_id AND status = 'open' AND last_seen_at < @before::timestamptz;

-- name: ListJobs :many
SELECT j.id, j.title, j.url, j.country, j.city, j.work_mode, j.role_family, j.hire_type,
       j.yoe_min, j.yoe_max, j.salary_min, j.salary_max, j.salary_currency, j.salary_period,
       j.posted_at, j.first_seen_at, j.sort_at, e.display_name AS employer
FROM jobs j
JOIN boards b ON b.id = j.board_id
JOIN employers e ON e.id = b.employer_id
WHERE j.status = 'open'
  -- Hide jobs of boards without a successful read since fresh_after (the API
  -- passes now - 14 days): a permanently failing board never closes its jobs.
  AND b.last_ok_at > sqlc.arg(fresh_after)::timestamptz
  AND (sqlc.narg(country)::text IS NULL OR j.country = sqlc.narg(country)::text)
  AND (sqlc.narg(role)::text IS NULL OR j.role_family = sqlc.narg(role)::text)
  AND (sqlc.narg(work_mode)::text IS NULL OR j.work_mode = sqlc.narg(work_mode)::text)
  AND (sqlc.narg(hire_type)::text IS NULL OR j.hire_type = sqlc.narg(hire_type)::text)
  AND (sqlc.narg(max_yoe)::int IS NULL OR j.yoe_min IS NULL OR j.yoe_min <= sqlc.narg(max_yoe)::int)
  AND (sqlc.narg(posted_after)::timestamptz IS NULL OR j.sort_at >= sqlc.narg(posted_after)::timestamptz)
  AND (sqlc.narg(city)::text IS NULL OR lower(j.city) = lower(sqlc.narg(city)::text))
  -- salary_min: annual salaries only, compared as-is (no currency conversion).
  AND (sqlc.narg(salary_min)::bigint IS NULL
       OR (j.salary_period = 'year' AND coalesce(j.salary_max, j.salary_min) >= sqlc.narg(salary_min)::bigint))
  AND (sqlc.narg(q)::text IS NULL OR j.title ILIKE '%' || sqlc.narg(q)::text || '%')
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (j.sort_at, j.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::bigint))
ORDER BY j.sort_at DESC, j.id DESC
LIMIT sqlc.arg(lim)::int;

-- name: GetJob :one
SELECT j.id, j.title, j.url, j.location_raw, j.country, j.city, j.work_mode, j.role_family,
       j.hire_type, j.yoe_min, j.yoe_max, j.salary_min, j.salary_max, j.salary_currency,
       j.salary_period, j.posted_at, j.posted_at_source, j.first_seen_at, j.last_seen_at,
       j.status, j.closed_reason, j.description, e.display_name AS employer
FROM jobs j
JOIN boards b ON b.id = j.board_id
JOIN employers e ON e.id = b.employer_id
WHERE j.id = @id;
