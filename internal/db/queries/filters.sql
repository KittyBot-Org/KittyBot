-- name: ListFilterPresets :many
SELECT id, user_id, name, filters
FROM filter_presets
WHERE user_id = $1
ORDER BY lower(name), id;

-- name: GetFilterPreset :one
SELECT id, user_id, name, filters
FROM filter_presets
WHERE id = $1;

-- name: SaveFilterPreset :one
INSERT INTO filter_presets (user_id, name, filters)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, name) DO UPDATE
    SET filters = EXCLUDED.filters
RETURNING id, user_id, name, filters;

-- name: DeleteFilterPreset :execrows
DELETE
FROM filter_presets
WHERE id = $1
  AND user_id = $2;
