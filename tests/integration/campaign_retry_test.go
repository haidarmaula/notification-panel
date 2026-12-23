//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"hello/internal/database/sqlc"
	"hello/internal/dispatch"
	"hello/internal/features/applications"
	"hello/internal/kafka"
	"hello/internal/middleware"
	"hello/internal/token"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestRetryCampaignTargetsOnlyFailedInstallation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	f := newExecutionFixture(t, ctx)
	executionSQL(t, ctx, f, `UPDATE notification_delivery_intents
		SET status='DELIVERED', provider_message_id='fixture', provider_accepted_at=clock_timestamp(),
		    observed_delivered_at=clock_timestamp()
		WHERE id=$1`, f.deliveries[0])
	executionSQL(t, ctx, f, `UPDATE notification_delivery_intents
		SET status='FAILED', failed_at=clock_timestamp(), terminal_reason='ttl_expired'
		WHERE id=$1`, f.deliveries[1])
	executionSQL(t, ctx, f, "UPDATE notifications SET status='COMPLETED',completed_at=clock_timestamp() WHERE id=$1", f.campaign)
	manager := token.NewTokenManager("fixture-access", "fixture-refresh")
	bearer, err := fixtureAccess(ctx, f.q, manager, f.staff, "ADMIN", "")
	require.NoError(t, err)
	claims, err := manager.ParseAccessToken(bearer)
	require.NoError(t, err)
	actor := context.WithValue(ctx, middleware.UserContextKey, claims)
	handler := applications.NewHandler(applications.NewService(f.q, f.pool))
	send := func(method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/retry-failed", strings.NewReader(body)).WithContext(actor)
		r.Header.Set("Content-Type", "application/json")
		r.SetPathValue("app_id", f.project.String())
		r.SetPathValue("campaign_id", strconv.FormatInt(f.campaign, 10))
		w := httptest.NewRecorder()
		if method == http.MethodGet {
			handler.PreviewCampaignRetry(w, r)
		} else {
			handler.RetryCampaignFailedDevices(w, r)
		}
		return w
	}
	preview := send(http.MethodGet, "")
	require.Equal(t, 200, preview.Code, preview.Body.String())
	require.Contains(t, preview.Body.String(), `"eligible_devices":1`)
	changed := send(http.MethodPost, `{"expected_devices":2}`)
	require.Equal(t, 409, changed.Code, changed.Body.String())
	first := send(http.MethodPost, `{"expected_devices":1}`)
	require.Equal(t, 202, first.Code, first.Body.String())
	repeat := send(http.MethodPost, `{"expected_devices":1}`)
	require.Equal(t, 202, repeat.Code, repeat.Body.String())
	require.JSONEq(t, first.Body.String(), repeat.Body.String())
	var accepted struct{ Data applications.Acceptance }
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &accepted))
	retryID, err := strconv.ParseInt(accepted.Data.ID, 10, 64)
	require.NoError(t, err)
	require.NotEqual(t, f.campaign, retryID)

	var origin, source pgtype.UUID
	require.NoError(t, f.pool.QueryRow(ctx, `SELECT origin_epoch,source_epoch
		FROM notification_send_outbox WHERE application_id=$1 AND notification_id=$2`, f.app, retryID).Scan(&origin, &source))
	preparer, err := dispatch.NewPreparer(f.pool)
	require.NoError(t, err)
	_, err = preparer.Prepare(ctx, kafka.ScopedSendRequested{
		SchemaVersion: 1, ApplicationID: f.project.String(), NotificationID: retryID,
		OriginEpoch: origin.String(), SourceEpoch: source.String(),
		RequestedAt: accepted.Data.QueuedAt.Time.UTC(), DeadlineAt: accepted.Data.DeadlineAt.Time.UTC(),
	})
	require.NoError(t, err)
	retryRows, err := f.q.ListScopedCampaignDeliveries(ctx, sqlc.ListScopedCampaignDeliveriesParams{
		ApplicationID: f.app, CampaignID: retryID, AfterID: pgtype.UUID{Valid: true}, PageSize: 20,
	})
	require.NoError(t, err)
	require.Len(t, retryRows, 1)
	original, err := f.q.ListScopedCampaignDeliveries(ctx, sqlc.ListScopedCampaignDeliveriesParams{
		ApplicationID: f.app, CampaignID: f.campaign, AfterID: pgtype.UUID{Valid: true}, PageSize: 20,
	})
	require.NoError(t, err)
	require.Len(t, original, 2)
	require.Equal(t, "DELIVERED", original[0].Status)
	require.Equal(t, "FAILED", original[1].Status)
	require.Equal(t, original[1].InstallationID, retryRows[0].InstallationID)
	require.NotEqual(t, original[0].InstallationID, retryRows[0].InstallationID)
}
