# Mobile installation lifecycle

Mount these routes by setting MOBILE_POLICY_FILE to an operator-managed JSON
file. The server rejects invalid configuration at startup. The file contains
encryption keys and must be restricted to the server identity.

| POST path under /api/v1/apps/{app_id}/mobile/installations | Required JSON fields | Success |
| --- | --- | --- |
| collection | platform, address_type, address, origin | 201 with state and proof |
| /{installation_id}/refresh | proof, version, platform, address_type, address | 200 with state |
| /{installation_id}/logout | proof, version | 200 with state |
| /{installation_id}/switch | proof, version, platform, address_type, address | 200 with state |

All routes use one Bearer mobile JWT. No staff API key is sent. The switch JWT
represents the destination user. Version and owner_epoch are decimal strings.
State includes installation_id, version and owner_epoch. The client stores the
one-time enrollment proof securely. An invalid JWT or origin assertion returns
401. Unknown installation or invalid proof returns 404. Stale version, address
conflict and non-ACTIVE project return 409. Invalid input returns 400.
Responses use the existing envelope and Cache-Control: no-store.

The signed mobile JWT and broker origin assertion must use unique lowercase
JSON field names in both compact-token header and payload. Duplicate names,
uppercase names, and case aliases are rejected before identity lookup or origin
nonce consumption.

Authentication (including origin verification) and each lifecycle operation have
separate five-second server budgets. Lifecycle retries share the same operation
deadline, covering pool acquisition, locking, SQL and commit. A shorter caller
deadline remains authoritative. Rollback gets an independent one-second cleanup
budget so caller cancellation does not strand a transaction. These are local
resource bounds, not a production latency SLO. Unknown timeout/commit errors keep
the generic 500 response; reconcile uncertain mutation outcomes before retrying.

The config file has current_key_version, fingerprint_key, encryption_keys
(entries with version and key), and projects. Each project has app_id, issuer,
audience, purpose, namespace, verification_key, origin_issuer, origin_audience,
origin_key, and routes. A route has platform, address_type, provider_namespace
and provider_route_key. Keys are standard base64. The server chooses the route
by project, platform and address type. Each pair has at most one configured
route. Per-project broker verification and provider eligibility require
deployment evidence. A consumed origin assertion must be replaced before
retrying enrollment.

## Consumer integration

Before enrollment, obtain an access JWT for the selected project and an origin
assertion from its configured broker bound to the exact JWT. The subject must
already have an explicit identity mapping in that project's namespace. Submit
the provider address using the configured platform and address type. Persist
the returned installation_id, proof, version and owner_epoch in protected local
storage. Update the stored version and epoch only from a successful response.

Use the same proof and current version for refresh and logout. For an account
switch, use the destination account's project JWT together with the installation
proof and version. Keep historical receipt attribution separate from the new
owner state. The [receipt endpoint](mobile-receipts.md) verifies the original payload and current owner.

The backend's local consumer test runs two separate HTTP clients against
PostgreSQL for Android and iOS with the same subject in different projects.
It covers enrollment, cross-project JWT/origin/proof rejection, shared-provider
address collision, logout and an unaffected refresh in the other project.

The first consumer source checkpoint on 2026-11-04 found kaiapps2 on branch
feat/notifications declaring react-native-onesignal and initializing OneSignal
in src/notification/OneSignalService.ts. Its migration still needs secure proof
storage, direct provider address acquisition, project-specific JWT/origin
integration and lifecycle calls. Released-device behavior and broker/platform
verification remain per-project acceptance items.

## Reconcile a lost lifecycle response

POST /{installation_id}/state under the installation collection accepts only
proof and the project mobile Bearer JWT. A valid proof with the current owner
returns installation_id, version, owner_epoch and has_active_binding. After
logout clears ownership, a valid project user holding proof can reconcile the
unbound state. A different current owner returns 404. Proof is never reissued.
Use this state before retrying a mutation whose commit outcome is uncertain.

Successful enrollment or refresh records the current binding. Dispatch also
requires the operator-approved route for that binding generation. An account
transfer or address replacement needs a fresh route decision. Mobile clients
cannot grant that permission. [Binding cutover procedure](../runbooks/binding-route-cutover.md)

## Kaiapps staging App Check and inbox

The Kaiapps staging project may opt in with `kaiapps_wjx: true`. That policy
requires a signed string `wjx` containing the canonical KAI username. A valid
App Check request can create a new user and link the stable JWT `sub` to that
username. Hello stores the submitted canonical username as `external_id`.
Existing identities must match the signed username. An inactive or conflicting
account returns HTTP 401.

For a project with `app_check` configured, send `X-Firebase-AppCheck`
with enrollment, refresh and switch. The server checks the configured Firebase
project and the app ID for the requested platform. Enrollment JSON carries
`platform`, `address_type` and `address`. Keep the JWT and installation proof
requirements for subsequent operations. A version conflict during switch
can be reconciled at `/{installation_id}/state` with the installation proof,
`platform` and App Check. This returns the version, owner epoch and
`owns_installation` for the authenticated user.

`POST /api/v1/apps/{app_id}/mobile/inbox` accepts a mobile Bearer JWT and
JSON. An empty object lists the latest 50 messages visible to the account in descending
notification ID order. Pass the last returned ID as the decimal string
`before` to fetch older items. History includes private messages and image
broadcasts with a committed delivery intent for the authenticated user.
Archived campaigns are excluded from history and history image lookup.
Rows with an image include `has_image: true`. To fetch one history image, send
only its decimal string `notification_id`. That lookup returns 404 for an
inaccessible or missing image. An FCM private signal can be resolved by
passing `delivery_id`, `installation_id` and `owner_epoch` together.
Signal resolution returns 404 when the authenticated user and current
installation ownership do not match the committed recipient. Successful
responses return an array of `id`, `title`, and `body` objects in the existing
envelope with `Cache-Control: no-store`.

Private FCM messages carry `private_signal=1`, the installation ID,
and existing delivery and receipt identifiers. APNs carries a background
signal. A KAI account can read its private messages in the inbox even if
the phone does not process the background signal.

[Kaiapps staging rollout](../runbooks/kaiapps-staging-push.md)

For an Android campaign with an attached image, Hello sends a private signal
for individual, segment, and broadcast delivery. The exact authenticated
delivery lookup and the history image lookup may return an `image` property
with standard base64 JPEG or PNG bytes. The history list and FCM payload omit the bytes. Android clients
that cannot render the image display the campaign text.
