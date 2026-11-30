package staff

import (
	"context"

	"hello/internal/audit"
	"hello/internal/database/sqlc"
)

// AuditService is the audit-logging contract required by the staff feature.
// Audit writes are mandatory: a failure aborts the surrounding operation.
type AuditService interface {
	Log(ctx context.Context, params audit.LogParams) error
}

// RoleRepository resolves roles by ID and name for staff reads and writes.
// Method semantics live on the concrete repository.
type RoleRepository interface {
	FindByID(ctx context.Context, id int64) (sqlc.Role, error)
	FindByName(ctx context.Context, name string) (sqlc.Role, error)
}

// UserRepository is the staff-user persistence contract; method semantics
// live on the concrete repository. The handler depends on Servicer, so both
// layers can be tested with fakes.
type UserRepository interface {
	CountMatching(ctx context.Context, search string) (int64, error)
	FindByID(ctx context.Context, id int64) (sqlc.StaffUser, error)
	FindByEmail(ctx context.Context, email string) (sqlc.StaffUser, error)
	List(ctx context.Context, offset, limit int32) ([]sqlc.ListStaffUsersRow, error)
	Search(ctx context.Context, keyword string, offset, limit int32) ([]sqlc.SearchStaffUsersRow, error)
	Create(ctx context.Context, params sqlc.CreateStaffUserParams) (sqlc.StaffUser, error)
	Update(ctx context.Context, params sqlc.UpdateStaffUserParams) error
	UpdatePassword(ctx context.Context, params sqlc.UpdateStaffPasswordParams) error
	UpdateStatus(ctx context.Context, params sqlc.UpdateStaffStatusParams) error
	Delete(ctx context.Context, id int64) error
	ExistsByEmail(ctx context.Context, email string) (bool, error)
}
