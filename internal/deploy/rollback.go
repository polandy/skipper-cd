package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/metrics"
)

// ErrRolledBack marks a failed deploy whose rollback succeeded; drives the rolled_back event.
var ErrRolledBack = errors.New("rolled back to previous version")

// ErrRollbackUnhealthy marks a rollback whose restored version also failed the health gate; drives rolled_back_unhealthy.
var ErrRollbackUnhealthy = errors.New("rolled back but still unhealthy")

// ErrNewVersionFailed marks a change that failed after it started, rollback or not; such a change is held (ADR-0062).
var ErrNewVersionFailed = errors.New("new version failed after it started")

// errNewVersionMark tags ErrNewVersionFailed without changing the error text the event and UI show.
var errNewVersionMark error = silentMark{ErrNewVersionFailed}

// errRestoreSkipped marks a failed new version left running on purpose: rollback off, beyond patch_only, or still starting.
var errRestoreSkipped = errors.New("restore skipped")

// errLeftRunningMark is errNewVersionMark for a failure that also skipped the restore.
var errLeftRunningMark error = silentMark{errors.Join(ErrNewVersionFailed, errRestoreSkipped)}

// errRolledForward marks an unhealthy rollback whose roll-forward passed every gate, recorded as a success (ADR-0072).
var errRolledForward = errors.New("rolled forward to the new version")

// silentMark is an error with no text of its own that unwraps to target.
type silentMark struct{ target error }

func (m silentMark) Error() string { return "" }
func (m silentMark) Unwrap() error { return m.target }

// rollBackFailedDeploy rolls back unless the policy skips it, wrapping ErrRolledBack or ErrRollbackUnhealthy for the event status.
func (d *Deployer) rollBackFailedDeploy(ctx context.Context, run stackRun, compose *composeFile, state *persistedState, stage string, cause error) error {
	// A skipped restore leaves the failed version running and held (ADR-0050).
	switch rollbackPolicyOf(run.stack) {
	case config.RollbackNever:
		state.dropBaseline(run.stack.Name)
		slog.Error(stage+" failed; automatic rollback is disabled for this stack, leaving the failed version running for inspection", "stack", run.stack.Name, "err", cause)
		return fmt.Errorf("%s: %w%w", stage, cause, errLeftRunningMark)
	case config.RollbackPatchOnly:
		// Restoring an older image over data a bigger update migrated (ADR-0074).
		reason := updateBeyondPatch(compose, state.imagesFor(run.stack.Name))
		if reason == "" {
			if hidden := d.overrideHiddenImage(ctx, run, state.baseCommitFor(run.stack.Name)); hidden != "" {
				reason = unknownLevel(hidden)
			}
		}
		if reason != "" {
			state.dropBaseline(run.stack.Name)
			slog.Error(stage+" failed; rollback skipped (rollback: patch_only), leaving the failed version running for inspection", "stack", run.stack.Name, "reason", reason, "err", cause)
			return fmt.Errorf("%s: %w (rollback skipped: %s)%w", stage, cause, reason, errLeftRunningMark)
		}
	}

	slog.Error(stage+" failed, attempting rollback", "stack", run.stack.Name, "err", cause)

	rbErr := d.rollbackStack(ctx, run, state)
	if ctx.Err() == nil {
		state.recordRestoreOutcome(run.stack.Name, false)
	}
	if rbErr != nil {
		// Also on a roll-forward, whose success records anew.
		state.dropBaseline(run.stack.Name)
		if errors.Is(rbErr, ErrRollbackUnhealthy) {
			slog.Error("rollback ran but the restored version is still unhealthy", "stack", run.stack.Name, "err", rbErr)
			// Rolling forward would replace the old container that still serves with a version seen unhealthy.
			if errors.Is(rbErr, errStillStarting) || errors.Is(cause, errCanaryUnhealthy) {
				return fmt.Errorf("%s: %w (%w)%w", stage, cause, rbErr, errNewVersionMark)
			}
			fwdErr := d.rollForward(ctx, run, compose, state)
			if fwdErr == nil {
				slog.Warn("rolled forward: the new version passed its gates on the second try", "stack", run.stack.Name, "first_failure", cause)
				return fmt.Errorf("%s: %w (%w)", stage, cause, errRolledForward)
			}
			slog.Error("roll-forward to the new version failed too", "stack", run.stack.Name, "err", fwdErr)
			return fmt.Errorf("%s: %w (%w; roll-forward also failed: %w)%w", stage, cause, rbErr, fwdErr, errNewVersionMark)
		}
		slog.Error("rollback failed", "stack", run.stack.Name, "err", rbErr)
		return fmt.Errorf("%s: %w (rollback also failed: %w)%w", stage, cause, rbErr, errNewVersionMark)
	}
	slog.Info("rollback successful, old containers restored", "stack", run.stack.Name)
	metrics.DeployRollbacks.WithLabelValues(run.stack.Name).Inc()
	state.recordBaseline(run.stack.Name, d.readBaseline(ctx, run), d.now())
	return fmt.Errorf("%s: %w (%w)%w", stage, cause, ErrRolledBack, errNewVersionMark)
}

