-- name: CreatePendingKey :one
INSERT INTO api_keys (email, verify_token_hash, verify_expires_at)
VALUES (@email, @verify_token_hash::text, @verify_expires_at::timestamptz)
RETURNING id;

-- name: ActivateKey :one
UPDATE api_keys
SET status = 'active', verified_at = @now::timestamptz, key_hash = @key_hash::text,
    verify_token_hash = NULL
WHERE verify_token_hash = @token_hash::text
  AND verify_expires_at > @now::timestamptz
  AND status = 'pending'
RETURNING id, daily_quota;

-- name: GetKeyByHash :one
SELECT id, daily_quota, status FROM api_keys WHERE key_hash = @key_hash::text;

-- name: AddUsage :exec
INSERT INTO api_usage (principal, day, count)
VALUES (@principal, @day, @delta::int)
ON CONFLICT (principal, day) DO UPDATE SET count = api_usage.count + EXCLUDED.count;

-- name: GetUsage :one
SELECT count FROM api_usage WHERE principal = @principal AND day = @day;
