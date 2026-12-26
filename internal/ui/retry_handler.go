package ui

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// retryResponse is the body of an accepted POST /api/stacks/{stack}/retry.
type retryResponse struct {
	Stack string `json:"stack"`
}

// RetryHandler serves POST /api/stacks/{stack}/retry (ADR-0062): 202 when request accepts it, else 409 with its reason.
func RetryHandler(request func(stack string) error, trigger func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stack := r.PathValue("stack")
		if err := request(stack); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		slog.Info("retry of held change requested", "stack", stack)
		if trigger != nil {
			trigger()
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		// A failed body write cannot be reported; the retry is recorded either way.
		_ = json.NewEncoder(w).Encode(retryResponse{Stack: stack})
	})
}
