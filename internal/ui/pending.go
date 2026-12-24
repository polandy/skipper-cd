package ui

import "net/http"

// PendingHandler serves GET /api/v1/stacks/{stack}/pending: the record of the change the stack waits for.
func PendingHandler(lookup func(stack string) (any, bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		record, ok := lookup(r.PathValue("stack"))
		if !ok {
			writeError(w, http.StatusNotFound, "no pending change")
			return
		}
		writeJSON(w, record)
	})
}
