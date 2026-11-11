-- name: UpsertEmployer :one
INSERT INTO employers (display_name, normalized_name)
VALUES (@display_name, @normalized_name)
ON CONFLICT (normalized_name) DO UPDATE SET display_name = EXCLUDED.display_name
RETURNING id;

-- name: UpsertBoard :one
INSERT INTO boards (employer_id, ats, token)
VALUES (@employer_id, @ats, @token)
ON CONFLICT (ats, token) DO UPDATE SET employer_id = EXCLUDED.employer_id
RETURNING id;

-- name: ListShardBoards :many
SELECT * FROM boards
WHERE id % sqlc.arg(shards)::bigint = sqlc.arg(shard)::bigint
ORDER BY id;

-- name: UpdateBoardHealth :exec
UPDATE boards
SET consecutive_failures = @consecutive_failures,
    quarantined_until    = @quarantined_until,
    status               = @status,
    last_ok_at           = @last_ok_at
WHERE id = @id;
