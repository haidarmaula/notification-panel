// Package repository is the data-access layer between feature services and
// sqlc-generated queries. Each repository wraps one aggregate with
// intent-named methods; services depend on these, never on sqlc directly.
//
// Constructors accept sqlc.Querier so a pool, a transaction-scoped querier or
// a test fake binds without type changes. Repositories are stateless and
// concurrency-safe when the underlying Querier is. Pagination passes through
// to SQL verbatim; bounds belong to the caller. Repositories never open
// transactions themselves — callers compose atomic work.
package repository

import (
	"context"

	"hello/internal/database/sqlc"
)

// AuditLogRepository is the persistence edge of the audit subsystem, consumed
// by internal/audit. Rows are append-only: no update or delete is exposed.
type AuditLogRepository struct {
	q sqlc.Querier
}

// NewAuditLogRepository returns an AuditLogRepository bound to q.
func NewAuditLogRepository(q sqlc.Querier) *AuditLogRepository {
	return &AuditLogRepository{q: q}
}

// Count returns the unfiltered audit row total; a full COUNT(*) intended for
// dashboards and pagination metadata, not per-request work.
func (r *AuditLogRepository) Count(ctx context.Context) (int64, error) {
	return r.q.CountAuditLogs(ctx)
}

// Create appends an audit row. Callers serialise before/after snapshots
// themselves; unique violations surface as pgx errors for the caller.
func (r *AuditLogRepository) Create(ctx context.Context, params sqlc.CreateAuditLogParams) error {
	return r.q.CreateAuditLog(ctx, params)
}

// FindByID returns one audit row with joined context (such as actor name),
// passing pgx.ErrNoRows through unchanged.
func (r *AuditLogRepository) FindByID(ctx context.Context, id int64) (sqlc.GetAuditLogByIDRow, error) {
	return r.q.GetAuditLogByID(ctx, id)
}

// List returns a page of audit rows with joined context, ordered by the
// query's default sort. offset/limit are not validated here.
func (r *AuditLogRepository) List(ctx context.Context, offset, limit int32) ([]sqlc.ListAuditLogsRow, error) {
	return r.q.ListAuditLogs(ctx, sqlc.ListAuditLogsParams{
		Offset: offset,
		Limit:  limit,
	})
}
