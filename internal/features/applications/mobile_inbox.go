package applications

import (
	"net/http"

	"hello/internal/httprequest"
	"hello/internal/installation"
	"hello/pkg/response"
)

func (h mobileLifecycle) inbox(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := query(r); err != nil {
		writeError(w, err)
		return
	}
	if !h.runtime.RequiresAppCheck(id) {
		response.JSON(w, http.StatusNotFound, nil, "inbox not found")
		return
	}
	var body struct {
		Before       string  `json:"before"`
		Notification *string `json:"notification_id"`
		Delivery     string  `json:"delivery_id"`
		Installation string  `json:"installation_id"`
		OwnerEpoch   string  `json:"owner_epoch"`
	}
	if !httprequest.DecodeStrictJSONObject(w, r, &body, httprequest.DefaultJSONLimit, "before", "notification_id", "delivery_id", "installation_id", "owner_epoch") {
		return
	}
	var query installation.InboxQuery
	switch {
	case body.Delivery != "" || body.Installation != "" || body.OwnerEpoch != "":
		epoch, ok := campaignReferenceID(body.OwnerEpoch)
		if !ok || body.Before != "" || body.Notification != nil || !uuidPattern.MatchString(body.Delivery) || !uuidPattern.MatchString(body.Installation) ||
			query.Delivery.Scan(body.Delivery) != nil || query.Installation.Scan(body.Installation) != nil {
			badBody(w)
			return
		}
		query.OwnerEpoch = epoch.Int64
	case body.Notification != nil:
		notification, ok := campaignReferenceID(*body.Notification)
		if !ok || body.Before != "" {
			badBody(w)
			return
		}
		query.Notification = notification
	case body.Before != "":
		before, ok := campaignReferenceID(body.Before)
		if !ok {
			badBody(w)
			return
		}
		query.Before = before
	}
	session, err := h.runtime.Authority.AuthenticateSession(r.Context(), id, mobileBearer(r))
	if err != nil {
		mobileError(w, err)
		return
	}
	items, err := h.runtime.ReadInbox(r.Context(), session, query)
	if err != nil {
		mobileError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, items, "success")
}
