//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"hello/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestCampaignRecipientDeviceOutcomes(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	f := newExecutionFixture(t, ctx)
	executionSQL(t, ctx, f, `UPDATE notification_delivery_intents
		SET status='OPENED', provider_message_id='fixture', provider_accepted_at=clock_timestamp(),
		    observed_opened_at=clock_timestamp()
		WHERE id=$1`, f.deliveries[0])
	executionSQL(t, ctx, f, `UPDATE notification_delivery_intents
		SET status='FAILED', failed_at=clock_timestamp(), terminal_reason='ttl_expired'
		WHERE id=$1`, f.deliveries[1])
	detail := sqlc.ListScopedCampaignDeliveriesParams{
		ApplicationID: f.app, CampaignID: f.campaign, UserID: f.user, Status: "FAILED",
		AfterID: pgtype.UUID{Valid: true}, PageSize: 21,
	}
	failed, err := f.q.ListScopedCampaignDeliveries(ctx, detail)
	require.NoError(t, err)
	require.Len(t, failed, 1)
	require.Equal(t, f.deliveries[1], failed[0].ID)
	require.Equal(t, "FAILED", failed[0].Status)
	require.Equal(t, pgtype.Text{String: "ttl_expired", Valid: true}, failed[0].FailureReason)
	var installation pgtype.UUID
	require.NoError(t, f.pool.QueryRow(ctx, `SELECT i.public_id
		FROM mobile_installations i JOIN notification_delivery_intents d ON (d.application_id,d.installation_id)=(i.application_id,i.id)
		WHERE d.id=$1`, f.deliveries[1]).Scan(&installation))
	require.Equal(t, installation, failed[0].InstallationID)
	detail.UserID++
	failed, err = f.q.ListScopedCampaignDeliveries(ctx, detail)
	require.NoError(t, err)
	require.Empty(t, failed)

	stats, err := f.q.GetCampaignStatistics(ctx, sqlc.GetCampaignStatisticsParams{
		ApplicationID: f.app, NotificationID: f.campaign,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, stats.ProviderAcceptedUsers)
	require.EqualValues(t, 1, stats.ObservedUsers)
	require.EqualValues(t, 1, stats.SubmissionFailedUsers)

	params := sqlc.ListScopedCampaignRecipientsParams{
		ApplicationID: f.app, CampaignID: f.campaign, Search: "EXECUTION", PageSize: 21,
	}
	for _, outcome := range []string{"", "sent", "received", "failed"} {
		params.Outcome = outcome
		rows, err := f.q.ListScopedCampaignRecipients(ctx, params)
		require.NoError(t, err)
		require.Equal(t, []sqlc.ListScopedCampaignRecipientsRow{{
			UserID: f.user, ExternalID: "execution-user", SentDevices: 1,
			ReceivedDevices: 1, FailedDevices: 1, FailureReasons: []string{"ttl_expired"},
		}}, rows)
	}
	for _, change := range []func(*sqlc.ListScopedCampaignRecipientsParams){
		func(p *sqlc.ListScopedCampaignRecipientsParams) { p.Outcome = "pending" },
		func(p *sqlc.ListScopedCampaignRecipientsParams) { p.Search = "%" },
		func(p *sqlc.ListScopedCampaignRecipientsParams) { p.AfterID = f.user },
		func(p *sqlc.ListScopedCampaignRecipientsParams) { p.ApplicationID++ },
		func(p *sqlc.ListScopedCampaignRecipientsParams) { p.CampaignID++ },
	} {
		filtered := params
		change(&filtered)
		rows, err := f.q.ListScopedCampaignRecipients(ctx, filtered)
		require.NoError(t, err)
		require.Empty(t, rows)
	}
}
