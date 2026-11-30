package profile

// ProfileResponse is the wire shape of GET/PATCH /api/v1/profile.
//
// CreatedAt and UpdatedAt are RFC3339 strings formatted by the handler, not
// time.Time; the wire format matches encoding/json's time.Time output. Both
// are always populated.
type ProfileResponse struct {
	ID       int64  `json:"id"`
	RoleID   int64  `json:"role_id"`
	RoleName string `json:"role_name"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	// IsActive is surfaced for display; profile handlers do not enforce it.
	IsActive  bool   `json:"is_active"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// UpdateProfileRequest is the body of PATCH /api/v1/profile.
//
// Despite the PATCH verb both fields are plain strings, so omitted and empty
// are indistinguishable; clients must send both fields on every request. The
// handler rejects a request where both are empty.
type UpdateProfileRequest struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// UpdatePasswordRequest is the body of PATCH /api/v1/profile/password. Both
// fields are required and carry plaintext passwords: CurrentPassword is
// verified against the stored bcrypt hash, NewPassword is hashed before
// storage. Neither value may be logged or persisted.
type UpdatePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}
