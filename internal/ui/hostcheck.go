package ui

import (
	"net"
	"net/http"
	"strings"
)

// RequireAllowedHost refuses requests whose Host does not name this server (ADR-0067): DNS rebinding defeats RequireSameOrigin but not this.
func RequireAllowedHost(allowed []string, next http.Handler) http.Handler {
	if len(allowed) == 0 {
		return next
	}
	names := make(map[string]bool, len(allowed))
	for _, a := range allowed {
		names[normalizeHost(a)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := normalizeHost(r.Host)
		if host == "" || (!names[host] && !names[hostname(host)]) {
			http.Error(w, "host not allowed: add it to allowed_hosts", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// normalizeHost lower-cases and bracket-strips IPv6, so "::1" and "[::1]:8080" compare by the same name.
func normalizeHost(h string) string {
	h = strings.ToLower(h)
	if _, _, err := net.SplitHostPort(h); err == nil {
		return h
	}
	return strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
}

// hostname drops the port from a normalized host[:port].
func hostname(h string) string {
	if name, _, err := net.SplitHostPort(h); err == nil {
		return name
	}
	return h
}
