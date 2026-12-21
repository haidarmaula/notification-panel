package applications

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"hello/internal/authz"
	"hello/internal/database/sqlc"
	"hello/pkg/response"

	"github.com/jackc/pgx/v5/pgtype"
)

const campaignReportRowLimit = 1000

var campaignReportZone = time.FixedZone("WIB", 7*60*60)

var (
	errCampaignReportDates = errors.New("choose a valid date range of up to 366 days")
	errCampaignReportSize  = errors.New("this range contains more than 1,000 campaigns; choose a shorter range")
)

type campaignReportCounts struct {
	TargetedUsers int64 `json:"targeted_users"`
	ReceivedUsers int64 `json:"received_users"`
	OpenedUsers   int64 `json:"opened_users"`
	FailedDevices int64 `json:"failed_devices"`
}

type campaignReportRow struct {
	ID       string                `json:"id"`
	Title    string                `json:"title"`
	Status   string                `json:"status"`
	QueuedAt string                `json:"queued_at"`
	Counts   *campaignReportCounts `json:"counts"`
}

func campaignReportRange(start, end string) (time.Time, time.Time, error) {
	from, startErr := time.ParseInLocation(time.DateOnly, start, campaignReportZone)
	to, endErr := time.ParseInLocation(time.DateOnly, end, campaignReportZone)
	if startErr != nil || endErr != nil || from.Year() < 1 || to.Year() >= 9999 ||
		to.Before(from) || !to.Before(from.AddDate(0, 0, 366)) {
		return time.Time{}, time.Time{}, errCampaignReportDates
	}
	return from, to.AddDate(0, 0, 1), nil
}

func (s *Service) campaignReport(ctx context.Context, id pgtype.UUID, from, endBefore time.Time) ([]campaignReportRow, error) {
	scope, err := authz.NewApplicationAuthorizer(s.q).RequireApplication(ctx, id, authz.NotificationsRead)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListCampaignReport(ctx, sqlc.ListCampaignReportParams{
		ApplicationID: scope.ApplicationID,
		StartAt:       pgtype.Timestamptz{Time: from, Valid: true},
		EndBefore:     pgtype.Timestamptz{Time: endBefore, Valid: true},
		RowLimit:      campaignReportRowLimit + 1,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) > campaignReportRowLimit {
		return nil, errCampaignReportSize
	}
	result := make([]campaignReportRow, 0, len(rows))
	for _, row := range rows {
		item := campaignReportRow{
			ID: strconv.FormatInt(row.ID, 10), Title: row.Title, Status: row.Status,
			QueuedAt: row.QueuedAt.Time.In(campaignReportZone).Format(time.RFC3339),
		}
		if row.SnapshotComplete {
			if row.LedgerDevices != row.TargetedDevices {
				return nil, errors.New("inconsistent report preparation snapshot")
			}
			item.Counts = &campaignReportCounts{
				TargetedUsers: row.TargetedUsers, ReceivedUsers: row.ReceivedUsers,
				OpenedUsers: row.OpenedUsers, FailedDevices: row.FailedDevices,
			}
		}
		result = append(result, item)
	}
	return result, nil
}

// GetCampaignReport returns one bounded report row per queued campaign in the requested date range.
func (h *Handler) GetCampaignReport(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	params, err := query(r, "start_date", "end_date")
	if err != nil {
		writeError(w, err)
		return
	}
	from, endBefore, err := campaignReportRange(params.Get("start_date"), params.Get("end_date"))
	if err != nil {
		writeError(w, err)
		return
	}
	rows, err := h.service.campaignReport(r.Context(), id, from, endBefore)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response.JSON(w, http.StatusOK, rows, "success")
}
