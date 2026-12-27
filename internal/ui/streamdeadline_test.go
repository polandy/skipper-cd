package ui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
	// The seed's frame proves the subscription exists; the opening and the backlog flush pass, the live one stalls.
	log.Append(time.Now(), "INFO", "seed", nil)
	w := &stallingWriter{sseWriter: newSSEWriter(), okFlushes: 2}
	h := LogsSSEHandler(log)

	exited := serveUntilExit(t, h, w, func() {
		w.waitFor(t, `"msg":"seed"`)
		log.Append(time.Now(), "INFO", "late line", nil)
	})

	if !exited {
		t.Fatal("handler kept the stream open after a flush failed")
	}
	if got := w.flushes.Load(); got != 3 {
		t.Errorf("stream ended at flush %d, want the live line's, the 3rd", got)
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

// quietClient is a connection whose write deadline has passed again by the next frame, as after a quiet spell.
type quietClient struct {
	*sseWriter
	fresh     bool
	unflushed bool
}

func newQuietClient() *quietClient { return &quietClient{sseWriter: newSSEWriter()} }

func (q *quietClient) SetWriteDeadline(d time.Time) error {
	q.fresh = d.After(time.Now())
	return nil
}

func (q *quietClient) Write(p []byte) (int, error) {
	if !q.fresh {
		return 0, errClientStalled
	}
	q.fresh, q.unflushed = false, true
	return q.sseWriter.Write(p)
}

func (q *quietClient) FlushError() error {
	q.fresh, q.unflushed = false, false
	return nil
}

// serveQuiet runs h on a fake clock: during publishes the live frames, then the clock passes one keepalive interval.
func serveQuiet(t *testing.T, build func() (h http.Handler, during func()), want []string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		h, during := build()
		w := newQuietClient()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
		synctest.Wait()
		during()
		synctest.Wait()
		time.Sleep(sseKeepaliveInterval) // the fake clock; returns at once
		synctest.Wait()

		body := w.Body()
		for _, frame := range want {
			if !strings.Contains(body, frame) {
				t.Errorf("frame %q did not reach a healthy client:\n%s", frame, body)
			}
		}
		if w.unflushed {
			t.Error("the last frame was not flushed")
		}
	})
}

func TestSSEHandler_WritesEveryFrameUnderAFreshDeadline(t *testing.T) {
	serveQuiet(t, func() (http.Handler, func()) {
		deployB, stateB, history := events.NewBroadcaster(), events.NewStateBroadcaster(), events.NewHistory("")
		history.Add(events.DeployEvent{ID: 1, Stack: "replayed-1"})
		history.Add(events.DeployEvent{ID: 2, Stack: "replayed-2"})
		baseline := func() []events.StateEvent {
			return []events.StateEvent{{Name: events.StateQueue, Data: "baseline-1"}, {Name: events.StateStacks, Data: "baseline-2"}}
		}
		return SSEHandler(deployB, stateB, history, baseline), func() {
			deployB.Publish(events.DeployEvent{ID: 3, Stack: "live-deploy"})
			synctest.Wait()
			stateB.Publish(events.StateEvent{Name: events.StateQueue, Data: "live-state"})
		}
	}, []string{"replayed-1", "replayed-2", sseSyncedMarker, "baseline-1", "baseline-2", "live-deploy", "live-state", ": keepalive\n\n"})
}

func TestLogsSSEHandler_WritesEveryFrameUnderAFreshDeadline(t *testing.T) {
	serveQuiet(t, func() (http.Handler, func()) {
		log := logbuf.New(10)
		log.Append(time.Now(), "INFO", "backlog-1", nil)
		log.Append(time.Now(), "INFO", "backlog-2", nil)
		return LogsSSEHandler(log), func() { log.Append(time.Now(), "INFO", "live-line", nil) }
	}, []string{"backlog-1", "backlog-2", "live-line", ": keepalive\n\n"})
}

// An empty log must still open the stream, or the browser waits for the headers until the first line.
func TestLogsSSEHandler_FlushesTheHeadersOfAnEmptyLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &stallingWriter{sseWriter: newSSEWriter(), okFlushes: 1}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go LogsSSEHandler(logbuf.New(10)).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
		synctest.Wait()
		if got := w.flushes.Load(); got != 1 {
			t.Errorf("flushes = %d, want 1 before any line exists", got)
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPeerContainerLogsHandler_WritesEveryChunkUnderAFreshDeadline(t *testing.T) {
	// Larger than one read buffer, so it takes several writes.
	stream := "data: " + strings.Repeat("x", 3*4096) + "\n\ndata: last\n\n"
	hc := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(stream))}, nil
	})}
	w := newQuietClient()

	PeerContainerLogsHandler(func(string, string) (string, bool) { return "http://peer.invalid/", true }, hc).
		ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := w.Body(); got != stream {
		t.Errorf("proxied %d of %d bytes to a healthy client", len(got), len(stream))
	}
	if w.unflushed {
		t.Error("the last chunk was not flushed")
	}
}
