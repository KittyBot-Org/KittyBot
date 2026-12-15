-- DJ mode turns what non-DJs do to the music into proposals a DJ approves, while a DJ listens. DJs can turn it off,
-- and the guild remembers it. It only matters once a DJ role is set.

ALTER TABLE guilds
    ADD COLUMN IF NOT EXISTS dj_mode_enabled BOOLEAN NOT NULL DEFAULT TRUE;
