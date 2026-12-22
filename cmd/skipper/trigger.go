package main

import (
	"context"
	"sync"

	"github.com/polandy/skipper-cd/internal/safego"
)

// runTrigger starts deploy runs for the web UI's POST routes, which need no login: at most one run at a time, plus one follow-up for calls made meanwhile (ADR-0010).
type runTrigger struct {
	stop  context.Context // done: no follow-up starts anymore
	run   func()
	spawn func(name string, fn func()) // safego.Go; tests record the calls

	mu     sync.Mutex
	active bool // a run is waiting for the deploy lock or in progress
	again  bool // fire was called since that run was spawned
}

func newRunTrigger(stop context.Context, run func()) *runTrigger {
	return &runTrigger{stop: stop, run: run, spawn: safego.Go}
}

// fire starts a run, or notes that one more must follow the active one, which may already be past the caller's change.
func (t *runTrigger) fire() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.active {
		t.again = true
		return
	}
	t.active = true
	t.spawn("autosync-trigger", t.runOnce)
}

// runOnce settles the trigger in a defer, so a panicking run does not block every later one.
func (t *runTrigger) runOnce() {
	defer t.finish()
	t.run()
}

func (t *runTrigger) finish() {
	t.mu.Lock()
	defer t.mu.Unlock()
	followUp := t.again && t.stop.Err() == nil
	t.again = false
	if !followUp {
		t.active = false
		return
	}
	t.spawn("autosync-trigger", t.runOnce)
}
