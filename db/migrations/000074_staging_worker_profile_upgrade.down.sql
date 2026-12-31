BEGIN;
SET LOCAL lock_timeout='2s';
DO $$
BEGIN
    IF EXISTS (SELECT FROM public.staging_worker_profile_upgrades) THEN
        RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='staging worker profile upgrade history must be retained';
    END IF;
END;
$$;
DROP FUNCTION public.upgrade_staging_worker_profile(uuid,bigint,bigint,bytea,bytea);
CREATE OR REPLACE FUNCTION public.protect_runtime_capacity_profile_rotation() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF current_user::regrole::oid<>(SELECT relowner FROM pg_class WHERE oid=TG_RELID) THEN
        RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='runtime preparation owner required';
    END IF;
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='immutable runtime preparation evidence';
    END IF;
    IF TG_OP='UPDATE' THEN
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
DROP TABLE public.staging_worker_profile_upgrades;
COMMIT;
