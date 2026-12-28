//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"hello/internal/database"
	"hello/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestScopedCampaignListFilters(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := database.New(ctx, databaseURL)
	require.NoError(t, err)
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()

	insert := func(query string, args ...any) int64 {
		t.Helper()
		var id int64
		require.NoError(t, tx.QueryRow(ctx, query, args...).Scan(&id))
		return id
	}
	app := insert("INSERT INTO applications(key,name) VALUES('campaign-list-a','Campaign List A') RETURNING id")
	otherApp := insert("INSERT INTO applications(key,name) VALUES('campaign-list-b','Campaign List B') RETURNING id")
	staff := insert(`INSERT INTO staff_users(role_id,name,email,password_hash)
		SELECT id,'Campaign list','campaign-list@example.invalid','fixture' FROM roles
		WHERE name='SUPER_ADMIN' RETURNING id`)
	add := func(appID int64, title, status string) int64 {
		return insert(`INSERT INTO notifications(application_id,title,body,created_by,status)
			VALUES($1,$2,'Fixture',$3,$4) RETURNING id`, appID, title, staff, status)
	}
	draft := add(app, "Service reminder", "DRAFT")
	older := add(app, "Service reminder", "COMPLETED")
	newer := add(app, "Service outage", "FAILED")
	add(otherApp, "Service reminder", "COMPLETED")
	newestDraft := add(app, "Later draft", "DRAFT")

	q := sqlc.New(tx)
	filter := sqlc.ListScopedCampaignsParams{ApplicationID: app, PageSize: 1, Search: "REMINDER", Status: "COMPLETED"}
	rows, err := q.ListScopedCampaigns(ctx, filter)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, older, rows[0].ID)
	require.True(t, rows[0].UpdatedAt.Valid)
	require.False(t, rows[0].TargetedUsers.Valid)

	filter = sqlc.ListScopedCampaignsParams{ApplicationID: app, PageSize: 1}
	rows, err = q.ListScopedCampaigns(ctx, filter)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, draft, rows[0].ID, "the unfiltered cursor remains ascending")

	filter.NewestFirst = true
	rows, err = q.ListScopedCampaigns(ctx, filter)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, newestDraft, rows[0].ID)
	filter.AfterID = newestDraft
	rows, err = q.ListScopedCampaigns(ctx, filter)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, newer, rows[0].ID)

	filter.AfterID = 0
	filter.NewestFirst = false
	filter.DeliveryOnly = true
	rows, err = q.ListScopedCampaigns(ctx, filter)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, newer, rows[0].ID)
	filter.AfterID = newer
	rows, err = q.ListScopedCampaigns(ctx, filter)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, older, rows[0].ID)
	filter.AfterID = older
	rows, err = q.ListScopedCampaigns(ctx, filter)
	require.NoError(t, err)
	require.Empty(t, rows)

	_, err = tx.Exec(ctx, "UPDATE notifications SET archived_at=now() WHERE application_id=$1 AND id IN ($2,$3)", app, draft, older)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `UPDATE notifications n SET origin_epoch=r.origin_epoch, source_epoch=r.source_epoch
		FROM notification_runtime r WHERE n.application_id=$1 AND n.id IN ($2,$3)`, app, older, newer)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO notification_preparations
		(notification_id,application_id,origin_epoch,source_epoch,resolved_user_count,eligible_user_count,eligible_device_count)
		SELECT id,application_id,origin_epoch,source_epoch,CASE WHEN id=$2 THEN 7 ELSE 0 END,0,0
		FROM notifications WHERE application_id=$1 AND id IN ($2,$3)`, app, older, newer)
	require.NoError(t, err)
	rows, err = q.ListScopedCampaigns(ctx, sqlc.ListScopedCampaignsParams{ApplicationID: app, PageSize: 10})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, newer, rows[0].ID)
	require.Equal(t, newestDraft, rows[1].ID)

	rows, err = q.ListScopedCampaigns(ctx, sqlc.ListScopedCampaignsParams{ApplicationID: app, PageSize: 10, DeliveryOnly: true})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, older, rows[1].ID, "archived campaigns remain visible in delivery history")

	for _, tc := range []struct {
		archive string
		want    int64
		targets int64
	}{{"unarchived", newer, 0}, {"archived", older, 7}} {
		rows, err = q.ListScopedCampaigns(ctx, sqlc.ListScopedCampaignsParams{
			ApplicationID: app, PageSize: 10, DeliveryOnly: true, Archive: tc.archive,
		})
		require.NoError(t, err)
		require.Len(t, rows, 1, tc.archive)
		require.Equal(t, tc.want, rows[0].ID, tc.archive)
		require.True(t, rows[0].TargetedUsers.Valid)
		require.Equal(t, tc.targets, rows[0].TargetedUsers.Int64)
	}

	_, err = q.LockScopedCampaign(ctx, sqlc.LockScopedCampaignParams{ApplicationID: app, CampaignID: draft})
	require.ErrorIs(t, err, pgx.ErrNoRows, "archived drafts cannot be modified")
}
