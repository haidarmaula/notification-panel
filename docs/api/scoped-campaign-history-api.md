# Project campaign history

GET /api/v1/apps/{app_id}/campaigns/{campaign_id}/deliveries and
GET /api/v1/apps/{app_id}/campaigns/{campaign_id}/reads, along with the
recipient endpoint below, require the staff API
key, JWT, notifications.read, an explicit project grant and ACTIVE status.

Missing and foreign campaigns return 404. A visible campaign with no matching
records returns `{"items":[],"next_after_id":null}` in the response data.
Responses carry `Cache-Control: no-store`.

## Delivery ledger and pagination

Deliveries read only modern `notification_delivery_intents`, strictly scoped to
the application and campaign. Legacy `notification_deliveries` / `device_tokens`
records do not appear, even when they have application attribution.

Delivery fields are `id`, `user_id`, `external_id`, `installation_id`, `status`,
`sent_at`, `delivered_at` and `opened_at`:

- `id` is the delivery intent UUID; `installation_id` is the public installation
  UUID, not an internal BIGINT or legacy device-token ID. `device_id` is removed.
- `user_id` is a decimal string from the intent's frozen `owner_user_id`.
  `external_id` is the identifier of that same user in the application.
  Installation owner switches or retired bindings preserve both identifiers
  for the original recipient.
- All stored statuses appear: `PENDING`, `SENT`, `DELIVERED`, `OPENED`, `FAILED`.
- `sent_at` maps to `provider_accepted_at` (provider acknowledgement, not proof of
  device delivery). `delivered_at` and `opened_at` map to
  `observed_delivered_at` and `observed_opened_at`. Absent timestamps are null.
- `failure_reason` is included for failed delivery intents with a recorded
  terminal reason code.
- Provider addresses, provider message IDs, installation proofs, credentials,
  binding internals and raw provider errors are never included.

`limit` defaults to 20 and accepts 1–100. Delivery `after_id`, when supplied,
must be a canonical lowercase, hyphenated, nonzero UUID. Empty, decimal, zero,
uppercase, malformed and repeated cursors return 400; unknown query parameters
are rejected. Omit `after_id` for the zero UUID lower bound. Results use ascending
UUID order (`id > after_id`), **not chronological order**. The query fetches
`limit + 1`; `next_after_id` is the last returned UUID only when another row is
available, otherwise null. Pagination is not a cross-request snapshot; new
random UUIDs below a previously returned cursor can be missed.

Optional `user_id` (positive decimal string) matches the original recipient
recorded on the intent. Optional `status` matches one stored status exactly.
Filters apply before pagination. For example, `?user_id=42&status=FAILED`
shows failed installations for user 42 within this application and campaign.

Example: `GET /api/v1/apps/{app_id}/campaigns/{campaign_id}/deliveries?limit=1`
returns data shaped as:

```json
{
  "items": [{
    "id": "12345678-abcd-4000-8000-000000000001",
    "user_id": "9007199254740993",
    "external_id": "000042",
    "installation_id": "12345678-abcd-4000-8000-000000000003",
    "status": "SENT",
    "sent_at": "2026-11-07T08:00:00Z",
    "delivered_at": null,
    "opened_at": null
  }],
  "next_after_id": null
}
```

## Recipient delivery report

`GET /api/v1/apps/{app_id}/campaigns/{campaign_id}/recipients` returns one row
per recorded delivery owner. It uses the same scoped modern intents as
Deliveries. Users without an eligible device at preparation do not have an
intent and are absent from the report.

Each row includes decimal-string `user_id`, string `external_id`, device
counts `sent_devices`, `received_devices`, `failed_devices`, `pending_devices`,
and sorted distinct `failure_reasons` (terminal reason codes, never raw provider
errors). Sent means provider acceptance. Received means a device reported
DELIVERED or OPENED. Failed and pending use the stored intent outcome.
These counts can overlap for the same recipient and for the same device.

Optional `q` matches a case-insensitive literal External ID substring of up to
120 characters. Optional `outcome` selects recipients with at least one device
matching `sent`, `received`, `failed`, or `pending`; omitted or empty includes
all recipients. Filtered rows still show all outcomes for their devices.
The list and both exports (CSV and Excel) use these same filters. The decimal `after_id` resumes after
the last returned user ID in ascending order, with `limit` from 1 to 100
(default 20). Requests do not share a database snapshot, so results can update
while a campaign is processing or new device receipts arrive.

## Retry eligible failed devices

`GET /api/v1/apps/{app_id}/campaigns/{campaign_id}/retry-failed` returns the eligible
device count, an existing retry campaign ID if queued, or the project hold state.
The same path accepts POST with `{"expected_devices":1}` after staff confirmation.
Both methods require `notifications.send` and an active application grant.
If the confirmed count changes before acceptance, POST returns 409. A successful
POST queues a separate campaign with the original content and a fresh deadline.
Additional submissions for the same source return its existing retry campaign.

Retry selection uses original FAILED delivery intents from a terminal campaign.
It requires a current binding, original owner epoch and an approved FCM route.
It excludes known provider acceptance and observations. If an attempt was
reserved, its latest outcome must be resolved as rejected or not submitted.
Admission rechecks eligibility
against the frozen selection, so fewer devices may be prepared if eligibility
changes. A late original receipt recorded before submission blocks that retry
submission. Original campaign history and counts remain intact.

## Read history


Reads retain the project user **decimal** cursor contract (`after_id` omitted or
`0` starts the page). Read fields are `id`, `user_id`, `external_id` and
`read_at`. The record ID and internal user ID are decimal strings.
`external_id` identifies the user who opened the notification in the same
application and is returned as a string.

## Modern campaign statistics

`GET /api/v1/apps/{app_id}/campaigns/{campaign_id}/statistics` uses the same
staff permission and explicit project grant. The response data contains
`schema_version: 1`, `snapshot_complete`, `observation_coverage` and `counts`.
Coverage is `reporting_devices_only`. An unprepared or legacy campaign returns
`snapshot_complete: false` with `counts: null`. A prepared empty audience has
a complete snapshot with zero counts.

The counts object reports targeted_users, eligible_users, targeted_devices,
pending_devices, provider_accepted_devices, submission_failed_devices,
observed_devices, opened_devices, opened_users and failed_observed_devices,
plus distinct owner counts for each outcome in provider_accepted_users,
observed_users and submission_failed_users.
The first three are frozen at preparation. Provider acceptance means a recorded
provider acknowledgement. OPENED counts once per device and once per distinct
original user. A failed device with a late report appears in both failure and
observation counts and in the explicit overlap. These counters have different
units and cannot be summed as disjoint delivery outcomes.
