-- name: ResolveMobileIdentity :one
SELECT u.id
FROM mobile_identities m
JOIN users u ON u.application_id = m.application_id AND u.id = m.user_id
WHERE m.application_id = sqlc.arg(application_id)::bigint
  AND m.identity_namespace = sqlc.arg(identity_namespace)
  AND m.subject = sqlc.arg(subject)
  AND u.status = 'ACTIVE'
  AND (sqlc.narg(external_id)::text IS NULL OR u.external_id=sqlc.narg(external_id)::text);

-- name: ProvisionKaiappsIdentity :one
SELECT result.user_id::bigint FROM provision_kaiapps_identity(sqlc.arg(application_id)::bigint,sqlc.arg(identity_namespace)::text,
    sqlc.arg(subject)::text,sqlc.arg(external_id)::text,sqlc.arg(session_expires_at)::timestamptz) AS result(user_id)
WHERE result.user_id IS NOT NULL;
