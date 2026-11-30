package staff

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"hello/internal/audit"
	"hello/internal/authz"
	"hello/internal/database/sqlc"
	"hello/internal/stafffields"
	"hello/internal/staffmutation"

	"golang.org/x/crypto/bcrypt"
)

// Password policy bounds: 8 characters minimum (NIST SP 800-63B), 72 bytes
// maximum (bcrypt's hard input limit). Composition rules are deliberately
// not enforced; NIST recommends against them.
const (
	// minPasswordLength is the shortest password the service accepts.
	minPasswordLength = 8

	// maxPasswordLength is the longest password the service accepts.
	// The bound is derived from bcrypt's hard input limit; a longer
	// value cannot be hashed without silent truncation.
	maxPasswordLength = 72
)

// Domain errors for the staff service. ErrEmailAlreadyRegistered (Create)
// and ErrEmailAlreadyUsed (Update) are the same conflict class kept distinct
// for method-level clarity; both map to 409.
var (
	// ErrEmailAlreadyRegistered reports an existing email on Create. The
	// ExistsByEmail pre-check is advisory; the schema constraint is authoritative.
	ErrEmailAlreadyRegistered = errors.New("email already registered")

	// ErrInvalidRole reports a role name that does not resolve, case-sensitively.
	ErrInvalidRole = errors.New("invalid role")

	// ErrStaffNotFound reports an absent staff ID; only pgx.ErrNoRows maps here,
	// other lookup failures stay non-sentinel for the 500 branch.
	ErrStaffNotFound = errors.New("staff user not found")

	// ErrInvalidPagination indicates that a requested page or limit is invalid,
	// or that their calculated row offset cannot be represented.
	ErrInvalidPagination = errors.New("invalid pagination")

	// ErrEmailAlreadyUsed reports an email collision on Update.
	ErrEmailAlreadyUsed = errors.New("email already used by another staff")

	// ErrCannotDeleteSelf forbids deleting the authenticated principal.
	ErrCannotDeleteSelf = errors.New("cannot delete your own account")

	// ErrForbidden aliases the shared current-authority permission denial.
	ErrForbidden = authz.ErrForbidden

	// ErrPasswordTooShort reports a new password below minPasswordLength,
	// measured in bytes to match bcrypt's own limit.
	ErrPasswordTooShort = errors.New("password must be at least 8 characters")

	// ErrPasswordTooLong reports a new password beyond maxPasswordLength;
	// explicit rejection avoids bcrypt's silent truncation.
	ErrPasswordTooLong = errors.New("password must not exceed 72 characters")

	// ErrInvalidCurrentPassword reports a wrong actor confirmation password.
	// Kept distinct from ErrForbidden so the caller can tell "session no
	// longer authorised" from "mistyped confirmation password".
	ErrInvalidCurrentPassword = errors.New("current password is incorrect")
)

// CreateStaffParams is the service-layer input for creating a staff user.
// Role is a name resolved by the service; Password is plaintext, hashed
// before storage and never logged.
type CreateStaffParams struct {
	Role     string
	Name     string
	Email    string
	Password string
}

// UpdateStaffParams is the service-layer input for updating a staff user.
// Empty Role/Name/Email mean "leave unchanged"; a same-value Email skips
// the existence check. The handler enforces at least one non-empty field.
type UpdateStaffParams struct {
	ID    int64
	Role  string
	Name  string
	Email string
}

// operations implements the staff business logic with independent current-DB
// authority checks on every public operation. Checks are statement snapshots,
// not transaction locks. Password reset additionally re-authenticates the
// actor. Audit writes are mandatory: a failure aborts the operation.
type operations struct {
	permissions  authz.Checker
	staffRepo    UserRepository
	roleRepo     RoleRepository
	auditService AuditService
}

// newOperations requires an explicit current-authority checker; no fallback exists.
func newOperations(staffRepo UserRepository, roleRepo RoleRepository, auditService AuditService, permissions authz.Checker) *operations {
	if permissions == nil {
		panic("staff: authorization checker is required")
	}
	return &operations{staffRepo: staffRepo, roleRepo: roleRepo, auditService: auditService, permissions: permissions}
}

