-- Shows the playing song as the status of the voice channel. Admins can turn it off.

ALTER TABLE guilds
    ADD COLUMN IF NOT EXISTS voice_status_enabled BOOLEAN NOT NULL DEFAULT TRUE;
