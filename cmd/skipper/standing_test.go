package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/polandy/skipper-cd/internal/audit"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/nixos"
)

// auditedNixOS returns the audit log a restarted process loads after these _nixos outcomes, oldest first.
func auditedNixOS(t *testing.T, outcomes ...events.DeployEvent) *audit.Log {
	t.Helper()
	dir := t.TempDir()
	written := audit.NewLog(dir)
	for i, e := range outcomes {
		e.Stack, e.Timestamp = deploy.NixosStateKey, time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC)
		written.Record(e)
	}
	return audit.NewLog(dir)
}

func TestNewDeployer_RestoresAFailedRebuildFromTheAuditLog(t *testing.T) {
	failed := events.DeployEvent{Status: events.StatusFailed, Error: "nixos-rebuild switch failed"}
	units := events.DeployEvent{Status: events.StatusFailed, Error: (&nixos.UnitsFailedError{Unit: "rebuild.service"}).Error()}
	success := events.DeployEvent{Status: events.StatusSuccess}
	for _, tc := range []struct {
		name     string
		disabled bool
		outcomes []events.DeployEvent
		// seeded is what stands after the restart, settled what still stands after a run with nothing to rebuild.
		seeded, settled []string
	}{
		{name: "no record"},
		{name: "a failed rebuild", outcomes: []events.DeployEvent{success, failed}, seeded: []string{deploy.NixosStateKey}},
		{name: "ended by a success", outcomes: []events.DeployEvent{units, failed, success}},
		{name: "rebuild disabled", disabled: true, outcomes: []events.DeployEvent{failed}},
		{name: "failed units", outcomes: []events.DeployEvent{units},
			seeded: []string{deploy.NixosStateKey}, settled: []string{deploy.NixosStateKey}},
		{name: "failed units behind a later plain failure", outcomes: []events.DeployEvent{success, units, failed},
			seeded: []string{deploy.NixosStateKey}, settled: []string{deploy.NixosStateKey}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enabled := !tc.disabled
			cfg := &config.Config{
				StateDir:     t.TempDir(),
				NixOSRebuild: &config.NixOSRebuild{Enabled: &enabled, Flake: ".#host-a", ChangeDetection: config.NixOSChangeDetectionFiles},
			}
			ref := &deployerRef{}
			var published []string
			// No nix file in the repo dir: a run finds nothing to rebuild.
			d := newDeployer(ref, deploy.Config{
				StateDir: cfg.StateDir, Runner: noopRunner{}, RepoDir: t.TempDir(),
				// Reads through ref, as the stacks snapshot does.
				StackSetSink: func() { published = ref.get().StandingFailures() },
			}, cfg, auditedNixOS(t, tc.outcomes...))

			if !slices.Equal(published, tc.seeded) {
				t.Errorf("published at the restart: %v, want %v", published, tc.seeded)
			}
			if got := d.StandingFailures(); !slices.Equal(got, tc.seeded) {
				t.Fatalf("after the restart: StandingFailures = %v, want %v", got, tc.seeded)
			}
			d.DeployAllStacks(context.Background(), cfg)
			if got := d.StandingFailures(); !slices.Equal(got, tc.settled) {
				t.Errorf("after an unchanged run: StandingFailures = %v, want %v", got, tc.settled)
			}
		})
	}
}
