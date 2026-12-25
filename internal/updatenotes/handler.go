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
		writeJSON(w, status, body)
	})
}

// ReadHandler queues a reading of the {stack} and {service} of the path; q is nil without a model.
func ReadHandler(q *Queue) http.Handler {
	return queueHandler(q, func(w http.ResponseWriter, stack, service string) {
		if err := q.Request(stack, service); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
}

// CancelHandler stops the reading of the {stack} and {service} of the path, if there is one.
func CancelHandler(q *Queue) http.Handler {
	return queueHandler(q, func(w http.ResponseWriter, stack, service string) {
		q.Cancel(stack, service)
		w.WriteHeader(http.StatusNoContent)
	})
}

func queueHandler(q *Queue, serve func(w http.ResponseWriter, stack, service string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q == nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "no model is configured (update_notes.url)"})
			return
		}
		serve(w, r.PathValue("stack"), r.PathValue("service"))
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("write update notes answer", "err", err)
	}
}
