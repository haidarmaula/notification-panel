//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hello/internal/database/sqlc"
	"hello/internal/features/applications"
	"hello/internal/installation"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

type attestedKaiappsFixture struct{ *pgxpool.Pool }

func (f attestedKaiappsFixture) BeginTx(ctx context.Context, options pgx.TxOptions) (pgx.Tx, error) {
	tx, err := f.Pool.BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('hello.app_check_verified', '1', true)"); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func TestKaiappsStaging(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	f := newReplayRegistrationFixture(t, ctx)
	f.acceptedEvent(t, ctx)

	cohort := replayUUID(t, ctx, f.pool)
	_, err := f.pool.Exec(ctx, "UPDATE application_onboarding SET environment='staging' WHERE application_id=$1", f.app)
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO kaiapps_staging_push(application_id,cohort_id,origin_epoch,source_epoch,android_route,provider_namespace)
		SELECT $1,$2,origin_epoch,source_epoch,'staging-android','firebase-staging' FROM notification_runtime`, f.app, cohort)
	require.NoError(t, err)
	addUser := func(name string) int64 {
		var id int64
		require.NoError(t, f.pool.QueryRow(ctx, "INSERT INTO users(application_id,external_id) VALUES($1,$2) RETURNING id", f.app, name).Scan(&id))
		return id
	}
	budi, andi := addUser("budi"), addUser("andi")
	_ = addUser("registered-account-with-no-phone")

	role := fmt.Sprintf("kaiapps_fixture_%d", time.Now().UnixNano())
	login := pgx.Identifier{role}.Sanitize()
	schema := pgx.Identifier{strings.Split(f.pool.Config().ConnConfig.RuntimeParams["search_path"], ",")[0]}.Sanitize()
	_, err = f.pool.Exec(ctx, "CREATE ROLE "+login+" LOGIN PASSWORD 'fixture-only'")
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := f.pool.Exec(cleanup, "DROP OWNED BY "+login+"; DROP ROLE "+login)
		require.NoError(t, err)
	})
	_, err = f.pool.Exec(ctx, "GRANT USAGE ON SCHEMA "+schema+" TO "+login+"; "+
		"GRANT SELECT,UPDATE ON applications,users TO "+login+"; "+
		"GRANT SELECT ON device_tokens TO "+login+"; "+
		"GRANT SELECT(application_id) ON kaiapps_staging_push TO "+login+"; "+
		"GRANT SELECT,INSERT,UPDATE ON mobile_installations,installation_bindings TO "+login+"; "+
		"GRANT USAGE ON SEQUENCE mobile_installations_id_seq,installation_bindings_id_seq TO "+login+"; "+
		"GRANT EXECUTE ON FUNCTION approve_kaiapps_staging_route(bigint,bigint), provision_kaiapps_identity(bigint,text,text,text,timestamptz) TO "+login)
	require.NoError(t, err)
	cfg := f.pool.Config()
	cfg.ConnConfig.User, cfg.ConnConfig.Password = role, "fixture-only"
	server, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	defer server.Close()

	protector, err := installation.NewProtector(1, map[int32][]byte{1: bytes.Repeat([]byte{1}, 32)}, bytes.Repeat([]byte{2}, 32))
	require.NoError(t, err)
	lifecycle, err := installation.NewLifecycle(attestedKaiappsFixture{server}, protector)
	require.NoError(t, err)
	route := installation.Route{Namespace: "firebase-staging", Key: "staging-android",
		Platform: "ANDROID", AddressType: installation.FCMRegistrationToken}
	budiPrincipal := installation.Principal{ApplicationID: f.app, UserID: budi}
	andiPrincipal := installation.Principal{ApplicationID: f.app, UserID: andi}
	budiPhone, err := lifecycle.Enroll(ctx, budiPrincipal, route, "budi-fcm")
	require.NoError(t, err)
	previous, err := installation.NewLifecycle(server, protector)
	require.NoError(t, err)
	andiPhone, err := previous.Enroll(ctx, andiPrincipal, route, "andi-fcm")
	require.NoError(t, err)
	var oldBinding int64
	require.NoError(t, f.pool.QueryRow(ctx, `SELECT b.id FROM installation_bindings b
		JOIN mobile_installations i ON (i.application_id,i.id)=(b.application_id,b.installation_id)
		WHERE i.public_id=$1`, andiPhone.State.PublicID).Scan(&oldBinding))
	approval := sqlc.ApproveKaiappsStagingRouteParams{ApplicationID: f.app, BindingID: oldBinding}
	countRoutes := func(want int) {
		t.Helper()
		var count int
		require.NoError(t, f.pool.QueryRow(ctx, "SELECT count(*) FROM current_binding_routes WHERE application_id=$1", f.app).Scan(&count))
		require.Equal(t, want, count)
	}
	require.NoError(t, sqlc.New(server).ApproveKaiappsStagingRoute(ctx, approval))
	countRoutes(1)
	tx, err := (attestedKaiappsFixture{server}).BeginTx(ctx, pgx.TxOptions{})
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	require.NoError(t, sqlc.New(tx).ApproveKaiappsStagingRoute(ctx, approval))
	require.NoError(t, tx.Commit(ctx))
	countRoutes(2)

	assertAudienceDevices := func(userID int64, want int) {
		t.Helper()
		devices, err := sqlc.New(server).ListScopedUserDevices(ctx, sqlc.ListScopedUserDevicesParams{
			ApplicationID: f.app, UserID: userID, PageSize: 10,
		})
		require.NoError(t, err)
		require.Len(t, devices, want)
		for _, device := range devices {
			require.Equal(t, "ANDROID", device.Platform)
			require.True(t, device.IsActive)
		}
	}
	assertAudienceDevices(budi, 1)
	assertAudienceDevices(andi, 1)
	assertAudienceSummary := func(wantUsers int64) {
		t.Helper()
		summary, err := sqlc.New(server).GetScopedAudienceSummary(ctx, sqlc.GetScopedAudienceSummaryParams{
			ApplicationID: f.app, Search: "BUDI",
		})
		require.NoError(t, err)
		require.GreaterOrEqual(t, summary.TotalUsers, int64(3))
		require.Equal(t, int64(1), summary.MatchingUsers)
		require.Equal(t, wantUsers, summary.UsersWithActiveDevices)
		require.Equal(t, int64(2), summary.ActiveDevices)
	}
	assertAudienceSummary(2)

	prepare := func(campaign int64, want int64) {
		ready, err := f.q.CampaignAcceptanceReady(ctx, sqlc.CampaignAcceptanceReadyParams{
			ApplicationID: f.app, CampaignID: campaign, PilotCohort: cohort,
		})
		require.NoError(t, err)
		require.True(t, ready)
		count, err := f.q.InsertPreparationIntents(ctx, sqlc.InsertPreparationIntentsParams{
			ApplicationID: f.app, NotificationID: campaign, PilotCohort: cohort,
		})
		require.NoError(t, err)
		require.True(t, count.Supported && count.Covered)
		require.Equal(t, want, count.EligibleDevices)
	}
	prepare(f.campaign, 2)

	var private int64
	image := []byte("image fixture")
	require.NoError(t, f.pool.QueryRow(ctx, "INSERT INTO notifications(application_id,title,body,created_by,image_bytes) VALUES($1,'Budi','Private',$2,$3) RETURNING id",
		f.app, f.staff, image).Scan(&private))
	_, err = f.q.CreateScopedCampaignTarget(ctx, sqlc.CreateScopedCampaignTargetParams{
		ApplicationID: f.app, NotificationID: private, TargetType: "INDIVIDUAL", UserID: pgtype.Int8{Int64: budi, Valid: true},
	})
	require.NoError(t, err)
	prepare(private, 1)
	_, err = f.q.CreateScopedCampaignTarget(ctx, sqlc.CreateScopedCampaignTargetParams{
		ApplicationID: f.app, NotificationID: private, TargetType: "INDIVIDUAL", UserID: pgtype.Int8{Int64: 999999, Valid: true},
	})
	require.ErrorIs(t, err, pgx.ErrNoRows)

	checkInbox := func(user int64, want int) {
		messages, err := f.q.ListMobileInbox(ctx, sqlc.ListMobileInboxParams{ApplicationID: f.app, UserID: user})
		require.NoError(t, err)
		require.Len(t, messages, want)
	}
	checkInbox(budi, 1)
	checkInbox(andi, 0)
	checkKaiappsInboxHTTP(t, ctx, f, budi, private, image)
	_, err = f.q.GetMobileInboxImage(ctx, sqlc.GetMobileInboxImageParams{
		ApplicationID: f.app, UserID: andi, NotificationID: private,
	})
	require.ErrorIs(t, err, pgx.ErrNoRows)

	var delivery pgtype.UUID
	require.NoError(t, f.pool.QueryRow(ctx, "SELECT id FROM notification_delivery_intents WHERE notification_id=$1", private).Scan(&delivery))
	signal := sqlc.GetMobileInboxSignalParams{ApplicationID: f.app, UserID: budi, DeliveryID: delivery,
		InstallationID: budiPhone.State.PublicID, OwnerEpoch: budiPhone.State.OwnerEpoch}
	_, err = f.q.GetMobileInboxSignal(ctx, signal)
	require.NoError(t, err)
	updated, err := lifecycle.Apply(ctx, andiPrincipal, installation.Change{
		InstallationID: budiPhone.State.PublicID, Proof: budiPhone.Proof, ExpectedVersion: budiPhone.State.Version,
		Operation: installation.SwitchOwner, Route: route, Address: "budi-fcm",
	})
	require.NoError(t, err)
	require.Greater(t, updated.OwnerEpoch, budiPhone.State.OwnerEpoch)
	assertAudienceDevices(budi, 0)
	assertAudienceDevices(andi, 2)
	assertAudienceSummary(1)
	_, err = lifecycle.Apply(ctx, budiPrincipal, installation.Change{
		InstallationID: budiPhone.State.PublicID, Proof: budiPhone.Proof, ExpectedVersion: budiPhone.State.Version,
		Operation: installation.Logout,
	})
	require.ErrorIs(t, err, installation.ErrNotFound)
	snapshot, err := lifecycle.ReadState(ctx, andiPrincipal, budiPhone.State.PublicID, budiPhone.Proof)
	require.NoError(t, err)
	require.True(t, snapshot.HasActiveBinding)
	_, err = f.q.GetMobileInboxSignal(ctx, signal)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	checkInbox(budi, 1)
	checkInbox(andi, 0)
	_, err = f.pool.Exec(ctx, "UPDATE notifications SET image_bytes=$1 WHERE id=$2", image, f.campaign)
	require.NoError(t, err)
	checkInbox(budi, 2)
	checkInbox(andi, 1)
	_, err = f.pool.Exec(ctx, "UPDATE notifications SET archived_at=now() WHERE application_id=$1 AND id=$2", f.app, private)
	require.NoError(t, err)
	checkInbox(budi, 1)
	checkInbox(andi, 1)
	_, err = f.q.GetMobileInboxImage(ctx, sqlc.GetMobileInboxImageParams{
		ApplicationID: f.app, UserID: budi, NotificationID: private,
	})
	require.ErrorIs(t, err, pgx.ErrNoRows)
	checkKaiappsProvisioning(t, ctx, f, server)
}

func checkKaiappsInboxHTTP(t *testing.T, ctx context.Context, f replayRegistrationFixture, owner int64, notification int64, image []byte) {
	t.Helper()
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{17}, ed25519.SeedSize))
	const namespace = "kaiapps-fixture"
	policy, err := json.Marshal(map[string]any{
		"current_key_version": 1, "fingerprint_key": bytes.Repeat([]byte{2}, 32),
		"encryption_keys": []map[string]any{{"version": 1, "key": bytes.Repeat([]byte{1}, 32)}},
		"projects": []map[string]any{{
			"app_id": f.project.String(), "issuer": "mobile", "audience": "fixture-app", "purpose": "access",
			"namespace": namespace, "verification_key": key.Public().(ed25519.PublicKey),
			"app_check": map[string]string{"project_number": "123", "android_app_id": "1:123:android:abcd"},
			"routes": []map[string]string{{"platform": "ANDROID", "address_type": installation.FCMRegistrationToken,
				"provider_namespace": "firebase-staging", "provider_route_key": "staging-android"}},
		}},
	})
	require.NoError(t, err)
	runtime, err := installation.LoadRuntime(bytes.NewReader(policy), f.q, f.pool)
	require.NoError(t, err)
	mux := http.NewServeMux()
	applications.RegisterMobileLifecycle(mux, runtime)
	token := lifecycleSessionBearer(t, key, time.Now().Add(time.Minute))
	read := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/apps/"+f.project.String()+"/mobile/inbox", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response
	}
	require.Equal(t, http.StatusUnauthorized, read("{}").Code)
	_, err = f.pool.Exec(ctx, "INSERT INTO mobile_identities(application_id,identity_namespace,subject,user_id) VALUES($1,$2,'owner',$3)",
		f.app, namespace, owner)
	require.NoError(t, err)
	response := read("{}")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"title":"Budi"`)
	require.NotContains(t, response.Body.String(), `"title":"Replay"`)
	require.Contains(t, response.Body.String(), `"has_image":true`)
	require.NotContains(t, response.Body.String(), `"image":`)

	find := read(fmt.Sprintf(`{"notification_id":"%d"}`, notification))
	require.Equal(t, http.StatusOK, find.Code, find.Body.String())
	require.Equal(t, "no-store", find.Header().Get("Cache-Control"))
	var body struct {
		Data []installation.InboxMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(find.Body.Bytes(), &body))
	require.Len(t, body.Data, 1)
	require.Equal(t, image, body.Data[0].Image)
	require.Equal(t, http.StatusBadRequest, read(fmt.Sprintf(`{"notification_id":"%d","before":"2"}`, notification)).Code)
}

