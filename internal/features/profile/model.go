package profile

import "time"

// Profile is the service-layer view of a staff_users row joined with its
// current role name. It is deliberately narrower than the full row: no
// password hash or audit metadata beyond the two timestamps. The wire shape
// is ProfileResponse.
//
// All fields are non-pointer because the reflected columns are NOT NULL; a
// zero ID means an uninitialised value, not a stored row.
type Profile struct {
	ID       int64
	RoleID   int64
	RoleName string
	Name     string
	Email    string
	// IsActive is surfaced for display; profile handlers do not enforce it.
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}
