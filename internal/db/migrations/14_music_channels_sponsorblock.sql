-- Admins can keep the music to some channels: music commands only work in the text channels listed, and the bot only
-- joins the voice channels listed. An empty list allows every channel.
ALTER TABLE guilds
    ADD COLUMN IF NOT EXISTS music_text_channel_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS music_voice_channel_ids BIGINT[] NOT NULL DEFAULT '{}';

-- The SponsorBlock segments the player skips in YouTube videos. An empty list skips nothing.
ALTER TABLE guilds
    ADD COLUMN IF NOT EXISTS sponsorblock_categories TEXT[] NOT NULL DEFAULT '{sponsor,selfpromo,interaction,music_offtopic}';

-- The reminders of the Java bot. Nothing uses them anymore.
DROP TABLE IF EXISTS notifications;
