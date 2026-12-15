-- The NSFW setting only gated the removed neko commands.

ALTER TABLE guilds
    DROP COLUMN IF EXISTS nsfw_enabled;
