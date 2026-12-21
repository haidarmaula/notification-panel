-- name: ListCampaignReport :many
WITH selected AS MATERIALIZED (
    SELECT id, title, status, queued_at, application_id, origin_epoch, source_epoch
    FROM notifications
    WHERE application_id = sqlc.arg(application_id)::bigint
      AND queued_at >= sqlc.arg(start_at)::timestamptz
      AND queued_at < sqlc.arg(end_before)::timestamptz
    ORDER BY queued_at DESC, id DESC
    LIMIT sqlc.arg(row_limit)::integer
)
SELECT n.id, n.title, n.status, n.queued_at,
       (p.notification_id IS NOT NULL)::boolean AS snapshot_complete,
       coalesce(p.resolved_user_count,0)::bigint AS targeted_users,
       coalesce(p.eligible_device_count,0)::bigint AS targeted_devices,
       count(d.id) AS ledger_devices,
       count(DISTINCT d.owner_user_id) FILTER (
           WHERE d.observed_delivered_at IS NOT NULL OR d.observed_opened_at IS NOT NULL
       ) AS received_users,
       count(DISTINCT d.owner_user_id) FILTER (WHERE d.observed_opened_at IS NOT NULL) AS opened_users,
       count(d.id) FILTER (WHERE d.status = 'FAILED') AS failed_devices
FROM selected n
LEFT JOIN notification_preparations p ON (p.application_id,p.notification_id) = (n.application_id,n.id)
    AND (p.origin_epoch,p.source_epoch) = (n.origin_epoch,n.source_epoch)
LEFT JOIN notification_delivery_intents d ON (d.application_id,d.notification_id) = (p.application_id,p.notification_id)
GROUP BY n.id, n.title, n.status, n.queued_at, p.notification_id, p.resolved_user_count, p.eligible_device_count
ORDER BY n.queued_at DESC, n.id DESC;
