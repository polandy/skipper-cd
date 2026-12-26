package updatenotes

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
)

const maxTickBody = 64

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

// TickHandler ticks the step {id} of {stack} and {service} and calls saved after a save.
func TickHandler(store *Store, saved func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refuse := func(status int, reason string) { writeJSON(w, status, map[string]string{"error": reason}) }
		done, ok := tickBody(http.MaxBytesReader(w, r.Body, maxTickBody))
		if !ok {
			refuse(http.StatusBadRequest, `body must be {"done": true|false}`)
			return
		}
		stack, service := r.PathValue("stack"), r.PathValue("service")
		switch err := store.SetDone(stack, service, r.PathValue("id"), done); {
		case errors.Is(err, ErrUnknownStep):
			refuse(http.StatusNotFound, "no such step")
		case errors.Is(err, ErrUnknownRecord):
			refuse(http.StatusNotFound, "no update record for "+Key(stack, service))
		case err != nil:
			slog.Error("save update notes tick", "stack", stack, "service", service, "err", err)
			refuse(http.StatusInternalServerError, "the tick could not be saved")
		default:
			saved()
			w.WriteHeader(http.StatusNoContent)
		}
	})
}

// tickBody reads one {"done": bool} object and nothing else.
func tickBody(body io.Reader) (done, ok bool) {
	var tick struct {
		Done *bool `json:"done"`
	}
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if dec.Decode(&tick) != nil || tick.Done == nil {
		return false, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return false, false
	}
	return *tick.Done, true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("write update notes answer", "err", err)
	}
}
