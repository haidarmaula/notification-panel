-- name: ListMobileInbox :many
SELECT n.id,n.title,n.body,(n.image_bytes IS NOT NULL)::boolean AS has_image
FROM notifications n
WHERE n.application_id=sqlc.arg(application_id)::bigint
  AND n.archived_at IS NULL
  AND EXISTS (SELECT 1 FROM kaiapps_staging_push k WHERE k.application_id=n.application_id)
  AND (sqlc.narg(before_id)::bigint IS NULL OR n.id<sqlc.narg(before_id)::bigint)
  AND EXISTS (SELECT 1 FROM notification_delivery_intents d
    WHERE (d.application_id,d.notification_id,d.owner_user_id)=(n.application_id,n.id,sqlc.arg(user_id)::bigint))
  AND (n.image_bytes IS NOT NULL OR NOT EXISTS (SELECT 1 FROM notification_targets t
    WHERE (t.application_id,t.notification_id)=(n.application_id,n.id) AND t.target_type='BROADCAST'))
ORDER BY n.id DESC LIMIT 50;

-- name: GetMobileInboxImage :one
SELECT n.id,n.title,n.body,n.image_bytes
FROM notifications n
WHERE n.application_id=sqlc.arg(application_id)::bigint AND n.id=sqlc.arg(notification_id)::bigint
  AND n.archived_at IS NULL
  AND n.image_bytes IS NOT NULL
  AND EXISTS (SELECT 1 FROM kaiapps_staging_push k WHERE k.application_id=n.application_id)
  AND EXISTS (SELECT 1 FROM notification_delivery_intents d
    WHERE (d.application_id,d.notification_id,d.owner_user_id)=(n.application_id,n.id,sqlc.arg(user_id)::bigint));

-- name: GetMobileInboxSignal :one
SELECT n.id,n.title,n.body,n.image_bytes
FROM notification_delivery_intents d
JOIN notifications n ON (n.application_id,n.id)=(d.application_id,d.notification_id)
JOIN mobile_installations i ON (i.application_id,i.id,i.owner_user_id,i.owner_epoch)=
    (d.application_id,d.installation_id,d.owner_user_id,d.owner_epoch)
WHERE d.application_id=sqlc.arg(application_id)::bigint AND d.owner_user_id=sqlc.arg(user_id)::bigint
  AND d.id=sqlc.arg(delivery_id)::uuid AND i.public_id=sqlc.arg(installation_id)::uuid
  AND i.owner_epoch=sqlc.arg(owner_epoch)::bigint
  AND EXISTS (SELECT 1 FROM kaiapps_staging_push k WHERE k.application_id=n.application_id)
  AND (n.image_bytes IS NOT NULL OR NOT EXISTS (SELECT 1 FROM notification_targets t
    WHERE (t.application_id,t.notification_id)=(n.application_id,n.id) AND t.target_type='BROADCAST'));
