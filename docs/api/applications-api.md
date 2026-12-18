# Application registry API

## Create a segment from external IDs

In the staff dashboard, a UTF-8 CSV with an `external_id` column is parsed into
JSON. Call `POST /api/v1/apps/{app_id}/segments/import-preview` with
`{"external_ids":["00042","00042","unknown"]}` to find exact matches in that
application. The response data contains `matched`, `duplicates`, and
`not_found` arrays. Each entry after an identifier's first occurrence goes
into `duplicates`. Entries are returned in input order within each group.

Submit the confirmed, unique matches in the optional `external_ids` array on
`POST /api/v1/apps/{app_id}/segments` alongside `name` and optional
`description`. The segment and memberships commit together. A missing match
at save time returns 409 and rolls back the entire transaction. An omitted
array creates an empty segment. The staff operator can continue to add
members individually.

Both import operations require a current application grant and
`segments.write`, `users.read`, and `segments.members.write`. Requests can
carry up to 1,000 external IDs of at most 100 characters each.

New projects start in `PROVISIONING`. The registry manages metadata and staff grants.
An independent offline operation may move a project to `ACTIVE`, `HELD` or
`RETIRED`. Metadata reads expose its current status and revision.
[Registry contract](../contracts/application-registry.openapi.json) · [Offline activation](../runbooks/application-lifecycle.md).

Optional protected FCM setup and OAuth verification use the separate
[onboarding setup API](application-onboarding-api.md). It does not activate apps
or release dispatch. The [full onboarding spec](../specs/application-onboarding.md)
and [implementation checkpoint](../analysis/application-onboarding-implementation.md)
distinguish those implemented setup routes from planned lifecycle automation.

Every operation requires `X-API-Key` and a staff `Authorization: Bearer ...` token.
Current active staff and DB role are checked at the route and service. Token role
claims confer no authority. Every registered operation returns `Cache-Control: no-store`,
including authentication/permission errors. Unknown paths/unsupported methods use
the existing server mux behavior.

| Method and path | Permission / result |
| --- | --- |
| GET `/api/v1/apps` | All four roles; list only explicitly granted metadata |
| GET `/api/v1/apps/{app_id}` | Explicit current active grant, including SUPER_ADMIN; detail + ETag |
| GET `/api/v1/admin/apps` | SUPER_ADMIN; global registry list; optional exact `key` |
| POST `/api/v1/admin/apps` | SUPER_ADMIN; `{ "key":"my-app", "name":"My app" }`; 201 + Location + ETag |
| GET `/api/v1/admin/apps/{app_id}` | SUPER_ADMIN; metadata + ETag |
| PATCH `/api/v1/admin/apps/{app_id}` | SUPER_ADMIN; `{ "name":"New name" }` + If-Match; 200 + ETag |
| GET `/api/v1/admin/apps/{app_id}/staff-grants` | SUPER_ADMIN; list active and revoked grants |
| GET `/api/v1/admin/apps/{app_id}/staff-grants/{staff_id}` | SUPER_ADMIN; grant + ETag |
| PUT `/api/v1/admin/apps/{app_id}/staff-grants/{staff_id}` | SUPER_ADMIN; `{ "is_active":true }`; conditional enable; 201 first row, otherwise 200; ETag |
| DELETE `/api/v1/admin/apps/{app_id}/staff-grants/{staff_id}` | SUPER_ADMIN; empty body + If-Match; soft revoke; 204 with no body |

`app_id` is the public UUID, never the internal database ID. `staff_id` is a
positive canonical decimal int64 string. Returned revision/staff IDs are strings
to preserve precision in JavaScript. Project DTOs contain only id, key, name,
status, revision and UTC timestamps; grants contain application_id, staff_id,
is_active, revision and UTC timestamps. Creating a project grants nobody access.
Staff roles remain global; project grants do not delegate global management.

Lists use the existing `{success,message,data}` envelope, where data contains
`items`, `total`, `page`, `limit`. Defaults are page=1/limit=20, bounds 1..1000 and
1..100. Empty pages use `items:[]` and retain the eligible total. Count and page
come from one SQL snapshot. Unknown, malformed or duplicate query parameters
return 400. No cross-request pagination snapshot is promised.

Writes accept exactly one UTF-8 JSON object, at most 65536 bytes including
whitespace, with exact case-sensitive field names. Required fields cannot be
null. Unknown fields, duplicate decoded keys (including escaped spelling),
multiple JSON values, invalid UTF-8, controls in names and invalid types return
400. Names are trimmed after rejecting controls and must occupy 1..128 UTF-8
bytes; keys are immutable lowercase ASCII identifiers per OpenAPI. New JSON
writes require `application/json`, optionally `charset=utf-8`; missing/other media
or parameters and non-identity Content-Encoding return 415. DELETE requires a
bounded empty body; even whitespace returns 400. These rules are opt-in and do
not change the existing legacy JSON endpoints.

For PATCH/DELETE, GET the resource and send its exact strong ETag in `If-Match`.
For PUT's first grant row, send `If-None-Match: *`; for an existing row, including
reactivation, send the current grant's `If-Match`. Missing conditions return 428;
stale conditions return 412. Weak tags, tag lists, duplicate headers, both
conditions, empty values and unsupported wildcards return 400. POST accepts no
condition headers. Matching no-ops keep the revision and emit no new audit;
revoke/regrant advances revisions and old tags stay stale.

Authentication/management authorization precedes path/body validation. Missing
or ungranted projects both return 404 on membership routes; malformed IDs return
400. Missing grants/staff return 404, duplicate project keys or inactive grant
targets return 409, oversized bodies return 413. Unknown errors return 500 with
literal `internal server error`, without database details or request values.
Mutations and allowlisted audit snapshots commit together. The service rechecks
authority inside its transaction; this is statement-time authority, not a promise
to cancel an already in-flight operation after revocation.

Migration 000016 introduced the registry and its audit-label preflight. Apply
the current reviewed migration sequence for a new deployment. The
[application lifecycle runbook](../runbooks/application-lifecycle.md) and
[onboarding API](application-onboarding-api.md) govern activation and reviewed
access for additional applications. See the
[production readiness plan](../analysis/production-readiness-plan.md) for target
deployment and delivery evidence.

Scoped campaign send and scheduling use the separate
[durable acceptance contract](campaign-acceptance-api.md).
