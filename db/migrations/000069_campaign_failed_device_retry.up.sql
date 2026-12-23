BEGIN;

CREATE TABLE notification_retries (
    application_id BIGINT NOT NULL,
    source_notification_id BIGINT NOT NULL,
    notification_id BIGINT NOT NULL,
    PRIMARY KEY (application_id,source_notification_id),
    UNIQUE (application_id,notification_id),
    UNIQUE (application_id,notification_id,source_notification_id),
    CHECK (notification_id <> source_notification_id),
    FOREIGN KEY (application_id,source_notification_id) REFERENCES notifications(application_id,id),
    FOREIGN KEY (application_id,notification_id) REFERENCES notifications(application_id,id)
);

CREATE TABLE notification_retry_targets (
    application_id BIGINT NOT NULL,
    notification_id BIGINT NOT NULL,
    source_notification_id BIGINT NOT NULL,
    source_delivery_id UUID NOT NULL,
    PRIMARY KEY (application_id,notification_id,source_delivery_id),
    FOREIGN KEY (application_id,notification_id,source_notification_id)
        REFERENCES notification_retries(application_id,notification_id,source_notification_id),
    FOREIGN KEY (application_id,source_notification_id,source_delivery_id)
        REFERENCES notification_delivery_intents(application_id,notification_id,id)
);

CREATE VIEW eligible_notification_retry_devices AS
SELECT d.application_id,d.notification_id,d.id,d.installation_id,d.binding_id,
       d.owner_user_id,d.owner_epoch,r.revision AS route_revision,r.cohort_id
FROM notification_delivery_intents d
JOIN notifications n ON (n.application_id,n.id)=(d.application_id,d.notification_id)
JOIN notification_preparations p ON (p.application_id,p.notification_id)=(n.application_id,n.id)
    AND (p.origin_epoch,p.source_epoch)=(n.origin_epoch,n.source_epoch)
JOIN notification_runtime runtime ON runtime.singleton
    AND (runtime.origin_epoch,runtime.source_epoch)=(n.origin_epoch,n.source_epoch)
JOIN users u ON (u.application_id,u.id)=(d.application_id,d.owner_user_id) AND u.status='ACTIVE'
JOIN installation_bindings b ON (b.application_id,b.id)=(d.application_id,d.binding_id)
    AND b.retired_at IS NULL
JOIN mobile_installations i ON (i.application_id,i.id,i.owner_user_id,i.owner_epoch)=
    (d.application_id,d.installation_id,d.owner_user_id,d.owner_epoch)
JOIN current_binding_routes r ON (r.application_id,r.binding_id)=(d.application_id,d.binding_id)
    AND r.destination='FCM_ACTIVE'
    AND (r.origin_epoch,r.source_epoch)=(runtime.origin_epoch,runtime.source_epoch)
WHERE n.status IN ('COMPLETED','FAILED')
  AND d.status='FAILED'
  AND d.provider_accepted_at IS NULL
  AND d.observed_delivered_at IS NULL
  AND d.observed_opened_at IS NULL
  AND (d.attempt_id IS NULL OR (d.attempt_resolved_at IS NOT NULL
       AND d.last_result_disposition IN ('rejected','not_submitted')));

REVOKE ALL ON notification_retries, notification_retry_targets, eligible_notification_retry_devices FROM PUBLIC;
DO $$
DECLARE
    worker_role name;
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='hello_server') THEN
        GRANT SELECT, INSERT ON public.notification_retries TO hello_server;
        GRANT INSERT ON public.notification_retry_targets TO hello_server;
        GRANT SELECT ON public.eligible_notification_retry_devices TO hello_server;
        GRANT INSERT (payload,priority) ON public.notifications TO hello_server;
    END IF;
    FOR worker_role IN SELECT rolname FROM pg_roles WHERE rolname IN ('hello_scheduler','hello_admission') LOOP
        EXECUTE format('GRANT SELECT ON public.notification_retries, public.notification_retry_targets, public.eligible_notification_retry_devices TO %I',worker_role);
        EXECUTE format('GRANT SELECT (application_id,owner_user_id) ON public.notification_delivery_intents TO %I',worker_role);
    END LOOP;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='hello_delivery') THEN
        GRANT SELECT ON public.notification_retry_targets TO hello_delivery;
    END IF;
END;
$$;

COMMIT;
