package applications

import (
	"net/http"
	"strconv"

	"hello/internal/database/sqlc"
	"hello/pkg/response"
)

type campaignRecipient struct {
	UserID          string   `json:"user_id"`
	ExternalID      string   `json:"external_id"`
	SentDevices     int64    `json:"sent_devices"`
	ReceivedDevices int64    `json:"received_devices"`
	FailedDevices   int64    `json:"failed_devices"`
	PendingDevices  int64    `json:"pending_devices"`
	FailureReasons  []string `json:"failure_reasons"`
}

// ListCampaignRecipients reports device outcomes by the owner recorded at preparation.
func (h *Handler) ListCampaignRecipients(w http.ResponseWriter, r *http.Request) {
	id, campaignID, err := campaignPathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	page, search, values, err := readSearchPage(r, "outcome")
	if err != nil {
		writeError(w, err)
		return
	}
	outcome := values.Get("outcome")
	switch outcome {
	case "", "sent", "received", "failed", "pending":
	default:
		writeError(w, errQuery)
		return
	}
	ctx := r.Context()
	appID, err := h.service.campaignHistoryScope(ctx, id, campaignID)
	if err != nil {
		writeError(w, err)
		return
	}
	rows, err := h.service.q.ListScopedCampaignRecipients(ctx, sqlc.ListScopedCampaignRecipientsParams{
		ApplicationID: appID,
		CampaignID:    campaignID,
		AfterID:       page.after,
		Search:        search,
		Outcome:       outcome,
		PageSize:      page.limit + 1,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	result := makeReadPage(rows, page.limit, func(row sqlc.ListScopedCampaignRecipientsRow) (campaignRecipient, string) {
		userID := strconv.FormatInt(row.UserID, 10)
		reasons := row.FailureReasons
		if reasons == nil {
			reasons = []string{}
		}
		return campaignRecipient{
			UserID:          userID,
			ExternalID:      row.ExternalID,
			SentDevices:     row.SentDevices,
			ReceivedDevices: row.ReceivedDevices,
			FailedDevices:   row.FailedDevices,
			PendingDevices:  row.PendingDevices,
			FailureReasons:  reasons,
		}, userID
	})
	response.JSON(w, http.StatusOK, result, "success")
}
