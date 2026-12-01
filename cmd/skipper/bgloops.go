package main

import (
	"context"
	"sync"

	"github.com/polandy/skipper-cd/internal/safego"
)

// bgLoops tracks the background loops so shutdown can join them and reap their `docker` children.
type bgLoops struct {
	wg sync.WaitGroup
}

// Go runs fn through safego.Go and counts it until it returns.
func (b *bgLoops) Go(name string, fn func()) {
	b.wg.Add(1)
	safego.Go(name, func() {
		defer b.wg.Done()
		fn()
	})
}

// Wait blocks until every loop has returned or ctx ends.
func (b *bgLoops) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() { b.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
