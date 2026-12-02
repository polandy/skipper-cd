package ui

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/polandy/skipper-cd/internal/autosync"
)

// autosyncPostRequest is the body of POST /api/autosync.
type autosyncPostRequest struct {
	Scope   string `json:"scope"` // "global" | "stack"
	Stack   string `json:"stack"` // required when scope == "stack"
	Enabled bool   `json:"enabled"`
}

// effectiveAfter reads the effective value back from the controller, since a per-stack override can win (ADR-0019).
func effectiveAfter(ctrl *autosync.Controller, req autosyncPostRequest) bool {
	if req.Scope == "global" {
		return ctrl.GlobalEffective()
	}
	return ctrl.Effective(req.Stack)
}

// AutosyncHandler serves GET and POST /api/autosync; onChange publishes a change, triggerDeploy drains the queue when sync turns on.
func AutosyncHandler(ctrl *autosync.Controller, order func() []string, onChange, triggerDeploy func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, ctrl.Snapshot(order()))
		case http.MethodPost:
			var req autosyncPostRequest
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
				http.Error(w, "invalid request body", http.StatusBadRequest)
				return
			}
			enabled := req.Enabled
			switch req.Scope {
			case "global":
				ctrl.SetGlobal(&enabled)
			case "stack":
				if req.Stack == "" {
					http.Error(w, "stack is required when scope is \"stack\"", http.StatusBadRequest)
					return
				}
				if !slices.Contains(order(), req.Stack) {
					http.Error(w, fmt.Sprintf("unknown stack %q", req.Stack), http.StatusNotFound)
					return
				}
				ctrl.SetStack(req.Stack, &enabled)
			default:
				http.Error(w, "scope must be \"global\" or \"stack\"", http.StatusBadRequest)
				return
			}
			// Logged after the controller accepted it, so the recorded value is the one that took.
			slog.Info("autosync set",
				"scope", req.Scope, "stack", req.Stack, "enabled", enabled,
				"effective", effectiveAfter(ctrl, req))
			if onChange != nil {
				onChange()
			}
			if req.Enabled && triggerDeploy != nil {
				triggerDeploy()
			}
			writeJSON(w, ctrl.Snapshot(order()))
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

// QueueHandler serves GET /api/queue — the ordered pending list.
func QueueHandler(q *autosync.Queue, order func() []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, q.View(order()))
	})
}
