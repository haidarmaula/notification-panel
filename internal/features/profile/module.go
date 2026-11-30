package profile

import (
	"hello/internal/database/sqlc"
	"hello/internal/middleware"
	"hello/internal/staffmutation"
)

// Module is the composition root of the profile feature: it owns the
// handler and the middleware chain gating its endpoints. Profile operations
// are not audited; adding an audit trail would require threading an audit
// dependency through the constructor and service.
type Module struct {
	middlewares []middleware.Middleware
	handler     *Handler
}

// NewProfileModule binds profile reads and transactional, session-checked writes.
func NewProfileModule(q *sqlc.Queries, db staffmutation.Transactor, middlewares ...middleware.Middleware) *Module {
	return &Module{middlewares: middlewares, handler: NewProfileHandler(NewProfileService(q, db))}
}