// passwordActor checks staff management permission before loading the actor's hash.
// Missing/inactive actors fail closed; infrastructure failures remain internal.
func (s *operations) passwordActor(ctx context.Context) (*sqlc.StaffUser, error) {
	principal, err := s.permissions.Require(ctx, authz.StaffManage)
	if err != nil {
		return nil, err
	}
	actor, err := s.staffRepo.FindByID(ctx, principal.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, authz.ErrUnauthenticated
	}
	if err != nil {
		return nil, fmt.Errorf("load password actor: %w", err)
	}
	if actor.ID != principal.ID {
		return nil, errors.New("inconsistent password actor identity")
	}
	if !actor.IsActive {
		return nil, authz.ErrUnauthenticated
	}
	return &actor, nil
}

// validatePasswordPolicy enforces the length bounds only; no composition
// rules and no comparison against the previous password.
func validatePasswordPolicy(password string) error {
	if len(password) < minPasswordLength {
		return ErrPasswordTooShort
	}
	if len(password) > maxPasswordLength {
		return ErrPasswordTooLong
	}
	return nil
}

// Create assigns a role and records a redacted create snapshot.
func (s *operations) Create(ctx context.Context, params CreateStaffParams) (*Staff, error) {
	if _, err := s.permissions.Require(ctx, authz.StaffManage); err != nil {
		return nil, err
	}
	if err := stafffields.ValidateText(params.Name, params.Email); err != nil {
		return nil, err
	}

	exists, err := s.staffRepo.ExistsByEmail(ctx, params.Email)
	if err != nil {
		return nil, fmt.Errorf("check email: %w", err)
	}
	if exists {
		return nil, ErrEmailAlreadyRegistered
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(params.Password), bcrypt.DefaultCost)
	if err != nil {
		if errors.Is(err, bcrypt.ErrPasswordTooLong) {
			return nil, ErrPasswordTooLong
		}
		return nil, fmt.Errorf("hash password: %w", err)
	}

	role, err := s.roleRepo.FindByName(ctx, params.Role)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInvalidRole
		}
		return nil, fmt.Errorf("get staff role: %w", err)
	}

	staff, err := s.staffRepo.Create(ctx, sqlc.CreateStaffUserParams{
		RoleID:       role.ID,
		Name:         params.Name,
		Email:        params.Email,
		PasswordHash: string(hashed),
	})
	if err != nil {
		if staffmutation.EmailConflict(err) {
			return nil, ErrEmailAlreadyRegistered
		}
		return nil, fmt.Errorf("create staff: %w", err)
	}

	if errLog := s.auditService.Log(ctx, audit.LogParams{
		Action:     audit.ACTION_STAFF_CREATE,
		EntityType: audit.ENTITY_TYPE_STAFF,
		EntityName: staff.Name,
		EntityID:   staff.ID,
		After:      snapshotStaffRow(staff),
	}); errLog != nil {
		return nil, fmt.Errorf("write staff audit: %w", errLog)
	}

	return &Staff{
		ID:        staff.ID,
		RoleID:    staff.RoleID,
		RoleName:  role.Name,
		Name:      staff.Name,
		Email:     staff.Email,
		IsActive:  staff.IsActive,
		CreatedAt: staff.CreatedAt.Time,
		UpdatedAt: staff.UpdatedAt.Time,
	}, nil
}

// GetByID retrieves a staff user and role name after a current-DB
// staff.manage check. Returns ErrStaffNotFound only for pgx.ErrNoRows;
// other failures are wrapped for the 500 branch.
func (s *operations) GetByID(ctx context.Context, id int64) (*Staff, error) {
	if _, err := s.permissions.Require(ctx, authz.StaffManage); err != nil {
		return nil, err
	}
	return s.getByID(ctx, id)
}

