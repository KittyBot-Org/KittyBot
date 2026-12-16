-- The guilds where someone turned off that the bot pauses and leaves once everyone else left. It only lasts as long as
-- the player, and is stored so a restart of the bot doesn't end it.

CREATE TABLE IF NOT EXISTS timeout_off
(
    guild_id BIGINT PRIMARY KEY
);
