package ui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/logbuf"
)

var errClientStalled = errors.New("write deadline exceeded")

// stallingWriter flushes okFlushes times, then fails like a client that stopped reading; it counts the deadlines set.
type stallingWriter struct {
	*sseWriter
	okFlushes int32
	flushes   atomic.Int32
	deadlines atomic.Int32
}

func (s *stallingWriter) SetWriteDeadline(time.Time) error {
	s.deadlines.Add(1)
	return nil
}

func (s *stallingWriter) FlushError() error {
	if s.flushes.Add(1) > s.okFlushes {
		return errClientStalled
	}
	return nil
}

// serveUntilExit runs h and reports whether it returned on its own; the context is never cancelled, so only a failed flush can end it.
func serveUntilExit(t *testing.T, h http.Handler, w http.ResponseWriter, during func()) bool {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	done := make(chan struct{})
	go func() {
		h.ServeHTTP(w, req)
		close(done)
	}()
	during()
	select {
	case <-done:
		return true
	case <-time.After(sseTestTimeout):
		return false
	}
}

func TestSSEHandler_EndsWhenALiveFlushCannotBeWritten(t *testing.T) {
	b := events.NewBroadcaster()
	// One flush covers the synced marker; the live event's flush is the one that stalls.
	w := &stallingWriter{sseWriter: newSSEWriter(), okFlushes: 1}
	h := SSEHandler(b, nil, events.NewHistory(""), nil)

	exited := serveUntilExit(t, h, w, func() {
		w.waitFor(t, sseSyncedMarker)
		b.Publish(events.DeployEvent{ID: 1, Stack: "gitea", Status: events.StatusSuccess})
	})

	if !exited {
		t.Fatal("handler kept the stream open after a flush failed")
	}
	if w.deadlines.Load() < 2 {
		t.Errorf("write deadline set %d times, want before each of the 2 flushes", w.deadlines.Load())
	}
}

func TestLogsSSEHandler_EndsWhenALiveFlushCannotBeWritten(t *testing.T) {
	log := logbuf.New(10)
	// The seed's frame proves the subscription exists; the backlog flush is the one allowed, the live one stalls.
	log.Append(time.Now(), "INFO", "seed", nil)
	w := &stallingWriter{sseWriter: newSSEWriter(), okFlushes: 1}
	h := LogsSSEHandler(log)

	exited := serveUntilExit(t, h, w, func() {
		w.waitFor(t, `"msg":"seed"`)
		log.Append(time.Now(), "INFO", "late line", nil)
	})

	if !exited {
		t.Fatal("handler kept the stream open after a flush failed")
	}
}

func TestPeerContainerLogsHandler_EndsWhenAFlushCannotBeWritten(t *testing.T) {
	release := make(chan struct{})
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: line\n\n"))
		w.(http.Flusher).Flush()
		<-release
	}))
	defer peer.Close()
	defer close(release)

	h := PeerContainerLogsHandler(func(string, string) (string, bool) { return peer.URL, true }, peer.Client())
	// The opening flush passes, the first frame's flush stalls.
	w := &stallingWriter{sseWriter: newSSEWriter(), okFlushes: 1}

	if !serveUntilExit(t, h, w, func() {}) {
		t.Fatal("proxy kept the stream open after a flush failed")
	}
}
