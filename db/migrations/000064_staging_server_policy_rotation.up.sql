BEGIN;

CREATE TABLE public.application_server_policy_rotations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    application_id bigint NOT NULL,
    generation bigint NOT NULL,
    server_login oid NOT NULL,
    previous_sha256 bytea NOT NULL CHECK (octet_length(previous_sha256)=32),
    replacement_sha256 bytea NOT NULL CHECK (octet_length(replacement_sha256)=32),
    origin_epoch uuid NOT NULL,
    source_epoch uuid NOT NULL,
    rotated_by name NOT NULL DEFAULT session_user,
    rotated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK (previous_sha256<>replacement_sha256),
    FOREIGN KEY (application_id,generation)
        REFERENCES public.application_runtime_reservations(application_id,generation)
);
REVOKE ALL ON public.application_server_policy_rotations FROM PUBLIC;
CREATE TRIGGER protect_server_policy_rotation
    BEFORE INSERT OR UPDATE OR DELETE ON public.application_server_policy_rotations
    FOR EACH ROW EXECUTE FUNCTION public.protect_application_worker_preflight_scope();
CREATE TRIGGER protect_server_policy_rotation_history
    BEFORE TRUNCATE ON public.application_server_policy_rotations
    FOR EACH STATEMENT EXECUTE FUNCTION public.protect_application_worker_preflight_scope();

CREATE FUNCTION public.guard_staging_server_policy_rotation() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    runtime public.notification_runtime%ROWTYPE;
BEGIN
    IF current_user::regrole::oid<>(SELECT relowner FROM pg_class WHERE oid=TG_RELID) THEN
        RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='runtime preparation owner required';
    END IF;
    IF OLD.component<>'SERVER'
        OR (to_jsonb(OLD)-'policy_sha256') IS DISTINCT FROM (to_jsonb(NEW)-'policy_sha256')
        OR OLD.policy_sha256=NEW.policy_sha256 THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='immutable runtime preparation evidence';
    END IF;

    SELECT * INTO STRICT runtime FROM public.notification_runtime WHERE singleton FOR UPDATE;
    IF runtime.sealed OR runtime.migration_hold OR runtime.deployment_hold IS NOT NULL
        OR NOT EXISTS (
            SELECT FROM public.application_runtime_reservations r
            JOIN public.applications a ON a.id=r.application_id AND a.status='ACTIVE'
            JOIN public.application_onboarding o ON o.application_id=a.id
            JOIN public.application_dispatch_policy p ON p.application_id=a.id
            WHERE (r.application_id,r.generation)=(OLD.application_id,OLD.generation)
                AND r.released_at IS NULL AND r.environment='staging' AND o.environment=r.environment
                AND (r.origin_epoch,r.source_epoch)=(runtime.origin_epoch,runtime.source_epoch)
                AND (o.runtime_generation,o.current_configuration_id)=(r.generation,r.configuration_id)
                AND p.dispatch_mode='HELD' AND p.hold_new
        )
        OR EXISTS (
            SELECT FROM public.application_runtime_reservations r WHERE r.released_at IS NULL
                AND (r.application_id,r.generation)<>(OLD.application_id,OLD.generation)
        )
        OR EXISTS (SELECT FROM public.notifications WHERE status IN ('QUEUED','PROCESSING'))
        OR EXISTS (SELECT FROM public.notification_delivery_intents WHERE status='PENDING')
        OR EXISTS (SELECT FROM public.notification_send_outbox)
        OR EXISTS (
            SELECT FROM public.application_runtime_acknowledgements ack
            WHERE (ack.application_id,ack.generation,ack.component)=(OLD.application_id,OLD.generation,'SERVER')
                AND (ack.lease_expires_at>clock_timestamp() OR ack.policy_sha256<>OLD.policy_sha256)
        ) THEN
        RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='staging server policy rotation prerequisites unavailable';
    END IF;

    -- A new digest cannot renew an expired acknowledgement owned by the previous policy.
    DELETE FROM public.application_runtime_acknowledgements
    WHERE (application_id,generation,component)=(OLD.application_id,OLD.generation,'SERVER');
    INSERT INTO public.application_server_policy_rotations (
        application_id,generation,server_login,previous_sha256,replacement_sha256,origin_epoch,source_epoch
    ) VALUES (
        OLD.application_id,OLD.generation,OLD.login_role,OLD.policy_sha256,NEW.policy_sha256,
        runtime.origin_epoch,runtime.source_epoch
    );
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION public.guard_staging_server_policy_rotation() FROM PUBLIC;

DROP TRIGGER protect_runtime_component_scope ON public.application_runtime_component_scopes;
CREATE TRIGGER protect_runtime_component_scope BEFORE INSERT OR DELETE ON public.application_runtime_component_scopes
    FOR EACH ROW EXECUTE FUNCTION public.protect_application_worker_preflight_scope();
CREATE TRIGGER guard_staging_server_policy_rotation BEFORE UPDATE ON public.application_runtime_component_scopes
    FOR EACH ROW EXECUTE FUNCTION public.guard_staging_server_policy_rotation();

COMMIT;
