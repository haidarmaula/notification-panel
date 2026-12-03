# Kaiapps staging issuer cutover

Use this procedure after the staging database and CD receiver accept schema 64.
It replaces the two mobile verification keys while retaining the app, provider,
runtime generation, worker, identity namespace, and existing installations.
Both issuer names, audiences and purposes stay unchanged. Share those values
from the approved policy with the Laravel owner.

## Prepare the reviewed change

1. Open the staging application's **Notification setup** in Hello. Under
   **Mobile issuer keys**, select **Generate issuer keys**, then download the
   Hello public keys and the issuer private keys separately. Use a supported
   browser over HTTPS. The browser generates both pairs, and the public
   download contains the app UUID and the two verification keys for the plan.
   Transfer the one-time private download through the approved secret store
   and delete the local copy after transfer. Its `mobileSeedBase64` and
   `originSeedBase64` fields each hold a standard Base64-encoded 32-byte
   Ed25519 seed for the login backend. Generation leaves the current
   verification keys active until the cutover below.
2. Obtain the stable subjects of the approved accounts from Laravel. Confirm
   the server-side enrollment authorization and match each subject to a
   reviewed Hello external user ID. Mark `create_user: true` only when the
   manifest explicitly approves a new staging-only user with that ID.
3. In a protected workspace, obtain the exact bytes the active server reads
   for `server.json` and `mobile-policy.json`. Include the live app UUID, runtime
   generation, and both epochs in the reviewed JSON plan.

   ```json
   {
     "app_id": "<canonical-application-uuid>",
     "generation": 4,
     "origin_epoch": "<reviewed-origin-uuid>",
     "source_epoch": "<reviewed-source-uuid>",
     "verification_key": "<standard-base64-mobile-public-key>",
     "origin_key": "<standard-base64-origin-public-key>",
     "accounts": [
       {"subject": "<verified-kai-subject>", "external_id": "<reviewed-hello-user-id>", "create_user": false}
     ]
   }
   ```

4. Generate the candidates and transaction scripts. The output directory must
   be new. Keep all output private because the mobile policies contain
   protected values and the SQL contains account mappings.

   ```sh
   go run scripts/staging-kaiapps-issuer.go \
     -server-policy /protected/server.json \
     -mobile-policy /protected/mobile-policy.json \
     -plan /protected/reviewed-issuer.json \
     -out /protected/kaiapps-issuer-cutover
   ```

   If the protected VM has no Go toolchain, build the generator for the VM
   platform and transfer the executable. Run it beside the protected policy
   files on the VM.

## Apply and verify

Obtain approval for the exact VM changes and take a fresh encrypted backup.
Serialize this operation with CD and the staging operations lock. Keep the app
dispatch policy `HELD` and verify that the global runtime is open, the queue is
empty, there is one active reservation, and the reviewed policies and epochs
still match.

1. Stop just the active server. Confirm it stopped and wait for the previous
   SERVER lease to expire. Keep the approved delivery worker running.
2. Install the candidate in the same protected, read-only mobile policy mount.
   Retain the original bytes and file custody for rollback. Apply
   `cutover.sql` as the staging database schema owner with psql
   `ON_ERROR_STOP=1`. The transaction compares the old digest, records the
   digest change, and inserts the reviewed account mappings. A conflicting
   subject, inactive account, or external ID belonging to another app aborts
   the entire transaction.
3. Start the server and verify HTTPS readiness and a fresh SERVER lease with
   the new digest. Check that the other three component leases are fresh and
   the app is still held. Test the accepted and rejected credential paths
   before enabling Kaiapps' Laravel endpoint for the cohort.
4. Register the cohort's devices and test logout before using a reviewed
   [binding route approval](binding-route-cutover.md). Account mappings grant
   no delivery route. Keep dispatch held until the pilot plan is approved.

If verification fails, leave dispatch held. Stop the candidate server and
wait for its lease to expire. If the SQL cutover committed, restore the old
policy and use `rollback.sql` under the same locks. This records the reverse
digest rotation and keeps correctly inserted staging account mappings for
review. If the SQL cutover did not commit, only restore the policy bytes.
Restart the original policy and verify its SERVER lease before releasing the
operations lock.

The rotation is intentionally limited to the single active staging reservation.
Changing one shared server digest with several active reservations requires a
coordinated change to every affected SERVER scope.

## Map later accounts without rotating keys

Use the same generator with `-map-only` and the active policies. Keep the app
UUID, epochs, generation, and reviewed accounts in the plan. Omit both key
fields. Run the generated `map-accounts.sql` under the operations lock while
staging dispatch is held and the matching SERVER lease is fresh. Exact
mappings can be applied again. Conflicts abort the whole batch. This operation
does not restart any service or grant any device delivery route.
