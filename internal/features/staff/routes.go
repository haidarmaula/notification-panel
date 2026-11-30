package staff

import (
	"net/http"

	"hello/internal/authz"
	"hello/internal/middleware"
)

// RegisterRoutes mounts the staff endpoints on mux. Every route requires
// current-DB staff.manage (active SUPER_ADMIN) inside the caller's
// API-key/JWT/audit chain; the service rechecks independently. JWT RoleName
// is never authority.
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	const prefix = "/api/v1/staff"

	use := middleware.Chain(m.middlewares...)

	mux.HandleFunc("GET "+prefix, use(authz.Guard(m.permissions, authz.StaffManage, m.handler.List)))
	mux.HandleFunc("GET "+prefix+"/{id}", use(authz.Guard(m.permissions, authz.StaffManage, m.handler.GetByID)))
	mux.HandleFunc("POST "+prefix, use(authz.Guard(m.permissions, authz.StaffManage, m.handler.Create)))
	mux.HandleFunc("PATCH "+prefix+"/{id}", use(authz.Guard(m.permissions, authz.StaffManage, m.handler.Update)))
	mux.HandleFunc("PATCH "+prefix+"/{id}/status", use(authz.Guard(m.permissions, authz.StaffManage, m.handler.UpdateStatus)))
	mux.HandleFunc("PATCH "+prefix+"/{id}/password", use(authz.Guard(m.permissions, authz.StaffManage, m.handler.UpdatePassword)))
	mux.HandleFunc("DELETE "+prefix+"/{id}", use(authz.Guard(m.permissions, authz.StaffManage, m.handler.Delete)))
}
