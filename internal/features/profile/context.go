// Package profile implements the authenticated staff user's self-service
// endpoints: read their own profile, update name or email, change password.
// Every operation derives its target from the request's JWT claims, so a
// staff user can only act on their own account; administrative edits live in
// the staff feature.
//
// Password changes take effect for future logins immediately but do not
// revoke outstanding tokens (see the token package). All types are safe for
// concurrent use after construction.
package profile

import (
	"context"

	"hello/internal/middleware"
	"hello/internal/token"
)

// GetStaffIDFromContext returns the acting staff ID from the JWT claims in
// ctx. A missing key, wrong type or nil claims yields (0, false), which
// handlers treat as unauthenticated.
//
// The extraction is duplicated in audit and notifications because importing
// either would cycle through middleware; a change to the context
// representation must be applied in all three places.
func GetStaffIDFromContext(ctx context.Context) (int64, bool) {
	claims, ok := ctx.Value(middleware.UserContextKey).(*token.AccessClaims)
	if !ok || claims == nil {
		return 0, false
	}
	return claims.StaffID, true
}
