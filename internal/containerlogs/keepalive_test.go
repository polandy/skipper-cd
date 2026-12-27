package containerlogs

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// testTimeout only bounds a broken handler; a passing run never depends on it.
const testTimeout = 5 * time.Second

var errStalled = errors.New("write deadline exceeded")

// clientWriter flushes okFlushes times, then fails like a client that stopped reading.
type clientWriter struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	header    http.Header
	okFlushes int
	flushes   int
	wrote     chan struct{}
}

func newClientWriter(okFlushes int) *clientWriter {
	return &clientWriter{header: http.Header{}, okFlushes: okFlushes, wrote: make(chan struct{}, 16)}
}

func (c *clientWriter) Header() http.Header { return c.header }
func (c *clientWriter) WriteHeader(int)     {}
func (c *clientWriter) Flush()              {}

func (c *clientWriter) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(p)
}

func (c *clientWriter) FlushError() error {
	c.mu.Lock()
	c.flushes++
	fail := c.flushes > c.okFlushes
	c.mu.Unlock()
	select {
	case c.wrote <- struct{}{}:
	default:
	}
	if fail {
		return errStalled
	}
	return nil
}

func (c *clientWriter) flushCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.flushes
}

func (c *clientWriter) body() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// quietStreamer is a quiet log: it returns only when its context ends, and records it.
type quietStreamer struct {
	started   chan struct{}
	cancelled chan struct{}
}

func newQuietStreamer() *quietStreamer {
	return &quietStreamer{started: make(chan struct{}), cancelled: make(chan struct{})}
}

func (b *quietStreamer) Stream(ctx context.Context, _ string, _ []string, _ string, _ []string, _ func(string)) error {
	close(b.started)
	<-ctx.Done()
	close(b.cancelled)
	return ctx.Err()
}

func runHandler(t *testing.T, h http.Handler, w http.ResponseWriter) <-chan struct{} {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("GET /api/container-logs/{stack}", h)
	done := make(chan struct{})
	go func() {
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/container-logs/web", nil))
		close(done)
	}()
	return done
}

func waitDone(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal(what)
	}
}

func TestHandler_KeepaliveEndsAStreamWhoseClientStalled(t *testing.T) {
	bs := newQuietStreamer()
	tick := make(chan time.Time)
	// Only the opening flush succeeds; the keepalive's flush stalls.
	w := newClientWriter(1)
	done := runHandler(t, handler(bs, okResolver("api"), func() (<-chan time.Time, func()) { return tick, func() {} }), w)

	<-bs.started
	tick <- time.Time{}

	waitDone(t, done, "a stalled keepalive did not end the stream")
	select {
	case <-bs.cancelled:
	default:
		t.Error("the docker child's context was not cancelled")
	}
}

func TestHandler_KeepaliveWritesAFrameWhileTheClientReads(t *testing.T) {
	bs := newQuietStreamer()
	tick := make(chan time.Time)
	w := newClientWriter(100)
	done := runHandler(t, handler(bs, okResolver("api"), func() (<-chan time.Time, func()) { return tick, func() {} }), w)

	<-bs.started
	tick <- time.Time{}
	// The frame is written before its flush is counted; wait for the opening and the keepalive flush, or the stall below could fail the keepalive's own flush.
	for w.flushCount() < 2 {
		select {
		case <-w.wrote:
		case <-time.After(testTimeout):
			t.Fatalf("no keepalive frame, body %q", w.body())
		}
	}
	select {
	case <-done:
		t.Fatal("a healthy stream ended")
	default:
	}
	// Ending the stream: the test owns no request context, so cancel through a failing flush.
	w.mu.Lock()
	w.okFlushes = 0
	w.mu.Unlock()
	if !strings.Contains(w.body(), ": keepalive") {
		t.Fatalf("no keepalive frame, body %q", w.body())
	}
	select {
	case tick <- time.Time{}:
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal("the keepalive loop took no second tick")
	}
	waitDone(t, done, "handler did not end")
}

func TestHandler_AFailedLineFlushCancelsTheDockerChild(t *testing.T) {
	streamed := make(chan error, 1)
	fs := funcStreamer(func(ctx context.Context, onLine func(string)) error {
		onLine("first line")
		streamed <- ctx.Err()
		return nil
	})
	w := newClientWriter(1) // the opening flush passes, the line's flush stalls
	waitDone(t, runHandler(t, handler(fs, okResolver("api"), func() (<-chan time.Time, func()) { return nil, func() {} }), w), "handler did not return")

	if err := <-streamed; !errors.Is(err, context.Canceled) {
		t.Errorf("context after a stalled flush = %v, want context.Canceled", err)
	}
}

type funcStreamer func(ctx context.Context, onLine func(string)) error

func (f funcStreamer) Stream(ctx context.Context, _ string, _ []string, _ string, _ []string, onLine func(string)) error {
	return f(ctx, onLine)
}

// quietClient is a connection whose write deadline has passed again by the next frame, as after a quiet spell.
type quietClient struct {
	*clientWriter
	fresh bool
}

func (q *quietClient) SetWriteDeadline(d time.Time) error {
	q.fresh = d.After(time.Now())
	return nil
}

func (q *quietClient) Write(p []byte) (int, error) {
	if !q.fresh {
		return 0, errStalled
	}
	q.fresh = false
	return q.clientWriter.Write(p)
}

func (q *quietClient) FlushError() error {
	q.fresh = false
	return q.clientWriter.FlushError()
}

func TestHandler_WritesLinesAndKeepalivesUnderAFreshDeadline(t *testing.T) {
	tick := make(chan time.Time)
	fs := funcStreamer(func(ctx context.Context, onLine func(string)) error {
		onLine("first")
		onLine("second")
		// The second tick is taken only once the first keepalive is written.
		for range 2 {
			select {
			case tick <- time.Time{}:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	})
	w := &quietClient{clientWriter: newClientWriter(100)}
	waitDone(t, runHandler(t, handler(fs, okResolver("api"), func() (<-chan time.Time, func()) { return tick, func() {} }), w), "handler did not return")

	if got, want := w.body(), "data: first\n\ndata: second\n\n: keepalive\n\n"; !strings.HasPrefix(got, want) {
		t.Errorf("a healthy client got %q, want %q first", got, want)
	}
}
