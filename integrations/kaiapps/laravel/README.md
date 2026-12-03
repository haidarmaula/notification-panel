# Kaiapps staging mobile issuer

Copy [HelloMobileIssuer.php](HelloMobileIssuer.php) to
`app/Services/HelloMobileIssuer.php` in the Laravel backend. It uses PHP 8.2+
and the Sodium extension. The component serves one configured Hello application
and expects the Laravel caller to supply a subject from an authenticated KAI
session.

## Laravel endpoint

Register a POST endpoint inside the existing **authenticated KAI staging**
middleware group. Point Kaiapps' `EXPO_PUBLIC_HELLO_SESSION_URL` at its HTTPS
address. Kaiapps sends its KAI bearer token and a JSON body with `app_id` and
a Boolean `enrollment`.

1. Validate the session and derive the stable KAI account ID on the server.
   Configure the same subject in Hello's app-scoped mobile identity mapping.
   Authorize the configured staging app for this account and environment.
   Return 401 for an invalid session and 403 when the account or app is outside
   the authorized staging scope.
2. For `enrollment: false`, call
   `issueForAuthenticatedSubject($appId, $verifiedSubject)`.
3. For `enrollment: true`, also verify installation origin according to the
   app's approved Hello enrollment policy. The request flag and app ID carry
   no origin authority. Once the verification succeeds, call
   `issueForVerifiedEnrollment($appId, $verifiedSubject)`. Return 403 if the
   verifier denies enrollment or is unavailable.
4. Return the method's result as the top-level JSON object with
   `Cache-Control: no-store`. The app sends the returned `token` and, when
   present, `origin` directly to Hello and registers its own FCM token there.
   Keep credentials and signing keys out of request logs.

The caller owns KAI session validation, build or origin verification, and
account authorization. For a restricted staging pilot, use the enrollment
evidence approved for that cohort. The current Kaiapps request carries no
platform attestation. If the approved policy requires it, extend the client
and endpoint together before enabling enrollment under that policy.

## Configuration

The Hello operator generates two Ed25519 key pairs under **Mobile issuer keys**
on the staging application's **Notification setup** page. Receive the private
values through the approved secret store and configure `mobileSeedBase64` and
`originSeedBase64` in the Laravel staging secret store. Keep the original public
download with the Hello operator. Use `verificationKeys()` to confirm the
Laravel configuration derives the same two public keys. Configure the canonical
app UUID, namespace, mobile issuer, mobile audience, mobile purpose, origin issuer,
and origin audience to match the approved Hello policy.

The mobile JWT lasts 10 minutes. The origin assertion lasts 90 seconds and
binds the configured app, account, namespace, and exact returned mobile JWT.
Hello consumes its nonce once. Request fresh enrollment evidence after an
enrollment failure.

Replacing the active pilot's issuer or keys requires a reviewed Hello trust
change. Follow the [Hello staging cutover runbook](../../../docs/runbooks/kaiapps-issuer-cutover.md).
Start the staging rollout with two known KAI accounts, verify their
Hello mappings and device registrations, and test logout before approving
delivery to the new devices.

## Interoperability check

From the Hello repository, run
`go test -tags issuerinterop ./internal/installation -run TestKaiappsLaravelIssuer`
with PHP and Sodium available on the path. `HELLO_ISSUER_PHP` can point to
an alternate PHP executable. The fixture uses disposable signing keys and
checks the real Hello verifiers without calling Laravel or Firebase.
