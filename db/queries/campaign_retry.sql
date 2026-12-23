-- name: GetCampaignRetry :one
SELECT n.id,n.queued_at,n.deadline_at
FROM notification_retries r
JOIN notifications n ON (n.application_id,n.id)=(r.application_id,r.notification_id)
WHERE r.application_id=sqlc.arg(application_id)::bigint
  AND r.source_notification_id=sqlc.arg(source_id)::bigint;

-- name: CountEligibleCampaignRetryDevices :one
SELECT count(*)::bigint FROM eligible_notification_retry_devices d
JOIN notifications n ON (n.application_id,n.id)=(d.application_id,d.notification_id)
WHERE d.application_id=sqlc.arg(application_id)::bigint
  AND d.notification_id=sqlc.arg(source_id)::bigint
  AND n.archived_at IS NULL
  AND (sqlc.narg(pilot_cohort)::uuid IS NULL OR d.cohort_id=sqlc.narg(pilot_cohort)::uuid);

-- name: CreateCampaignRetryDraft :one
INSERT INTO notifications(application_id,template_name,title,body,payload,priority,image_bytes,created_by)
SELECT application_id,template_name,title,body,payload,priority,image_bytes,sqlc.arg(staff_id)::bigint
FROM notifications
WHERE application_id=sqlc.arg(application_id)::bigint AND id=sqlc.arg(source_id)::bigint
  AND status IN ('COMPLETED','FAILED')
  AND archived_at IS NULL
RETURNING id;

-- name: CreateCampaignRetry :exec
INSERT INTO notification_retries(application_id,source_notification_id,notification_id)
VALUES(sqlc.arg(application_id)::bigint,sqlc.arg(source_id)::bigint,sqlc.arg(retry_id)::bigint);

-- name: FreezeCampaignRetryTargets :execrows
INSERT INTO notification_retry_targets(application_id,notification_id,source_notification_id,source_delivery_id)
SELECT application_id,sqlc.arg(retry_id)::bigint,notification_id,id FROM eligible_notification_retry_devices
WHERE application_id=sqlc.arg(application_id)::bigint AND notification_id=sqlc.arg(source_id)::bigint
  AND (sqlc.narg(pilot_cohort)::uuid IS NULL OR cohort_id=sqlc.narg(pilot_cohort)::uuid);

-- name: IsCampaignRetry :one
SELECT EXISTS (SELECT 1 FROM notification_retries
    WHERE application_id=sqlc.arg(application_id)::bigint AND notification_id=sqlc.arg(retry_id)::bigint);

-- name: InsertCampaignRetryIntents :one
WITH frozen AS MATERIALIZED (
    SELECT t.source_delivery_id,d.owner_user_id
    FROM notification_retry_targets t
    JOIN notification_delivery_intents d ON (d.application_id,d.notification_id,d.id)=
        (t.application_id,t.source_notification_id,t.source_delivery_id)
    WHERE t.application_id=sqlc.arg(application_id)::bigint
      AND t.notification_id=sqlc.arg(retry_id)::bigint
), inserted AS (
    INSERT INTO notification_delivery_intents(application_id,notification_id,installation_id,binding_id,
         owner_user_id,owner_epoch,audience_route_revision)
    SELECT d.application_id,sqlc.arg(retry_id)::bigint,d.installation_id,d.binding_id,
           d.owner_user_id,d.owner_epoch,d.route_revision
    FROM frozen f
    JOIN notification_retries r ON r.application_id=sqlc.arg(application_id)::bigint
        AND r.notification_id=sqlc.arg(retry_id)::bigint
    JOIN eligible_notification_retry_devices d ON (d.application_id,d.notification_id,d.id)=
        (r.application_id,r.source_notification_id,f.source_delivery_id)
    WHERE sqlc.narg(pilot_cohort)::uuid IS NULL OR d.cohort_id=sqlc.narg(pilot_cohort)::uuid
    RETURNING owner_user_id
)
SELECT (SELECT count(DISTINCT owner_user_id) FROM frozen)::bigint AS resolved_users,
       count(DISTINCT owner_user_id)::bigint AS eligible_users,count(*)::bigint AS eligible_devices
FROM inserted;
