-- name: GetScopedCampaignID :one
SELECT id FROM notifications
WHERE application_id = sqlc.arg(application_id)::bigint AND id = sqlc.arg(campaign_id)::bigint;

-- name: ListScopedCampaignDeliveries :many
SELECT d.id, d.owner_user_id AS user_id, u.external_id, i.public_id AS installation_id, d.status,
       d.provider_accepted_at AS sent_at, d.observed_delivered_at AS delivered_at,
       d.observed_opened_at AS opened_at, d.terminal_reason AS failure_reason
FROM notification_delivery_intents d
JOIN notifications n ON n.application_id = d.application_id AND n.id = d.notification_id
JOIN mobile_installations i ON i.application_id = d.application_id AND i.id = d.installation_id
JOIN users u ON u.application_id = d.application_id AND u.id = d.owner_user_id
WHERE d.application_id = sqlc.arg(application_id)::bigint
  AND d.notification_id = sqlc.arg(campaign_id)::bigint AND d.id > sqlc.arg(after_id)::uuid
  AND (sqlc.arg(user_id)::bigint = 0 OR d.owner_user_id = sqlc.arg(user_id)::bigint)
  AND (sqlc.arg(status)::text = '' OR d.status = sqlc.arg(status)::text)
ORDER BY d.id
LIMIT greatest(0, least(sqlc.arg(page_size)::integer, 101));

-- name: ListScopedCampaignRecipients :many
SELECT d.owner_user_id AS user_id, u.external_id,
       count(d.provider_accepted_at) AS sent_devices,
       count(*) FILTER (WHERE d.observed_delivered_at IS NOT NULL OR d.observed_opened_at IS NOT NULL) AS received_devices,
       count(*) FILTER (WHERE d.status = 'FAILED') AS failed_devices,
       count(*) FILTER (WHERE d.status = 'PENDING') AS pending_devices,
       coalesce(array_agg(DISTINCT d.terminal_reason ORDER BY d.terminal_reason)
           FILTER (WHERE d.status = 'FAILED' AND d.terminal_reason IS NOT NULL), ARRAY[]::text[])::text[] AS failure_reasons
FROM notification_delivery_intents d
JOIN users u ON u.application_id = d.application_id AND u.id = d.owner_user_id
WHERE d.application_id = sqlc.arg(application_id)::bigint
  AND d.notification_id = sqlc.arg(campaign_id)::bigint
  AND d.owner_user_id > sqlc.arg(after_id)::bigint
  AND (sqlc.arg(search)::text = '' OR strpos(lower(u.external_id), lower(sqlc.arg(search)::text)) > 0)
GROUP BY d.owner_user_id, u.external_id
HAVING CASE sqlc.arg(outcome)::text
    WHEN 'sent' THEN count(d.provider_accepted_at) > 0
    WHEN 'received' THEN bool_or(d.observed_delivered_at IS NOT NULL OR d.observed_opened_at IS NOT NULL)
    WHEN 'failed' THEN bool_or(d.status = 'FAILED')
    WHEN 'pending' THEN bool_or(d.status = 'PENDING')
    ELSE true
END
ORDER BY d.owner_user_id
LIMIT greatest(0, least(sqlc.arg(page_size)::integer, 101));

-- name: ListScopedCampaignReads :many
SELECT r.id, r.user_id, u.external_id, r.read_at
FROM notification_reads r
JOIN notifications n ON n.application_id = r.application_id AND n.id = r.notification_id
JOIN users u ON u.application_id = r.application_id AND u.id = r.user_id
WHERE r.application_id = sqlc.arg(application_id)::bigint
  AND r.notification_id = sqlc.arg(campaign_id)::bigint AND r.id > sqlc.arg(after_id)::bigint
ORDER BY r.id
LIMIT greatest(0, least(sqlc.arg(page_size)::integer, 101));
