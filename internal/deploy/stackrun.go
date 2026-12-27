// Per-stack apply pipeline: resolve inputs, detect changes, apply, record.

package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// stackPrep bundles what deployStackIfChanged resolves before change detection.
type stackPrep struct {
	run           stackRun
	compose       *composeFile // nil when the compose file failed to parse
	currentImages serviceImageByName
	currentHashes stackFileHashes
	refusal       error // why these inputs must not be deployed as a new version
}

// noteRefusal warns once per finding that a stack's files are read as an older skipper read them.
func (d *Deployer) noteRefusal(stack string, refusal error) {
	if refusal == nil {
		d.refusedFiles.clear(stack)
		return
	}
	if d.refusedFiles.record(stack, refusal.Error()) {
		slog.Warn("compose files are refused as a new version; the running version is read from the first documents", "stack", stack, "err", refusal)
	}
}

// prepareStackRun resolves the run values (Invariant 1), compose parse, deploy gate and input hashes (Invariant 2).
func (d *Deployer) prepareStackRun(ctx context.Context, stack config.Stack, baseDir, varsFile string, baseEnv []string) (stackPrep, error) {
	// Change detection always uses the repo clone so that merged PRs are detected.
	run := newStackRun(stack, baseDir, baseEnv)
	run.varsFile = varsFile
	repoDir := filepath.Dir(run.composePath)

	// On a parse failure the deploy degrades: no build tracking, pull everything.
	compose, err := parseComposeFile(run.composePath)
	if err != nil {
		slog.Warn("could not parse compose file, pulling all services and skipping build tracking", "stack", stack.Name, "err", err)
	}

	// Resolved once so rollback.go, rollout.go and applyStack see the effective gate (ADR-0046, ADR-0049).
	run.stack.DeployHealthCheck = resolveHealthCheck(stack, compose)

	var currentImages serviceImageByName
	if compose != nil {
		currentImages = compose.images()
	}

	currentHashes, effective, refusal, err := d.hashStackInputs(ctx, stack, baseDir, repoDir, varsFile, compose)
	if err != nil {
		return stackPrep{}, fmt.Errorf("compute per-file hashes: %w", err)
	}
	run.effective = effective
	d.noteRefusal(stack.Name, refusal)

	return stackPrep{
		run:           run,
		compose:       compose,
		currentImages: currentImages,
		currentHashes: currentHashes,
		refusal:       refusal,
	}, nil
}

