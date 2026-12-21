-- name: ListLavalinkNodes :many
SELECT name, COALESCE(session_id, '') AS session_id
FROM lavalink_nodes
WHERE bot = $1;

-- name: UpsertLavalinkNode :exec
INSERT INTO lavalink_nodes (name, bot, session_id)
VALUES ($1, $2, $3)
ON CONFLICT (name, bot) DO UPDATE
    SET session_id = EXCLUDED.session_id;

-- name: GetPlaylists :many
SELECT id, name, user_id
FROM playlists
WHERE user_id = $1
ORDER BY lower(name), id;

-- name: SearchPlaylists :many
SELECT id, name, user_id
FROM playlists
WHERE user_id = sqlc.arg(user_id)
ORDER BY sqlc.arg(query)::text <<<-> name
LIMIT sqlc.arg(result_limit);

-- name: GetPlaylist :one
SELECT id, name, user_id
FROM playlists
WHERE id = $1;

-- name: CreatePlaylist :one
INSERT INTO playlists (name, user_id)
VALUES ($1, $2)
RETURNING id, name, user_id;

-- name: RenamePlaylist :execrows
UPDATE playlists
SET name = $3
WHERE id = $1
  AND user_id = $2;

-- name: DeletePlaylist :exec
DELETE
FROM playlists
WHERE id = $1
  AND user_id = $2;

-- name: ListPlaylistTracks :many
SELECT id, playlist_id, position, track
FROM playlist_tracks
WHERE playlist_id = $1
ORDER BY position, id;

-- name: InsertPlaylistTrack :exec
INSERT INTO playlist_tracks (playlist_id, track)
VALUES ($1, $2);

-- name: SetPlaylistTrackPosition :exec
UPDATE playlist_tracks
SET position = $3
WHERE id = $1
  AND playlist_id = $2;

-- name: SearchPlaylistTracks :many
SELECT id, playlist_id, position, track
FROM playlist_tracks
WHERE playlist_id = sqlc.arg(playlist_id)
ORDER BY sqlc.arg(query)::text <<<-> (track -> 'info' ->> 'title')
LIMIT sqlc.arg(result_limit);

-- name: RemovePlaylistTrack :exec
-- Removes a song from one of the user's playlists.
DELETE
FROM playlist_tracks
WHERE playlist_tracks.id = sqlc.arg(id)
  AND playlist_id IN (SELECT playlists.id FROM playlists WHERE playlists.user_id = sqlc.arg(user_id));

-- name: AddLikedTrack :exec
INSERT INTO liked_tracks (user_id, track)
VALUES ($1, $2);

-- name: RemoveLikedTrack :exec
DELETE
FROM liked_tracks
WHERE id = $1
  AND user_id = $2;

-- name: GetLikedTracks :many
SELECT id, user_id, track
FROM liked_tracks
WHERE user_id = $1
ORDER BY id;

-- name: SearchLikedTracks :many
SELECT id, user_id, track
FROM liked_tracks
WHERE user_id = sqlc.arg(user_id)
ORDER BY sqlc.arg(query)::text <<<-> (track -> 'info' ->> 'title')
LIMIT sqlc.arg(result_limit);

-- name: ClearLikedTracks :exec
DELETE
FROM liked_tracks
WHERE user_id = $1;

-- name: GetLikedTrack :one
SELECT id, user_id, track
FROM liked_tracks
WHERE id = $1;

-- name: FindLikedTrack :one
SELECT id, user_id, track
FROM liked_tracks
WHERE user_id = $1
  AND track -> 'info' ->> 'uri' = sqlc.arg(uri)::text;

-- name: UpsertPlayHistory :exec
INSERT INTO play_histories (user_id, played_at, track)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, (COALESCE(track -> 'info' ->> 'uri', track -> 'info' ->> 'identifier'))) DO UPDATE
    SET played_at = EXCLUDED.played_at,
        track     = EXCLUDED.track;

-- name: TrimPlayHistory :exec
DELETE
FROM play_histories AS histories
WHERE histories.user_id = $1
  AND histories.id NOT IN (SELECT recent.id
                           FROM play_histories AS recent
                           WHERE recent.user_id = histories.user_id
                           ORDER BY recent.played_at DESC
                           LIMIT 10);

