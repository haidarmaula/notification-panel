BEGIN;
SET LOCAL lock_timeout='2s';

DO $$
BEGIN
    IF EXISTS (SELECT FROM public.staging_legacy_delivery_handoffs) THEN
        RAISE EXCEPTION USING ERRCODE='55000',MESSAGE='staging legacy handoff history must be retained';
    END IF;
END;
$$;
DROP FUNCTION public.handoff_staging_legacy_delivery(uuid,bigint,bigint,bigint,bytea,bytea);
DROP TRIGGER reject_replaced_legacy_delivery_attempt ON public.notification_delivery_intents;
DROP TRIGGER reject_replaced_legacy_delivery_claim ON public.notifications;
DROP FUNCTION public.reject_replaced_legacy_delivery_work();
DROP TABLE public.staging_legacy_delivery_handoffs;

COMMIT;
