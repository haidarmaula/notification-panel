CREATE TABLE public.application_delivery_generation_fences (
    application_id bigint NOT NULL,
    generation bigint NOT NULL,
    instance_id uuid NOT NULL,
    PRIMARY KEY(application_id,generation),
    FOREIGN KEY(application_id,generation)
        REFERENCES public.application_runtime_reservations(application_id,generation)
);

REVOKE ALL ON public.application_delivery_generation_fences FROM PUBLIC;

CREATE FUNCTION public.register_delivery_generation_fence(p_app uuid,p_generation bigint,p_instance uuid)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp SET lock_timeout='2s' AS $$
BEGIN
    INSERT INTO public.application_delivery_generation_fences(application_id,generation,instance_id)
    SELECT a.id,w.generation,ack.executor_id
    FROM public.applications a
    JOIN public.application_worker_preflight_scopes w ON w.application_id=a.id
    JOIN public.application_runtime_acknowledgements ack ON
        (ack.application_id,ack.generation,ack.configuration_id,ack.profile_revision,ack.policy_sha256)
        =(w.application_id,w.generation,w.configuration_id,w.profile_revision,w.delivery_policy_sha256)
    WHERE a.public_id=p_app AND w.generation=p_generation
        AND w.worker_role=session_user::regrole::oid
        AND ack.component='DELIVERY' AND ack.executor_id=p_instance
        AND ack.lease_expires_at>clock_timestamp()
    ON CONFLICT(application_id,generation) DO UPDATE SET instance_id=EXCLUDED.instance_id;
    RETURN FOUND;
END;
$$;
REVOKE ALL ON FUNCTION public.register_delivery_generation_fence(uuid,bigint,uuid) FROM PUBLIC;

CREATE TABLE public.kaiapps_ios_runtime_activations (
    application_id bigint NOT NULL,
    generation bigint NOT NULL,
    previous_generation bigint NOT NULL,
    android_route text NOT NULL,
    ios_route text NOT NULL,
    server_sha256 bytea NOT NULL CHECK(octet_length(server_sha256)=32),
    delivery_sha256 bytea NOT NULL CHECK(octet_length(delivery_sha256)=32),
    activated_by name NOT NULL DEFAULT session_user,
    activated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(application_id,generation),
    FOREIGN KEY(application_id,generation)
        REFERENCES public.application_runtime_reservations(application_id,generation),
    FOREIGN KEY(application_id,previous_generation)
        REFERENCES public.application_runtime_reservations(application_id,generation)
);
REVOKE ALL ON public.kaiapps_ios_runtime_activations FROM PUBLIC;
CREATE TRIGGER protect_kaiapps_ios_runtime_activation
    BEFORE INSERT OR UPDATE OR DELETE ON public.kaiapps_ios_runtime_activations
    FOR EACH ROW EXECUTE FUNCTION public.protect_application_worker_preflight_scope();
CREATE TRIGGER protect_kaiapps_ios_runtime_activation_history
    BEFORE TRUNCATE ON public.kaiapps_ios_runtime_activations
    FOR EACH STATEMENT EXECUTE FUNCTION public.protect_application_worker_preflight_scope();

CREATE FUNCTION public.delivery_generation_replaced(p_app uuid,p_generation bigint,p_instance uuid)
RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT EXISTS (
        SELECT FROM public.kaiapps_ios_runtime_activations change
        JOIN public.applications a ON a.id=change.application_id
        JOIN public.application_onboarding setup ON setup.application_id=a.id
        JOIN public.application_dispatch_policy policy ON policy.application_id=a.id
        JOIN public.application_worker_preflight_scopes w
            ON (w.application_id,w.generation)=(change.application_id,change.previous_generation)
        JOIN public.application_delivery_generation_fences fence
            ON (fence.application_id,fence.generation)=(w.application_id,w.generation)
        JOIN public.notification_runtime runtime ON runtime.singleton
        WHERE a.public_id=p_app AND a.status='ACTIVE' AND change.generation=setup.runtime_generation
            AND setup.current_configuration_id=w.configuration_id AND w.generation=p_generation
            AND w.worker_role=session_user::regrole::oid AND fence.instance_id=p_instance
            AND NOT runtime.sealed AND NOT runtime.migration_hold AND runtime.deployment_hold IS NULL
            AND policy.dispatch_mode='FULL' AND NOT policy.hold_new
            AND (policy.dispatch_origin_epoch,policy.dispatch_source_epoch)=(runtime.origin_epoch,runtime.source_epoch)
    )
$$;
REVOKE ALL ON FUNCTION public.delivery_generation_replaced(uuid,bigint,uuid) FROM PUBLIC;

-- This owner-only transition adds a route to an already FULL staging app.
-- The caller reviews the exact digests for Android compatibility and keeps
-- both backends available. The previous reservation retains its capacity
-- until the existing executor reconciles and releases the stopped allocation.
CREATE FUNCTION public.activate_kaiapps_ios_runtime(
    p_app uuid,p_previous bigint,p_candidate bigint,p_setup_revision bigint,
    p_android_route text,p_ios_route text,p_server_sha256 bytea,p_delivery_sha256 bytea
) RETURNS bigint LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp SET lock_timeout='2s' AS $$
DECLARE
    runtime public.notification_runtime%ROWTYPE;
    app public.applications%ROWTYPE;
    setup public.application_onboarding%ROWTYPE;
    policy public.application_dispatch_policy%ROWTYPE;
    routes public.kaiapps_staging_push%ROWTYPE;
    previous public.application_runtime_reservations%ROWTYPE;