-- name: ListPlayHistory :many
SELECT id, user_id, played_at, track
FROM play_histories
WHERE user_id = $1
ORDER BY played_at DESC, id DESC;

-- name: GetPlayHistoryTrack :one
SELECT id, user_id, played_at, track
FROM play_histories
WHERE id = $1;

-- name: SearchPlayHistory :many
SELECT id, user_id, played_at, track
FROM play_histories
WHERE user_id = sqlc.arg(user_id)
ORDER BY sqlc.arg(query)::text <<<-> (track -> 'info' ->> 'title')
LIMIT sqlc.arg(result_limit);

-- name: SearchPlay :many
SELECT results.id, results.type, results.name
FROM (SELECT liked.id, 'liked_track' AS type, liked.track -> 'info' ->> 'title' AS name
      FROM liked_tracks AS liked
      WHERE liked.user_id = sqlc.arg(user_id)
      UNION ALL
      SELECT lists.id, 'playlist', lists.name
      FROM playlists AS lists
      WHERE lists.user_id = sqlc.arg(user_id)
      UNION ALL
      SELECT histories.id, 'play_history', histories.track -> 'info' ->> 'title'
      FROM play_histories AS histories
      WHERE histories.user_id = sqlc.arg(user_id)) AS results
ORDER BY sqlc.arg(query)::text <<<-> results.name
LIMIT sqlc.arg(result_limit);

-- name: GetPlaylistShareCode :one
SELECT COALESCE(share_code, '') AS share_code
FROM playlists
WHERE id = $1;

-- name: SetPlaylistShareCode :execrows
UPDATE playlists
SET share_code = sqlc.narg(share_code)
WHERE id = sqlc.arg(id)
  AND user_id = sqlc.arg(user_id);

-- name: GetPlaylistByShareCode :one
SELECT id, name, user_id
FROM playlists
WHERE share_code = $1;

-- name: SharePlaylistWithGuild :exec
INSERT INTO playlist_guilds (playlist_id, guild_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: UnsharePlaylistFromGuild :exec
DELETE
FROM playlist_guilds
WHERE playlist_id = $1
  AND guild_id = $2;

-- name: ListPlaylistGuilds :many
SELECT guild_id
FROM playlist_guilds
WHERE playlist_id = $1;

-- name: IsPlaylistSharedWithGuild :one
SELECT EXISTS (SELECT 1 FROM playlist_guilds WHERE playlist_id = $1 AND guild_id = $2);

-- name: ListGuildPlaylists :many
SELECT playlists.id, playlists.name, playlists.user_id, (SELECT count(*) FROM playlist_tracks WHERE playlist_tracks.playlist_id = playlists.id) AS tracks
FROM playlist_guilds
         JOIN playlists ON playlists.id = playlist_guilds.playlist_id
WHERE playlist_guilds.guild_id = $1
ORDER BY lower(playlists.name), playlists.id;

-- name: SearchGuildPlaylists :many
SELECT playlists.id, playlists.name, playlists.user_id
FROM playlist_guilds
         JOIN playlists ON playlists.id = playlist_guilds.playlist_id
WHERE playlist_guilds.guild_id = sqlc.arg(guild_id)
  AND playlists.user_id != sqlc.arg(user_id)
ORDER BY sqlc.arg(query)::text <<<-> playlists.name
LIMIT sqlc.arg(result_limit);

-- name: ListTimeoutOff :many
SELECT guild_id
FROM timeout_off;

-- name: SetTimeoutOff :exec
INSERT INTO timeout_off (guild_id)
VALUES ($1)
ON CONFLICT (guild_id) DO NOTHING;

-- name: ClearTimeoutOff :exec
DELETE
FROM timeout_off
WHERE guild_id = $1;

-- name: ListPlayerAutoplay :many
SELECT guild_id, enabled
FROM player_autoplay;

-- name: SetPlayerAutoplay :exec
INSERT INTO player_autoplay (guild_id, enabled)
VALUES ($1, $2)
ON CONFLICT (guild_id) DO UPDATE SET enabled = excluded.enabled;

-- name: ClearPlayerAutoplay :exec
DELETE
FROM player_autoplay
WHERE guild_id = $1;
