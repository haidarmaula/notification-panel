BEGIN;

CREATE TABLE public.application_issuer_candidates (
    application_id bigint NOT NULL REFERENCES public.applications(id),
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    verification_key bytea NOT NULL CHECK (octet_length(verification_key) = 32),
    origin_key bytea NOT NULL CHECK (octet_length(origin_key) = 32),
    expected_setup_revision bigint NOT NULL CHECK (expected_setup_revision > 0),
    requested_by bigint REFERENCES public.staff_users(id) ON DELETE SET NULL,
    queued_at timestamptz,
    mobile_signature bytea,
    origin_signature bytea,
    CHECK ((queued_at IS NULL AND mobile_signature IS NULL AND origin_signature IS NULL)
        OR (queued_at IS NOT NULL AND mobile_signature IS NOT NULL AND origin_signature IS NOT NULL
            AND octet_length(mobile_signature) = 64 AND octet_length(origin_signature) = 64)),
    applying_at timestamptz,
    applied_at timestamptz,
    canceled_at timestamptz,
    CHECK (applying_at IS NULL OR (queued_at IS NOT NULL AND canceled_at IS NULL)),
    CHECK (applied_at IS NULL OR applying_at IS NOT NULL),
    CHECK (verification_key <> origin_key),
    CHECK (applied_at IS NULL OR (queued_at IS NOT NULL AND applied_at >= queued_at))
);
CREATE UNIQUE INDEX application_issuer_one_candidate_idx
    ON public.application_issuer_candidates (application_id) WHERE applied_at IS NULL AND canceled_at IS NULL;
REVOKE ALL ON public.application_issuer_candidates FROM PUBLIC;

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='hello_server') THEN
        GRANT SELECT, INSERT (application_id, verification_key, origin_key, expected_setup_revision)
            ON public.application_issuer_candidates TO hello_server;
        GRANT UPDATE (id, verification_key, origin_key, expected_setup_revision, requested_by, queued_at, canceled_at, mobile_signature, origin_signature)
            ON public.application_issuer_candidates TO hello_server;
    END IF;
END;
$$;

COMMIT;
