package updatenotes

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// Handler serves the record of the {stack} and {service} of the path as JSON.
func Handler(store *Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stack, service := r.PathValue("stack"), r.PathValue("service")
		status, body := http.StatusOK, any(nil)
		if record, ok := store.Get(stack, service); ok {
			body = record
		} else {
			status, body = http.StatusNotFound, map[string]string{"error": "no update record for " + Key(stack, service)}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(body); err != nil {
			slog.Debug("write update record", "err", err)
		}
	})
}
