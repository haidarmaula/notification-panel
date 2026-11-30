package middleware

import (
	"context"
	"net/http"
	"strings"

	"hello/internal/token"
	"hello/pkg/response"
)

// contextKey is a private key type distinct from auditContextKey in audit.go;
// the separation prevents collisions between context namespaces and must
// not be merged.
type contextKey string

// UserContextKey stores the parsed *token.AccessClaims set by JWTMiddleware.
// It is absent on requests that skip JWT (for example login); consumers must
// check the type assertion's ok value and should read through helpers such
// as audit.GetStaffID so the representation can change in one place.
const UserContextKey = contextKey("staff")

// StaffSessionChecker resolves current database authority for a signed family.
type StaffSessionChecker interface {
	SessionActive(context.Context, int64, string) (bool, error)
}

// JWTMiddleware verifies the access credential and the current database
// session before passing claims downstream.
type JWTMiddleware struct {
	tokenManager *token.TokenManager
	staffChecker StaffSessionChecker
}

// NewJWTMiddleware returns a JWTMiddleware bound to manager and checker.
func NewJWTMiddleware(manager *token.TokenManager, checker StaffSessionChecker) *JWTMiddleware {
	return &JWTMiddleware{tokenManager: manager, staffChecker: checker}
}

// Use verifies the access credential and current database session before
// passing claims to an endpoint. Infrastructure failures fail closed.
func (m *JWTMiddleware) Use(next http.HandlerFunc) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			response.JSON(w, http.StatusUnauthorized, nil, "missing token")
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			response.JSON(w, http.StatusUnauthorized, nil, "invalid token")
			return
		}

		tokenString := parts[1]
		claims, err := m.tokenManager.ParseAccessToken(tokenString)
		if err != nil {
			response.JSON(w, http.StatusUnauthorized, nil, "invalid token")
			return
		}

		active, err := m.staffChecker.SessionActive(r.Context(), claims.StaffID, claims.SessionID)
		if err != nil {
			response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
			return
		}
		if !active {
			response.JSON(w, http.StatusUnauthorized, nil, "invalid token")
			return
		}

		ctx := context.WithValue(r.Context(), UserContextKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
