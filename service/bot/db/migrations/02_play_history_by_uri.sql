-- Play history used to be unique per track JSON, which differs between loads of the same song
-- (encoded track, plugin info, user data), so the same song showed up several times.
-- Keep one entry per song instead, identified by its uri, or its identifier for tracks without one.

DELETE
FROM play_histories AS histories
    USING play_histories AS newer
WHERE histories.user_id = newer.user_id
  AND COALESCE(histories.track -> 'info' ->> 'uri', histories.track -> 'info' ->> 'identifier') =
      COALESCE(newer.track -> 'info' ->> 'uri', newer.track -> 'info' ->> 'identifier')
  AND (histories.played_at, histories.id) < (newer.played_at, newer.id);

ALTER TABLE play_histories
    DROP CONSTRAINT IF EXISTS play_histories_user_id_track_key;

CREATE UNIQUE INDEX IF NOT EXISTS play_histories_user_id_track_uri_key
    ON play_histories (user_id, (COALESCE(track -> 'info' ->> 'uri', track -> 'info' ->> 'identifier')));
