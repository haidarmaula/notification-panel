CREATE FUNCTION public.lock_delivery_generation(p_app bigint,p_generation bigint,p_instance uuid)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp SET lock_timeout='2s' AS $$
DECLARE setup public.application_onboarding%ROWTYPE;
BEGIN
    IF NOT EXISTS (SELECT FROM public.application_worker_preflight_scopes scope
        WHERE scope.application_id=p_app AND scope.generation=p_generation
            AND scope.worker_role=session_user::regrole::oid)
    THEN RETURN false; END IF;

    -- Callers already lock notification_runtime and applications in this order.
    -- Taking the onboarding lock keeps the generation stable until ledger commit.
    SELECT * INTO setup FROM public.application_onboarding WHERE application_id=p_app FOR SHARE;
    IF NOT FOUND OR setup.runtime_generation<>p_generation THEN RETURN false; END IF;

    RETURN EXISTS (SELECT FROM public.application_worker_preflight_scopes scope
        JOIN public.application_runtime_acknowledgements ack
            ON ack.application_id=scope.application_id AND ack.generation=scope.generation
            AND ack.configuration_id=scope.configuration_id AND ack.profile_revision=scope.profile_revision
            AND ack.policy_sha256=scope.delivery_policy_sha256
        JOIN public.notification_runtime runtime ON runtime.singleton
            AND ack.origin_epoch=runtime.origin_epoch AND ack.source_epoch=runtime.source_epoch
        WHERE scope.application_id=p_app AND scope.generation=p_generation
            AND scope.worker_role=session_user::regrole::oid
            AND scope.configuration_id=setup.current_configuration_id
            AND ack.component='DELIVERY' AND ack.executor_id=p_instance
            AND ack.lease_expires_at>clock_timestamp());
END;
$$;
REVOKE ALL ON FUNCTION public.lock_delivery_generation(bigint,bigint,uuid) FROM PUBLIC;
