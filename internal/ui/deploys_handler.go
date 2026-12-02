package ui

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"

	"github.com/polandy/skipper-cd/internal/events"
)

// Deploy history page sizes (docs/dev/http-api-spec.md).
const (
	defaultDeploysLimit = 100
	maxDeploysLimit     = 500
)

// DeploysHandler serves GET /api/v1/deploys: newest first without diffs, filtered by ?stack, ?status, ?before, ?limit.
func DeploysHandler(history *events.History) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, err := positiveParam(q.Get("limit"), defaultDeploysLimit)
		if err != nil {
			writeError(w, http.StatusBadRequest, "limit: "+err.Error())
			return
		}
		before, err := positiveParam(q.Get("before"), 0)
		if err != nil {
			writeError(w, http.StatusBadRequest, "before: "+err.Error())
			return
		}
		limit = min(limit, maxDeploysLimit)
		stack, status := q.Get("stack"), events.Status(q.Get("status"))

		all := history.Events()
		slices.Reverse(all)
		out := []events.DeployEvent{}
		for _, e := range all {
			if int64(len(out)) == limit {
				break
			}
			if (stack != "" && e.Stack != stack) || (status != "" && e.Status != status) || (before > 0 && e.ID >= before) {
				continue
			}
			out = append(out, e.SSEPayload())
		}
		writeJSON(w, out)
	})
}

// DeployHandler serves GET /api/v1/deploys/{id}: one event including diffs and commits.
func DeployHandler(history *events.History) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid event id")
			return
		}
		evt, ok := history.EventByID(id)
		if !ok {
			writeError(w, http.StatusNotFound, "event not found")
			return
		}
		writeJSON(w, evt)
	})
}

// positiveParam parses an optional positive integer query value; empty yields def.
func positiveParam(v string, def int64) (int64, error) {
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return 0, strconv.ErrSyntax
	}
	return n, nil
}

// writeError writes the v1 error body {"error": msg} with status.
func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
