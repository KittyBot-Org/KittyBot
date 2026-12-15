-- Reports of messages and members, filed by members or by Discord AutoMod, and what moderators did about them.

ALTER TABLE guilds
    ADD COLUMN IF NOT EXISTS moderation_log_channel_id BIGINT NOT NULL DEFAULT -1;

CREATE TABLE IF NOT EXISTS reports
(
    id             BIGSERIAL PRIMARY KEY,
    guild_id       BIGINT    NOT NULL REFERENCES guilds (id) ON DELETE CASCADE,
    -- user_id is the reported member.
    user_id        BIGINT    NOT NULL,
    -- reporter_id is the member who reported, 0 for AutoMod.
    reporter_id    BIGINT    NOT NULL,
    -- source is message, user or automod.
    source         TEXT      NOT NULL,
    description    TEXT      NOT NULL,
    -- channel_id and message_id are the reported message, 0 when the report is about the member.
    channel_id     BIGINT    NOT NULL DEFAULT 0,
    message_id     BIGINT    NOT NULL DEFAULT 0,
    -- log_channel_id and log_message_id are the report's message in the moderation log, 0 when it has none.
    log_channel_id BIGINT    NOT NULL DEFAULT 0,
    log_message_id BIGINT    NOT NULL DEFAULT 0,
    confirmed      BOOLEAN   NOT NULL DEFAULT false,
    created_at     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS reports_guild_id_user_id_idx ON reports (guild_id, user_id);

CREATE TABLE IF NOT EXISTS report_actions
(
    id           BIGSERIAL PRIMARY KEY,
    report_id    BIGINT    NOT NULL REFERENCES reports (id) ON DELETE CASCADE,
    -- moderator_id is who took the action.
    moderator_id BIGINT    NOT NULL,
    -- action is delete-message, timeout, kick or ban.
    action       TEXT      NOT NULL,
    reason       TEXT      NOT NULL,
    created_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS report_actions_report_id_idx ON report_actions (report_id);
