package profile

import (
	"net/http"

	"hello/internal/middleware"
)

// RegisterRoutes mounts the profile endpoints on mux: GET/PATCH
// /api/v1/profile and PATCH /api/v1/profile/password. The caller's middleware
// chain must include the JWT middleware that sets the staff identity, or
// every handler answers 401.
func (m *ProfileModule) RegisterRoutes(mux *http.ServeMux) {
	const prefix = "/api/v1/profile"

	use := middleware.Chain(m.middlewares...)

	mux.HandleFunc("GET "+prefix, use(m.handler.GetProfile))
	mux.HandleFunc("PATCH "+prefix, use(m.handler.UpdateProfile))
	mux.HandleFunc("PATCH "+prefix+"/password", use(m.handler.UpdatePassword))
}
