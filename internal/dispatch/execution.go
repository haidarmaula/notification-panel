package dispatch

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"hello/internal/database/sqlc"
	"hello/internal/receipt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	minLeaseDuration  = 30 * time.Second
	maxLeaseDuration  = 5 * time.Minute
	minRetryFloor     = 10 * time.Second
	maxRetryFloor     = 24 * time.Hour
	maxAttemptBudget  = 100
	ledgerTxTimeout   = 5 * time.Second
	ledgerCleanupWait = time.Second
)

var (
	// ErrExecutionInput reports invalid execution input or policy.
	ErrExecutionInput = errors.New("invalid execution input or policy")
	// ErrExecutionHeld reports a held campaign execution.
	ErrExecutionHeld = errors.New("campaign execution is held")
	// ErrExecutionUnavailable reports a missing execution lease or delivery.
	ErrExecutionUnavailable = errors.New("execution lease or delivery is unavailable")
)

// ExecutionPolicy bounds durable ownership and reservation. It does not enable
// provider execution or approve production rate, request timeout or freshness.
type ExecutionPolicy struct {
	LeaseDuration time.Duration
	RetryFloor    time.Duration
	MaxAttempts   int32
	Receipt       receipt.Policy
}

// Validate rejects unbounded/overflowing intervals before SQL second conversion.
func (p ExecutionPolicy) Validate() error {
	leaseBounded := p.LeaseDuration >= minLeaseDuration && p.LeaseDuration <= maxLeaseDuration && p.LeaseDuration%time.Second == 0
	retryBounded := p.RetryFloor >= minRetryFloor && p.RetryFloor <= maxRetryFloor && p.RetryFloor%time.Second == 0
	attemptsBounded := p.MaxAttempts >= 1 && p.MaxAttempts <= maxAttemptBudget
	if !leaseBounded || !retryBounded || !attemptsBounded || p.Receipt.Validate() != nil {
		return ErrExecutionInput
	}
	return nil
}

// Execution owns one random process identity and immutable policy. Its operations
// use the delivery ledger and outbox; it never calls a provider or broker.
type Execution struct {
	db                Transactor
	owner             pgtype.UUID
	policy            ExecutionPolicy
	runtimeGeneration int64
	runtimeInstance   pgtype.UUID
}

// ExecutionLease is an opaque acknowledged-commit capability. It cannot be
// rebuilt from a database row or transferred to another Execution instance.
// Do not log the capability.
type ExecutionLease struct {
	bookkeepingOnly                           bool
	service                                   *Execution
	application                               pgtype.UUID
	applicationID, notificationID, generation int64
	origin, source                            pgtype.UUID
}

// AttemptReservation is an opaque, acknowledged single-device charge. It grants
// no independent send permission. Submitter consumes its shared one-use state
// with fresh lease/deadline/route checks immediately before provider I/O.
// Do not log the reservation.
type AttemptReservation struct {
	lease                                              *ExecutionLease
	deliveryID, attemptID                              pgtype.UUID
	bindingID, installationID, ownerUserID, ownerEpoch int64
	routeRevision, dispatchRevision                    int64
	material                                           receipt.Material
	use                                                *atomic.Bool
}

// NewExecution creates a distinct owner; restarts do not recover old capabilities.
func NewExecution(db Transactor, policy ExecutionPolicy) (*Execution, error) {
	if db == nil || policy.Validate() != nil {
		return nil, ErrExecutionInput
	}
	owner, err := newReplayClaimToken()
	if err != nil {
		return nil, err
	}
	return &Execution{db: db, owner: owner, policy: policy}, nil
}

// NewManagedExecution also binds send authority to a delivery runtime lease.
func NewManagedExecution(db Transactor, policy ExecutionPolicy, generation int64, instance pgtype.UUID) (*Execution, error) {
	if generation < 1 || !executionUUID(instance) {
		return nil, ErrExecutionInput
	}
	execution, err := NewExecution(db, policy)
	if err != nil {
		return nil, err
	}
	execution.runtimeGeneration = generation
	execution.runtimeInstance = instance
	return execution, nil
}

