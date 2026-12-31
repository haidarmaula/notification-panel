BEGIN;
SET LOCAL lock_timeout='2s';

CREATE TABLE public.staging_legacy_delivery_handoffs (
    application_id bigint PRIMARY KEY REFERENCES public.applications(id),
    previous_generation bigint NOT NULL,
    replacement_generation bigint NOT NULL,
    previous_worker oid NOT NULL,
    activated_by name NOT NULL DEFAULT session_user,
    activated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY(application_id,previous_generation)
        REFERENCES public.application_runtime_reservations(application_id,generation),
    FOREIGN KEY(application_id,replacement_generation)
        REFERENCES public.application_runtime_reservations(application_id,generation)
);
REVOKE ALL ON public.staging_legacy_delivery_handoffs FROM PUBLIC;
CREATE TRIGGER protect_staging_legacy_delivery_handoff
    BEFORE INSERT OR UPDATE OR DELETE ON public.staging_legacy_delivery_handoffs
    FOR EACH ROW EXECUTE FUNCTION public.protect_application_worker_preflight_scope();
CREATE TRIGGER protect_staging_legacy_delivery_handoff_history
    BEFORE TRUNCATE ON public.staging_legacy_delivery_handoffs
    FOR EACH STATEMENT EXECUTE FUNCTION public.protect_application_worker_preflight_scope();

CREATE FUNCTION public.reject_replaced_legacy_delivery_work() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF EXISTS (SELECT FROM public.staging_legacy_delivery_handoffs h
        WHERE h.application_id=NEW.application_id AND h.previous_worker=session_user::regrole::oid)
    THEN RETURN NULL; END IF;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION public.reject_replaced_legacy_delivery_work() FROM PUBLIC;
CREATE TRIGGER reject_replaced_legacy_delivery_claim
    BEFORE UPDATE OF lease_generation ON public.notifications
    FOR EACH ROW WHEN (NEW.lease_generation>OLD.lease_generation)
    EXECUTE FUNCTION public.reject_replaced_legacy_delivery_work();
CREATE TRIGGER reject_replaced_legacy_delivery_attempt
    BEFORE UPDATE OF attempt_count ON public.notification_delivery_intents
    FOR EACH ROW WHEN (NEW.attempt_count>OLD.attempt_count)
    EXECUTE FUNCTION public.reject_replaced_legacy_delivery_work();

-- The old worker uses the same application lock before making claims and
-- reservations. Use a natural gap, so it can exit normally after the switch.
-- Restrict the bootstrap to the same verified configuration and shared runtime.
CREATE FUNCTION public.handoff_staging_legacy_delivery(
    p_app uuid,p_previous bigint,p_replacement bigint,p_setup_revision bigint,
    p_old_policy bytea,p_new_policy bytea
) RETURNS boolean LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp SET lock_timeout='2s' AS $$
DECLARE
    runtime public.notification_runtime%ROWTYPE;
    app public.applications%ROWTYPE;
    policy public.application_dispatch_policy%ROWTYPE;
    setup public.application_onboarding%ROWTYPE;
    old_worker public.application_worker_preflight_scopes%ROWTYPE;
