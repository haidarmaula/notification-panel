package auth

import (
	"hello/internal/database/sqlc"
	"hello/internal/middleware"
	"hello/internal/token"
)

// Module wires the staff credential exchange behind the server's API-key guard.
type Module struct {
	middlewares []middleware.Middleware
	handler     *Handler
}

// NewAuthModule wires the credential handler with queries, tokens and guard middlewares.
func NewAuthModule(queries *sqlc.Queries, tokens *token.Manager, middlewares ...middleware.Middleware) *Module {
	return &Module{middlewares: middlewares, handler: NewAuthHandler(&Service{q: queries, tokens: tokens})}
}
