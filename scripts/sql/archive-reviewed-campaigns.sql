-- Run as the schema owner after deploying archive-aware readers and writers.
-- Required psql variables are app_uuid, through_campaign_id and expected_count.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL lock_timeout = '3s';
SET LOCAL statement_timeout = '10s';

CREATE TEMP TABLE archive_request ON COMMIT DROP AS
SELECT :'app_uuid'::uuid AS public_id, :'through_campaign_id'::bigint AS through_id,
       :'expected_count'::bigint AS expected_count;

DO $$
DECLARE
    request archive_request%ROWTYPE;
    app_id bigint;
    archived_count bigint;
BEGIN
    SELECT * INTO STRICT request FROM archive_request;
    IF request.expected_count <= 0 OR request.through_id <= 0
       OR NOT EXISTS (SELECT FROM schema_migrations WHERE version >= 70 AND NOT dirty)
    THEN
        RAISE EXCEPTION 'Archive requires a reviewed campaign range and a clean compatible schema';
    END IF;

    PERFORM singleton FROM notification_runtime
    WHERE singleton AND NOT sealed AND NOT migration_hold FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Archive requires the active notification runtime';
    END IF;

    SELECT id INTO STRICT app_id FROM applications
    WHERE public_id=request.public_id AND status='ACTIVE' FOR UPDATE;
    PERFORM id FROM notifications
    WHERE application_id=app_id AND id<=request.through_id ORDER BY id FOR UPDATE;

    IF (SELECT count(*) FROM notifications WHERE application_id=app_id AND id<=request.through_id)
       <> request.expected_count THEN
        RAISE EXCEPTION 'Campaign count changed since archive review';
    END IF;

    IF EXISTS (SELECT FROM notifications WHERE application_id=app_id AND id<=request.through_id
               AND (status NOT IN ('DRAFT','COMPLETED','FAILED','CANCELLED') OR lease_until>clock_timestamp()))
       OR EXISTS (SELECT FROM notification_delivery_intents WHERE application_id=app_id
                  AND notification_id<=request.through_id AND status='PENDING')
       OR EXISTS (SELECT FROM notification_send_outbox WHERE application_id=app_id
                  AND notification_id<=request.through_id)
       OR EXISTS (SELECT FROM notification_update_outbox WHERE application_id=app_id
                  AND notification_id<=request.through_id)
    THEN
        RAISE EXCEPTION 'Campaign range still has active or unpublished work';
    END IF;

    UPDATE notifications SET archived_at=statement_timestamp()
    WHERE application_id=app_id AND id<=request.through_id AND archived_at IS NULL;
    GET DIAGNOSTICS archived_count=ROW_COUNT;
    RAISE NOTICE 'Newly archived campaigns: %', archived_count;
END $$;
COMMIT;
