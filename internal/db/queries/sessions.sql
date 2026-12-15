-- name: CreateSession :exec
INSERT INTO sessions (id, user_id, access_token, refresh_token, token_expiration, expires_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetSession :one
SELECT id, user_id, access_token, refresh_token, token_expiration, created_at, expires_at
FROM sessions
WHERE id = $1
  AND expires_at > NOW();

-- name: UpdateSessionTokens :exec
UPDATE sessions
SET access_token     = $2,
    refresh_token    = $3,
    token_expiration = $4
WHERE id = $1;

-- name: DeleteSession :exec
DELETE
FROM sessions
WHERE id = $1;

-- name: DeleteExpiredSessions :exec
DELETE
FROM sessions
WHERE expires_at <= NOW();

-- name: AddVote :exec
-- Adds duration to the vote, counting from now if the last vote already ran out.
INSERT INTO voters (user_id, vote_expiry)
VALUES ($1, NOW() + sqlc.arg(duration)::interval)
ON CONFLICT (user_id) DO UPDATE
    SET vote_expiry = GREATEST(voters.vote_expiry, NOW()) + sqlc.arg(duration)::interval;

-- name: VoteExpiry :one
SELECT vote_expiry
FROM voters
WHERE user_id = $1;
