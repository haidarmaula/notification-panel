-- name: ListScopedCampaigns :many
SELECT n.id, n.title, n.status, n.updated_at, p.resolved_user_count AS targeted_users
FROM notifications n
LEFT JOIN notification_preparations p ON (p.application_id,p.notification_id,p.origin_epoch,p.source_epoch) =
    (n.application_id,n.id,n.origin_epoch,n.source_epoch)
WHERE n.application_id = sqlc.arg(application_id)::bigint
  AND CASE sqlc.arg(archive)::text
        WHEN 'archived' THEN archived_at IS NOT NULL
        WHEN 'unarchived' THEN archived_at IS NULL
        ELSE archived_at IS NULL OR sqlc.arg(delivery_only)::boolean
      END
  AND (sqlc.arg(search)::text = '' OR strpos(lower(title), lower(sqlc.arg(search)::text)) > 0)
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text)
  AND (NOT sqlc.arg(delivery_only)::boolean OR status IN ('QUEUED', 'PROCESSING', 'COMPLETED', 'FAILED'))
  AND CASE WHEN sqlc.arg(delivery_only)::boolean OR sqlc.arg(newest_first)::boolean
        THEN sqlc.arg(after_id)::bigint = 0 OR id < sqlc.arg(after_id)::bigint
        ELSE id > sqlc.arg(after_id)::bigint END
ORDER BY CASE WHEN sqlc.arg(delivery_only)::boolean OR sqlc.arg(newest_first)::boolean THEN id END DESC, id
LIMIT greatest(0, least(sqlc.arg(page_size)::integer, 101));

-- name: GetScopedCampaign :one
SELECT n.id, n.title, n.body, n.status, n.updated_at, n.template_id, n.template_name, n.image_bytes,
       retry.source_notification_id AS retry_source_id,
       coalesce((
           SELECT jsonb_agg(jsonb_build_object(
               'type', t.target_type,
               'id', CASE t.target_type
                   WHEN 'SEGMENT' THEN t.segment_id::text
                   WHEN 'INDIVIDUAL' THEN t.user_id::text
                   WHEN 'UPLOAD' THEN t.upload_batch_id::text
               END
           ) ORDER BY t.id)
           FROM notification_targets t
           WHERE t.application_id = n.application_id AND t.notification_id = n.id
       ), '[]'::jsonb)::jsonb AS targets
FROM notifications n
LEFT JOIN notification_retries retry ON (retry.application_id,retry.notification_id)=(n.application_id,n.id)
WHERE n.application_id = sqlc.arg(application_id)::bigint
  AND n.id = sqlc.arg(campaign_id)::bigint;

-- name: LockScopedCampaign :one
SELECT status FROM notifications
WHERE application_id = sqlc.arg(application_id)::bigint AND id = sqlc.arg(campaign_id)::bigint
  AND archived_at IS NULL
FOR UPDATE;

-- name: CampaignHasProtectedChildren :one
SELECT (
    EXISTS (SELECT 1 FROM notification_deliveries WHERE notification_id = sqlc.arg(campaign_id)::bigint)
    OR EXISTS (SELECT 1 FROM notification_reads WHERE notification_id = sqlc.arg(campaign_id)::bigint)
    OR EXISTS (
        SELECT 1 FROM notification_targets
        WHERE notification_id = sqlc.arg(campaign_id)::bigint
          AND application_id IS DISTINCT FROM sqlc.arg(application_id)::bigint
    )
)::boolean;

-- name: ReplaceScopedCampaignDraft :execrows
UPDATE notifications
SET title = sqlc.arg(title), body = sqlc.arg(body), template_id = sqlc.narg(template_id),
    template_name = sqlc.narg(template_name), updated_at = now(),
    image_bytes = CASE WHEN sqlc.arg(replace_image)::boolean THEN sqlc.narg(image_bytes)::bytea ELSE image_bytes END
WHERE application_id = sqlc.arg(application_id)::bigint
  AND id = sqlc.arg(campaign_id)::bigint AND status = 'DRAFT';

-- name: ClearScopedCampaignTargets :exec
DELETE FROM notification_targets
WHERE application_id = sqlc.arg(application_id)::bigint AND notification_id = sqlc.arg(campaign_id)::bigint;

-- name: DeleteScopedCampaignDraft :execrows
DELETE FROM notifications
WHERE application_id = sqlc.arg(application_id)::bigint
  AND id = sqlc.arg(campaign_id)::bigint AND status = 'DRAFT';