func checkKaiappsProvisioning(t *testing.T, ctx context.Context, f replayRegistrationFixture, server *pgxpool.Pool) {
	t.Helper()
	q := sqlc.New(server)
	input := sqlc.ProvisionKaiappsIdentityParams{
		ApplicationID: f.app, IdentityNamespace: "kai-apps-staging-pilot", Subject: "stable-account-id",
		ExternalID: "new-staging-username", SessionExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Minute), Valid: true},
	}
	user, err := q.ProvisionKaiappsIdentity(ctx, input)
	require.NoError(t, err)
	repeated, err := q.ProvisionKaiappsIdentity(ctx, input)
	require.NoError(t, err)
	require.Equal(t, user, repeated)
	resolved, err := f.q.ResolveMobileIdentity(ctx, sqlc.ResolveMobileIdentityParams{
		ApplicationID: f.app, IdentityNamespace: input.IdentityNamespace, Subject: input.Subject,
		ExternalID: pgtype.Text{String: input.ExternalID, Valid: true},
	})
	require.NoError(t, err)
	require.Equal(t, user, resolved)
	for _, test := range []struct {
		name   string
		change func(*sqlc.ProvisionKaiappsIdentityParams)
	}{
		{"username in use", func(p *sqlc.ProvisionKaiappsIdentityParams) { p.Subject = "another-account" }},
		{"username changed", func(p *sqlc.ProvisionKaiappsIdentityParams) { p.ExternalID = "different-username" }},
		{"other namespace", func(p *sqlc.ProvisionKaiappsIdentityParams) { p.IdentityNamespace = "untrusted" }},
		{"expired token", func(p *sqlc.ProvisionKaiappsIdentityParams) { p.SessionExpiresAt.Time = time.Now().Add(-time.Minute) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			conflict := input
			test.change(&conflict)
			_, err := q.ProvisionKaiappsIdentity(ctx, conflict)
			require.ErrorIs(t, err, pgx.ErrNoRows)
		})
	}
	_, err = f.pool.Exec(ctx, "UPDATE users SET status='INACTIVE' WHERE id=$1", user)
	require.NoError(t, err)
	_, err = q.ProvisionKaiappsIdentity(ctx, input)
	require.ErrorIs(t, err, pgx.ErrNoRows)
}
