BEGIN;

LOCK TABLE public.application_runtime_capacity_profile IN ACCESS EXCLUSIVE MODE;

DO $$
BEGIN
    IF EXISTS (
        SELECT h.environment,h.revision FROM public.application_runtime_capacity_profile_history h
        EXCEPT SELECT p.environment,p.revision FROM public.application_runtime_capacity_profile p
    ) THEN
        RAISE EXCEPTION 'cannot roll back staging runtime profile rotation with historical revisions';
    END IF;
END;
$$;

ALTER TABLE public.application_runtime_executor_scopes
    DROP CONSTRAINT runtime_executor_scope_profile_history_fk,
    DROP CONSTRAINT runtime_executor_scope_profile_unique,
    ADD CONSTRAINT application_runtime_executor_scopes_application_id_key UNIQUE (application_id),
    ADD CONSTRAINT application_runtime_executor__environment_profile_revision_fkey FOREIGN KEY (environment,profile_revision)
        REFERENCES public.application_runtime_capacity_profile(environment,revision);
ALTER TABLE public.application_runtime_reservations
    DROP CONSTRAINT runtime_reservation_profile_history_fk,
    ADD CONSTRAINT application_runtime_reservati_environment_profile_revision_fkey FOREIGN KEY (environment,profile_revision)
        REFERENCES public.application_runtime_capacity_profile(environment,revision);
ALTER TABLE public.application_worker_preflight_scopes
    DROP CONSTRAINT worker_preflight_profile_history_fk,
    ADD CONSTRAINT application_worker_preflight__environment_profile_revision_fkey FOREIGN KEY (environment,profile_revision)
        REFERENCES public.application_runtime_capacity_profile(environment,revision);

DROP TRIGGER protect_runtime_capacity_profile ON public.application_runtime_capacity_profile;
CREATE TRIGGER protect_runtime_capacity_profile
    BEFORE INSERT OR UPDATE OR DELETE ON public.application_runtime_capacity_profile
    FOR EACH ROW EXECUTE FUNCTION public.protect_application_runtime_preparation();
DROP FUNCTION public.protect_runtime_capacity_profile_rotation();
DROP TABLE public.application_runtime_capacity_profile_history;
DROP FUNCTION public.protect_runtime_capacity_profile_history();

COMMIT;
