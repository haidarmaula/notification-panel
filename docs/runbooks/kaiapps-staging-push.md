# Kaiapps staging push

The Kaiapps preview exchanges the KAI login token at
`POST /hello/session` with `enrollment: false`. Keep the signed mobile
JWT issuer, audience, purpose, namespace, and verification key in the
Hello application's protected mobile policy. The preview sends FCM tokens and
Firebase App Check directly to Hello.

## Prepare the staging scope

1. Confirm the signed Hello token from KAI staging carries its stable account ID
   in `sub` and the canonical login username as a string in `wjx`. Set
   `"kaiapps_wjx": true` for the Kaiapps staging project in Hello's protected
   mobile policy alongside App Check. After a valid attestation, Hello creates
   the first identity mapping from those signed claims and uses `wjx` as
   `external_id`. Resolve existing username conflicts or renames through a
   reviewed mapping change before enabling affected accounts.
2. Compare the live application's public verification key against the key used
   by the KAI session signer. Rotate the protected policy through the existing
   issuer cutover if the keys differ. Apply migration 66 and the updated
   server and daemon grants. Keep dispatch
   held for rollout and use the existing backup, restore, and schema checks
   before signing the staging release. [Staging CD](../../deploy/staging/CD.md)
3. Use the same staging Firebase project for FCM and App Check. Register the
   Android release signing identity for Play Integrity and configure the
   iOS application for DeviceCheck and APNs. Add `app_check` to the existing
   Hello project policy. The keys below are JSON fields and the values are
   placeholders for the approved Firebase project and application IDs.

   ```json
   {
     "project_number": "<Firebase project number>",
     "android_app_id": "<Firebase Android app ID>",
     "ios_app_id": "<Firebase iOS app ID>"
   }
   ```

4. As schema owner, record one `kaiapps_staging_push` row for the active
   Kaiapps application's internal `application_id`. Use the approved
   dispatch cohort, current `notification_runtime.origin_epoch` and
   `source_epoch`, and exact `provider_namespace`, `android_route` and
   `ios_route` from the protected policy. An attested binding receives a
   route only when those values match. Install the reviewed policy and
   expose `POST /api/v1/apps/{app_id}/mobile/inbox` through the mobile
   gateway alongside the installation endpoints.