// rollbackStack ups the compose and env files from the stack's base commit (ADR-0061, ADR-0077), rerunning the health gate if any; failures wrap ErrRollbackUnhealthy.
func (d *Deployer) rollbackStack(ctx context.Context, run stackRun, state *persistedState) error {
	base := state.baseCommitFor(run.stack.Name)
	if d.commitReader == nil || base == "" {
		return fmt.Errorf("no previous commit available for rollback")
	}

	rbRun, cleanup, err := d.runAtCommit(ctx, run, base)
	if err != nil {
		return err
	}
	defer cleanup()
	rbRun, envCleanup, err := d.envAtCommit(ctx, rbRun, base)
	if err != nil {
		return err
	}
	defer envCleanup()

	rbRun.recreateContainers = run.recreateContainers || d.networksDifferBetween(ctx, run, base, state.possiblyRunningCommits(run.stack.Name))

	slog.Info("rolling back with previous compose and env files", "stack", run.stack.Name, "commit", base)
	if err := d.upStack(ctx, rbRun, state, rbRun.restoreFlags()...); err != nil {
		if run.stack.DeployHealthCheck != nil {
			return fmt.Errorf("restored version did not come up healthy: %w (%w)", err, ErrRollbackUnhealthy)
		}
		return err
	}
	if err := d.awaitReady(ctx, rbRun); err != nil {
		return fmt.Errorf("restored version did not come up healthy: %w (%w)", err, ErrRollbackUnhealthy)
	}
	if err := d.probeHealthURL(ctx, run.stack.DeployHealthCheck); err != nil {
		return fmt.Errorf("restored version failed the health probe: %w (%w)", err, ErrRollbackUnhealthy)
	}
	return nil
}

// rollForward reapplies the new version once after an unhealthy rollback (ADR-0072): a plain up, since a rollout cutover has nothing healthy left to protect, then the wait for the rollout services and the same gates.
func (d *Deployer) rollForward(ctx context.Context, run stackRun, compose *composeFile, state *persistedState) error {
	run.untouched = nil
	slog.Warn("rolling forward to the new version once", "stack", run.stack.Name)
	run.recreateContainers = run.recreateContainers || d.networksChanged(ctx, run, state.possiblyRunningCommits(run.stack.Name))
	if err := d.upStack(ctx, run, state, "--remove-orphans"); err != nil {
		return fmt.Errorf("docker compose up: %w", err)
	}
	if run.stack.Rollout != nil {
		// The gate takes an exit 0 or a missing health value as ready; a rolled service must be healthy.
		if _, err := d.waitNewHealthy(ctx, run, run.stack.Rollout.Services, nil, "container", d.rolloutTimeout(run.stack, compose)); err != nil {
			return fmt.Errorf("health check: %w", err)
		}
	}
	if stage, err := d.verifyNewVersion(ctx, run); err != nil {
		return fmt.Errorf("%s: %w", stage, err)
	}
	return nil
}

// runAtCommit applies the compose file as of commit via a temp file, with the override a deploy of it auto-loads, keeping --project-directory (Invariant 3) and dropping the build override (ADR-0057).
// Relative include:/extends: files do not resolve from the temp copy, so such a stack's restore fails and is reported as a failed rollback.
func (d *Deployer) runAtCommit(ctx context.Context, run stackRun, commit string) (stackRun, func(), error) {
	composePath, cleanup, err := d.composeFileAtCommit(ctx, "skipper-restored-*.yml", commit, run.composePath)
	if err != nil {
		return stackRun{}, nil, err
	}

	restored := run
	restored.commit = commit
	restored.composePath = composePath
	restored.extraComposeFiles = nil
	if run.projectDir != "" {
		return restored, cleanup, nil // a deploy passes -f, so compose loads no override
	}
	restored.projectDir = filepath.Dir(run.composePath)
	override, overrideCleanup, err := d.overrideAtCommit(ctx, run, commit)
	if err != nil {
		cleanup()
		return stackRun{}, nil, err
	}
	if override != "" {
		restored.extraComposeFiles = []string{override}
	}
	return restored, func() { cleanup(); overrideCleanup() }, nil
}

// unheldLink is a CommitReader's error for a symlink that leads to a path Git does not hold.
type unheldLink interface {
	error
	UnheldTarget() string
}

// atCommit returns path's content at the commit, or else the file to use as it is: a link's target Git has no history of.
func (d *Deployer) atCommit(ctx context.Context, commit, path string) (content []byte, asIs string, err error) {
	content, err = d.commitReader.FileAtCommit(ctx, commit, path)
	var link unheldLink
	if errors.As(err, &link) {
		return nil, link.UnheldTarget(), nil
	}
	return content, "", err
}

