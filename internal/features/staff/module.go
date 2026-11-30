package staff

import (
	"hello/internal/authz"
	"hello/internal/database/repository"
	"hello/internal/database/sqlc"
	"hello/internal/middleware"
	"hello/internal/staffmutation"
)

// Module is the composition root of the staff feature: it owns the handler,
// the middleware chain and the authority checker used by routes. The handler
// depends on the Servicer interface, satisfied by the concrete Service.
type Module struct {
	middlewares []middleware.Middleware
	handler     *Handler
	permissions authz.Checker
}

// NewStaffModule binds read operations to the shared pool and each mutation
// to a transaction that locks the authenticated actor and target until commit.
func NewStaffModule(queries *sqlc.Queries, db staffmutation.Transactor, middlewares ...middleware.Middleware) *Module {
	service := NewStaffService(queries, db, authz.New(repository.NewStaffUserRepository(queries)))
	return &Module{middlewares: middlewares, handler: NewStaffHandler(service), permissions: service.permissions}
}
