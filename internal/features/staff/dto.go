// Package staff implements administrative staff management: super-admins
// create, inspect, modify and deactivate other staff accounts. Every route
// and public service method requires current-DB staff.manage authority;
// self-service lives in the profile feature.
//
// Credential, role and status changes advance the authentication generation
// via schema trigger, so existing sessions fail on the next request.
// Email-uniqueness pre-checks are advisory; the schema constraint is
// authoritative. All types are safe for concurrent use after construction.
package staff

// Response is the wire shape of every staff read endpoint. CreatedAt and
// UpdatedAt are RFC3339 strings formatted by the handler. The field set
// matches profile.ProfileResponse today; the two are declared separately so
// they can diverge deliberately.
type Response struct {
	ID       int64  `json:"id"`
	RoleID   int64  `json:"role_id"`
	RoleName string `json:"role_name"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	// IsActive reports whether the account is enabled; deactivation advances
	// the authentication generation and invalidates existing sessions.
	IsActive  bool   `json:"is_active"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// ListStaffResponse is the paginated staff list. TotalPages is ceiling
// division computed by the handler; a zero total yields zero pages.
type ListStaffResponse struct {
	Data       []Response `json:"data"`
	Total      int64      `json:"total"`
	Page       int32      `json:"page"`
	Limit      int32      `json:"limit"`
	TotalPages int32      `json:"total_pages"`
}

// CreateStaffRequest is the body of POST /api/v1/staff. All fields are
// required. Role carries the role name, resolved to an ID by the service;
// Password is plaintext, bcrypt-hashed before storage and never logged.
type CreateStaffRequest struct {
	Role     string `json:"role"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// UpdateStaffRequest is the body of PATCH /api/v1/staff/{id}. Plain strings
// cannot distinguish omitted from empty; empty means "leave unchanged", so
// a field cannot be set to empty through this API. At least one field must
// be non-empty.
type UpdateStaffRequest struct {
	Role  string `json:"role"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// UpdateStatusRequest distinguishes an explicit false from an omitted field.
type UpdateStatusRequest struct {
	IsActive *bool `json:"is_active"`
}

// UpdatePasswordRequest is the body of PATCH /api/v1/staff/{id}/password,
// an administrative reset. CurrentPassword is the acting super-admin's own
// password ("sudo mode"): a stolen token alone cannot reset an account.
// Both values are plaintext and never logged; Password is hashed before
// storage.
type UpdatePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	Password        string `json:"password"`
}
