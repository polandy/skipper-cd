package ui

import "net/http"

// LimitConcurrent caps concurrent requests of a streaming handler; one over the cap gets 429 with Retry-After.
func LimitConcurrent(maxRequests int, next http.Handler) http.Handler {
	return limit(maxRequests, next, func(w http.ResponseWriter) {
		http.Error(w, "too many concurrent streams", http.StatusTooManyRequests)
	})
}

// LimitCommitLookups is LimitConcurrent for the commit lookup, answering with the JSON API's error body.
func LimitCommitLookups(maxRequests int, next http.Handler) http.Handler {
	return limit(maxRequests, next, func(w http.ResponseWriter) {
		writeError(w, http.StatusTooManyRequests, "too many concurrent commit lookups; retry shortly")
	})
}

func limit(maxRequests int, next http.Handler, reject func(http.ResponseWriter)) http.Handler {
	slots := make(chan struct{}, maxRequests)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "5")
			reject(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}
