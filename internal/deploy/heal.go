package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// ErrHealDeferred means the recorded version cannot be reproduced, or must not replace a failed one left running; returned with ran=false so no attempt is spent (ADR-0029).
var ErrHealDeferred = errors.New("self-heal deferred")

// HealStack runs a corrective `docker compose up -d` of the recorded version (ADR-0029): no hashes, hooks, pull, gate or rollback, never a queued or held change.
// It takes the deploy mutex (Invariant 7) but returns ran=false instead of waiting; an up error is a failed attempt, and EmitHealed, not HealStack, emits the event.
func (d *Deployer) HealStack(ctx context.Context, cfg *config.Config, stackName string, drift []events.DriftedService) (ran bool, err error) {
	if !d.mu.TryLock() {
		return false, nil
	}
	defer d.mu.Unlock()

	stack, ok := d.effectiveStack(cfg, stackName)
	if !ok {
		return true, fmt.Errorf("self-heal: unknown stack %q", stackName)
	}

	baseEnv, err := BaseEnv(cfg.VarsFile)
	if err != nil {
		return true, fmt.Errorf("self-heal: %w", err)
	}
	state, err := loadPersistedDeployState(d.stateDir, d.repoDir)
	if err != nil {
		return true, fmt.Errorf("self-heal %q: load deploy state: %w", stack.Name, err)
	}
	run, commit, cleanup, err := d.deployedVersionRun(ctx, newStackRun(stack, cfg.StacksBaseDir, baseEnv), cfg, state)
	if errors.Is(err, ErrHealDeferred) {
		return false, err
	}
	if err != nil {
		return true, fmt.Errorf("self-heal %q: %w", stack.Name, err)
	}
	defer cleanup()

	slog.Info("self-heal: restoring stack to its deployed version", "stack", stack.Name, "drift", len(drift), "restored_from", commit)
	// A plain up — no readiness wait/health gate, no rollback (see the doc comment).
	err = d.healUp(ctx, run, state)
	d.recordHealedImages(ctx, run, state)
	if err != nil {
		return true, fmt.Errorf("self-heal up %q: %w", stack.Name, err)
	}
	d.recordHealedBaseline(ctx, run, state)
	metrics.LastDeployTimestamp.WithLabelValues(stack.Name).Set(float64(time.Now().Unix()))
	// No healed event: an up that exits 0 does not mean the stack came back.
	return true, nil
}

// healUp ups the recorded version, saving the state only when it names another version that may have run.
func (d *Deployer) healUp(ctx context.Context, run stackRun, state *persistedState) error {
	if _, uncertain := state.PossiblyRunning[run.stack.Name]; !uncertain {
		return d.runWholeUp(ctx, run, run.upArgs("--remove-orphans"))
	}
	run.commit = state.baseCommitFor(run.stack.Name)
	upErr := d.upStack(ctx, run, state, "--remove-orphans")
	if err := saveDeployState(d.stateDir, state); err != nil {
		slog.Error("could not save deploy state", "err", err)
	}
	return upErr
}

// recordHealedImages records what runs after a heal up, even a failed one: it may have started a newer local image (ADR-0054).
func (d *Deployer) recordHealedImages(ctx context.Context, run stackRun, state *persistedState) {
	running := d.runningImages(ctx, run)
	if len(running) == 0 {
		return
	}
	state.recordRunningImages(run.stack.Name, running)
	if err := saveDeployState(d.stateDir, state); err != nil {
		slog.Error("could not save the running images after self-heal", "stack", run.stack.Name, "err", err)
	}
}

// recordHealedBaseline records, saves and publishes what a successful heal left running.
func (d *Deployer) recordHealedBaseline(ctx context.Context, run stackRun, state *persistedState) {
	state.recordBaseline(run.stack.Name, d.readBaseline(ctx, run), d.now())
	if err := saveDeployState(d.stateDir, state); err != nil {
		slog.Error("could not save deploy state", "err", err)
	}
	d.publishBaselines(state)
}