5. Set `EXPO_PUBLIC_HELLO_API_URL` in the Kaiapps EAS preview environment
   to `https://hello-api-staging.koperasi-astra.com` after the
   [staging ingress cutover](../../deploy/staging/README.md#public-mobile-domain-handover).
   Supply `HELLO_ANDROID_FIREBASE_JSON` and `HELLO_IOS_FIREBASE_PLIST` as file
   variables from that same staging project. Verify App Check and the incoming
   JWT against Hello with an account whose imported username is known.
6. Use the existing protected procedure to release staging dispatch. Keep the
   scope row during a dispatch hold so queued private messages retain
   their private classification. Give any targeted notification already submitted
   as an alert by the previous release time to expire at FCM before testing
   delayed delivery. A valid attested refresh can authorize a matching existing
   binding with no route decision. The binding route procedure still governs
   held or retired routes. [Binding route cutover](binding-route-cutover.md)

## Prepare an additive server candidate

`deploy/staging/ops_mobile_cutover.py` renders candidate policy files in a
new private directory. Start with the active protected server and mobile
policy files. The renderer keeps the Firebase project, Android App Check
identity, Android routes, and issuer keys. It adds the approved iOS App Check
identity and FCM route and assigns two unused loopback ports. The output
`server.sha256` binds both rendered files to the expected SERVER lease.

Validate the server with mutual TLS on the candidate port and confirm its
lease matches that digest. Before switching the public mobile gateway, the
release must also verify the approved delivery generation can send through
both routes. Keep the old backend serving the private gateway and any
in-flight requests while the public gateway reloads.

The gateway helper checks the current upstream, patches only the loopback
port on the mounted inode, validates and reloads Nginx, and probes the new
upstream through a fresh gateway connection. The rollback restores and
probes the old upstream. The release controller must hold its operations
lock and supply the readiness and upstream identity probes. The ordinary
staging release procedure still requires its dispatch hold.

Migration 000072 adds the owner-only generation switch for a FULL staging
application with an existing Android route. It uses the same verified
provider configuration, keeps dispatch policy unchanged, and publishes the
generation and iOS route in one transaction. Before invoking it, reserve the
candidate using the existing capacity workflow. Approve both candidate
policy digests, confirm all four candidate leases, and verify that both
delivery instances have registered their generation fences. The active
worker keeps settling previously authorized requests after the switch.
Keep the previous allocation reserved until its process has stopped and the
runtime executor has reconciled and released it.
If the activation connection fails around commit, inspect
`kaiapps_ios_runtime_activations` and the active generation and route before
continuing with ingress. Reverting the ingress only returns mobile traffic
to the previous server. A runtime recovery still has to preserve the active
generation fence and pending delivery evidence.

### Upgrade an active legacy Android worker

An active worker from before migration 000072 cannot report the generation
fence. Use the Android-only bootstrap before the additive iOS switch.

1. Build and verify the replacement image and review the protected runtime
   profile. Use `ops_mobile_cutover.py android-worker` to render the dedicated
   worker login and the profile revision with the pinned image. Install
   migrations 000071 through 000074 and the daemon grants before starting
   a candidate. Use an online migration path with a short lock timeout.
2. Apply `upgrade_staging_worker_profile` against the observed generation,
   profile revision and both policy digests. It preserves the existing
   capacity limits and the active worker's reservation. Approve the new
   executor scope and reserve the Android-only replacement using the new
   profile. Keep the same verified Firebase configuration, source, encryption
   material and Android route. Approve the candidate delivery policy digest
   and reuse the three shared component policies.
3. Verify the candidate's four leases, approved image and registered delivery
   fence. Call `handoff_staging_legacy_delivery` with the exact old and new
   policy digests. If it reports busy, let dispatch continue and retry during a
   natural gap. It changes the generation only when there are no active
   campaign leases or unresolved pending attempts. Queued work stays eligible.
4. Confirm the new generation and Android delivery are healthy. Confirm the
   old worker has exited, then reconcile and release the old allocation.
   Proceed with the additive iOS candidate and public gateway switch.

The legacy worker's old database login cannot claim or charge after the
handoff. Recovery requires a newly approved generation. The ordinary staging
deployment and rollback commands still acquire a hold.

Verify the legacy handoff with the pre-fence worker binary and the isolated
service fixture:

```bash
HELLO_TEST_LEGACY_HANDOFF=1 bash scripts/application-onboarding-preflight-fixture.sh --preflight-services
```

Run the gateway fixture with the pinned staging Nginx image present locally:

```bash
HELLO_TEST_MOBILE_INGRESS=1 python3 -m unittest discover -s deploy/staging -p ops_mobile_cutover_test.py
```

Run the service fixture for the runtime switch. It uses an internal Docker
network and its synthetic Firebase provider:

```bash
bash scripts/application-onboarding-preflight-fixture.sh --preflight-services
```

## Acceptance on two physical phones

- Sign in as two distinct eligible accounts and allow notifications. Confirm
  both installations have current bindings and the expected external IDs.
- Select Broadcast and verify both phones display it. Select one exact
  external ID and verify only that account displays private content. Repeat
  with two selected IDs. Search for an unknown ID and verify no send is queued.
- While Budi is offline, sign out. Restore connectivity and sign in as
  Andi on that phone. Exercise an old Budi signal and the original-version
  Budi logout. Confirm no banner, sound, badge, or fallback message and
  confirm Andi's binding survives.
- With iOS background delivery unavailable, open Kotak Masuk after signing
  in as the intended recipient. Confirm only that account can see the
  prepared private message. Record device, platform, build and observed
  results for each check.
