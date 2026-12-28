package deploy

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/nixos"
)

// NixosStateKey is the reserved stack key for the NixOS rebuild in state, events and metrics.
const NixosStateKey = config.ReservedStackName

// rebuildNixOSIfChanged runs nixos-rebuild when the host config changed (ADR-0065), pre-saving state since the switch may restart skipper.
// Returns false when the phase failed and the stack deploys must abort; units failed after an applied switch do not abort.
func (d *Deployer) rebuildNixOSIfChanged(ctx context.Context, cfg *config.Config, state *persistedState) bool {
	startTime := d.now()

	reconciled, ok := d.reconcileInterruptedRebuild(ctx, cfg, state, startTime)
	if !ok {
		return false
	}
	sys, ok := d.measureNixSystem(ctx, cfg, state, startTime)
	if !ok {
		return false
	}
	if !sys.changed {
		d.skipUnchangedSystem(cfg, state, sys, !reconciled)
		return true
	}
	fingerprint := sys.current.fingerprint()

	// LastDeployedCommit only advances at the end of the run, so it is still the diff base.
	cs := d.collectChange(ctx, sys.changedFiles, state.LastDeployedCommit, nil)
	if !d.gateRebuild(sys, cs) {
		return true
	}
	if d.isHeld(NixosStateKey, fingerprint, state, d.now()) {
		// Live-only like a held stack; the stacks stay aborted, since the host config never applied.
		logHeld(NixosStateKey, state)
		d.emit(events.StatusHeld, NixosStateKey, 0, "", cs)
		d.standNixOS("")
		return false
	}
	if d.shutdownRequested() {
		slog.Warn("shutdown before nixos-rebuild: not starting it; the next startup rebuilds")
		return false
	}
	return d.runRebuildRecorded(ctx, cfg, state, sys, fingerprint, cs, startTime)
}

// nixSystem is the host configuration as measured against the recorded state.
type nixSystem struct {
	recorded     stackFileHashes // the _nixos entry before this run
	current      stackFileHashes // what to record once the rebuild is due or done
	changedFiles []string
	changed      bool // the files (files mode) or the derivation (derivation mode) moved
}

// measureNixSystem hashes the nix files and evaluates the derivation; either failure aborts, since "could not tell" must never read as "unchanged" (ADR-0015, ADR-0065).
func (d *Deployer) measureNixSystem(ctx context.Context, cfg *config.Config, state *persistedState, startTime time.Time) (nixSystem, bool) {
	currentNixHashes, err := nixos.HashFiles(d.repoDir)
	if err != nil {
		return nixSystem{}, d.abortNixOSPhase(startTime, "could not hash the repo's nix files, aborting all stack deploys", err)
	}
	recorded := state.hashesFor(NixosStateKey)
	changed := nixos.DiffHashes(currentNixHashes, recorded)
	sys := nixSystem{recorded: recorded, current: stackFileHashes(currentNixHashes), changedFiles: changed, changed: len(changed) > 0}
	if cfg.NixOSRebuild.ComparesDerivation() {
		drv, err := d.systemDerivation(ctx, cfg.NixOSRebuild.Flake)
		if err != nil {
			return nixSystem{}, d.abortNixOSPhase(startTime, "could not evaluate the system derivation, aborting all stack deploys", err)
		}
		sys.current[nixos.SystemDrvKey] = drv
		sys.changed = recorded[nixos.SystemDrvKey] != drv // a missing key counts as changed
	}
	return sys, true
}

