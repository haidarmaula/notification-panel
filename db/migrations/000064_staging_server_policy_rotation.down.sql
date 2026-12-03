BEGIN;

LOCK TABLE public.application_runtime_component_scopes IN ACCESS EXCLUSIVE MODE;
LOCK TABLE public.application_server_policy_rotations IN ACCESS EXCLUSIVE MODE;
DO $$
BEGIN
    IF EXISTS (SELECT FROM public.application_server_policy_rotations) THEN
        RAISE EXCEPTION 'Cannot remove retained server policy rotation evidence';
    END IF;
END;
$$;

DROP TRIGGER guard_staging_server_policy_rotation ON public.application_runtime_component_scopes;
DROP TRIGGER protect_runtime_component_scope ON public.application_runtime_component_scopes;
CREATE TRIGGER protect_runtime_component_scope BEFORE INSERT OR UPDATE OR DELETE ON public.application_runtime_component_scopes
    FOR EACH ROW EXECUTE FUNCTION public.protect_application_worker_preflight_scope();
DROP FUNCTION public.guard_staging_server_policy_rotation();
DROP TABLE public.application_server_policy_rotations;

COMMIT;
