-- Without DJ mode, skipping, stopping and the other actions that throw away songs others queued become a vote of the
-- members listening. Admins can turn it off.

ALTER TABLE guilds
    ADD COLUMN IF NOT EXISTS votes_enabled BOOLEAN NOT NULL DEFAULT TRUE;
