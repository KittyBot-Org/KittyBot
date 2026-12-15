-- name: CreateReport :one
INSERT INTO reports (guild_id, user_id, reporter_id, source, description, channel_id, message_id)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: SetReportLogMessage :exec
UPDATE reports
SET log_channel_id = $2,
    log_message_id = $3
WHERE id = $1;

-- name: GetReport :one
SELECT *
FROM reports
WHERE guild_id = $1
  AND id = $2;

-- name: ListReports :many
-- Lists a guild's reports, newest first, optionally only those about one member.
SELECT *
FROM reports
WHERE guild_id = sqlc.arg(guild_id)
  AND (sqlc.narg(user_id)::BIGINT IS NULL OR user_id = sqlc.narg(user_id))
ORDER BY id DESC
LIMIT sqlc.arg(max_results) OFFSET sqlc.arg(skip);

-- name: CountReports :one
SELECT COUNT(*)
FROM reports
WHERE guild_id = sqlc.arg(guild_id)
  AND (sqlc.narg(user_id)::BIGINT IS NULL OR user_id = sqlc.narg(user_id));

-- name: CountConfirmedReports :one
SELECT COUNT(*)
FROM reports
WHERE guild_id = $1
  AND user_id = $2
  AND confirmed;

-- name: ConfirmReport :one
UPDATE reports
SET confirmed = true
WHERE guild_id = $1
  AND id = $2
RETURNING *;

-- name: DeleteReport :one
DELETE
FROM reports
WHERE guild_id = $1
  AND id = $2
RETURNING *;

-- name: DeleteUserReports :many
DELETE
FROM reports
WHERE guild_id = $1
  AND user_id = $2
RETURNING *;

-- name: AddReportAction :one
INSERT INTO report_actions (report_id, moderator_id, action, reason)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListReportActions :many
SELECT *
FROM report_actions
WHERE report_id = ANY (sqlc.arg(report_ids)::BIGINT[])
ORDER BY id;

-- name: CountOpenReports :one
-- Counts a guild's reports that no moderator confirmed yet.
SELECT COUNT(*)
FROM reports
WHERE guild_id = $1
  AND NOT confirmed;