// deployedVersionRun returns the run that applies the recorded version; commit is the restored compose file's base, empty when the clone is used as is.
func (d *Deployer) deployedVersionRun(ctx context.Context, run stackRun, cfg *config.Config, state *persistedState) (_ stackRun, commit string, cleanup func(), err error) {
	recorded := state.hashesFor(run.stack.Name)
	if len(recorded) == 0 {
		return stackRun{}, "", nil, fmt.Errorf("%w: no deployed version is recorded", ErrHealDeferred)
	}

	compose, err := parseComposeFile(run.composePath)
	if err != nil {
		slog.Debug("self-heal: compose file does not parse, Dockerfiles are not compared", "stack", run.stack.Name, "err", err)
	}
	current, _, refusal, err := d.hashStackInputs(ctx, run.stack, cfg.StacksBaseDir, filepath.Dir(run.composePath), cfg.VarsFile, compose)
	if err != nil {
		return stackRun{}, "", nil, fmt.Errorf("compute per-file hashes: %w", err)
	}

	if refusal != nil {
		addUnchangedRecorded(ctx, current, recorded)
	}
	differing := differingInputs(current, recorded)
	switch {
	case len(differing) == 0:
		run.recreateContainers = d.networksChanged(ctx, run, state.possiblyRunningCommits(run.stack.Name))
		return run, "", func() {}, nil
	case !run.restorable(differing):
		return stackRun{}, "", nil, fmt.Errorf("%w: pending change in %v", ErrHealDeferred, d.repoRelativePaths(differing))
	case state.Unrestored[run.stack.Name]:
		return stackRun{}, "", nil, fmt.Errorf("%w: the failed new version was left running because its rollback was skipped; revert the change in Git, push a fix or retry it", ErrHealDeferred)
	}

	base := state.baseCommitFor(run.stack.Name)
	if d.commitReader == nil || base == "" {
		return stackRun{}, "", nil, fmt.Errorf("%w: the compose file has a pending change and no base commit is recorded", ErrHealDeferred)
	}
	restored, cleanup, err := d.runAtCommit(ctx, run, base)
	if err != nil {
		return stackRun{}, "", nil, err
	}
	if override := changedOverride(differing, filepath.Dir(run.composePath)); override != "" {
		isRecorded, err := restored.hasRecordedOverride(ctx, override, recorded)
		if err != nil || !isRecorded {
			cleanup()
		}
		if err != nil {
			return stackRun{}, "", nil, err
		}
		if !isRecorded {
			return stackRun{}, "", nil, fmt.Errorf("%w: pending change in %s, whose recorded version Git does not hold", ErrHealDeferred, d.repoRelative(override))
		}
	}
	restored.recreateContainers = d.networksDifferBetween(ctx, run, base, state.possiblyRunningCommits(run.stack.Name))
	return restored, base, cleanup, nil
}

// addUnchangedRecorded adds the recorded files a refused version's list misses and that still hash as recorded.
func addUnchangedRecorded(ctx context.Context, current, recorded stackFileHashes) {
	for _, path := range droppedInputs(current, recorded) {
		if hash, err := hashFile(ctx, path); err == nil && hash == recorded[path] {
			current[path] = hash
		}
	}
}

// restorable reports whether every differing input is one runAtCommit restores: the compose file or the override a deploy auto-loads.
func (r stackRun) restorable(differing []string) bool {
	files := []string{r.composePath}
	if r.projectDir == "" {
		files = append(files, overridePaths(filepath.Dir(r.composePath))...)
	}
	return !slices.ContainsFunc(differing, func(path string) bool { return !slices.Contains(files, path) })
}

// hasRecordedOverride reports whether the restored run carries the override the recorded version ran with, not a pending one Git has no history of.
func (r stackRun) hasRecordedOverride(ctx context.Context, pending string, recorded stackFileHashes) (bool, error) {
	recordedHash := ""
	for _, path := range overridePaths(filepath.Dir(pending)) {
		if hash, ok := recorded[path]; ok {
			recordedHash = hash
		}
	}
	if len(r.extraComposeFiles) == 0 {
		return recordedHash == "", nil
	}
	restored := r.extraComposeFiles[0]
	if recordedHash == "" {
		return !sameFile(restored, pending), nil
	}
	hash, err := hashFile(ctx, restored)
	if err != nil {
		return false, fmt.Errorf("hash the restored compose override: %w", err)
	}
	return hash == recordedHash, nil
}

// sameFile reports whether both paths lead to one existing file.
func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// differingInputs is changedFiles, sorted.
func differingInputs(current, recorded stackFileHashes) []string {
	differing := changedFiles(current, recorded)
	slices.Sort(differing)
	return differing
}
