package ui

import (
	"net/http"
	"net/url"
)

// RequireSameOrigin refuses a cross-site state-changing request: the write endpoints carry no token, and a proxy authenticates the viewer, not the page.
func RequireSameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			http.Error(w, "cross-site request rejected", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin trusts Sec-Fetch-Site, which page script cannot forge; without it a non-browser client is allowed.
// Origin is the fallback for older browsers, compared by host only since a TLS-terminating proxy hides the scheme.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "":
		// Not a browser — fall through to the Origin fallback below.
	default: // cross-site, same-site
		return false
	}

	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return u.Host == r.Host
}
