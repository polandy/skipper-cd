// Package applink discovers each stack's Traefik-routed hostnames from container labels, best-effort.
package applink

import (
	"context"
	"log/slog"
	"sync/atomic"
)

// Outputter runs a command and returns its captured stdout.
type Outputter interface {
	Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error)
}

// Snapshot maps each stack with a discovered host to its sorted hostnames.
type Snapshot struct {
	Stacks map[string][]string `json:"stacks"`
}

// Config wires a Detector; Managed maps each active stack to its working_dir, stable across a rollback.
type Config struct {
	Outputter Outputter
	Managed   func() map[string]string // stack name -> working_dir
	Publish   func(Snapshot)
}

// Detector finds Traefik-routed hostnames for the managed stacks; the caller drives Detect.
type Detector struct {
	out     Outputter
	managed func() map[string]string
	publish func(Snapshot)
	last    atomic.Pointer[Snapshot]
}

// New builds a Detector from cfg.
func New(cfg Config) *Detector {
	return &Detector{out: cfg.Outputter, managed: cfg.Managed, publish: cfg.Publish}
}

// Detect publishes and returns the current hosts; a docker failure keeps the last snapshot.
func (d *Detector) Detect(ctx context.Context) Snapshot {
	refs, err := d.listContainers(ctx)
	if err != nil {
		slog.Warn("app-link detection skipped: could not list compose containers", "err", err)
		return d.Current()
	}
	if len(refs) == 0 {
		return d.publishSnapshot(Snapshot{Stacks: map[string][]string{}})
	}

	labelMaps, err := d.inspectLabels(ctx, refs)
	if err != nil {
		slog.Warn("app-link detection skipped: could not inspect containers", "err", err)
		return d.Current()
	}

	hostsByDir := hostsByWorkingDir(refs, labelMaps)
	stacks := make(map[string][]string)
	for name, dir := range d.managed() {
		if hosts := hostsByDir[dir]; len(hosts) > 0 {
			stacks[name] = hosts
		}
	}
	return d.publishSnapshot(Snapshot{Stacks: stacks})
}

func (d *Detector) publishSnapshot(snap Snapshot) Snapshot {
	d.last.Store(&snap)
	if d.publish != nil {
		d.publish(snap)
	}
	return snap
}

// Current returns the most recent snapshot; safe for concurrent use.
func (d *Detector) Current() Snapshot {
	if s := d.last.Load(); s != nil {
		return *s
	}
	return Snapshot{Stacks: map[string][]string{}}
}
