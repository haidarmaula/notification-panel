package applications

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"hello/internal/audit"
	"hello/internal/authz"
	"hello/internal/database/sqlc"
	"hello/internal/httprequest"
	"hello/pkg/response"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var errRetrySelectionChanged = errors.New("eligible failed devices changed; review the updated retry count")

type campaignRetryPreview struct {
	EligibleDevices int64  `json:"eligible_devices"`
	RetryCampaignID string `json:"retry_campaign_id,omitempty"`
	Held            bool   `json:"held,omitempty"`
}

// PreviewCampaignRetry returns the currently eligible device count or an existing retry.
func (h *Handler) PreviewCampaignRetry(w http.ResponseWriter, r *http.Request) {
	id, source, err := campaignPath(r)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx := r.Context()
	q := h.service.q
	scope, err := authz.NewApplicationAuthorizer(q).RequireApplication(ctx, id, authz.NotificationsSend)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := q.GetScopedCampaignID(ctx, sqlc.GetScopedCampaignIDParams{ApplicationID: scope.ApplicationID, CampaignID: source}); err != nil {
		writeError(w, campaignLookupError(err))
		return
	}
	preview := campaignRetryPreview{}
	existing, err := q.GetCampaignRetry(ctx, sqlc.GetCampaignRetryParams{ApplicationID: scope.ApplicationID, SourceID: source})
	if err == nil {
		preview.RetryCampaignID = strconv.FormatInt(existing.ID, 10)
	} else if errors.Is(err, pgx.ErrNoRows) {
		runtime, err := q.LockNotificationRuntime(ctx)
		if err != nil {
			writeError(w, err)
			return
		}
		// Preview uses the current policy; acceptance rechecks it under transaction locks.
		policy, err := q.GetApplicationDispatchPolicy(ctx, scope.ApplicationID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, err)
			return
		}
		preview.Held = err != nil || runtime.Sealed || runtime.MigrationHold || policy.HoldNew || !policy.CoverageApproved
		if !preview.Held {
			preview.EligibleDevices, err = q.CountEligibleCampaignRetryDevices(ctx, sqlc.CountEligibleCampaignRetryDevicesParams{
				ApplicationID: scope.ApplicationID, SourceID: source, PilotCohort: policy.PilotCohort,
			})
			if err != nil {
				writeError(w, err)
				return
			}
		}
	} else {
		writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, preview, "success")
}

func (s *Service) retryFailedDevices(ctx context.Context, id pgtype.UUID, source, expected int64) (Acceptance, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result Acceptance
	err := s.writeAcceptance(ctx, id, authz.NotificationsSend, func(ctx context.Context, q *sqlc.Queries, runtime sqlc.LockNotificationRuntimeRow, app sqlc.Application, scope authz.ApplicationPrincipal) error {
		// Serialize all requests for this source, including those from different staff sessions.
		if _, err := q.LockCampaignAcceptance(ctx, sqlc.LockCampaignAcceptanceParams{ApplicationID: app.ID, CampaignID: source}); err != nil {
			return campaignLookupError(err)
		}
		existing, err := q.GetCampaignRetry(ctx, sqlc.GetCampaignRetryParams{ApplicationID: app.ID, SourceID: source})
		if err == nil {
			result = acceptanceSnapshot(existing.ID, existing.QueuedAt, existing.DeadlineAt)
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		policy, err := acceptancePolicy(ctx, q, runtime, app.ID)
		if err != nil {
			return err
		}
		retryID, err := q.CreateCampaignRetryDraft(ctx, sqlc.CreateCampaignRetryDraftParams{ApplicationID: app.ID, StaffID: scope.Staff.ID, SourceID: source})
		if errors.Is(err, pgx.ErrNoRows) {
			return errRetrySelectionChanged
		}
		if err != nil {
			return err
		}
		if err := q.CreateCampaignRetry(ctx, sqlc.CreateCampaignRetryParams{ApplicationID: app.ID, SourceID: source, RetryID: retryID}); err != nil {
			return err
		}
		frozen, err := q.FreezeCampaignRetryTargets(ctx, sqlc.FreezeCampaignRetryTargetsParams{
			ApplicationID: app.ID, SourceID: source, RetryID: retryID, PilotCohort: policy.PilotCohort,
		})
		if err != nil {
			return err
		}
		if frozen != expected {
			return errRetrySelectionChanged
		}
		queued, err := q.QueueScopedCampaign(ctx, sqlc.QueueScopedCampaignParams{
			ApplicationID: app.ID, CampaignID: retryID, PushTtlSeconds: policy.PushTtlSeconds,
			OriginEpoch: runtime.OriginEpoch, SourceEpoch: runtime.SourceEpoch,
		})
		if err != nil {
			return campaignLookupError(err)
		}
		if err := q.InsertSendOutbox(ctx, sqlc.InsertSendOutboxParams{
			ApplicationID: app.ID, NotificationID: retryID, RequestedAt: queued.QueuedAt, DeadlineAt: queued.DeadlineAt,
			OriginEpoch: runtime.OriginEpoch, SourceEpoch: runtime.SourceEpoch,
		}); err != nil {
			return err
		}
		result = acceptanceSnapshot(retryID, queued.QueuedAt, queued.DeadlineAt)
		return logChange(ctx, q, app, audit.ACTION_NOTIFICATION_SEND, audit.ENTITY_TYPE_NOTIFICATION, retryID, nil, struct {
			Acceptance
			SourceCampaignID string `json:"source_campaign_id"`
			TargetDevices    int64  `json:"target_devices"`
		}{result, strconv.FormatInt(source, 10), frozen})
	})
	if err != nil {
		return Acceptance{}, err
	}
	return result, nil
}

// RetryCampaignFailedDevices queues a separate campaign for the confirmed device count.
func (h *Handler) RetryCampaignFailedDevices(w http.ResponseWriter, r *http.Request) {
	id, source, err := campaignPath(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var input struct {
		ExpectedDevices int64 `json:"expected_devices"`
	}
	if !httprequest.DecodeStrictJSONObject(w, r, &input, 1024, "expected_devices") {
		return
	}
	if input.ExpectedDevices <= 0 {
		writeError(w, errQuery)
		return
	}
	result, err := h.service.retryFailedDevices(r.Context(), id, source, input.ExpectedDevices)
	if errors.Is(err, errRetrySelectionChanged) {
		response.JSON(w, http.StatusConflict, nil, errRetrySelectionChanged.Error())
		return
	}
	if err != nil {
		acceptanceError(w, err)
		return
	}
	response.JSON(w, http.StatusAccepted, result, "retry campaign accepted")
}
