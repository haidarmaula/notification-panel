package repository

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"hello/internal/database/sqlc"
)

// StaffUserRepository provides database access for staff users — the human
// operators, distinct from end users in UserRepository. Password, status and
// profile changes are discrete methods so their SQL side effects stay in one
// place. The repository never hashes: callers supply bcrypt-hashed values.
type StaffUserRepository struct {
	q sqlc.Querier
}

// NewStaffUserRepository returns a StaffUserRepository bound to q.
func NewStaffUserRepository(q sqlc.Querier) *StaffUserRepository {
	return &StaffUserRepository{q: q}
}

// GetStaffAuthority reads only identity, active status and role in one snapshot.
// A transaction-bound querier can be used for future guarded mutations.
func (r *StaffUserRepository) GetStaffAuthority(ctx context.Context, id int64) (sqlc.GetStaffAuthorityRow, error) {
	return r.q.GetStaffAuthority(ctx, id)
}

// Count returns the unfiltered staff total, including deactivated accounts.
func (r *StaffUserRepository) Count(ctx context.Context) (int64, error) {
	return r.q.CountStaffUsers(ctx)
}

// FindByID returns the base model, which carries the password hash — callers
// must not render or log it. pgx.ErrNoRows passes through unchanged.
func (r *StaffUserRepository) FindByID(ctx context.Context, id int64) (sqlc.StaffUser, error) {
	return r.q.GetStaffUserByID(ctx, id)
}

// SessionActive checks the signed family and the account's current authentication generation.
func (r *StaffUserRepository) SessionActive(ctx context.Context, staffID int64, sessionID string) (bool, error) {
	var id pgtype.UUID
	if err := id.Scan(sessionID); err != nil {
		return false, nil
	}
	return r.q.StaffSessionActive(ctx, sqlc.StaffSessionActiveParams{StaffID: staffID, SessionID: id})
}

// FindByEmail returns pgx.ErrNoRows when no account matches; login and
// bootstrap's idempotency check rely on exactly that error.
func (r *StaffUserRepository) FindByEmail(ctx context.Context, email string) (sqlc.StaffUser, error) {
	return r.q.GetStaffUserByEmail(ctx, email)
}

// List returns a page of staff users with joined role names; offset/limit
// pass through unvalidated.
func (r *StaffUserRepository) List(ctx context.Context, offset, limit int32) ([]sqlc.ListStaffUsersRow, error) {
	return r.q.ListStaffUsers(ctx, sqlc.ListStaffUsersParams{
		Offset: offset,
		Limit:  limit,
	})
}

// Search returns a page of staff users matching keyword by name or email.
// An empty keyword is a valid search term, not "no filter"; use List for
// optional-keyword semantics.
func (r *StaffUserRepository) Search(ctx context.Context, keyword string, offset, limit int32) ([]sqlc.SearchStaffUsersRow, error) {
	return r.q.SearchStaffUsers(ctx, sqlc.SearchStaffUsersParams{
		Keyword: pgtype.Text{String: keyword, Valid: true},
		Offset:  offset,
		Limit:   limit,
	})
}

// Create inserts a staff user. params.PasswordHash must already be
// bcrypt-hashed; email uniqueness is enforced by the schema.
func (r *StaffUserRepository) Create(ctx context.Context, params sqlc.CreateStaffUserParams) (sqlc.StaffUser, error) {
	return r.q.CreateStaffUser(ctx, params)
}

// Update modifies role, name or email only. Password and status changes are
// separate operations so their side effects and audit entries stay distinct.
func (r *StaffUserRepository) Update(ctx context.Context, params sqlc.UpdateStaffUserParams) error {
	return r.q.UpdateStaffUser(ctx, params)
}

// UpdatePassword stores an already-bcrypt-hashed value. The schema trigger
// advances the authentication generation on hash change, so existing
// sessions fail SessionActive after commit.
func (r *StaffUserRepository) UpdatePassword(ctx context.Context, params sqlc.UpdateStaffPasswordParams) error {
	return r.q.UpdateStaffPassword(ctx, params)
}

// UpdateStatus toggles the active flag without deleting the row, preserving
// audit history and references. The change advances the authentication
// generation and takes effect on the next authenticated request.
func (r *StaffUserRepository) UpdateStatus(ctx context.Context, params sqlc.UpdateStaffStatusParams) error {
	return r.q.UpdateStaffStatus(ctx, params)
}

// Delete hard-deletes a staff user; prefer UpdateStatus when history matters.
// Sessions reference the user with ON DELETE SET NULL, so a deleted account
// fails SessionActive on the next authenticated request. Deleting an absent
// row is not an error.
func (r *StaffUserRepository) Delete(ctx context.Context, id int64) error {
	return r.q.DeleteStaffUser(ctx, id)
}

// ExistsByEmail reports whether an email is taken, returning false, nil when
// absent — the cheap pre-check for Create and email-changing Update.
func (r *StaffUserRepository) ExistsByEmail(ctx context.Context, email string) (bool, error) {
	return r.q.ExistsStaffUserByEmail(ctx, email)
}

// CountMatching counts the same name/email search as Search.
func (r *StaffUserRepository) CountMatching(ctx context.Context, search string) (int64, error) {
	if search == "" {
		return r.Count(ctx)
	}
	return r.q.CountMatchingStaff(ctx, search)
}
