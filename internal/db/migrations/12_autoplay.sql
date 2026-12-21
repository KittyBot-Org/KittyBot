-- Autoplay keeps the music going with songs like the last one when the queue runs out. Admins pick whether new players
-- start with it on, and anyone who controls the player turns it on or off until the player ends.

ALTER TABLE guilds
    ADD COLUMN IF NOT EXISTS autoplay_enabled BOOLEAN NOT NULL DEFAULT FALSE;

-- The players whose autoplay someone changed from the guild's default. It is stored so a restart of the bot keeps it.
CREATE TABLE IF NOT EXISTS player_autoplay
(
    guild_id BIGINT PRIMARY KEY,
    enabled  BOOLEAN NOT NULL
);
