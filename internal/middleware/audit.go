package middleware

import (
	"context"
	"net"
	"net/http"
	"strings"
)

// auditContextKey is a private key type distinct from contextKey in jwt.go;
// the separation prevents collisions between context namespaces and must
// not be merged.
type auditContextKey string

// AuditIPKey stores the resolved client IP string; read it through the audit
// package's GetIP helper rather than directly.
const AuditIPKey auditContextKey = "audit_ip"

// AuditUserAgentKey stores the raw User-Agent string; read it through the
// audit package's GetUserAgent helper rather than directly.
const AuditUserAgentKey auditContextKey = "audit_user_agent"

// AuditMiddleware attaches the client IP and raw User-Agent to the request
// context for the audit subsystem. It performs no logging and no
// authorization, and never rejects a request.
type AuditMiddleware struct {
	// VerifiedClientIP uses the authenticated API gateway policy when deployed.
	VerifiedClientIP func(*http.Request) string

	// IPHeader names the client-IP header; empty skips header lookup and
	// falls back to RemoteAddr.
	IPHeader string

	// TrustedProxies lists CIDRs whose members may supply X-Forwarded-For.
	// An untrusted peer's header is ignored entirely, closing the IP-spoofing
	// vector when the service is reachable directly. Nil or empty trusts no
	// peer; nil entries are skipped.
	TrustedProxies []*net.IPNet
}

// NewAuditMiddleware returns an AuditMiddleware reading X-Forwarded-For and
// trusting only loopback and RFC 1918 ranges. Deployments behind a public-IP
// proxy must override TrustedProxies; directly exposed deployments should
// leave it empty.
func NewAuditMiddleware() *AuditMiddleware {
	return &AuditMiddleware{
		IPHeader:       "X-Forwarded-For",
		TrustedProxies: DefaultTrustedProxies(),
	}
}

// DefaultTrustedProxies returns a fresh slice of loopback, RFC 1918 and
// IPv6 unique-local CIDRs — the common sidecar/bridge/same-host topology.
// Callers may mutate the result; unparseable entries are skipped.
func DefaultTrustedProxies() []*net.IPNet {
	cidrs := []string{
		"127.0.0.0/8",
		"::1/128",
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"fc00::/7",
	}
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, block, err := net.ParseCIDR(c)
		if err != nil {
			continue
		}
		out = append(out, block)
	}
	return out
}

// Use wraps next with audit-context injection. The resolved IP (trusted-proxy
// check applied) and raw User-Agent are stored on a context copy; missing
// values become empty strings, which downstream audit entries accept.
func (m *AuditMiddleware) Use(next http.HandlerFunc) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ip string
		if m.VerifiedClientIP != nil {
			ip = m.VerifiedClientIP(r)
		} else {
			ip = extractClientIP(r, m.IPHeader, m.TrustedProxies)
		}
		ctx := context.WithValue(r.Context(), AuditIPKey, ip)
		ctx = context.WithValue(ctx, AuditUserAgentKey, r.UserAgent())
		r = r.WithContext(ctx)
		next.ServeHTTP(w, r)
	})
}

// extractClientIP resolves the client IP, consulting the header only when
// the immediate peer is a trusted proxy. The chain is walked right to left,
// skipping trusted entries, so a client cannot prepend forged addresses.
// Malformed entries are skipped; an absent, unparseable or untrusted header
// falls back to the peer address, keeping a partially-correct value for
// auditing rather than discarding it.
func extractClientIP(r *http.Request, header string, trusted []*net.IPNet) string {
	peerIP := peerIPFromRemoteAddr(r.RemoteAddr)

	// Only consult the header when the immediate peer is a trusted proxy.
	if peerIP == nil || !isTrustedProxy(peerIP, trusted) {
		if peerIP != nil {
			return peerIP.String()
		}
		// Could not parse RemoteAddr; return it as-is rather than
		// discarding a possibly-useful value.
		return r.RemoteAddr
	}

	if header == "" {
		return peerIP.String()
	}

	fwd := r.Header.Get(header)
	if fwd == "" {
		return peerIP.String()
	}

	// Walk the X-Forwarded-For chain from right to left, skipping entries
	// that are themselves trusted proxies. The first untrusted address
	// encountered is the closest-to-us client we can trust.
	parts := strings.Split(fwd, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		candidate := strings.TrimSpace(parts[i])
		ip := net.ParseIP(candidate)
		if ip == nil {
			// Malformed entry; skip and continue the walk.
			continue
		}
		if isTrustedProxy(ip, trusted) {
			continue
		}
		return candidate
	}

	// Every entry in the chain was either malformed or a trusted proxy;
	// the only meaningful value left is the peer address itself.
	return peerIP.String()
}

// peerIPFromRemoteAddr parses the IP out of a "host:port" RemoteAddr,
// falling back to the raw value for bare addresses; nil when unparseable.
func peerIPFromRemoteAddr(remoteAddr string) net.IP {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	return net.ParseIP(host)
}

// isTrustedProxy reports whether ip falls in any supplied CIDR. A nil ip or
// nil/empty trusted set never matches; nil entries are skipped.
func isTrustedProxy(ip net.IP, trusted []*net.IPNet) bool {
	if ip == nil {
		return false
	}
	for _, block := range trusted {
		if block != nil && block.Contains(ip) {
			return true
		}
	}
	return false
}
