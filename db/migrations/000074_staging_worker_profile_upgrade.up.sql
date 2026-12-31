BEGIN;
SET LOCAL lock_timeout='2s';

CREATE TABLE public.staging_worker_profile_upgrades (
    replacement_revision bigint PRIMARY KEY,
    previous_revision bigint NOT NULL,
    application_id bigint NOT NULL,
    generation bigint NOT NULL,
    previous_sha256 bytea NOT NULL CHECK(octet_length(previous_sha256)=32),
    replacement_sha256 bytea NOT NULL CHECK(octet_length(replacement_sha256)=32),
    changed_by name NOT NULL DEFAULT session_user,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK(replacement_revision>previous_revision AND previous_sha256<>replacement_sha256),
    FOREIGN KEY(application_id,generation)
        REFERENCES public.application_runtime_reservations(application_id,generation)
);
REVOKE ALL ON public.staging_worker_profile_upgrades FROM PUBLIC;
CREATE TRIGGER protect_staging_worker_profile_upgrade
    BEFORE INSERT OR UPDATE OR DELETE ON public.staging_worker_profile_upgrades
    FOR EACH ROW EXECUTE FUNCTION public.protect_application_worker_preflight_scope();
CREATE TRIGGER protect_staging_worker_profile_upgrade_history
    BEFORE TRUNCATE ON public.staging_worker_profile_upgrades
    FOR EACH STATEMENT EXECUTE FUNCTION public.protect_application_worker_preflight_scope();

CREATE OR REPLACE FUNCTION public.protect_runtime_capacity_profile_rotation() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF current_user::regrole::oid<>(SELECT relowner FROM pg_class WHERE oid=TG_RELID) THEN
        RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='runtime preparation owner required';
    END IF;
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='immutable runtime preparation evidence';
    END IF;
    IF TG_OP='UPDATE' AND NOT EXISTS (
        SELECT FROM public.staging_worker_profile_upgrades change
        WHERE (change.previous_revision,change.replacement_revision,
               change.previous_sha256,change.replacement_sha256)
            =(OLD.revision,NEW.revision,OLD.policy_sha256,NEW.policy_sha256)
            AND OLD.environment='staging' AND NEW.environment=OLD.environment
            AND (NEW.max_applications,NEW.max_overlap,NEW.max_database_connections,NEW.delivery_database_connections)
                =(OLD.max_applications,OLD.max_overlap,OLD.max_database_connections,OLD.delivery_database_connections)
    ) THEN
        IF OLD.environment<>'staging' OR NEW.environment<>OLD.environment
            OR NEW.revision<=OLD.revision OR NEW.policy_sha256=OLD.policy_sha256 THEN
            RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='invalid staging runtime profile replacement';
        END IF;
        -- Reservations lock the runtime before the profile. Fail fast if a preparer already holds the runtime.
        PERFORM 1 FROM public.notification_runtime
        WHERE singleton AND sealed AND migration_hold FOR UPDATE NOWAIT;
        IF NOT FOUND OR EXISTS (SELECT FROM public.application_runtime_reservations WHERE released_at IS NULL)
            OR EXISTS (SELECT FROM public.applications WHERE status<>'PROVISIONING')
            OR EXISTS (SELECT FROM public.application_onboarding WHERE current_configuration_id IS NOT NULL OR runtime_generation<>0)
            OR EXISTS (SELECT FROM public.application_dispatch_policy
                WHERE dispatch_mode<>'HELD' OR NOT hold_new OR coverage_approved) THEN
            RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='staging runtime profile replacement prerequisites unavailable';
        END IF;
    END IF;
    INSERT INTO public.application_runtime_capacity_profile_history(
        environment,revision,max_applications,max_overlap,max_database_connections,
        delivery_database_connections,policy_sha256
    ) VALUES (
        NEW.environment,NEW.revision,NEW.max_applications,NEW.max_overlap,NEW.max_database_connections,
        NEW.delivery_database_connections,NEW.policy_sha256
    );
    RETURN NEW;
END;
$$;

