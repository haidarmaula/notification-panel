package audit

import (
	"context"
	"hello/internal/middleware"
	"hello/internal/token"
)

// GetStaffID extracts the authenticated staff ID from ctx, placed there by
// the JWT middleware as *token.AccessClaims under middleware.UserContextKey.
// The boolean reports whether valid non-nil claims were present. Service.Log
// deliberately accepts a zero ID when absent so system/worker events are
// still recorded; callers requiring a well-formed actor must check it.
func GetStaffID(ctx context.Context) (int64, bool) {
	claims, ok := ctx.Value(middleware.UserContextKey).(*token.AccessClaims)
	if !ok || claims == nil {
		return 0, false
	}
	return claims.StaffID, true
}

// GetIP returns the client IP address recorded in ctx by the audit middleware.
//
// The value is stored under middleware.AuditIPKey. If no value is present —
// for example, because the call originates from a background worker rather
// than an HTTP request — an empty string is returned rather than an error;
// audit entries with an empty IP are legitimate for system-initiated actions.
func GetIP(ctx context.Context) string {
	ip, _ := ctx.Value(middleware.AuditIPKey).(string)
	return ip
}

// GetUserAgent returns the client User-Agent header recorded in ctx by the
// audit middleware.
//
// The value is stored under middleware.AuditUserAgentKey. As with GetIP, an
// empty string is returned when the header is absent or the context did not
// originate from an HTTP request, and this is not treated as an error.
func GetUserAgent(ctx context.Context) string {
	ua, _ := ctx.Value(middleware.AuditUserAgentKey).(string)
	return ua
}

// GetAuditContext is a convenience helper that atomically extracts the three
// actor attributes an audit entry needs: the acting staff ID, the client IP,
// and the client User-Agent.
//
// The fourth return value (ok) reports whether a valid staff identity was
// found. When ok is false, the other three values are the zero values of
// their types — (0, "", "", false) — and the caller must decide whether to
// reject the audit entry or record it as a system/anonymous action. The IP
// and User-Agent are always returned as-is (possibly empty) when ok is true;
// their absence is not considered a failure.
//
// Use this function when you need more than one of the three attributes and
// want a single, consistent extraction point. For retrieving just the actor
// ID, prefer GetStaffID, which also reports presence via a bool.
func GetAuditContext(ctx context.Context) (actorID int64, ip string, userAgent string, ok bool) {
	actorID, ok = GetStaffID(ctx)
	if !ok {
		return 0, "", "", false
	}
	ip = GetIP(ctx)
	userAgent = GetUserAgent(ctx)
	return actorID, ip, userAgent, true
}
