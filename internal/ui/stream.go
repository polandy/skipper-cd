package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/sse"
)

// The stream and the snapshot share one collector (ADR-0039), so a payload change touches both.

// sseKeepaliveInterval keeps idle SSE streams alive through proxies.
const sseKeepaliveInterval = 30 * time.Second

// SSEHandler streams deploy history and events plus the state baseline and its changes; a lagging subscription ends the stream.
// Both subscriptions exist before history and baseline are read, so nothing falls into a gap; a duplicate live event is dropped by ID. A nil collect or state broadcaster sends no baseline.
func SSEHandler(deployB *events.Broadcaster[events.DeployEvent], stateB *events.Broadcaster[events.StateEvent], history *events.History, collect func() []events.StateEvent) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")

		// Subscribe before any snapshot so a mid-connect event queues instead of vanishing (ADR-0039).
		dch, unsubD := deployB.Subscribe()
		defer unsubD()
		var sch <-chan events.StateEvent
		if stateB != nil {
			var unsubS func()
			sch, unsubS = stateB.Subscribe()
			defer unsubS()
		}

		// lastSentID lets the live loop drop events the replay already covered (IDs are monotonic).
		var lastSentID int64
		var historyEvents []events.DeployEvent
		if lastID := resumeID(r); lastID != "" {
			if id, err := strconv.ParseInt(lastID, 10, 64); err == nil {
				lastSentID = id
				historyEvents = history.EventsAfterID(id)
			}
		} else {
			historyEvents = history.Events()
		}

		for _, evt := range historyEvents {
			if err := writeSSE(w, evt); err != nil {
				return
			}
			if evt.ID > lastSentID {
				lastSentID = evt.ID
			}
		}
		// End-of-replay marker: tells "still replaying" from "caught up with zero deploys" (T4.17).
		if _, err := fmt.Fprint(w, "event: synced\ndata: {}\n\n"); err != nil {
			return
		}
		if sse.Flush(w) != nil {
			return
		}

		if stateB != nil && collect != nil {
			for _, se := range collect() {
				if err := writeSSEState(w, se); err != nil {
					return
				}
			}
			if sse.Flush(w) != nil {
				return
			}
		}

		// Keepalive ticker.
		keepalive := time.NewTicker(sseKeepaliveInterval)
		defer keepalive.Stop()

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				return
			case evt, ok := <-dch:
				if !ok {
					return // lagged: the client reconnects and resumes via Last-Event-ID
				}
				if evt.ID <= lastSentID {
					continue // already sent by the replay, or seen pre-resume
				}
				lastSentID = evt.ID
				if err := writeSSE(w, evt); err != nil {
					return
				}
				if sse.Flush(w) != nil {
					return
				}
			case se, ok := <-sch: // sch is nil (blocks forever) when no state broadcaster
				if !ok {
					return // lagged: the reconnect resends the state baseline
				}
				if err := writeSSEState(w, se); err != nil {
					return
				}
				if sse.Flush(w) != nil {
					return
				}
			case <-keepalive.C:
				// A failed keepalive means the client is gone.
				if _, err := fmt.Fprintf(w, ": keepalive\n\n"); err != nil {
					return
				}
				if sse.Flush(w) != nil {
					return
				}
			}
		}
	})
}

func writeSSE(w http.ResponseWriter, evt events.DeployEvent) error {
	payload := evt.SSEPayload()
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "id: %d\nevent: deploy\ndata: %s\n\n", evt.ID, data)
	return err
}

func writeSSEState(w http.ResponseWriter, se events.StateEvent) error {
	data, err := json.Marshal(se.Data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", se.Name, data)
	return err
}

// SnapshotHandler serves GET /api/v1/snapshot: the state payloads keyed by name, from the same collector as the stream (ADR-0039).
func SnapshotHandler(collect func() []events.StateEvent) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		snap := make(map[string]any, len(events.AllStateNames))
		for _, se := range collect() {
			snap[se.Name] = se.Data
		}
		w.Header().Set("Content-Type", "application/json")
		// A failed body write cannot be reported to the client anymore.
		_ = json.NewEncoder(w).Encode(snap)
	})
}

// resumeID is the id to resume after: the Last-Event-ID header, else the lastEventId query parameter a browser-opened reconnect lacks the header for.
func resumeID(r *http.Request) string {
	if id := r.Header.Get("Last-Event-ID"); id != "" {
		return id
	}
	return r.URL.Query().Get("lastEventId")
}
