package notify

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/polandy/skipper-cd/internal/metrics"
)

// transport is the shared bounded-queue delivery; the alerters' semantics stay separate (ADR-0031).
type transport[T any] struct {
	doer    Doer
	timeout time.Duration
	items   chan T
	dropMsg string // logged when a full buffer drops an item
}

// newTransport defaults a nil doer and a non-positive timeout.
func newTransport[T any](doer Doer, timeout time.Duration, dropMsg string) *transport[T] {
	if doer == nil {
		doer = http.DefaultClient
	}
	if timeout <= 0 {
		timeout = defaultRequestTimeout
	}
	return &transport[T]{
		doer:    doer,
		timeout: timeout,
		items:   make(chan T, notifyBufferSize),
		dropMsg: dropMsg,
	}
}

// push never blocks: the deploy and health paths must not wait on outbound HTTP.
func (t *transport[T]) push(item T, attrs ...any) {
	select {
	case t.items <- item:
	default:
		slog.Warn(t.dropMsg, attrs...)
		metrics.NotificationsDropped.Inc()
	}
}

// run consumes until ctx ends, finishes the item in progress, then drains within one timeout; never block shutdown on it (ADR-0014).
func (t *transport[T]) run(ctx context.Context, handle func(context.Context, T)) {
	t.runThen(ctx, handle, nil)
}

// runThen is run plus a final drained step within the same deadline.
func (t *transport[T]) runThen(ctx context.Context, handle func(context.Context, T), drained func(context.Context)) {
	for {
		select {
		case <-ctx.Done():
			t.drainThen(handle, drained)
			return
		case item := <-t.items:
			// Stopping must not abort the send in progress; it has its own timeout.
			handle(context.WithoutCancel(ctx), item)
		}
	}
}

func (t *transport[T]) drainThen(handle func(context.Context, T), drained func(context.Context)) {
	ctx, cancel := context.WithTimeout(context.Background(), t.timeout)
	defer cancel()
	for {
		select {
		case item := <-t.items:
			handle(ctx, item)
		default:
			if drained != nil {
				drained(ctx)
			}
			return
		}
	}
}