// getByID is only used after the owning public operation authorized the caller.
func (s *operations) getByID(ctx context.Context, id int64) (*Staff, error) {
	staff, err := s.staffRepo.FindByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrStaffNotFound
		}
		return nil, fmt.Errorf("get staff: %w", err)
	}

	role, err := s.roleRepo.FindByID(ctx, staff.RoleID)
	if err != nil {
		return nil, fmt.Errorf("get role: %w", err)
	}

	return &Staff{
		ID:        staff.ID,
		RoleID:    staff.RoleID,
		RoleName:  role.Name,
		Name:      staff.Name,
		Email:     staff.Email,
		IsActive:  staff.IsActive,
		CreatedAt: staff.CreatedAt.Time,
		UpdatedAt: staff.UpdatedAt.Time,
	}, nil
}

func paginationOffset(page, limit int32) (int32, error) {
	if page < 1 || limit < 1 || limit > 100 {
		return 0, ErrInvalidPagination
	}
	offset := (int64(page) - 1) * int64(limit)
	if offset > int64(1<<31-1) {
		return 0, ErrInvalidPagination
	}
	return int32(offset), nil
}

// List returns staff and a total using the same name and email filter.
func (s *operations) List(ctx context.Context, page, limit int32, search string) ([]Staff, int64, error) {
	if _, err := s.permissions.Require(ctx, authz.StaffManage); err != nil {
		return nil, 0, err
	}
	offset, err := paginationOffset(page, limit)
	if err != nil {
		return nil, 0, err
	}

	var staffs []Staff
	var total int64

	if search != "" {
		rows, err := s.staffRepo.Search(ctx, search, offset, limit)
		if err != nil {
			return nil, 0, fmt.Errorf("search staff: %w", err)
		}

		staffs = make([]Staff, len(rows))
		for i, row := range rows {
			staffs[i] = Staff{
				ID:        row.ID,
				RoleID:    row.RoleID,
				RoleName:  row.RoleName,
				Name:      row.Name,
				Email:     row.Email,
				IsActive:  row.IsActive,
				CreatedAt: row.CreatedAt.Time,
				UpdatedAt: row.UpdatedAt.Time,
			}
		}
	} else {
		rows, err := s.staffRepo.List(ctx, offset, limit)
		if err != nil {
			return nil, 0, fmt.Errorf("list staff: %w", err)
		}

		staffs = make([]Staff, len(rows))
		for i, row := range rows {
			staffs[i] = Staff{
				ID:        row.ID,
				RoleID:    row.RoleID,
				RoleName:  row.RoleName,
				Name:      row.Name,
				Email:     row.Email,
				IsActive:  row.IsActive,
				CreatedAt: row.CreatedAt.Time,
				UpdatedAt: row.UpdatedAt.Time,
			}
		}
	}

	total, err = s.staffRepo.CountMatching(ctx, search)
	if err != nil {
		return nil, 0, fmt.Errorf("count staff: %w", err)
	}

	return staffs, total, nil
}

// Update applies partial fields to the locked target, then records its before and after snapshots.
func (s *operations) Update(ctx context.Context, params UpdateStaffParams) (*Staff, error) {
	if _, err := s.permissions.Require(ctx, authz.StaffManage); err != nil {
		return nil, err
	}
	if err := stafffields.ValidateText(params.Name, params.Email); err != nil {
		return nil, err
	}
	existing, err := s.staffRepo.FindByID(ctx, params.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrStaffNotFound
		}
		return nil, fmt.Errorf("get staff for update: %w", err)
	}

	update := sqlc.UpdateStaffUserParams{
		ID:     params.ID,
		RoleID: existing.RoleID,
		Name:   existing.Name,
		Email:  existing.Email,
	}

	if params.Role != "" {
		role, err := s.roleRepo.FindByName(ctx, params.Role)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrInvalidRole
			}
			return nil, fmt.Errorf("get staff role: %w", err)
		}
		update.RoleID = role.ID
	}

	if params.Name != "" {
		update.Name = params.Name
	}

	if params.Email != "" && params.Email != existing.Email {
		exists, err := s.staffRepo.ExistsByEmail(ctx, params.Email)
		if err != nil {
			return nil, fmt.Errorf("check email: %w", err)
		}
		if exists {
			return nil, ErrEmailAlreadyUsed
		}
		update.Email = params.Email
	}

	if err := s.staffRepo.Update(ctx, update); err != nil {
		if staffmutation.EmailConflict(err) {
			return nil, ErrEmailAlreadyUsed
		}
		return nil, fmt.Errorf("update staff: %w", err)
	}

	staff, err := s.getByID(ctx, params.ID)
	if err == nil {
		if errLog := s.auditService.Log(ctx, audit.LogParams{
			Action:     audit.ACTION_STAFF_UPDATE,
			EntityType: audit.ENTITY_TYPE_STAFF,
			EntityName: staff.Name,
			EntityID:   staff.ID,
			Before:     snapshotStaffRow(existing),
			After:      snapshotStaff(*staff),
		}); errLog != nil {
			return nil, fmt.Errorf("write staff audit: %w", errLog)
		}
	}

	return staff, err
}

