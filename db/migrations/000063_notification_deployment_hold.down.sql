BEGIN;

LOCK TABLE public.notifications IN ACCESS EXCLUSIVE MODE;
LOCK TABLE public.notification_runtime IN ACCESS EXCLUSIVE MODE;

DO $$
BEGIN
    IF EXISTS (SELECT FROM public.notification_runtime WHERE deployment_hold IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot remove an active deployment hold';
    END IF;
END;
$$;

DROP TRIGGER guard_notification_deployment_hold ON public.notifications;
DROP FUNCTION public.guard_notification_deployment_hold();
ALTER TABLE public.notification_runtime DROP COLUMN deployment_hold;

COMMIT;
