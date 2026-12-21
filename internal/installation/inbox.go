package installation

import (
	"context"
	"errors"
	"strconv"

	"hello/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// InboxMessage is private content returned only to the current account.
type InboxMessage struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Image    []byte `json:"image,omitempty"`
	HasImage bool   `json:"has_image,omitempty"`
}

// InboxQuery pages account history, fetches a history image, or resolves an exact installation signal.
type InboxQuery struct {
	Before       pgtype.Int8
	Notification pgtype.Int8
	Delivery     pgtype.UUID
	Installation pgtype.UUID
	OwnerEpoch   int64
}

// ReadInbox rechecks the verified account while reading the committed delivery audience.
func (r *Runtime) ReadInbox(ctx context.Context, session MobileSession, input InboxQuery) ([]InboxMessage, error) {
	result := make([]InboxMessage, 0)
	err := r.Lifecycle.write(ctx, &session, func(ctx context.Context, q *sqlc.Queries) error {
		actor := session.Principal()
		app, err := q.LockExecutionApplication(ctx, session.project)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMobileCredential
		}
		if err != nil {
			return err
		}
		if app.ID != actor.ApplicationID || app.Status != "ACTIVE" {
			return ErrProjectInactive
		}
		_, err = q.LockInstallationUser(ctx, sqlc.LockInstallationUserParams{
			ApplicationID: actor.ApplicationID, UserID: actor.UserID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMobileCredential
		}
		if err != nil {
			return err
		}
		if err := session.LockIdentity(ctx, q, session.project); err != nil {
			return err
		}
		if input.Delivery.Valid {
			row, err := q.GetMobileInboxSignal(ctx, sqlc.GetMobileInboxSignalParams{
				ApplicationID: actor.ApplicationID, UserID: actor.UserID, DeliveryID: input.Delivery,
				InstallationID: input.Installation, OwnerEpoch: input.OwnerEpoch,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			result = []InboxMessage{{ID: strconv.FormatInt(row.ID, 10), Title: row.Title, Body: row.Body, Image: row.ImageBytes}}
			return nil
		}
		if input.Notification.Valid {
			row, err := q.GetMobileInboxImage(ctx, sqlc.GetMobileInboxImageParams{
				ApplicationID: actor.ApplicationID, UserID: actor.UserID, NotificationID: input.Notification.Int64,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			result = []InboxMessage{{ID: strconv.FormatInt(row.ID, 10), Title: row.Title, Body: row.Body, Image: row.ImageBytes}}
			return nil
		}
		rows, err := q.ListMobileInbox(ctx, sqlc.ListMobileInboxParams{
			ApplicationID: actor.ApplicationID, UserID: actor.UserID, BeforeID: input.Before,
		})
		if err != nil {
			return err
		}
		result = make([]InboxMessage, 0, len(rows))
		for _, row := range rows {
			result = append(result, InboxMessage{
				ID: strconv.FormatInt(row.ID, 10), Title: row.Title, Body: row.Body, HasImage: row.HasImage,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
