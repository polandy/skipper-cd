package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/polandy/skipper-cd/internal/logbuf"
	"github.com/polandy/skipper-cd/internal/sse"
)

// LogsSSEHandler streams captured log entries via Server-Sent Events, replaying the backlog first.
func LogsSSEHandler(log *logbuf.Log) http.Handler {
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

		// Subscribe before the backlog snapshot so no entry falls into the gap; replayed ones are skipped via lastSent.
		ch, unsub := log.Subscribe()
		defer unsub()

		var backlog []logbuf.Entry
		if lastID := r.Header.Get("Last-Event-ID"); lastID != "" {
			if id, err := strconv.ParseInt(lastID, 10, 64); err == nil {
				backlog = log.EntriesAfter(id)
			}
		} else {
			backlog = log.Entries()
		}

		var lastSent int64
		for _, e := range backlog {
			if err := writeLogSSE(w, e); err != nil {
				return
			}
			lastSent = e.ID
		}
		if sse.Flush(w) != nil {
			return
		}

		keepalive := time.NewTicker(sseKeepaliveInterval)
		defer keepalive.Stop()

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				return
			case e, ok := <-ch:
				if !ok {
					return // lagged: the client reconnects and resumes via Last-Event-ID
				}
				if e.ID <= lastSent {
					continue
				}
				if err := writeLogSSE(w, e); err != nil {
					return
				}
				lastSent = e.ID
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

func writeLogSSE(w http.ResponseWriter, e logbuf.Entry) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "id: %d\nevent: log\ndata: %s\n\n", e.ID, data)
	return err
}
