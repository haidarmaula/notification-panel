BEGIN;

DO $$
BEGIN
    IF EXISTS (SELECT FROM public.application_issuer_candidates WHERE queued_at IS NOT NULL) THEN
        RAISE EXCEPTION 'reconcile queued and historical issuer rotations before removing issuer candidates';
    END IF;
END;
$$;

DROP TABLE public.application_issuer_candidates;

COMMIT;
