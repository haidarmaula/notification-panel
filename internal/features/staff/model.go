package staff

import "time"

// Staff is the service-layer view of a staff_users row joined with its
// current role name; the wire shape is Response. The password hash is
// excluded — password work goes through repository methods returning sqlc
// types. All fields are non-pointer (NOT NULL columns); a zero ID means an
// uninitialised value, not a stored row.
type Staff struct {
	ID        int64
	RoleID    int64
	RoleName  string
	Name      string
	Email     string
	IsActive  bool
	CreatedAt time.Time
	UpdatedAt time.Time
}
