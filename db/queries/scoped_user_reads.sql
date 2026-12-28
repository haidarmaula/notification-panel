-- name: GetScopedUser :one
SELECT id, external_id, name, email, status, created_at, updated_at
FROM users
WHERE application_id = sqlc.arg(application_id)::bigint
  AND sqlc.arg(application_id)::bigint > 0
  AND id = sqlc.arg(user_id)::bigint
  AND sqlc.arg(user_id)::bigint > 0;

-- name: ListScopedUsers :many
SELECT id, external_id, name, email, status, created_at, updated_at
FROM users
WHERE application_id = sqlc.arg(application_id)::bigint
  AND sqlc.arg(application_id)::bigint > 0
  AND id > sqlc.arg(after_id)::bigint
  AND (sqlc.arg(search)::text = ''
       OR strpos(lower(name), lower(sqlc.arg(search)::text)) > 0
       OR strpos(lower(external_id), lower(sqlc.arg(search)::text)) > 0
       OR strpos(lower(id::text), lower(sqlc.arg(search)::text)) > 0)
  AND sqlc.arg(after_id)::bigint >= 0
  AND sqlc.arg(page_size)::integer BETWEEN 1 AND 101
ORDER BY id
LIMIT greatest(0, least(sqlc.arg(page_size)::integer, 101));

-- name: GetScopedAudienceSummary :one
WITH scope AS (
    SELECT sqlc.arg(application_id)::bigint AS application_id,
           EXISTS (SELECT 1 FROM kaiapps_staging_push k WHERE k.application_id = sqlc.arg(application_id)::bigint) AS uses_installations
), user_counts AS (
    SELECT count(*) AS total_users,
           count(*) FILTER (WHERE sqlc.arg(search)::text = ''
               OR strpos(lower(name), lower(sqlc.arg(search)::text)) > 0
               OR strpos(lower(external_id), lower(sqlc.arg(search)::text)) > 0
               OR strpos(lower(id::text), lower(sqlc.arg(search)::text)) > 0) AS matching_users
    FROM users
    WHERE application_id = sqlc.arg(application_id)::bigint
), active_registrations AS (
    SELECT d.user_id
    FROM scope s
    JOIN device_tokens d ON d.application_id = s.application_id
    JOIN users u ON (u.application_id,u.id) = (d.application_id,d.user_id)
    WHERE NOT s.uses_installations AND d.is_active
    UNION ALL
    SELECT i.owner_user_id
    FROM scope s
    JOIN mobile_installations i ON i.application_id = s.application_id
    JOIN installation_bindings b ON (b.application_id,b.installation_id,b.owner_user_id,b.owner_epoch) =
        (i.application_id,i.id,i.owner_user_id,i.owner_epoch)
    WHERE s.uses_installations AND b.retired_at IS NULL
)
SELECT total_users, matching_users,
       (SELECT count(DISTINCT user_id) FROM active_registrations) AS users_with_active_devices,
       (SELECT count(*) FROM active_registrations) AS active_devices
FROM user_counts;

-- name: ListScopedUserDevices :many
WITH scope AS (
    SELECT u.application_id, u.id AS user_id,
           EXISTS (SELECT 1 FROM kaiapps_staging_push k WHERE k.application_id = u.application_id) AS uses_installations
    FROM users u
    WHERE u.application_id = sqlc.arg(application_id)::bigint AND u.id = sqlc.arg(user_id)::bigint
), devices AS (
    SELECT d.id, d.platform, d.is_active, d.last_seen_at, d.created_at, d.updated_at
    FROM scope s
    JOIN device_tokens d ON (d.application_id,d.user_id) = (s.application_id,s.user_id)
    WHERE NOT s.uses_installations AND d.id > sqlc.arg(after_id)::bigint
    UNION ALL
    SELECT i.id, b.platform, true AS is_active,
           i.last_seen_at, i.created_at, greatest(i.last_seen_at,b.created_at) AS updated_at
    FROM scope s
    JOIN mobile_installations i ON (i.application_id,i.owner_user_id) = (s.application_id,s.user_id)
    JOIN installation_bindings b ON (b.application_id,b.installation_id,b.owner_user_id,b.owner_epoch) =
        (i.application_id,i.id,i.owner_user_id,i.owner_epoch)
    WHERE s.uses_installations AND b.retired_at IS NULL AND i.id > sqlc.arg(after_id)::bigint
)
SELECT d.id, d.platform, d.is_active, d.last_seen_at, d.created_at, d.updated_at
FROM devices d
WHERE sqlc.arg(application_id)::bigint > 0
  AND sqlc.arg(user_id)::bigint > 0
  AND sqlc.arg(after_id)::bigint >= 0
  AND sqlc.arg(page_size)::integer BETWEEN 1 AND 101
ORDER BY d.id
LIMIT greatest(0, least(sqlc.arg(page_size)::integer, 101));