BEGIN
    IF current_user::regrole::oid<>(SELECT relowner FROM pg_class
        WHERE oid='public.staging_legacy_delivery_handoffs'::regclass)
    THEN RAISE EXCEPTION USING ERRCODE='42501',MESSAGE='staging handoff owner required'; END IF;
    IF (p_previous>0 AND p_replacement>p_previous AND p_setup_revision>0
        AND octet_length(p_old_policy)=32 AND octet_length(p_new_policy)=32
        AND p_old_policy<>p_new_policy) IS NOT TRUE
    THEN RAISE EXCEPTION USING ERRCODE='22023',MESSAGE='invalid staging handoff input'; END IF;
    SELECT * INTO STRICT runtime FROM public.notification_runtime WHERE singleton FOR SHARE;
    SELECT * INTO STRICT app FROM public.applications WHERE public_id=p_app FOR NO KEY UPDATE;
    SELECT * INTO STRICT policy FROM public.application_dispatch_policy WHERE application_id=app.id FOR SHARE;
    SELECT * INTO STRICT setup FROM public.application_onboarding WHERE application_id=app.id FOR UPDATE;
    SELECT * INTO STRICT old_worker FROM public.application_worker_preflight_scopes
        WHERE application_id=app.id AND generation=p_previous;

    IF runtime.sealed OR runtime.migration_hold OR runtime.deployment_hold IS NOT NULL
        OR app.status<>'ACTIVE' OR setup.environment IS DISTINCT FROM 'staging'
        OR (setup.runtime_generation,setup.revision) IS DISTINCT FROM (p_previous,p_setup_revision)
        OR (setup.current_configuration_id,setup.candidate_configuration_id)
            IS DISTINCT FROM (old_worker.configuration_id,old_worker.configuration_id)
        OR policy.dispatch_mode<>'FULL' OR policy.hold_new OR NOT policy.coverage_approved
        OR (policy.dispatch_origin_epoch,policy.dispatch_source_epoch)
            IS DISTINCT FROM (runtime.origin_epoch,runtime.source_epoch)
        OR old_worker.delivery_policy_sha256 IS DISTINCT FROM p_old_policy
        OR NOT EXISTS (SELECT FROM public.kaiapps_staging_push k WHERE k.application_id=app.id
            AND k.android_route IS NOT NULL AND k.ios_route IS NULL
            AND (k.origin_epoch,k.source_epoch)=(runtime.origin_epoch,runtime.source_epoch))
        OR EXISTS (SELECT FROM public.staging_legacy_delivery_handoffs h WHERE h.application_id=app.id)
        OR NOT EXISTS (SELECT FROM public.application_runtime_reservations r
            JOIN public.application_runtime_acknowledgements ack USING(application_id,generation)
            WHERE (r.application_id,r.generation,r.configuration_id,r.profile_revision,r.environment)
                =(app.id,p_previous,old_worker.configuration_id,old_worker.profile_revision,'staging')
                AND r.released_at IS NULL AND ack.component='DELIVERY' AND ack.policy_sha256=p_old_policy
                AND (r.origin_epoch,r.source_epoch,ack.origin_epoch,ack.source_epoch)
                    =(runtime.origin_epoch,runtime.source_epoch,runtime.origin_epoch,runtime.source_epoch)
                AND ack.lease_expires_at>clock_timestamp()+interval '3 seconds')
        OR NOT public.onboarding_runtime_prepared(app.id,p_replacement,old_worker.configuration_id)
        OR 3<>(SELECT count(*) FROM public.application_runtime_component_scopes old
            JOIN public.application_runtime_component_scopes candidate
                USING(application_id,component,login_role,policy_sha256)
            WHERE old.application_id=app.id AND old.generation=p_previous AND candidate.generation=p_replacement
                AND old.component IN ('SERVER','SCHEDULER','ADMISSION'))
        OR NOT EXISTS (SELECT FROM public.application_delivery_generation_fences f
            JOIN public.application_runtime_acknowledgements ack USING(application_id,generation)
            JOIN public.application_runtime_capacity_profile current_profile
                ON (current_profile.environment,current_profile.revision)=('staging',ack.profile_revision)
            WHERE (f.application_id,f.generation,f.instance_id)=(app.id,p_replacement,ack.executor_id)
                AND ack.component='DELIVERY' AND ack.policy_sha256=p_new_policy
                AND ack.lease_expires_at>clock_timestamp()+interval '3 seconds')
    THEN RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='staging handoff prerequisites unavailable'; END IF;

    IF EXISTS (SELECT FROM public.notifications n
        WHERE n.application_id=app.id AND n.status='PROCESSING' AND n.lease_until>clock_timestamp())
        OR EXISTS (SELECT FROM public.notification_delivery_intents d
            WHERE d.application_id=app.id AND d.status='PENDING' AND d.attempt_id IS NOT NULL
                AND d.attempt_resolved_at IS NULL)
    THEN RETURN false; END IF;

    INSERT INTO public.staging_legacy_delivery_handoffs
        (application_id,previous_generation,replacement_generation,previous_worker)
    VALUES(app.id,p_previous,p_replacement,old_worker.worker_role);
    UPDATE public.application_onboarding SET runtime_generation=p_replacement,
        candidate_configuration_id=NULL,revision=revision+1,updated_at=clock_timestamp()
    WHERE application_id=app.id;
    RETURN true;
END;
$$;
REVOKE ALL ON FUNCTION public.handoff_staging_legacy_delivery(uuid,bigint,bigint,bigint,bytea,bytea) FROM PUBLIC;

COMMIT;