// reconcileInterruptedRebuild settles a rebuild an earlier process left marked (ADR-0025); false ok aborts the run with the marker kept.
func (d *Deployer) reconcileInterruptedRebuild(ctx context.Context, cfg *config.Config, state *persistedState, startTime time.Time) (reconciled, ok bool) {
	if len(state.NixOSRebuildInFlight) == 0 {
		return false, true
	}
	err := d.resumeNixOSRebuild(ctx, cfg.NixOSRebuild, state.NixOSRebuildUnrecorded)
	switch {
	case err != nil && (d.shutdownRequested() || ctx.Err() != nil):
		return false, false
	case errors.Is(err, nixos.ErrUnitUnreadable) || errors.Is(err, errNoOutputter):
		return false, d.abortNixOSPhase(startTime, "could not tell how the last nixos-rebuild ended, aborting all stack deploys", err)
	}

	marker := state.NixOSRebuildInFlight
	files := markedFiles(marker)
	// The interrupted run never advanced LastDeployedCommit, so it is still the diff base.
	cs := d.collectChange(ctx, files, state.LastDeployedCommit, nil)
	succeeded := err == nil
	applied := succeeded || errors.Is(err, nixos.ErrActivatedUnitsFailed)
	switch {
	case applied:
		state.release(NixosStateKey)
	case errors.Is(err, nixos.ErrNoRecord):
		// The attempts were counted by a skipper that lost its records, so they start over (ADR-0025).
		state.release(NixosStateKey)
		d.publishHeld(state)
		state.invalidateNixOSRebuild(marker)
	default:
		// Never applied: count the attempt and unrecord the pre-saved hashes (ADR-0015, ADR-0025).
		d.countFailedRebuild(state, state.hashesFor(NixosStateKey).fingerprint(), startTime, cs, err)
		state.invalidateNixOSRebuild(marker)
	}
	state.clearNixOSRebuildInFlight()
	if err := saveDeployState(d.stateDir, state); err != nil {
		slog.Error("could not save deploy state", "err", err)
	}

	if succeeded {
		metrics.DeploysTriggered.WithLabelValues(NixosStateKey).Inc()
		metrics.LastDeployTimestamp.WithLabelValues(NixosStateKey).Set(float64(time.Now().Unix()))
		d.emit(events.StatusSuccess, NixosStateKey, 0, "", cs)
		d.clearNixOSFailure()
		slog.Info("reconciled nixos-rebuild interrupted by a self-restart", "changed_files", files)
		return true, true
	}
	slog.Error("the last nixos-rebuild did not succeed", "err", err)
	metrics.DeployErrors.WithLabelValues(NixosStateKey).Inc()
	d.emit(events.StatusFailed, NixosStateKey, 0, err.Error(), cs)
	d.standNixOS(err.Error())
	return applied, true
}

// skipUnchangedSystem settles a phase with nothing to rebuild, without a skipped event after a reconciled success.
func (d *Deployer) skipUnchangedSystem(cfg *config.Config, state *persistedState, sys nixSystem, reportSkipped bool) {
	d.clearQueued(NixosStateKey)
	state.release(NixosStateKey) // a reverted config leaves nothing to hold
	if reportSkipped {
		metrics.DeploysSkipped.WithLabelValues(NixosStateKey).Inc()
		d.emit(events.StatusSkipped, NixosStateKey, 0, "", changeSet{})
	}
	d.recordUnchangedSystem(cfg, state, sys.current)
	d.nixosFailing.rebuild = false
	d.publishStanding()
}

// gateRebuild reports whether the rebuild runs now; a paused _nixos queues without pre-saving, and the stacks still run.
func (d *Deployer) gateRebuild(sys nixSystem, cs changeSet) bool {
	if d.isPaused(NixosStateKey) {
		d.takeRetryRequest(NixosStateKey)
		reason, level := d.markQueued(NixosStateKey, sys.changedFiles)
		metrics.DeploysQueued.WithLabelValues(NixosStateKey).Inc()
		d.emit(events.StatusQueued, NixosStateKey, 0, "", cs)
		slog.Log(context.Background(), level, "nixos-rebuild deferred: autosync paused", "reason", reason, "changed_files", sys.changedFiles)
		return false
	}
	d.clearQueued(NixosStateKey)
	return true
}

