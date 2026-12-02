BEGIN;

LOCK TABLE public.application_runtime_capacity_profile IN ACCESS EXCLUSIVE MODE;

CREATE TABLE public.application_runtime_capacity_profile_history (
    environment text NOT NULL,
    revision bigint NOT NULL,
    max_applications integer NOT NULL,
    max_overlap integer NOT NULL,
    max_database_connections integer NOT NULL,
    delivery_database_connections integer NOT NULL,
    policy_sha256 bytea NOT NULL,
    PRIMARY KEY (environment, revision)
);
REVOKE ALL ON public.application_runtime_capacity_profile_history FROM PUBLIC;

INSERT INTO public.application_runtime_capacity_profile_history
SELECT environment,revision,max_applications,max_overlap,max_database_connections,
    delivery_database_connections,policy_sha256
FROM public.application_runtime_capacity_profile;

CREATE FUNCTION public.protect_runtime_capacity_profile_history() RETURNS trigger
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF current_user::regrole::oid<>(SELECT relowner FROM pg_class WHERE oid=TG_RELID) THEN
        RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='runtime preparation owner required';
    END IF;
    IF TG_OP='INSERT' THEN RETURN NEW; END IF;
    RAISE EXCEPTION USING ERRCODE='23514',MESSAGE='immutable runtime profile history';
END;
$$;
REVOKE ALL ON FUNCTION public.protect_runtime_capacity_profile_history() FROM PUBLIC;
CREATE TRIGGER protect_runtime_capacity_profile_history
    BEFORE INSERT OR UPDATE OR DELETE ON public.application_runtime_capacity_profile_history
    FOR EACH ROW EXECUTE FUNCTION public.protect_runtime_capacity_profile_history();
CREATE TRIGGER protect_runtime_capacity_profile_history_truncate
    BEFORE TRUNCATE ON public.application_runtime_capacity_profile_history
    FOR EACH STATEMENT EXECUTE FUNCTION public.protect_runtime_capacity_profile_history();

ALTER TABLE public.application_runtime_executor_scopes
    DROP CONSTRAINT application_runtime_executor__environment_profile_revision_fkey,
    DROP CONSTRAINT application_runtime_executor_scopes_application_id_key,
    ADD CONSTRAINT runtime_executor_scope_profile_unique UNIQUE (application_id,environment,profile_revision),
    ADD CONSTRAINT runtime_executor_scope_profile_history_fk FOREIGN KEY (environment,profile_revision)
        REFERENCES public.application_runtime_capacity_profile_history(environment,revision);
ALTER TABLE public.application_runtime_reservations
    DROP CONSTRAINT application_runtime_reservati_environment_profile_revision_fkey,
    ADD CONSTRAINT runtime_reservation_profile_history_fk FOREIGN KEY (environment,profile_revision)
        REFERENCES public.application_runtime_capacity_profile_history(environment,revision);
ALTER TABLE public.application_worker_preflight_scopes
    DROP CONSTRAINT application_worker_preflight__environment_profile_revision_fkey,
    ADD CONSTRAINT worker_preflight_profile_history_fk FOREIGN KEY (environment,profile_revision)
        REFERENCES public.application_runtime_capacity_profile_history(environment,revision);

CREATE FUNCTION public.protect_runtime_capacity_profile_rotation() RETURNS trigger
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
REVOKE ALL ON FUNCTION public.protect_runtime_capacity_profile_rotation() FROM PUBLIC;

DROP TRIGGER protect_runtime_capacity_profile ON public.application_runtime_capacity_profile;
CREATE TRIGGER protect_runtime_capacity_profile
    BEFORE INSERT OR UPDATE OR DELETE ON public.application_runtime_capacity_profile
    FOR EACH ROW EXECUTE FUNCTION public.protect_runtime_capacity_profile_rotation();

COMMIT;