// UpdateStatus writes account activation and records its before and after snapshots.
func (s *operations) UpdateStatus(ctx context.Context, id int64, isActive bool) (*Staff, error) {
	if _, err := s.permissions.Require(ctx, authz.StaffManage); err != nil {
		return nil, err
	}
	existing, err := s.staffRepo.FindByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrStaffNotFound
		}
		return nil, fmt.Errorf("get staff for update status: %w", err)
	}

	if err := s.staffRepo.UpdateStatus(ctx, sqlc.UpdateStaffStatusParams{ID: id, IsActive: isActive}); err != nil {
		return nil, fmt.Errorf("update status: %w", err)
	}

	staff, err := s.getByID(ctx, id)
	if err == nil {
		if errLog := s.auditService.Log(ctx, audit.LogParams{
			Action:     audit.ACTION_STAFF_UPDATE_STATUS,
			EntityType: audit.ENTITY_TYPE_STAFF,
			EntityName: staff.Name,
			EntityID:   staff.ID,
			Before:     snapshotStaffRow(existing),
			After:      snapshotStaff(*staff),
		}); errLog != nil {
			return nil, fmt.Errorf("write staff audit: %w", errLog)
		}
	}

	return staff, err
}

// UpdatePassword verifies the acting administrator's current password before resetting the locked target.
func (s *operations) UpdatePassword(ctx context.Context, id int64, currentPassword, newPassword string) error {
	actor, err := s.passwordActor(ctx)
	if err != nil {
		return err
	}

	if len(currentPassword) > maxPasswordLength ||
		bcrypt.CompareHashAndPassword([]byte(actor.PasswordHash), []byte(currentPassword)) != nil {
		return ErrInvalidCurrentPassword
	}

	if err := validatePasswordPolicy(newPassword); err != nil {
		return err
	}

	existing, err := s.staffRepo.FindByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaffNotFound
		}
		return fmt.Errorf("get staff for update password: %w", err)
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	err = s.staffRepo.UpdatePassword(ctx, sqlc.UpdateStaffPasswordParams{
		ID:           id,
		PasswordHash: string(hashed),
	})

	if err == nil {
		if errLog := s.auditService.Log(ctx, audit.LogParams{
			Action:     audit.ACTION_STAFF_UPDATE_PASSWORD,
			EntityType: audit.ENTITY_TYPE_STAFF,
			EntityName: existing.Name,
			EntityID:   existing.ID,
		}); errLog != nil {
			return fmt.Errorf("write staff audit: %w", errLog)
		}
	}

	return err
}

// Delete requires another account as its target and records the last redacted snapshot.
func (s *operations) Delete(ctx context.Context, id int64) error {
	principal, err := s.permissions.Require(ctx, authz.StaffManage)
	if err != nil {
		return err
	}
	existing, err := s.staffRepo.FindByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStaffNotFound
		}
		return fmt.Errorf("get staff for delete: %w", err)
	}

	if principal.ID == id {
		return ErrCannotDeleteSelf
	}

	err = s.staffRepo.Delete(ctx, id)
	if err == nil {
		if errLog := s.auditService.Log(ctx, audit.LogParams{
			Action:     audit.ACTION_STAFF_DELETE,
			EntityType: audit.ENTITY_TYPE_STAFF,
			EntityName: existing.Name,
			EntityID:   existing.ID,
			Before:     snapshotStaffRow(existing),
		}); errLog != nil {
			return fmt.Errorf("write staff audit: %w", errLog)
		}
	}

	return err
}