BEGIN
    IF current_user::regrole::oid<>(SELECT relowner FROM pg_class
        WHERE oid='public.kaiapps_ios_runtime_activations'::regclass)
    THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='staging activation owner required'; END IF;
    IF (p_previous>0 AND p_candidate>p_previous AND p_setup_revision>0
        AND p_ios_route COLLATE "C" ~ '^[a-z0-9][a-z0-9_-]{0,79}$'
        AND p_android_route<>p_ios_route
        AND octet_length(p_server_sha256)=32 AND octet_length(p_delivery_sha256)=32) IS NOT TRUE
    THEN RAISE EXCEPTION USING ERRCODE='22023',MESSAGE='invalid staging activation input'; END IF;

    SELECT * INTO STRICT runtime FROM public.notification_runtime WHERE singleton FOR SHARE;
    SELECT * INTO STRICT app FROM public.applications WHERE public_id=p_app FOR NO KEY UPDATE;
    SELECT * INTO STRICT policy FROM public.application_dispatch_policy WHERE application_id=app.id FOR SHARE;
    SELECT * INTO STRICT setup FROM public.application_onboarding WHERE application_id=app.id FOR UPDATE;
    SELECT * INTO STRICT routes FROM public.kaiapps_staging_push WHERE application_id=app.id FOR UPDATE;
    SELECT * INTO STRICT previous FROM public.application_runtime_reservations
        WHERE application_id=app.id AND generation=p_previous FOR SHARE;

    IF runtime.sealed OR runtime.migration_hold OR runtime.deployment_hold IS NOT NULL
        OR app.status<>'ACTIVE' OR setup.environment IS DISTINCT FROM 'staging'
        OR policy.dispatch_mode<>'FULL' OR policy.hold_new OR NOT policy.coverage_approved
        OR (policy.dispatch_origin_epoch,policy.dispatch_source_epoch)
            IS DISTINCT FROM (runtime.origin_epoch,runtime.source_epoch)
        OR (routes.origin_epoch,routes.source_epoch) IS DISTINCT FROM (runtime.origin_epoch,runtime.source_epoch)
        OR routes.android_route IS DISTINCT FROM p_android_route OR routes.ios_route IS NOT NULL
        OR (setup.runtime_generation,setup.revision) IS DISTINCT FROM (p_previous,p_setup_revision)
        OR setup.current_configuration_id IS DISTINCT FROM previous.configuration_id
        OR setup.candidate_configuration_id IS DISTINCT FROM previous.configuration_id
        OR previous.environment<>'staging' OR previous.released_at IS NOT NULL
        OR (previous.origin_epoch,previous.source_epoch) IS DISTINCT FROM (runtime.origin_epoch,runtime.source_epoch)
        OR NOT public.onboarding_runtime_prepared(app.id,p_candidate,previous.configuration_id)
        OR EXISTS (SELECT FROM public.application_runtime_reservations candidate
            WHERE (candidate.application_id,candidate.generation)=(app.id,p_candidate)
                AND candidate.profile_revision<>previous.profile_revision)
        OR 2<>(SELECT count(*) FROM public.application_runtime_component_scopes old
            JOIN public.application_runtime_component_scopes candidate
                USING(application_id,component,login_role,policy_sha256)
            WHERE old.application_id=app.id AND old.generation=p_previous AND candidate.generation=p_candidate
                AND old.component IN ('ADMISSION','SCHEDULER'))
        OR 2<>(SELECT count(*) FROM public.application_runtime_component_scopes candidate
            WHERE candidate.application_id=app.id AND candidate.generation=p_candidate
                AND (candidate.component,candidate.policy_sha256) IN
                    (('SERVER',p_server_sha256),('DELIVERY',p_delivery_sha256)))
        OR 4<>(SELECT count(*) FROM public.application_runtime_acknowledgements ack
            WHERE ack.application_id=app.id AND ack.generation=p_candidate
                AND ack.lease_expires_at>clock_timestamp()+interval '3 seconds')
        OR 2<>(SELECT count(*) FROM public.application_delivery_generation_fences fence
            JOIN public.application_runtime_acknowledgements ack ON
                (ack.application_id,ack.generation,ack.executor_id)
                =(fence.application_id,fence.generation,fence.instance_id)
            WHERE fence.application_id=app.id AND fence.generation IN (p_previous,p_candidate)
                AND ack.component='DELIVERY' AND ack.lease_expires_at>clock_timestamp()+interval '3 seconds')
    THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='staging activation prerequisites unavailable'; END IF;

    UPDATE public.application_onboarding
    SET runtime_generation=p_candidate,candidate_configuration_id=NULL,
        revision=revision+1,updated_at=clock_timestamp()
    WHERE application_id=app.id;
    UPDATE public.kaiapps_staging_push SET ios_route=p_ios_route WHERE application_id=app.id;
    INSERT INTO public.kaiapps_ios_runtime_activations
        (application_id,generation,previous_generation,android_route,ios_route,server_sha256,delivery_sha256)
    VALUES(app.id,p_candidate,p_previous,p_android_route,p_ios_route,p_server_sha256,p_delivery_sha256);
    RETURN p_candidate;
END;
$$;
REVOKE ALL ON FUNCTION public.activate_kaiapps_ios_runtime(uuid,bigint,bigint,bigint,text,text,bytea,bytea) FROM PUBLIC;
