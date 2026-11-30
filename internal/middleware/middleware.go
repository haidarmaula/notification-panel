// Package middleware provides the composable HTTP middleware chain shared by
// every endpoint. Middlewares are http.HandlerFunc decorators, communicate
// through request context values and are safe for concurrent use.
package middleware

import "net/http"

// Middleware wraps the next handler in the chain. The HandlerFunc-in/out
// shape is deliberate: every handler here is a plain http.HandlerFunc on a
// ServeMux pattern, so staying in that domain avoids an adapter at each call
// site. Logging is the exception because it wraps the mux as a whole.
type Middleware func(http.HandlerFunc) http.HandlerFunc

// Chain composes middlewares into one Middleware. The first argument is the
// outermost wrapper: Chain(A, B, C)(h) runs A → B → C → h, and any stage may
// short-circuit by writing a response. Chain() is a pass-through. The result
// is stateless and reusable across handlers.
func Chain(middlewares ...Middleware) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		for i := len(middlewares) - 1; i >= 0; i-- {
			next = middlewares[i](next)
		}
		return next
	}
}
