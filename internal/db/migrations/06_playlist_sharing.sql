-- Playlists can be shared by a secret link, and with servers, where every member can play them.

ALTER TABLE playlists
    ADD COLUMN IF NOT EXISTS share_code TEXT UNIQUE;

CREATE TABLE IF NOT EXISTS playlist_guilds
(
    playlist_id BIGINT NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
    guild_id    BIGINT NOT NULL,
    shared_at   TIMESTAMP NOT NULL DEFAULT now(),
    PRIMARY KEY (playlist_id, guild_id)
);

CREATE INDEX IF NOT EXISTS playlist_guilds_guild_id ON playlist_guilds (guild_id);
