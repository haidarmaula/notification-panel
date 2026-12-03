BEGIN;

ALTER TABLE public.notification_runtime ADD COLUMN deployment_hold uuid
    CHECK (deployment_hold <> '00000000-0000-0000-0000-000000000000');

CREATE FUNCTION public.guard_notification_deployment_hold() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    hold_token uuid;
BEGIN
    IF TG_OP='UPDATE' AND (OLD.status=NEW.status OR (OLD.status='QUEUED' AND NEW.status='PROCESSING')) THEN
        RETURN NEW;
    END IF;
    -- Serialize admission with the operations transaction that starts the drain.
    SELECT deployment_hold INTO STRICT hold_token
    FROM public.notification_runtime WHERE singleton FOR SHARE;
    IF hold_token IS NOT NULL THEN
        RAISE EXCEPTION USING ERRCODE='55000', CONSTRAINT='notification_deployment_hold',
            MESSAGE='Campaign acceptance is paused for deployment';
    END IF;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION public.guard_notification_deployment_hold() FROM PUBLIC;

CREATE TRIGGER guard_notification_deployment_hold
    BEFORE INSERT OR UPDATE OF status ON public.notifications
    FOR EACH ROW WHEN (NEW.status IN ('QUEUED','SCHEDULED','PROCESSING'))
    EXECUTE FUNCTION public.guard_notification_deployment_hold();

COMMIT;
