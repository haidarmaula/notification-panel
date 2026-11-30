package repository

import (
	"context"

	"hello/internal/database/sqlc"
)

// RoleRepository provides access to the roles table. Role names are opaque
// strings here; the canonical set is established by bootstrap. Delete is
// subject to the staff_users.role_id foreign key — no reassignment happens
// in this layer.
type RoleRepository struct {
	q sqlc.Querier
}

// NewRoleRepository returns a RoleRepository bound to q.
func NewRoleRepository(q sqlc.Querier) *RoleRepository {
	return &RoleRepository{q: q}
}

// Count returns the total number of role rows.
func (r *RoleRepository) Count(ctx context.Context) (int64, error) {
	return r.q.CountRoles(ctx)
}

// FindByID returns pgx.ErrNoRows unchanged when no role matches id.
func (r *RoleRepository) FindByID(ctx context.Context, id int64) (sqlc.Role, error) {
	return r.q.GetRoleByID(ctx, id)
}

// FindByName returns pgx.ErrNoRows unchanged when no role matches name;
// bootstrap relies on that to detect unapplied migrations.
func (r *RoleRepository) FindByName(ctx context.Context, name string) (sqlc.Role, error) {
	return r.q.GetRoleByName(ctx, name)
}

// List returns a page of roles; offset/limit pass through unvalidated and
// ordering is defined by the query.
func (r *RoleRepository) List(ctx context.Context, offset, limit int32) ([]sqlc.Role, error) {
	return r.q.ListRoles(ctx, sqlc.ListRolesParams{
		Offset: offset,
		Limit:  limit,
	})
}

// Create inserts a role and returns the persisted row. Name uniqueness is
// enforced by the schema; a collision surfaces as a pgx error.
func (r *RoleRepository) Create(ctx context.Context, params sqlc.CreateRoleParams) (sqlc.Role, error) {
	return r.q.CreateRole(ctx, params)
}

// Update applies the columns defined by sqlc.UpdateRole. Role-name
// immutability and orphan policy belong to the caller; staff reference roles
// by ID, so a rename needs no coordinated staff update.
func (r *RoleRepository) Update(ctx context.Context, params sqlc.UpdateRoleParams) error {
	return r.q.UpdateRole(ctx, params)
}

// Delete removes a role. A referenced role fails with the schema's
// foreign-key behaviour, passed through unchanged; deleting an absent row is
// not an error.
func (r *RoleRepository) Delete(ctx context.Context, id int64) error {
	return r.q.DeleteRole(ctx, id)
}

// ExistsByName reports whether a role name is taken, returning false, nil
// when absent — the cheap pre-check for Create.
func (r *RoleRepository) ExistsByName(ctx context.Context, name string) (bool, error) {
	return r.q.ExistsRoleByName(ctx, name)
}