//nolint:funlen // R-02
func (d *Deployer) deployStackIfChanged(ctx context.Context, stack config.Stack, baseDir, varsFile string, baseEnv []string, state *persistedState) (err error) {
	prep, err := d.prepareStackRun(ctx, stack, baseDir, varsFile, baseEnv)
	if err != nil {
		d.emitDeployFailure(stack.Name, 0, err, changeSet{})
		return err
	}

	changed := changedFiles(prep.currentHashes, state.hashesFor(stack.Name))
	if len(changed) == 0 {
		// Debug: once per stack per tick; the skipped event and run summary still report it (ADR-0042).
		slog.Debug("skipping stack, no changes detected", "stack", stack.Name)
		d.clearQueued(stack.Name) // nothing pending anymore
		d.clearPending(stack.Name)
		d.takeRetryRequest(stack.Name)
		// A revert settles once the containers run the recorded version (ADR-0068), also without a hold after a shutdown; a failed converge leaves the stack unsettled.
		if _, held := state.heldFor(stack.Name); held || state.mayRunFailedVersion(stack.Name) {
			emitted, err := d.settleReverted(ctx, prep, state)
			if err != nil {
				return err
			}
			state.markSettled(stack.Name)
			if emitted {
				return nil
			}
		} else {
			state.markSettled(stack.Name)
		}
		metrics.DeploysSkipped.WithLabelValues(stack.Name).Inc()
		d.emit(events.StatusSkipped, stack.Name, 0, "", changeSet{})
		return nil
	}

	// Only a new version is refused; the one that runs is skipped, healed and restored as before.
	if prep.refusal != nil {
		d.emitDeployFailure(stack.Name, 0, prep.refusal, changeSet{})
		return prep.refusal
	}

	// Paused: defer without recording hashes, so the stack stays dirty and deploys once sync resumes.
	att := attribution{
		composePath:   prep.run.composePath,
		compose:       prep.run.effective,
		stack:         stack,
		varsFile:      varsFile,
		stacksBaseDir: baseDir,
		dropped:       droppedInputs(prep.currentHashes, state.hashesFor(stack.Name)),
	}

	if err := d.upgradeHold(ctx, stack, baseDir, varsFile, prep.currentHashes, state); err != nil {
		d.emitDeployFailure(stack.Name, 0, err, changeSet{}) // unknown inputs must not release the hold
		return err
	}
	fingerprint := prep.currentHashes.fingerprint()
	if d.isPaused(stack.Name) {
		d.takeRetryRequest(stack.Name) // must not deploy a held change once autosync resumes
		reason, level := d.markQueued(stack.Name, changed)
		metrics.DeploysQueued.WithLabelValues(stack.Name).Inc()
		// Carry the waiting diff so the paused row can show it.
		base := state.baseCommitFor(stack.Name)
		queuedChange := d.collectChange(ctx, changed, base, att.envFiles())
		queuedChange.fileChanges = d.attributeChanges(ctx, att, changed, base)
		d.notePending(stack.Name, PendingPaused, fingerprint, base, queuedChange, pendingImageChanges(prep.currentImages, state.imagesFor(stack.Name)))
		d.emit(events.StatusQueued, stack.Name, 0, "", queuedChange)
		slog.Log(ctx, level, "deploy deferred: autosync paused", "stack", stack.Name, "reason", reason, "changed_files", changed)
		return nil
	}
	// Deploying now: no longer an autosync deferral, whatever the outcome.
	d.clearQueued(stack.Name)

	if d.isHeld(stack.Name, holdFingerprint(fingerprint), state, d.now()) {
		// Live-only: the causing failure is already in history, and this recurs every tick.
		logHeld(stack.Name, state)
		d.emit(events.StatusHeld, stack.Name, 0, "", changeSet{files: changed})
		d.noteHeld(ctx, att, changed, fingerprint, prep.currentImages, state)
		return ErrHeld
	}

	deployStart := d.now()
	d.emit(events.StatusDeploying, stack.Name, 0, "", changeSet{files: changed})
	// This stack is now the active deploy: surface the ones still to come.
	d.publishUpcomingAfter(stack.Name)
	slog.Info("deploying stack", "stack", stack.Name, "dir", filepath.Dir(prep.run.composePath), "project_dir", prep.run.projectDir, "changed_files", d.repoRelativePaths(changed))
	base := state.baseCommitFor(stack.Name)
	cs := d.collectChange(ctx, changed, base, att.envFiles())
	// Name the services each changed file reaches (ADR-0059).
	cs.fileChanges = d.attributeChanges(ctx, att, changed, base)
	// Captured before the deploy so a failure carries the same list; skipped without a parse, which would report every service removed.
	if prep.compose != nil {
		cs.imageChanges = imageChanges(prep.currentImages, state.imagesFor(stack.Name))
	}
	prep.run.commit = d.headCommit(ctx)
	prep.run.hookEnv = d.hookContextEnv(ctx, prep.run, prep.compose, cs, base, state.mayRunAnotherVersion(stack.Name, base))
	// A gated success reports a verified deploy, not just a completed one.
	cs.healthGated = prep.run.stack.DeployHealthCheck != nil
	// Every error below emits its terminal event here; the success path returns nil, so this never double-fires.
	defer func() {
		if err == nil {
			return
		}
		if errors.Is(err, errRestoreSkipped) {
			state.recordRestoreOutcome(stack.Name, true)
		}
		switch {
		case ctx.Err() != nil:
			// Cut short by shutdown: says nothing about the change, even one tagged ErrNewVersionFailed.
		case errors.Is(err, ErrNewVersionFailed):
			state.hold(stack.Name, heldChange{Fingerprint: holdFingerprint(fingerprint), Since: d.now(), Status: failureStatus(err), Commit: newestCommit(cs)})
		default:
			h := state.recordPreStartFailure(stack.Name, holdFingerprint(fingerprint), deployStart, d.now(), newestCommit(cs))
			logPreStartFailure(stack.Name, h)
		}
		if h, held := state.heldFor(stack.Name); held && ctx.Err() == nil {
			d.notePending(stack.Name, heldKind(h), fingerprint, base, cs, cs.imageChanges)
		}
		// Published before the event, so a retry reacting to it finds the hold.
		d.publishHeld(state)
		d.emitDeployFailure(stack.Name, time.Since(deployStart), err, cs)
	}()
	metrics.DeploysTriggered.WithLabelValues(stack.Name).Inc()
	prep.run.recreateContainers = d.networksChanged(ctx, prep.run, state.possiblyRunningCommits(stack.Name))

	if err := d.applyStack(ctx, prep, state); err != nil {
		return err
	}

	// Read only on success; with a baseline it replaces the compose delta, so a moved floating tag shows.
	running := d.runningImages(ctx, prep.run)
	if delta, ok := runningImageDelta(running, state.runningImagesFor(stack.Name), prep.compose); ok {
		cs.imageChanges = delta
	}

	d.recordStackSuccess(prep, state, deployStart, cs, running, d.readBaseline(ctx, prep.run))
	return nil
}

