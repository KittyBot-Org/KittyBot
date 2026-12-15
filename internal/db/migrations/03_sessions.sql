-- Dashboard logins used to be one row per user, found through a JWT the website kept.
-- The backend now gives each login its own random session id in a cookie, so a user can be logged in on several devices.
-- Old rows can't be reached without the JWT, so they are dropped.

DROP TABLE IF EXISTS sessions;

CREATE TABLE sessions
(
    id               TEXT PRIMARY KEY,
    user_id          BIGINT    NOT NULL,
    access_token     TEXT      NOT NULL,
    refresh_token    TEXT      NOT NULL,
    -- token_expiration is when the Discord access token runs out and has to be refreshed.
    token_expiration TIMESTAMP NOT NULL,
    created_at       TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    -- expires_at is when the login itself ends.
    expires_at       TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS sessions_user_id_idx ON sessions (user_id);
