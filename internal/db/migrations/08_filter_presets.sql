-- Filters people saved to use again, in Lavalink's format. They belong to the user and work in every server.

CREATE TABLE IF NOT EXISTS filter_presets
(
    id      BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL,
    name    TEXT   NOT NULL,
    filters JSONB  NOT NULL,
    UNIQUE (user_id, name)
);