// applyStack runs hooks, pull, build, up or rollout, gates and the on-demand stop; every returned error has been through the rollback path where one applies.
func (d *Deployer) applyStack(ctx context.Context, prep stackPrep, state *persistedState) error {
	run, compose := prep.run, prep.compose

	// Pinned for the whole apply: a `pull_policy: build` service builds again inside up (ADR-0057).
	run, cleanup, err := run.withClonedBuildContexts(compose)
	if err != nil {
		return err
	}
	defer cleanup()

	stack := run.stack

	// pre_deploy runs while the old version is up (ADR-0038); a failure aborts with nothing to roll back.
	if err := d.runHooks(ctx, run, hookPhasePre, stack.Hooks.PreDeploy); err != nil {
		return err
	}

	if err := d.pullIfImagesChanged(ctx, run, compose, prep.currentImages, state.imagesFor(stack.Name)); err != nil {
		return fmt.Errorf("docker compose pull: %w", err)
	}

	if prep.run.effective.hasBuild() {
		slog.Info("building images", "stack", stack.Name)
		buildArgs := []string{"build"}
		if !d.bootstrapRun {
			// --pull refreshes the base image; on a bootstrap run that is an unasked-for jump.
			buildArgs = append(buildArgs, "--pull")
		}
		if err := d.runDockerCompose(ctx, run, buildArgs...); err != nil {
			return fmt.Errorf("docker compose build: %w", err)
		}
	}

	// A roll-forward (errRolledForward) already verified the new version.
	if err := d.applyNewVersion(ctx, run, compose, state); err != nil && !errors.Is(err, errRolledForward) {
		return err
	}

	d.stopOnDemandContainers(ctx, stack, compose)
	return nil
}

// applyNewVersion ups and verifies the new version, rolling back on a decided failure and holding an undecided one (ADR-0072).
func (d *Deployer) applyNewVersion(ctx context.Context, run stackRun, compose *composeFile, state *persistedState) error {
	// A replaced network stops every container, so there is no old version left for a canary to stand beside.
	if run.stack.Rollout != nil && !run.recreateContainers {
		if err := d.rollout(ctx, run, compose, state); err != nil {
			return err
		}
	} else if err := d.upInPlace(ctx, run, compose, state); err != nil {
		return err
	} else if run.stack.Rollout != nil {
		if err := d.awaitRolledInPlace(ctx, run, compose, state); err != nil {
			return err
		}
	}
	stage, err := d.verifyNewVersion(ctx, run)
	if err == nil {
		return nil
	}
	if errors.Is(err, errStillStarting) {
		state.dropBaseline(run.stack.Name) // the new version is left running
		return stillStartingError(run, err, healthCheckShortfall(run.stack, compose))
	}
	return d.rollBackFailedDeploy(ctx, run, compose, state, stage, err)
}

// upInPlace ups the whole stack, rolling back when that fails; --remove-orphans removes containers for services deleted from docker-compose.yml.
func (d *Deployer) upInPlace(ctx context.Context, run stackRun, compose *composeFile, state *persistedState) error {
	if err := d.upStack(ctx, run, state, "--remove-orphans"); err != nil {
		return d.rollBackFailedDeploy(ctx, run, compose, state, "docker compose up", err)
	}
	return nil
}

