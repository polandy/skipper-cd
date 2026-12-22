package main

import (
	"context"
	"testing"
)

// spawnLog records spawned runs instead of starting them, so a test decides when each one runs.
type spawnLog struct{ fns []func() }

func (s *spawnLog) spawn(_ string, fn func()) { s.fns = append(s.fns, fn) }

func newTestTrigger(stop context.Context, run func()) (*runTrigger, *spawnLog) {
	log := &spawnLog{}
	tr := newRunTrigger(stop, run)
	tr.spawn = log.spawn
	return tr, log
}

func TestRunTrigger_CallsWhileARunIsActiveSpawnNothing(t *testing.T) {
	runs := 0
	tr, log := newTestTrigger(context.Background(), func() { runs++ })

	for range 100 {
		tr.fire()
	}
	if len(log.fns) != 1 {
		t.Fatalf("100 calls spawned %d runs, want 1", len(log.fns))
	}

	log.fns[0]()
	if len(log.fns) != 2 {
		t.Fatalf("after the first run %d spawned in total, want 2: one follow-up for the 99 calls", len(log.fns))
	}
	log.fns[1]()
	if len(log.fns) != 2 || runs != 2 {
		t.Errorf("spawned %d, ran %d, want 2 and 2: a follow-up nobody asked for", len(log.fns), runs)
	}
}

func TestRunTrigger_CallDuringTheRunIsNotLost(t *testing.T) {
	var tr *runTrigger
	calls := 0
	tr, log := newTestTrigger(context.Background(), func() {
		calls++
		if calls == 1 {
			tr.fire() // the run already read its inputs when this change arrives
		}
	})

	tr.fire()
	log.fns[0]()
	if len(log.fns) != 2 {
		t.Fatalf("spawned %d runs, want 2: the call during the run was lost", len(log.fns))
	}
}

func TestRunTrigger_IdleAgainAfterTheRunEnded(t *testing.T) {
	tr, log := newTestTrigger(context.Background(), func() {})
	tr.fire()
	log.fns[0]()
	tr.fire()
	if len(log.fns) != 2 {
		t.Errorf("spawned %d runs, want 2: a call after the run ended must start one", len(log.fns))
	}
}

func TestRunTrigger_PanickingRunDoesNotBlockLaterCalls(t *testing.T) {
	tr, log := newTestTrigger(context.Background(), func() { panic("boom") })
	tr.fire()
	func() {
		defer func() { _ = recover() }()
		log.fns[0]()
	}()
	tr.fire()
	if len(log.fns) != 2 {
		t.Errorf("spawned %d runs, want 2: the trigger stayed active after a panic", len(log.fns))
	}
}

func TestRunTrigger_NoFollowUpAfterShutdownBegan(t *testing.T) {
	stop, cancel := context.WithCancel(context.Background())
	tr, log := newTestTrigger(stop, func() {})
	tr.fire()
	tr.fire()
	cancel()
	log.fns[0]()
	if len(log.fns) != 1 {
		t.Errorf("spawned %d runs, want 1: a follow-up started during shutdown", len(log.fns))
	}
}