// runRebuildRecorded pre-saves hashes with an in-flight marker (ADR-0005, ADR-0025), rebuilds and records the outcome; false aborts the stack deploys.
func (d *Deployer) runRebuildRecorded(ctx context.Context, cfg *config.Config, state *persistedState, sys nixSystem, fingerprint string, cs changeSet, startTime time.Time) bool {
	// Saved before the reset: an old marker still on disk would be judged by the new record.
	if err := d.saveState(d.stateDir, state); err != nil {
		return d.abortUnmarkedRebuild(state, startTime, err)
	}
	if err := nixos.ResetResult(d.rebuildResultPath()); err != nil {
		return d.abortNixOSPhase(startTime, "could not reset the last rebuild's record, aborting all stack deploys", err)
	}
	state.recordStack(NixosStateKey, sys.current)
	state.markNixOSRebuildInFlight(inFlightMarker(sys.changedFiles))
	// Unmarked, a cut-off rebuild could not be told from a finished one (ADR-0025).
	if err := d.saveState(d.stateDir, state); err != nil {
		// The marker may be in place despite the error (a failed directory fsync): take it back.
		state.revertStack(NixosStateKey, sys.recorded)
		state.clearNixOSRebuildInFlight()
		if revertErr := d.saveState(d.stateDir, state); revertErr != nil {
			slog.Error("could not save deploy state", "err", revertErr)
		}
		return d.abortUnmarkedRebuild(state, startTime, err)
	}

	if err := d.runNixOSRebuild(ctx, cfg.NixOSRebuild); err != nil {
		return d.recordFailedRebuild(state, sys, fingerprint, cs, startTime, err)
	}

	// The marker clear and the hold's release are persisted by the run's end-of-run save.
	state.clearNixOSRebuildInFlight()
	state.release(NixosStateKey)
	metrics.DeploysTriggered.WithLabelValues(NixosStateKey).Inc()
	metrics.LastDeployTimestamp.WithLabelValues(NixosStateKey).Set(float64(time.Now().Unix()))
	d.emit(events.StatusSuccess, NixosStateKey, time.Since(startTime), "", cs)
	d.clearNixOSFailure()
	if len(sys.changedFiles) == 0 {
		slog.Info("nixos-rebuild complete: the system derivation changed without a nix-file change", "drv", sys.current[nixos.SystemDrvKey])
	} else {
		slog.Info("nixos-rebuild complete", "changed_files", sys.changedFiles)
	}
	return true
}

func (d *Deployer) abortUnmarkedRebuild(state *persistedState, startTime time.Time, err error) bool {
	// Only a retry gets a hold that is not due this far, and it was consumed without a rebuild.
	if h, held := state.heldFor(NixosStateKey); held && !h.due(d.now()) {
		d.requeueRetry(NixosStateKey)
	}
	return d.abortNixOSPhase(startTime, "could not save the rebuild marker, aborting all stack deploys", markerSaveError(d.stateDir, err))
}

// markerSaveError drops the random temp-file name, so repeats collapse in the history (ADR-0056).
func markerSaveError(stateDir string, err error) error {
	var pathErr *fs.PathError
	var linkErr *os.LinkError
	switch {
	case errors.As(err, &pathErr):
		err = pathErr.Err
	case errors.As(err, &linkErr):
		err = linkErr.Err
	}
	return fmt.Errorf("nixos-rebuild not started: could not save its rebuild marker in state_dir %s: %w; make it writable with free space, the next sync retries", stateDir, err)
}

// recordFailedRebuild settles a failed rebuild and reports whether the stack deploys may still run.
func (d *Deployer) recordFailedRebuild(state *persistedState, sys nixSystem, fingerprint string, cs changeSet, startTime time.Time, err error) bool {
	if d.shutdownRequested() && errors.Is(err, nixos.ErrNotStarted) {
		// Not a self-restart: a kept marker would read as a success at the next startup (ADR-0025).
		slog.Warn("shutdown before nixos-rebuild started: the next startup rebuilds", "err", err)
		state.revertStack(NixosStateKey, sys.recorded)
		state.clearNixOSRebuildInFlight()
		if err := saveDeployState(d.stateDir, state); err != nil {
			slog.Error("could not save deploy state", "err", err)
		}
		return false
	}
	if d.shutdownRequested() {
		// A self-restart, not a failure: keep hashes and marker for the next startup (ADR-0014, ADR-0025).
		slog.Warn("shutdown during nixos-rebuild: the rebuild keeps running in its transient unit; stack deploys abort and reconcile on the next sync", "err", err)
		return false
	}
	appliedWithFailedUnits := errors.Is(err, nixos.ErrActivatedUnitsFailed)
	switch {
	case appliedWithFailedUnits:
		// Applied: keep the hashes; a rebuild cannot fix the units, and one waiting on a stack needs the stack phase (ADR-0071).
		state.release(NixosStateKey)
		slog.Error("nixos-rebuild activated the new configuration but units failed; continuing with the stack deploys", "err", err)
	default:
		// Never applied: revert so the next sync retries (ADR-0015).
		slog.Error("nixos-rebuild failed, aborting all stack deploys", "err", err)
		state.revertStack(NixosStateKey, sys.recorded)
		d.countFailedRebuild(state, fingerprint, startTime, cs, err)
	}
	state.clearNixOSRebuildInFlight()
	if err := saveDeployState(d.stateDir, state); err != nil {
		slog.Error("could not save deploy state", "err", err)
	}
	metrics.DeployErrors.WithLabelValues(NixosStateKey).Inc()
	d.emit(events.StatusFailed, NixosStateKey, time.Since(startTime), err.Error(), cs)
	d.standNixOS(err.Error())
	return appliedWithFailedUnits
}

