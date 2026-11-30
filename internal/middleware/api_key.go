package middleware

import (
	"crypto/subtle"
	"net/http"

	"hello/pkg/response"
)

// APIKeyMiddleware validates the shared X-API-Key header. The key identifies
// a first-party client, not a staff user; JWT authentication is still
// required on every endpoint except login and refresh. Stateless and
// concurrency-safe after construction.
type APIKeyMiddleware struct {
	apiKey string
}

// NewAPIKeyMiddleware returns an APIKeyMiddleware accepting exactly apiKey.
// An empty configured key is not rejected here but fails closed in Use: it
// can never match a non-empty header, and an empty header is rejected.
func NewAPIKeyMiddleware(apiKey string) *APIKeyMiddleware {
	return &APIKeyMiddleware{
		apiKey: apiKey,
	}
}

// Use wraps next with API key validation. A missing, empty or mismatched
// header is rejected with the same 401 "invalid api key" response so callers
// cannot distinguish the cases. Comparison is constant-time; the explicit
// empty checks keep a misconfigured key failing closed.
func (m *APIKeyMiddleware) Use(next http.HandlerFunc) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providedAPIKey := r.Header.Get("X-API-Key")

		if providedAPIKey == "" ||
			subtle.ConstantTimeCompare([]byte(providedAPIKey), []byte(m.apiKey)) != 1 {
			response.JSON(w, http.StatusUnauthorized, nil, "invalid api key")
			return
		}

		next.ServeHTTP(w, r)
	})
}
