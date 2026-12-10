package installation

import (
	"context"
	"errors"

	"hello/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// StateSnapshot reports installation state and whether a current binding remains active.
type StateSnapshot struct {
	State
	HasActiveBinding bool
	OwnsInstallation bool
}

// ReadState permits reconciliation after logout using retained proof. A current
// owner belonging to another account remains hidden from the authenticated user.
func (s *Lifecycle) ReadState(ctx context.Context, actor Principal, id pgtype.UUID, proof string) (StateSnapshot, error) {
	return s.readState(ctx, actor, nil, id, proof, false)
}

// ReadSessionState rechecks the bearer identity before returning installation state.
func (s *Lifecycle) ReadSessionState(ctx context.Context, session MobileSession, id pgtype.UUID, proof string) (StateSnapshot, error) {
	return s.readState(ctx, session.Principal(), &session, id, proof, false)
}

// ReadSwitchState gives an attested device with installation proof the version
// needed to retry a switch. The current owner's identity stays on the server.
func (s *Lifecycle) ReadSwitchState(ctx context.Context, session MobileSession, id pgtype.UUID, proof string) (StateSnapshot, error) {
	if !session.appCheckVerified {
		return StateSnapshot{}, ErrMobileOrigin
	}
	return s.readState(ctx, session.Principal(), &session, id, proof, true)
}

func (s *Lifecycle) readState(ctx context.Context, actor Principal, session *MobileSession, id pgtype.UUID, proof string, allowSwitch bool) (StateSnapshot, error) {
	var result StateSnapshot
	err := s.write(ctx, session, func(ctx context.Context, q *sqlc.Queries) error {
		if err := requireLifecycleActor(ctx, q, actor, session); err != nil {
			return err
		}
		row, err := q.LockMobileInstallation(ctx, sqlc.LockMobileInstallationParams{ApplicationID: actor.ApplicationID, PublicID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if session != nil {
			if err := session.LockIdentity(ctx, q, session.project); err != nil {
				return err
			}
		}
		if !VerifyProof(proof, row.ProofVerifier) {
			return ErrNotFound
		}
		if row.OwnerUserID.Valid && row.OwnerUserID.Int64 != actor.UserID {
			if !allowSwitch {
				return ErrNotFound
			}
			result.State = installationState(row)
			return nil
		}
		_, err = q.LockActiveInstallationBinding(ctx, sqlc.LockActiveInstallationBindingParams{ApplicationID: actor.ApplicationID, InstallationID: row.ID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		result = StateSnapshot{State: installationState(row), HasActiveBinding: err == nil, OwnsInstallation: row.OwnerUserID.Valid}
		return nil
	})
	if err != nil {
		return StateSnapshot{}, err
	}
	return result, nil
}

// Invalidate retires only the delivery's original current generation. It is an
// internal worker operation, including when project dispatch has been held.
func (s *Lifecycle) Invalidate(ctx context.Context, applicationID int64, id pgtype.UUID, bindingID, ownerEpoch int64) (bool, error) {
	if applicationID <= 0 || !id.Valid || bindingID <= 0 || ownerEpoch <= 0 {
		return false, ErrTransition
	}
	changed := false
	err := s.write(ctx, nil, func(ctx context.Context, q *sqlc.Queries) error {
		changed = false
		if _, err := q.LockInstallationProject(ctx, applicationID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		row, err := q.LockMobileInstallation(ctx, sqlc.LockMobileInstallationParams{ApplicationID: applicationID, PublicID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		binding, err := q.LockActiveInstallationBinding(ctx, sqlc.LockActiveInstallationBindingParams{ApplicationID: applicationID, InstallationID: row.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if binding.ID != bindingID || binding.OwnerEpoch != ownerEpoch {
			return nil
		}
		if _, err := q.RetireInstallationBinding(ctx, sqlc.RetireInstallationBindingParams{ApplicationID: applicationID, ID: bindingID}); err != nil {
			return err
		}
		_, err = q.AdvanceMobileInstallation(ctx, sqlc.AdvanceMobileInstallationParams{ApplicationID: applicationID, ID: row.ID,
			OwnerUserID: row.OwnerUserID, OwnerEpoch: row.OwnerEpoch, ExpectedVersion: row.Version})
		changed = err == nil
		return err
	})
	return changed && err == nil, err
}
