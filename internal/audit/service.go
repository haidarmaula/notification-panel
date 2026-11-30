// Package audit provides the application-level audit trail for administrative
// actions. It owns the action vocabulary (constants.go), the entry shape
// (model.go) and actor extraction from the request context (context.go).
//
// Service sits between feature services and persistence: callers build
// LogParams, and Log encodes snapshots, merges actor ID/IP/User-Agent from
// the context and writes via repository.AuditLogRepository. Log returns an
// error on encoding or write failure; mounted staff and application
// operations treat that failure as fatal and roll back.
package audit

import (
	"context"
	"errors"
	"hello/internal/database/repository"
	"hello/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

// Service records administrative actions to the audit_logs table. It holds
// only a repository pointer and is safe for concurrent use.
type Service struct {
	repo *repository.AuditLogRepository
}

// NewAuditService constructs a Service backed by the supplied
// repository.
//
// repo must be non-nil; a nil repo panics on the first Log call.
func NewAuditService(repo *repository.AuditLogRepository) *Service {
	return &Service{
		repo: repo,
	}
}

// Log records a single audit entry derived from params.
//
// # Behaviour
//
// The method encodes params.Before and params.After to JSON (omitting each
// when nil), extracts the actor ID, client IP, and User-Agent from ctx via
// GetAuditContext, and persists the result through the underlying repository.
// Zero-valued optional fields are translated to SQL NULLs so that the audit
// table does not accumulate meaningless empty strings or zeros.
//
// # Actor attribution
//
// If ctx carries no staff identity, GetAuditContext reports ok = false and
// Log proceeds with an actor ID of 0. This is deliberate: the audit trail is
// expected to record system- or worker-initiated events as well as
// staff-initiated ones, and rejecting them outright would leave gaps in the
// history. Callers that need to distinguish staff actions from system actions
// should inspect the actor ID after retrieval.
//
// # Errors
//
// Staff snapshots must use StaffSnapshot; password-reset snapshots are forbidden.
// Unsafe payloads return ErrUnsafeStaffSnapshot before any insert.
// Log also returns an error in these cases:
//
//   - params.Before or params.After cannot be marshalled to JSON (for
//     example, because the value contains a channel, function, or cyclic
//     reference). No database write occurs in this case.
//   - The repository write fails, typically because of a database
//     connectivity issue or a constraint violation.
//
// The method performs no retry; callers requiring durability guarantees
// should handle errors and decide whether to fail the surrounding operation.
//
// # Concurrency
//
// Log is safe for concurrent invocation. Each call operates on its own
// LogParams and its own marshalled buffers; no shared mutable state exists
// on the receiver.
func (s *Service) Log(ctx context.Context, params LogParams) error {
	if params.ApplicationID < 0 {
		return errors.New("invalid audit application scope")
	}
	// Password changes record metadata only, regardless of the entity label.
	if params.Action == ACTION_STAFF_UPDATE_PASSWORD && (params.Before != nil || params.After != nil) {
		return ErrUnsafeStaffSnapshot
	}
	beforeJSON, err := marshalSnapshot(params.EntityType, params.Before)
	if err != nil {
		return err
	}
	afterJSON, err := marshalSnapshot(params.EntityType, params.After)
	if err != nil {
		return err
	}

	staffID, ipAddress, userAgent, _ := GetAuditContext(ctx)
	err = s.repo.Create(ctx, sqlc.CreateAuditLogParams{
		ActorUserID:   staffID,
		ApplicationID: pgtype.Int8{Int64: params.ApplicationID, Valid: params.ApplicationID > 0},
		Action:        params.Action,
		EntityType:    params.EntityType,
		EntityName:    pgtype.Text{String: params.EntityName, Valid: params.EntityName != ""},
		EntityID:      pgtype.Int8{Int64: params.EntityID, Valid: params.EntityID != 0},
		BeforeJson:    beforeJSON,
		AfterJson:     afterJSON,
		IpAddress:     pgtype.Text{String: ipAddress, Valid: ipAddress != ""},
		UserAgent:     pgtype.Text{String: userAgent, Valid: userAgent != ""},
	})

	return err
}