// Acquire increments the campaign generation only after the previous lease is
// absent/expired and work is due or ready for finalization. Errors return no capability,
// including unknown commit acknowledgement. The accepted TTL is never extended.
func (s *Execution) Acquire(ctx context.Context, application pgtype.UUID, notificationID int64) (*ExecutionLease, error) {
	return s.acquire(ctx, application, notificationID, nil)
}

func (s *Execution) acquire(ctx context.Context, application pgtype.UUID, notificationID int64, discovered *RecoveryCampaign) (*ExecutionLease, error) {
	if s == nil || s.db == nil || !executionUUID(s.owner) || !executionUUID(application) || notificationID < 1 {
		return nil, ErrExecutionInput
	}
	var provisional *ExecutionLease
	err := s.transaction(ctx, func(ctx context.Context, q *sqlc.Queries) error {
		appID, runtime, sendAllowed, err := s.lockScope(ctx, q, application)
		if err != nil {
			return err
		}
		// A discovered recovery must match the runtime epochs it was found under;
		// a fresh acquisition must still be allowed to send.
		freshAllowed := discovered == nil && sendAllowed
		recoveryMatches := discovered != nil && discovered.origin == runtime.OriginEpoch && discovered.source == runtime.SourceEpoch
		if !freshAllowed && !recoveryMatches {
			return ErrExecutionHeld
		}
		if sendAllowed {
			if err := s.lockSendGeneration(ctx, q, appID); err != nil {
				return err
			}
		}
		if err := lockExecutionCampaign(ctx, q, appID, notificationID, runtime); err != nil {
			return err
		}
		row, err := q.AcquireExecutionLease(ctx, sqlc.AcquireExecutionLeaseParams{
			ApplicationID:  appID,
			NotificationID: notificationID,
			Owner:          s.owner,
			OriginEpoch:    runtime.OriginEpoch,
			SourceEpoch:    runtime.SourceEpoch,
			LeaseSeconds:   int32(s.policy.LeaseDuration / time.Second),
			MaxAttempts:    s.policy.MaxAttempts,
			SendAllowed:    sendAllowed,
		})
		if err != nil {
			return executionMissing(err)
		}
		provisional = &ExecutionLease{
			service:         s,
			application:     application,
			applicationID:   appID,
			notificationID:  notificationID,
			generation:      row.LeaseGeneration,
			origin:          runtime.OriginEpoch,
			source:          runtime.SourceEpoch,
			bookkeepingOnly: !sendAllowed,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return provisional, nil
}

// Renew cannot revive an expired, released or replaced lease. Holds and lineage
// changes fail closed; a caller must cancel local work on renewal failure.
func (s *Execution) Renew(ctx context.Context, lease *ExecutionLease) error {
	return s.changeLease(ctx, lease, true)
}

// Release clears only this still-live owner/generation and preserves generation.
// A held deployment may leave its lease to expire instead of changing state.
func (s *Execution) Release(ctx context.Context, lease *ExecutionLease) error {
	return s.changeLease(ctx, lease, false)
}
func (s *Execution) changeLease(ctx context.Context, lease *ExecutionLease, renew bool) error {
	if !s.owns(lease) {
		return ErrExecutionInput
	}
	return s.transaction(ctx, func(ctx context.Context, q *sqlc.Queries) error {
		if lease.bookkeepingOnly {
			if err := s.lockResultBase(ctx, q, lease, false); err != nil {
				return err
			}
		} else if err := s.lockLeaseBase(ctx, q, lease); err != nil {
			return err
		}
		runtime := sqlc.LockNotificationRuntimeRow{OriginEpoch: lease.origin, SourceEpoch: lease.source}
		if err := lockExecutionCampaign(ctx, q, lease.applicationID, lease.notificationID, runtime); err != nil {
			return err
		}
		var count int64
		var err error
		if renew {
			count, err = q.RenewExecutionLease(ctx, sqlc.RenewExecutionLeaseParams{
				ApplicationID:  lease.applicationID,
				NotificationID: lease.notificationID,
				Owner:          s.owner,
				Generation:     lease.generation,
				OriginEpoch:    lease.origin,
				SourceEpoch:    lease.source,
				LeaseSeconds:   int32(s.policy.LeaseDuration / time.Second),
			})
		} else {
			count, err = q.ReleaseExecutionLease(ctx, sqlc.ReleaseExecutionLeaseParams{
				ApplicationID:  lease.applicationID,
				NotificationID: lease.notificationID,
				Owner:          s.owner,
				Generation:     lease.generation,
				OriginEpoch:    lease.origin,
				SourceEpoch:    lease.source,
			})
		}
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrExecutionUnavailable
		}
		return nil
	})
}

// Reserve charges one due eligible PENDING intent under a live lease. The caller
// must first obtain concurrency/rate/breaker permits and approve the provider
// route. Unresolved charges cannot repeat in the same generation. A takeover
// retains their count/retry floor. No network I/O or blind transaction retry occurs.
func (s *Execution) Reserve(ctx context.Context, lease *ExecutionLease, deliveryID pgtype.UUID) (*AttemptReservation, error) {
	if !s.owns(lease) || !executionUUID(deliveryID) {
		return nil, ErrExecutionInput
	}
	var provisional *AttemptReservation
	err := s.transaction(ctx, func(ctx context.Context, q *sqlc.Queries) error {
		if err := s.lockLeaseBase(ctx, q, lease); err != nil {
			return err
		}
		if err := s.lockSendGeneration(ctx, q, lease.applicationID); err != nil {
			return err
		}
		identity, err := q.GetExecutionIntentIdentity(ctx, sqlc.GetExecutionIntentIdentityParams{
			ApplicationID:  lease.applicationID,
			NotificationID: lease.notificationID,
			DeliveryID:     deliveryID,
		})
		if err != nil {
			return executionMissing(err)
		}
		if identity.AuthorizationRevision == 0 {
			return ErrExecutionHeld
		}
		// Identity discovery takes no child lock. The immutable user is locked before
		// the campaign; installation/binding locks follow it in the shared protocol.
		if _, err = q.LockInstallationUser(ctx, sqlc.LockInstallationUserParams{
			ApplicationID: lease.applicationID,
			UserID:        identity.OwnerUserID,
		}); err != nil {
			return executionMissing(err)
		}
		if err := lockDeviceExecutionCampaign(ctx, q, lease); err != nil {
			return err
		}
		installation, err := q.LockExecutionInstallation(ctx, sqlc.LockExecutionInstallationParams{
			ApplicationID:  lease.applicationID,
			InstallationID: identity.InstallationID,
		})
		if err != nil {
			return executionMissing(err)
		}
		binding, err := q.LockExecutionBinding(ctx, sqlc.LockExecutionBindingParams{
			ApplicationID: lease.applicationID,
			BindingID:     identity.BindingID,
		})
		if err != nil {
			return executionMissing(err)
		}
		installationMatches := installation.OwnerUserID.Valid && installation.OwnerUserID.Int64 == identity.OwnerUserID &&
			installation.OwnerEpoch == identity.OwnerEpoch
		bindingLive := !binding.RetiredAt.Valid && binding.InstallationID == identity.InstallationID &&
			binding.OwnerUserID == identity.OwnerUserID && binding.OwnerEpoch == identity.OwnerEpoch
		if !installationMatches || !bindingLive {
			return ErrExecutionUnavailable
		}
		delivery, err := q.LockReceiptDelivery(ctx, sqlc.LockReceiptDeliveryParams{
			ApplicationID:  lease.applicationID,
			NotificationID: lease.notificationID,
			DeliveryID:     deliveryID,
		})
		if err != nil {
			return executionMissing(err)
		}
		if delivery.Status != "PENDING" || delivery.AttemptCount >= s.policy.MaxAttempts {
			return ErrExecutionUnavailable
		}
		material, err := s.freezeReceipt(ctx, q, lease, deliveryID, identity, installation.PublicID)
		if err != nil {
			return err
		}
		attemptID, err := newReplayClaimToken()
		if err != nil {
			return err
		}
		// Commit the backoff with the charge so a crash before RecordResult
		// cannot shorten the next attempt's delay.
		retryDelay := max(s.policy.RetryFloor, deliveryRetryDelay(delivery.AttemptCount+1, attemptID))
		_, err = q.ReserveExecutionAttempt(ctx, sqlc.ReserveExecutionAttemptParams{
			ApplicationID:    lease.applicationID,
			NotificationID:   lease.notificationID,
			DeliveryID:       deliveryID,
			AttemptID:        attemptID,
			Owner:            s.owner,
			Generation:       lease.generation,
			OriginEpoch:      lease.origin,
			SourceEpoch:      lease.source,
			MaxAttempts:      s.policy.MaxAttempts,
			RetryFloorMicros: retryDelay.Microseconds(),
		})
		if err != nil {
			return executionMissing(err)
		}
		provisional = &AttemptReservation{
			lease:            lease,
			deliveryID:       deliveryID,
			attemptID:        attemptID,
			bindingID:        identity.BindingID,
			installationID:   identity.InstallationID,
			ownerUserID:      identity.OwnerUserID,
			ownerEpoch:       identity.OwnerEpoch,
			routeRevision:    identity.AuthorizationRevision,
			dispatchRevision: identity.DispatchRevision,
			material:         material,
			use:              new(atomic.Bool),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return provisional, nil
}

func (s *Execution) owns(lease *ExecutionLease) bool {
	return s != nil && s.db != nil && executionUUID(s.owner) && lease != nil && lease.service == s && lease.generation > 0
}
func executionUUID(id pgtype.UUID) bool { return id.Valid && id.Bytes != [16]byte{} }
func executionMissing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrExecutionUnavailable
	}
	return err
}
func (s *Execution) lockScope(ctx context.Context, q *sqlc.Queries, application pgtype.UUID) (int64, sqlc.LockNotificationRuntimeRow, bool, error) {
	runtime, err := q.LockNotificationRuntime(ctx)
	if err != nil {
		return 0, runtime, false, err
	}
	if runtime.Sealed || runtime.MigrationHold {
		return 0, runtime, false, ErrExecutionHeld
	}
	app, err := q.LockExecutionApplication(ctx, application)
	if err != nil {
		return 0, runtime, false, executionMissing(err)
	}
	policy, err := q.GetApplicationDispatchPolicy(ctx, app.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, runtime, false, ErrExecutionHeld
	}
	if err != nil {
		return 0, runtime, false, err
	}
	return app.ID, runtime, app.Status == "ACTIVE" && !policy.HoldNew && policy.CoverageApproved, nil
}
func (s *Execution) lockLeaseBase(ctx context.Context, q *sqlc.Queries, lease *ExecutionLease) error {
	if lease.bookkeepingOnly {
		return ErrExecutionHeld
	}
	appID, runtime, sendAllowed, err := s.lockScope(ctx, q, lease.application)
	if err != nil {
		return err
	}
	leaseStillValid := sendAllowed && appID == lease.applicationID &&
		runtime.OriginEpoch == lease.origin && runtime.SourceEpoch == lease.source
	if !leaseStillValid {
		return ErrExecutionHeld
	}
	return nil
}

// Only transactions that authorize new delivery work check the runtime generation.
// A worker can still settle a charged attempt or release its campaign lease.
func (s *Execution) lockSendGeneration(ctx context.Context, q *sqlc.Queries, appID int64) error {
	if s.runtimeGeneration == 0 {
		return nil
	}
	allowed, err := q.LockDeliveryGeneration(ctx, sqlc.LockDeliveryGenerationParams{
		ApplicationID: appID,
		Generation:    s.runtimeGeneration,
		InstanceID:    s.runtimeInstance,
	})
	if err != nil {
		return err
	}
	if !allowed {
		return ErrExecutionHeld
	}
	return nil
}
func lockExecutionCampaign(ctx context.Context, q *sqlc.Queries, appID, notificationID int64, runtime sqlc.LockNotificationRuntimeRow) error {
	campaign, err := q.LockPreparationCampaign(ctx, sqlc.LockPreparationCampaignParams{
		ApplicationID:  appID,
		NotificationID: notificationID,
	})
	if err != nil {
		return executionMissing(err)
	}
	state := sqlc.LockDeviceExecutionCampaignRow{
		Status: campaign.Status, DeadlineAt: campaign.DeadlineAt,
		OriginEpoch: campaign.OriginEpoch, SourceEpoch: campaign.SourceEpoch,
	}
	return validateLockedExecutionCampaign(ctx, q, appID, notificationID, state, runtime)
}

// Reservation, submission validation and result writes read the campaign.
// They retain their own intent locks and exact lease/time checks.
func lockDeviceExecutionCampaign(ctx context.Context, q *sqlc.Queries, lease *ExecutionLease) error {
	row, err := q.LockDeviceExecutionCampaign(ctx, sqlc.LockDeviceExecutionCampaignParams{
		ApplicationID:  lease.applicationID,
		NotificationID: lease.notificationID,
	})
	if err != nil {
		return executionMissing(err)
	}
	runtime := sqlc.LockNotificationRuntimeRow{OriginEpoch: lease.origin, SourceEpoch: lease.source}
	return validateLockedExecutionCampaign(ctx, q, lease.applicationID, lease.notificationID, row, runtime)
}

func validateLockedExecutionCampaign(ctx context.Context, q *sqlc.Queries, appID, notificationID int64,
	campaign sqlc.LockDeviceExecutionCampaignRow, runtime sqlc.LockNotificationRuntimeRow,
) error {
	if campaign.OriginEpoch != runtime.OriginEpoch || campaign.SourceEpoch != runtime.SourceEpoch {
		return ErrExecutionHeld
	}
	if campaign.Status == "COMPLETED" || campaign.Status == "FAILED" {
		return ErrExecutionUnavailable
	}
	if campaign.Status != "PROCESSING" || !campaign.DeadlineAt.Valid {
		return ErrExecutionHeld
	}
	complete, err := q.GetCompletePreparation(ctx, sqlc.GetCompletePreparationParams{
		ApplicationID:  appID,
		NotificationID: notificationID,
	})
	if err != nil {
		return executionMissing(err)
	}
	if complete.OriginEpoch != runtime.OriginEpoch || complete.SourceEpoch != runtime.SourceEpoch {
		return ErrExecutionHeld
	}
	return nil
}
func (s *Execution) transaction(ctx context.Context, run func(context.Context, *sqlc.Queries) error) error {
	return ledgerTransaction(ctx, s.db, run)
}

func ledgerTransaction(ctx context.Context, db Transactor, run func(context.Context, *sqlc.Queries) error) error {
	ctx, cancel := context.WithTimeout(ctx, ledgerTxTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), ledgerCleanupWait)
		defer stop()
		_ = tx.Rollback(cleanup)
	}()
	if err := run(ctx, sqlc.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReceiptMaterial returns committed signing inputs only. It cannot recreate or
// transfer provider execution authority. Nil/unacknowledged reservations return false.
func (r *AttemptReservation) ReceiptMaterial() (receipt.Material, bool) {
	if r == nil || !r.material.Valid() {
		return receipt.Material{}, false
	}
	return r.material, true
}
func (s *Execution) freezeReceipt(ctx context.Context, q *sqlc.Queries, lease *ExecutionLease, deliveryID pgtype.UUID, identity sqlc.GetExecutionIntentIdentityRow, installationPublicID pgtype.UUID) (receipt.Material, error) {
	none := receipt.Material{}
	if err := q.FreezeReceiptMetadata(ctx, sqlc.FreezeReceiptMetadataParams{
		ApplicationID:  lease.applicationID,
		NotificationID: lease.notificationID,
		DeliveryID:     deliveryID,
		KeyID:          s.policy.Receipt.KeyID,
		Environment:    s.policy.Receipt.Environment,
		WindowSeconds:  int64(s.policy.Receipt.ObservationWindow / time.Second),
	}); err != nil {
		return none, err
	}
	frozen, err := q.GetFrozenReceiptMetadata(ctx, sqlc.GetFrozenReceiptMetadataParams{
		ApplicationID: lease.applicationID,
		DeliveryID:    deliveryID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, ErrExecutionHeld
	}
	if err != nil {
		return none, err
	}
	material := receipt.Material{
		Version:     frozen.Version,
		KeyID:       frozen.KeyID,
		Environment: frozen.Environment,
		Scope: receipt.Scope{
			ApplicationID:  lease.application,
			OriginEpoch:    lease.origin,
			NotificationID: lease.notificationID,
			DeliveryID:     deliveryID,
			BindingID:      identity.BindingID,
			InstallationID: installationPublicID,
			OwnerEpoch:     identity.OwnerEpoch,
			ExpiresUnix:    frozen.ExpiresUnix,
		},
	}
	if !frozen.CoversDeadline || !material.Valid() || material.Environment != s.policy.Receipt.Environment {
		return none, ErrExecutionHeld
	}
	return material, nil
}
