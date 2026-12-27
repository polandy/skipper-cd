// Rollout restore: after a failed rollout, bring back what the new version changed and leave the rest running (ADR-0040).

package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
)

// containerSnapshot maps each service of a stack to its container IDs and whether each runs; nil when docker could not be read.
type containerSnapshot map[string]map[string]bool

// snapshotContainers is listContainers for a rollout, where nil means unknown.
func (d *Deployer) snapshotContainers(ctx context.Context, run stackRun) containerSnapshot {
	snapshot, err := d.listContainers(ctx, run)
	if err != nil {
		slog.Warn("rollout: could not list the stack's containers, a failure restores the whole stack", "stack", run.stack.Name, "err", err)
	}
	return snapshot
}

// listContainers lists all containers of the stack, services the compose file no longer declares included, one-off containers left out.
func (d *Deployer) listContainers(ctx context.Context, run stackRun) (containerSnapshot, error) {
	lines, err := composeJSONRead[containerLine](ctx, d, run, "ps", "--format", "json", "--all")
	if err != nil {
		return nil, err
	}
	snapshot := containerSnapshot{}
	for _, l := range lines {
		if l.isOneOff() {
			continue
		}
		if snapshot[l.Service] == nil {
			snapshot[l.Service] = map[string]bool{}
		}
		snapshot[l.Service][l.ID] = strings.EqualFold(l.State, containerStateRunning)
	}
	return snapshot, nil
}

// snapshotAfterFailure is snapshotContainers on its own deadline, since a shutdown may have cancelled the run.
func (d *Deployer) snapshotAfterFailure(ctx context.Context, run stackRun) containerSnapshot {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), canaryCleanupTimeout)
	defer cancel()
	return d.snapshotContainers(ctx, run)
}

// sameContainers reports whether the service has the same containers in both, running or not.
func (s containerSnapshot) sameContainers(other containerSnapshot, service string) bool {
	return maps.EqualFunc(s[service], other[service], func(bool, bool) bool { return true })
}

// withoutCleared leaves out the stopped containers of the rolled services that are gone in after: a rollout removes them before its canary.
func (s containerSnapshot) withoutCleared(after containerSnapshot, rolled []string) containerSnapshot {
	if s == nil || after == nil {
		return s
	}
	out := maps.Clone(s)
	for _, service := range rolled {
		kept := maps.Clone(s[service])
		maps.DeleteFunc(kept, func(id string, running bool) bool {
			_, still := after[service][id]
			return !running && !still
		})
		if out[service] = kept; len(kept) == 0 {
			delete(out, service)
		}
	}
	return out
}

// unchangedSince reports whether every service still has the containers of before; false when either is unknown.
func (s containerSnapshot) unchangedSince(before containerSnapshot) bool {
	if s == nil || before == nil {
		return false
	}
	return len(s) == len(before) && !slices.ContainsFunc(slices.Collect(maps.Keys(s)), func(service string) bool {
		return !s.sameContainers(before, service)
	})
}

// untouched returns those of the services whose containers are the ones of before and all run.
func (s containerSnapshot) untouched(before containerSnapshot, services []string) map[string]bool {
	out := map[string]bool{}
	for _, service := range services {
		running := !slices.Contains(slices.Collect(maps.Values(s[service])), false)
		if len(s[service]) > 0 && running && s.sameContainers(before, service) {
			out[service] = true
		}
	}
	return out
}

// rolloutFailure is what the restore of a failed rollout decides on.
type rolloutFailure struct {
	before, after containerSnapshot
	upped         []string // services brought to the new version, for when a snapshot is missing
	uncertain     bool     // an earlier failed deploy may have left its version running, a kept canary included
}

// restoreFailedRollout rolls back what the rollout changed; a failure that leaves the new version running names its services.
func (d *Deployer) restoreFailedRollout(ctx context.Context, run stackRun, compose *composeFile, state *persistedState, f rolloutFailure, stage string, cause error) error {
	if !f.uncertain {
		run.untouched = f.after.untouched(f.before, run.stack.Rollout.Services)
	}
	err := d.rollBackFailedDeploy(ctx, run, compose, state, stage, cause)
	if errors.Is(err, ErrRolledBack) || errors.Is(err, ErrRollbackUnhealthy) || errors.Is(err, errRolledForward) {
		return err
	}
	return fmt.Errorf("%w%s", err, f.leftNote(d.snapshotAfterFailure(ctx, run)))
}

// leftNote names what a failed or skipped restore left of the new version, given what runs now.
func (f rolloutFailure) leftNote(now containerSnapshot) string {
	left := slices.Sorted(slices.Values(f.upped))
	var removed []string
	if f.before != nil && f.after != nil && now != nil {
		left = nil
		for _, service := range slices.Sorted(maps.Keys(now)) {
			if !f.after.sameContainers(f.before, service) && now.sameContainers(f.after, service) {
				left = append(left, service)
			}
		}
		for _, service := range slices.Sorted(maps.Keys(f.before)) {
			if len(now[service]) == 0 {
				removed = append(removed, service)
			}
		}
	}
	var note string
	if len(left) > 0 {
		note += "; services left on the new version: " + strings.Join(left, ", ")
	}
	if len(removed) > 0 {
		note += "; services the new version removed: " + strings.Join(removed, ", ")
	}
	if f.uncertain {
		note += "; an earlier failed deploy may have left more services on its version"
	}
	return note
}

// restoreFlags are the up flags of a rollback: the whole stack, or all but the untouched services.
func (r stackRun) restoreFlags() []string {
	flags := []string{"--remove-orphans"}
	if len(r.untouched) == 0 || r.recreateContainers {
		return flags
	}
	services := map[string]bool{}
	for _, path := range append([]string{r.composePath}, r.extraComposeFiles...) {
		cf, err := parseComposeFile(path)
		if err != nil || len(cf.Include) > 0 {
			slog.Warn("rollback: the services of the restored version are not known, restoring the whole stack", "stack", r.stack.Name, "err", err)
			return flags
		}
		for _, service := range cf.servicesExcept(r.untouched) {
			services[service] = true
		}
	}
	if len(services) == 0 {
		// An up without services means all of them; this one only removes what the failed version added.
		return append(flags, "--no-recreate")
	}
	return append(append(flags, "--no-deps", "--"), slices.Sorted(maps.Keys(services))...)
}
