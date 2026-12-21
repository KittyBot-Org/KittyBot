-- name: EnsureGuild :exec
INSERT INTO guilds (id)
VALUES ($1)
ON CONFLICT (id) DO NOTHING;

-- name: GetGuild :one
SELECT id,
       announcement_channel_id,
       join_message,
       join_messages_enabled,
       leave_message,
       leave_messages_enabled,
       dj_role_id,
       role_saver_enabled,
       moderation_log_channel_id,
       dj_mode_enabled,
       voice_status_enabled,
       autoplay_enabled,
       votes_enabled,
       music_text_channel_ids,
       music_voice_channel_ids,
       sponsorblock_categories
FROM guilds
WHERE id = $1;

-- name: UpdateGuild :exec
UPDATE guilds
SET announcement_channel_id = $2,
    join_message            = $3,
    join_messages_enabled   = $4,
    leave_message           = $5,
    leave_messages_enabled  = $6,
    dj_role_id              = $7,
    role_saver_enabled      = $8,
    moderation_log_channel_id = $9,
    dj_mode_enabled         = $10,
    voice_status_enabled    = $11,
    autoplay_enabled        = $12,
    votes_enabled           = $13,
    music_text_channel_ids  = $14,
    music_voice_channel_ids = $15,
    sponsorblock_categories = $16
WHERE id = $1;

-- name: DeleteMemberRoles :exec
DELETE
FROM member_roles
WHERE guild_id = $1
  AND user_id = $2;

-- name: InsertMemberRole :exec
INSERT INTO member_roles (guild_id, user_id, role_id)
VALUES ($1, $2, $3)
ON CONFLICT (guild_id, user_id, role_id) DO NOTHING;

-- name: GetMemberRoles :many
SELECT role_id
FROM member_roles
WHERE guild_id = $1
  AND user_id = $2;
