package ui

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/logbuf"
)

// Log query page sizes (docs/dev/http-api-spec.md).
const (
	defaultLogsLimit = 100
	maxLogsLimit     = 500
)

// logStackAttr is the attr the deploy path tags a stack's log lines with.
const logStackAttr = "stack"

// logLevelNames are the minimum levels ?level= accepts; slog's offsets such as info+2 are not.
var logLevelNames = []string{"debug", "info", "warn", "error"}

// LogsHandler serves GET /api/v1/logs: the newest captured lines, oldest first, filtered by ?stack, ?level, ?since, ?limit.
func LogsHandler(log *logbuf.Log) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, err := positiveParam(q.Get("limit"), defaultLogsLimit)
		if err != nil {
			writeError(w, http.StatusBadRequest, "limit: "+err.Error())
			return
		}
		limit = min(limit, maxLogsLimit)
		minLevel := slog.LevelDebug
		if v := q.Get("level"); v != "" {
			if !slices.Contains(logLevelNames, strings.ToLower(v)) || minLevel.UnmarshalText([]byte(v)) != nil {
				writeError(w, http.StatusBadRequest, "level: want debug, info, warn or error")
				return
			}
		}
		var since time.Time
		if v := q.Get("since"); v != "" {
			if since, err = time.Parse(time.RFC3339, v); err != nil {
				writeError(w, http.StatusBadRequest, "since: want an RFC3339 time such as 2026-11-20T09:00:00Z")
				return
			}
		}
		stack := q.Get(logStackAttr)

		out := []logbuf.Entry{}
		for _, e := range log.Entries() {
			var lvl slog.Level
			if lvl.UnmarshalText([]byte(e.Level)) == nil && lvl < minLevel {
				continue
			}
			if e.Time.Before(since) || (stack != "" && e.Attrs[logStackAttr] != stack) {
				continue
			}
			out = append(out, e)
		}
		if int64(len(out)) > limit {
			out = out[int64(len(out))-limit:]
		}
		writeJSON(w, out)
	})
}
