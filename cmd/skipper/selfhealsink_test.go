package main

import (
	"context"
	"errors"
	"testing"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/selfheal"
)

func TestSelfHealSink_HealRunsOnTheRunContext(t *testing.T) {
	entered := make(chan context.Context, 1)
	engine := selfheal.New(selfheal.Config{
		Healer: healerFunc(func(ctx context.Context, _ string, _ []events.DriftedService) (bool, error) {
			entered <- ctx
			<-ctx.Done()
			return true, ctx.Err()
		}),
		MinUnhealthyPolls: 1,
		MaxAttempts:       1,
	})
	pollCtx, stopPolling := context.WithCancel(context.Background())
	runCtx, cancelRuns := context.WithCancel(context.Background())
	sink := selfHealSink(engine, runCtx)

	done := make(chan struct{})
	go func() {
		defer close(done)
		sink(pollCtx, health.Snapshot{Stacks: map[string]health.StackHealth{"web": {Status: health.Unhealthy}}})
	}()
	healCtx := <-entered
	stopPolling() // the signal: the heal goes on
	if err := healCtx.Err(); err != nil {
		t.Errorf("heal context ended with the poll context: %v", err)
	}
	cancelRuns() // the grace period is over: it stops
	<-done

	if !errors.Is(healCtx.Err(), context.Canceled) {
		t.Errorf("heal context = %v, want context.Canceled from the run context", healCtx.Err())
	}
}