// composeFileAtCommit returns a compose file as of commit: a temp copy, or the file itself when Git does not hold it.
func (d *Deployer) composeFileAtCommit(ctx context.Context, pattern, commit, path string) (string, func(), error) {
	content, asIs, err := d.atCommit(ctx, commit, path)
	if err != nil {
		return "", nil, fmt.Errorf("retrieve old compose file %s: %w", d.repoRelative(path), err)
	}
	if asIs != "" {
		return asIs, func() {}, nil
	}
	return writeRestoredCompose(pattern, content)
}

// writeRestoredCompose writes a restored compose file to a private temp file and returns its path and removal.
func writeRestoredCompose(pattern string, content []byte) (string, func(), error) {
	tmpFile, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", nil, fmt.Errorf("create temp file: %w", err)
	}
	cleanup := func() {
		if err := os.Remove(tmpFile.Name()); err != nil {
			slog.Warn("could not remove restored compose file", "path", tmpFile.Name(), "err", err)
		}
	}
	if _, err := tmpFile.Write(content); err != nil {
		tmpFile.Close()
		cleanup()
		return "", nil, fmt.Errorf("write temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("write temp file: %w", err)
	}
	return tmpFile.Name(), cleanup, nil
}

// envAtCommit points the run's env_files and vars_file inside the clone at private copies of their content at commit (ADR-0077); files outside the clone are used as is.
func (d *Deployer) envAtCommit(ctx context.Context, run stackRun, commit string) (stackRun, func(), error) {
	rs := &envRestore{d: d, commit: commit}
	restored, err := rs.apply(ctx, run)
	if err != nil {
		rs.cleanup()
		return stackRun{}, nil, err
	}
	return restored, rs.cleanup, nil
}

// envRestore writes env files as of one commit into a private temp dir, created on first use.
type envRestore struct {
	d      *Deployer
	commit string
	dir    string
	// keepUnreadable leaves a file that cannot be read at commit at its current content; only a comparison may do that.
	keepUnreadable bool
}

func (rs *envRestore) apply(ctx context.Context, run stackRun) (stackRun, error) {
	restored := run
	restored.stack.EnvFiles = slices.Clone(run.stack.EnvFiles)
	for i, f := range run.stack.EnvFiles {
		if !rs.d.inClone(f) {
			continue
		}
		tmp, err := rs.restore(ctx, f, fmt.Sprintf("%d-%s", i, filepath.Base(f)))
		if err != nil && rs.keepUnreadable {
			slog.Debug("env file not readable at the commit, using its current content", "file", rs.d.repoRelative(f), "commit", rs.commit, "err", err)
			continue
		}
		if err != nil {
			return stackRun{}, err
		}
		restored.stack.EnvFiles[i] = tmp
	}
	if rs.d.inClone(run.varsFile) {
		tmp, err := rs.restore(ctx, run.varsFile, "vars-"+filepath.Base(run.varsFile))
		if err != nil && rs.keepUnreadable {
			slog.Debug("vars_file not readable at the commit, using its current content", "commit", rs.commit, "err", err)
			return restored, nil
		}
		if err != nil {
			return stackRun{}, err
		}
		if restored.baseEnv, err = BaseEnv(tmp); err != nil {
			return stackRun{}, fmt.Errorf("restored vars_file %s: %w", rs.d.repoRelative(run.varsFile), err)
		}
	}
	return restored, nil
}

// restore writes path's content at the commit to name in the temp dir, mode 0600 since it may hold secrets.
func (rs *envRestore) restore(ctx context.Context, path, name string) (string, error) {
	content, asIs, err := rs.d.atCommit(ctx, rs.commit, path)
	if err != nil {
		return "", fmt.Errorf("retrieve %s at the base commit: %w", rs.d.repoRelative(path), err)
	}
	if asIs != "" {
		return asIs, nil
	}
	if rs.dir == "" {
		if rs.dir, err = os.MkdirTemp("", "skipper-restored-env-*"); err != nil {
			return "", fmt.Errorf("create temp dir: %w", err)
		}
	}
	tmp := filepath.Join(rs.dir, name)
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		return "", fmt.Errorf("write restored %s: %w", rs.d.repoRelative(path), err)
	}
	return tmp, nil
}

func (rs *envRestore) cleanup() {
	if rs.dir == "" {
		return
	}
	if err := os.RemoveAll(rs.dir); err != nil {
		slog.Warn("could not remove restored env files", "path", rs.dir, "err", err)
	}
}

// inClone reports whether path lies in the clone, so Git holds its history; unlike insideRepo, an unknown clone holds nothing.
func (d *Deployer) inClone(path string) bool {
	if path == "" || d.repoDir == "" {
		return false
	}
	_, inside := RelToDir(d.repoDir, path)
	return inside
}