// verifyNewVersion runs the readiness wait, the HTTP probe (ADR-0022) and the post_deploy hooks, a user-authored gate (ADR-0038); returns the failing stage.
func (d *Deployer) verifyNewVersion(ctx context.Context, run stackRun) (stage string, err error) {
	if err := d.awaitReady(ctx, run); err != nil {
		return "health check", err
	}
	if err := d.probeHealthURL(ctx, run.stack.DeployHealthCheck); err != nil {
		return "health check", err
	}
	if err := d.runHooks(ctx, run, hookPhasePost, run.stack.Hooks.PostDeploy); err != nil {
		return "post_deploy hook", err
	}
	return "", nil
}

// stopOnDemandContainers stops the on_demand_containers up just started; a failure is only logged.
func (d *Deployer) stopOnDemandContainers(ctx context.Context, stack config.Stack, compose *composeFile) {
	if len(stack.OnDemandContainers) == 0 {
		return
	}
	if compose != nil {
		compose.warnUnmatchedOnDemandContainers(stack.Name, stack.OnDemandContainers)
	}
	slog.Info("stopping on-demand containers after deploy", "stack", stack.Name, "containers", stack.OnDemandContainers)
	if err := d.runner.Run(ctx, "", nil, "docker", append([]string{"stop", "--"}, stack.OnDemandContainers...)...); err != nil {
		slog.Warn("could not stop on-demand containers", "stack", stack.Name, "err", err)
	}
}

// recordStackSuccess records hashes, images and project dir (Invariant 2) and emits success; a nil running or baseline keeps the previous one.
func (d *Deployer) recordStackSuccess(prep stackPrep, state *persistedState, deployStart time.Time, cs changeSet, running serviceImageByName, baseline map[string]ServiceBaseline) {
	name := prep.run.stack.Name
	state.recordStack(name, prep.currentHashes)
	state.runsRecordedVersion(name)
	state.release(name) // a retried or backed-off change that now deployed
	d.clearPending(name)
	if prep.currentImages != nil {
		state.recordImages(name, prep.currentImages)
	}
	state.recordRunningImages(name, running)
	state.recordBaseline(name, baseline, d.now())
	state.recordProjectDir(name, prep.run.effectiveProjectDir())
	state.markSettled(name)
	metrics.LastDeployTimestamp.WithLabelValues(name).Set(float64(time.Now().Unix()))
	eventID := d.emit(events.StatusSuccess, name, time.Since(deployStart), "", cs)
	if eventID != 0 {
		// The event ID lets the log view fetch this deploy's diffs.
		slog.Info("deploy complete", "stack", name, "event_id", eventID)
	} else {
		slog.Info("deploy complete", "stack", name)
	}
}

// BootstrapPullSkipped is the log message of a stack whose pull a bootstrap run skipped (ADR-0051).
const BootstrapPullSkipped = "skipping pull, bootstrap run"

// pullIfImagesChanged pulls only when an image: reference changed, excluding build services; without a parse it pulls everything.
func (d *Deployer) pullIfImagesChanged(ctx context.Context, run stackRun, compose *composeFile, currentImages, previousImages serviceImageByName) error {
	if d.bootstrapRun {
		// Every image reads as changed, so a pull would move every floating tag unattended; compose still fetches missing images (ADR-0051).
		slog.Info(BootstrapPullSkipped, "stack", run.stack.Name)
		return nil
	}
	if currentImages != nil && !hasAnyImageChanged(currentImages, previousImages) {
		slog.Info("skipping pull, no image changes", "stack", run.stack.Name)
		return nil
	}

	if compose == nil {
		return d.runDockerCompose(ctx, run, "pull", "--quiet")
	}

	pullable := compose.pullableServices()
	if len(pullable) == 0 {
		slog.Info("skipping pull, all services use locally-built images", "stack", run.stack.Name)
		return nil
	}
	pullArgs := append([]string{"pull", "--quiet", "--"}, pullable...)
	return d.runDockerCompose(ctx, run, pullArgs...)
}

// runDockerCompose runs a docker compose command for the stack run.
func (d *Deployer) runDockerCompose(ctx context.Context, run stackRun, args ...string) error {
	dir, env, argv, err := d.composeCommand(run, args...)
	if err != nil {
		return err
	}
	return withFailureCause(d.runner.Run(ctx, dir, env, "docker", argv...))
}
