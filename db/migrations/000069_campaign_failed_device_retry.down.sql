BEGIN;

DO $$
DECLARE
    worker_role name;
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='hello_server') THEN
        REVOKE INSERT (payload,priority) ON public.notifications FROM hello_server;
    END IF;
    FOR worker_role IN SELECT rolname FROM pg_roles WHERE rolname IN ('hello_scheduler','hello_admission') LOOP
        EXECUTE format('REVOKE SELECT (application_id,owner_user_id) ON public.notification_delivery_intents FROM %I',worker_role);
    END LOOP;
END;
$$;

DROP VIEW eligible_notification_retry_devices;
DROP TABLE notification_retry_targets;
DROP TABLE notification_retries;

COMMIT;
