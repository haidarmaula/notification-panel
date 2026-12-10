-- The database owner approves one staging app, cohort, runtime epoch and each
-- Firebase route. Enrollment cannot supply or change this authority.
CREATE TABLE kaiapps_staging_push (
    application_id bigint PRIMARY KEY REFERENCES applications(id) ON DELETE RESTRICT,
    cohort_id uuid NOT NULL,
    origin_epoch uuid NOT NULL,
    source_epoch uuid NOT NULL,
    android_route text,
    ios_route text,
    provider_namespace text NOT NULL,
    CHECK (android_route IS NOT NULL OR ios_route IS NOT NULL)
);

CREATE FUNCTION approve_kaiapps_staging_route(p_app bigint,p_binding bigint) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    settings public.kaiapps_staging_push%ROWTYPE;
    issued timestamptz;
BEGIN
    SELECT k.* INTO settings
    FROM public.kaiapps_staging_push k
    JOIN public.application_onboarding o ON o.application_id=k.application_id AND o.environment='staging'
    JOIN public.notification_runtime r ON r.singleton AND (r.origin_epoch,r.source_epoch)=(k.origin_epoch,k.source_epoch)
    JOIN public.applications a ON a.id=k.application_id AND a.status='ACTIVE'
    JOIN public.installation_bindings b ON b.application_id=k.application_id AND b.id=p_binding
    JOIN public.mobile_installations i ON (i.application_id,i.id,i.owner_user_id,i.owner_epoch)=
        (b.application_id,b.installation_id,b.owner_user_id,b.owner_epoch)
    JOIN public.users u ON (u.application_id,u.id)=(b.application_id,b.owner_user_id) AND u.status='ACTIVE'
    WHERE k.application_id=p_app AND b.retired_at IS NULL
      AND current_setting('hello.app_check_verified',true)='1' AND NOT r.sealed AND NOT r.migration_hold
      AND b.address_type='FCM_REGISTRATION_TOKEN'
      AND b.provider_namespace=k.provider_namespace
      AND b.provider_route_key=CASE b.platform WHEN 'ANDROID' THEN k.android_route WHEN 'IOS' THEN k.ios_route END
      AND NOT EXISTS (SELECT 1 FROM public.binding_route_grants g
          WHERE (g.application_id,g.binding_id)=(p_app,p_binding));
    IF NOT FOUND THEN RETURN; END IF;
    -- An explicit per-binding decision always takes precedence over first approval.
    issued := clock_timestamp();
    INSERT INTO public.binding_route_grants(id,application_id,binding_id,operator_role,issuer_role,
        origin_epoch,source_epoch,expected_revision,destination,cohort_id,evidence_id,reason,issued_at,applied_at,expires_at)
    VALUES(gen_random_uuid(),p_app,p_binding,session_user::regrole::oid,current_user::regrole::oid,
        settings.origin_epoch,settings.source_epoch,0,'FCM_ACTIVE',settings.cohort_id,settings.cohort_id,'expansion',
        issued,issued,issued+interval '1 minute')
    ON CONFLICT DO NOTHING;
END;
$$;
REVOKE ALL ON FUNCTION approve_kaiapps_staging_route(bigint,bigint) FROM PUBLIC;

CREATE FUNCTION approve_kaiapps_staging_binding() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    PERFORM public.approve_kaiapps_staging_route(NEW.application_id,NEW.id);
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION approve_kaiapps_staging_binding() FROM PUBLIC;
CREATE TRIGGER approve_kaiapps_staging_binding AFTER INSERT ON installation_bindings
    FOR EACH ROW WHEN (NEW.retired_at IS NULL) EXECUTE FUNCTION approve_kaiapps_staging_binding();

CREATE INDEX idx_kaiapps_inbox_owner ON notification_delivery_intents(application_id,owner_user_id,notification_id);

-- Only an explicitly configured staging application can create identities from its issuer.
CREATE FUNCTION provision_kaiapps_identity(p_app bigint,p_namespace text,p_subject text,p_username text,p_expires timestamptz)
RETURNS bigint LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    account_id bigint;
BEGIN
    IF p_namespace IS DISTINCT FROM 'kai-apps-staging-pilot' OR p_subject IS NULL OR octet_length(p_subject) NOT BETWEEN 1 AND 255
        OR p_username IS NULL OR char_length(p_username) NOT BETWEEN 1 AND 100
        OR p_expires IS NULL OR NOT isfinite(p_expires) OR p_expires<=clock_timestamp() THEN
        RETURN NULL;
    END IF;
    PERFORM 1 FROM public.applications a
    JOIN public.application_onboarding o ON o.application_id=a.id AND o.environment='staging'
    JOIN public.kaiapps_staging_push k ON k.application_id=a.id
    WHERE a.id=p_app AND a.status='ACTIVE' FOR UPDATE OF a;
    IF NOT FOUND OR p_expires<=clock_timestamp() THEN RETURN NULL; END IF;

    SELECT u.id INTO account_id FROM public.mobile_identities m
    JOIN public.users u ON (u.application_id,u.id)=(m.application_id,m.user_id)
    WHERE (m.application_id,m.identity_namespace,m.subject)=(p_app,p_namespace,p_subject)
      AND u.external_id=p_username AND u.status='ACTIVE';
    IF FOUND THEN RETURN account_id; END IF;

    -- An existing subject or username is never relinked by mobile enrollment.
    IF EXISTS (SELECT FROM public.mobile_identities WHERE
        (application_id,identity_namespace,subject)=(p_app,p_namespace,p_subject)) THEN
        RETURN NULL;
    END IF;
    INSERT INTO public.users(application_id,external_id) VALUES(p_app,p_username)
    ON CONFLICT (external_id) DO NOTHING RETURNING id INTO account_id;
    IF NOT FOUND THEN RETURN NULL; END IF;
    IF p_expires<=clock_timestamp() THEN
        RAISE EXCEPTION USING ERRCODE='28000',MESSAGE='mobile credential expired';
    END IF;
    INSERT INTO public.mobile_identities(application_id,identity_namespace,subject,user_id)
    VALUES(p_app,p_namespace,p_subject,account_id);
    RETURN account_id;
END;
$$;
REVOKE ALL ON FUNCTION provision_kaiapps_identity(bigint,text,text,text,timestamptz) FROM PUBLIC;