// countFailedRebuild backs off and then holds like a pre-start stack failure (ADR-0064); a cut-off rebuild is due at once until the hold.
func (d *Deployer) countFailedRebuild(state *persistedState, fingerprint string, started time.Time, cs changeSet, err error) {
	h := state.recordPreStartFailure(NixosStateKey, fingerprint, started, d.now(), newestCommit(cs))
	if h.backingOff() && errors.Is(err, nixos.ErrInterrupted) {
		h.RetryAt = h.Since
		state.hold(NixosStateKey, h)
	}
	logPreStartFailure(NixosStateKey, h)
	d.publishHeld(state)
}

// abortNixOSPhase reports a failure before a rebuild started; the stack deploys abort.
func (d *Deployer) abortNixOSPhase(startTime time.Time, msg string, err error) bool {
	slog.Error(msg, "err", err)
	metrics.DeployErrors.WithLabelValues(NixosStateKey).Inc()
	d.emit(events.StatusFailed, NixosStateKey, time.Since(startTime), err.Error(), changeSet{})
	d.standNixOS(err.Error())
	return false
}

func (d *Deployer) standNixOS(message string) {
	d.nixosFailing.set(message)
	d.publishStanding()
}

func (d *Deployer) clearNixOSFailure() {
	d.nixosFailing = nixosFailure{}
	d.publishStanding()
}

// recordUnchangedSystem records the nix file hashes when the derivation is unchanged, so a later rebuild does not list them (ADR-0065).
func (d *Deployer) recordUnchangedSystem(cfg *config.Config, state *persistedState, current stackFileHashes) {
	if cfg.NixOSRebuild.ComparesDerivation() {
		state.recordStack(NixosStateKey, current)
	}
}

// rebuildResultName is the file in state_dir the rebuild unit records its end in.
const rebuildResultName = "nixos-rebuild.result"

func (d *Deployer) rebuildResultPath() string {
	return filepath.Join(d.stateDir, rebuildResultName)
}

// runNixOSRebuild dispatches the rebuild and waits for its outcome.
func (d *Deployer) runNixOSRebuild(ctx context.Context, rebuild *config.NixOSRebuild) error {
	return d.withRebuilder(ctx, func(ctx context.Context, r *nixos.Rebuilder) error {
		return r.Rebuild(ctx, d.repoDir, rebuild.Flake, rebuild.Timeout(), d.rebuildResultPath())
	})
}

// resumeNixOSRebuild waits for the outcome of an already dispatched rebuild; unrecorded is one whose unit writes no end record.
func (d *Deployer) resumeNixOSRebuild(ctx context.Context, rebuild *config.NixOSRebuild, unrecorded bool) error {
	return d.withRebuilder(ctx, func(ctx context.Context, r *nixos.Rebuilder) error {
		if unrecorded {
			return r.ResumeUnrecorded(ctx, rebuild.Timeout())
		}
		return r.Resume(ctx, d.rebuildResultPath(), rebuild.Timeout())
	})
}

// withRebuilder stops waiting on shutdown: the switch may be restarting this service (ADR-0014).
func (d *Deployer) withRebuilder(ctx context.Context, wait func(context.Context, *nixos.Rebuilder) error) error {
	if d.shutdownCtx != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(d.shutdownCtx, cancel)()
	}
	if d.outputter == nil {
		return errNoOutputter
	}
	return wait(ctx, nixos.New(d.runner, d.outputter))
}

func (d *Deployer) shutdownRequested() bool {
	return d.shutdownCtx != nil && d.shutdownCtx.Err() != nil
}