-- Authorize an image-only profile change before reserving the one replacement.
-- The owner reviews both policy files. The unchanged capacity remains enforced
-- by the allocator and the running generation keeps its previous profile.
CREATE FUNCTION public.upgrade_staging_worker_profile(
    p_app uuid,p_generation bigint,p_revision bigint,p_previous_sha256 bytea,p_replacement_sha256 bytea
) RETURNS bigint LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp SET lock_timeout='2s' AS $$
DECLARE
    runtime public.notification_runtime%ROWTYPE;
    app public.applications%ROWTYPE;
    policy public.application_dispatch_policy%ROWTYPE;
    setup public.application_onboarding%ROWTYPE;
    profile public.application_runtime_capacity_profile%ROWTYPE;
BEGIN
    IF current_user::regrole::oid<>(SELECT relowner FROM pg_class
        WHERE oid='public.staging_worker_profile_upgrades'::regclass)
    THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='staging profile upgrade owner required'; END IF;
    IF (p_generation>0 AND p_revision>0 AND octet_length(p_previous_sha256)=32
        AND octet_length(p_replacement_sha256)=32 AND p_previous_sha256<>p_replacement_sha256) IS NOT TRUE
    THEN RAISE EXCEPTION USING ERRCODE='22023',MESSAGE='invalid staging profile upgrade input'; END IF;
    SELECT * INTO STRICT runtime FROM public.notification_runtime WHERE singleton FOR SHARE;
    SELECT * INTO STRICT app FROM public.applications WHERE public_id=p_app FOR NO KEY UPDATE;
    SELECT * INTO STRICT policy FROM public.application_dispatch_policy WHERE application_id=app.id FOR SHARE;
    SELECT * INTO STRICT setup FROM public.application_onboarding WHERE application_id=app.id FOR UPDATE;
    SELECT * INTO STRICT profile FROM public.application_runtime_capacity_profile WHERE singleton FOR UPDATE;
    IF runtime.sealed OR runtime.migration_hold OR runtime.deployment_hold IS NOT NULL
        OR app.status<>'ACTIVE' OR setup.environment IS DISTINCT FROM 'staging' OR setup.runtime_generation<>p_generation
        OR policy.dispatch_mode<>'FULL' OR policy.hold_new OR NOT policy.coverage_approved
        OR (policy.dispatch_origin_epoch,policy.dispatch_source_epoch)
            IS DISTINCT FROM (runtime.origin_epoch,runtime.source_epoch)
        OR profile.environment<>'staging' OR profile.revision<>p_revision OR profile.policy_sha256<>p_previous_sha256
        OR profile.max_overlap<1 OR profile.max_database_connections<2*profile.delivery_database_connections
        OR EXISTS (SELECT FROM public.applications other WHERE other.id<>app.id AND other.status='ACTIVE')
        OR (SELECT count(*) FROM public.application_runtime_reservations WHERE released_at IS NULL)<>1
        OR NOT EXISTS (SELECT FROM public.application_runtime_reservations r
            WHERE (r.application_id,r.generation,r.configuration_id,r.environment,r.profile_revision)
                =(app.id,p_generation,setup.current_configuration_id,'staging',profile.revision)
                AND r.released_at IS NULL AND (r.origin_epoch,r.source_epoch)=(runtime.origin_epoch,runtime.source_epoch))
    THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='staging profile upgrade prerequisites unavailable'; END IF;
    INSERT INTO public.staging_worker_profile_upgrades
        (replacement_revision,previous_revision,application_id,generation,previous_sha256,replacement_sha256)
    VALUES(p_revision+1,p_revision,app.id,p_generation,p_previous_sha256,p_replacement_sha256);
    UPDATE public.application_runtime_capacity_profile SET revision=p_revision+1,policy_sha256=p_replacement_sha256
    WHERE singleton;
    RETURN p_revision+1;
END;
$$;
REVOKE ALL ON FUNCTION public.upgrade_staging_worker_profile(uuid,bigint,bigint,bytea,bytea) FROM PUBLIC;

COMMIT;
